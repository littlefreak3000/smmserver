package hubsync

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PretendoNetwork/super-mario-maker/hubclient"
)

// Config says where the copy lives and where the release and peers come from.
type Config struct {
	Dir string // data/hub: chunks.json, chunks/<sha256>.jsonl.zst, index-<n>.sqlite, sync.json

	Release func() *hubclient.Release // the current verified release, or nil
	Peers   func() []hubclient.Peer   // the current peers

	// OnIndex is called with the path of each newly built index. When it returns, older index files are deleted.
	OnIndex func(path string)

	Every     time.Duration // pause between chunk downloads (default 30 s)
	HTTP      *http.Client  // default: hubclient.PeerHTTPClient (only public addresses, no redirects)
	Allowed   func(rawURL string) bool
	UserAgent string
	Logf      func(format string, args ...any)
	Now       func() time.Time
}

// Status is what the web page shows about the copy.
type Status struct {
	Release   string `json:"release,omitempty"`
	Chunks    int    `json:"chunks"`
	Held      int    `json:"held"`
	Levels    int64  `json:"levels"`     // levels in the release
	HeldLevel int64  `json:"heldLevels"` // levels in the chunks held
	Indexed   int64  `json:"indexed"`    // levels in the chunks the current index was built from
	Index     string `json:"index,omitempty"`
	LastError string `json:"lastError,omitempty"`
}

// Syncer downloads the chunks of the current release and rebuilds the index from them. Start it with Run.
type Syncer struct {
	cfg Config

	mu       sync.Mutex
	list     *hubclient.ChunkList
	listFile *hubclient.ReleaseFile // the release entry the list was checked against
	held     map[string]bool        // chunk sha256 -> file present
	state    syncState
	order    []int // chunk indexes, in the (random) order this server fetches them
	bad      map[string]time.Time
	have     map[string]peerHave // peer base URL -> its bitmap
	lastErr  string
	building bool
}

type syncState struct {
	Index   string `json:"index"`   // file name of the current index
	List    string `json:"list"`    // sha256 of the chunks.json it was built from
	Chunks  int    `json:"chunks"`  // chunks it was built from
	Levels  int64  `json:"levels"`  // levels in those chunks
	Counter int    `json:"counter"` // number of the last index file
}

type peerHave struct {
	at   time.Time
	list string
	have []byte
}

const (
	listFile  = "chunks.json"
	stateFile = "sync.json"
	chunkDir  = "chunks"
	badFor    = time.Hour
	haveFor   = 30 * time.Minute
)

// New opens (or starts) the copy in cfg.Dir.
func New(cfg Config) (*Syncer, error) {
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}

	if cfg.Every <= 0 {
		cfg.Every = 30 * time.Second
	}

	if cfg.HTTP == nil {
		cfg.HTTP = hubclient.PeerHTTPClient(2 * time.Minute)
	}

	if cfg.Allowed == nil {
		cfg.Allowed = hubclient.IsPublicShareURL
	}

	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	if err := os.MkdirAll(filepath.Join(cfg.Dir, chunkDir), 0o755); err != nil {
		return nil, err
	}

	s := &Syncer{cfg: cfg, held: map[string]bool{}, bad: map[string]time.Time{}, have: map[string]peerHave{}}

	if b, err := os.ReadFile(s.path(stateFile)); err == nil {
		_ = json.Unmarshal(b, &s.state)
	}

	if s.state.Index != "" {
		if _, err := os.Stat(s.path(s.state.Index)); err != nil {
			s.state = syncState{Counter: s.state.Counter}
		}
	}

	ents, err := os.ReadDir(s.path(chunkDir))
	if err != nil {
		return nil, err
	}

	for _, e := range ents {
		if name, ok := strings.CutSuffix(e.Name(), ".jsonl.zst"); ok && shaRe.MatchString(name) {
			s.held[name] = true
		} else if strings.HasSuffix(e.Name(), ".tmp") {
			os.Remove(s.path(chunkDir, e.Name()))
		}
	}

	if b, err := os.ReadFile(s.path(listFile)); err == nil {
		var l hubclient.ChunkList
		if json.Unmarshal(b, &l) == nil && CheckList(&l) == nil {
			sum := sha256.Sum256(b)
			s.setList(&l, &hubclient.ReleaseFile{Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:])})
		}
	}

	s.removeOldIndexes()

	return s, nil
}

func (s *Syncer) path(parts ...string) string {
	return filepath.Join(append([]string{s.cfg.Dir}, parts...)...)
}

func (s *Syncer) chunkPath(sha string) string { return s.path(chunkDir, sha+".jsonl.zst") }

// IndexPath is the newest index built from the copy, or "" if there is none yet.
func (s *Syncer) IndexPath() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.state.Index == "" {
		return ""
	}

	return s.path(s.state.Index)
}

// Status returns the state of the copy.
func (s *Syncer) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()

	st := Status{Indexed: s.state.Levels, LastError: s.lastErr, Index: s.state.Index}

	if s.list != nil {
		st.Release, st.Chunks, st.Levels = s.list.Version, len(s.list.Chunks), s.list.Levels

		for _, c := range s.list.Chunks {
			if s.held[c.SHA256] {
				st.Held++
				st.HeldLevel += c.Levels
			}
		}
	}

	return st
}

// setList takes a checked list (s.mu held or not yet shared) and picks a fresh random order for the missing chunks.
func (s *Syncer) setList(l *hubclient.ChunkList, f *hubclient.ReleaseFile) {
	s.list, s.listFile = l, f
	s.order = make([]int, len(l.Chunks))

	for i := range s.order {
		s.order[i] = i
	}

	for i := len(s.order) - 1; i > 0; i-- {
		j := randInt(i + 1)
		s.order[i], s.order[j] = s.order[j], s.order[i]
	}
}

// Run fetches one missing chunk every cfg.Every, and rebuilds the index as the copy grows, until ctx ends.
func (s *Syncer) Run(ctx context.Context) {
	for {
		progressed, err := s.Step(ctx)
		if err != nil {
			s.fail(err)
		}

		wait := s.cfg.Every
		if err != nil && !progressed {
			wait = max(wait, 5*time.Minute)
		}

		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// Bootstrap gets a first index as fast as it can: the chunk list and up to n chunks, then a build. It is for a server's
// first start, when lists have nothing to draw from yet.
func (s *Syncer) Bootstrap(ctx context.Context, n int) error {
	for range n {
		progressed, err := s.fetchStep(ctx)
		if err != nil {
			s.fail(err) // logged once: Run does not repeat it

			return err
		}

		if !progressed {
			break
		}
	}

	_, err := s.rebuild(true)

	return err
}

// Step does one unit of work: refresh the chunk list if the release changed, fetch one missing chunk, rebuild the index
// if the copy has grown enough. progressed says whether anything changed.
func (s *Syncer) Step(ctx context.Context) (progressed bool, err error) {
	progressed, err = s.fetchStep(ctx)

	built, berr := s.rebuild(false)
	if berr != nil && err == nil {
		err = berr
	}

	return progressed || built, err
}

func (s *Syncer) fetchStep(ctx context.Context) (bool, error) {
	rel := s.cfg.Release()
	if rel == nil || rel.Files.Chunks == nil {
		return false, nil
	}

	s.mu.Lock()
	needList := s.listFile == nil || s.listFile.SHA256 != rel.Files.Chunks.SHA256
	s.mu.Unlock()

	if needList {
		if err := s.fetchList(ctx, rel); err != nil {
			return false, err
		}

		return true, nil
	}

	s.mu.Lock()
	next := -1

	for _, i := range s.order {
		if !s.held[s.list.Chunks[i].SHA256] {
			next = i
			break
		}
	}

	var c hubclient.Chunk
	var base *string

	if next >= 0 {
		c, base = s.list.Chunks[next], s.list.BaseURL
	}
	s.mu.Unlock()

	if next < 0 {
		return false, nil
	}

	var static string
	if base != nil {
		static = *base + c.Path
	}

	b, err := s.download(ctx, rel, c.Path, c.Size, c.SHA256, static, next)
	if err != nil {
		return false, fmt.Errorf("metadata chunk %s: %w", c.Path, err)
	}

	if err := writeFile(s.chunkPath(c.SHA256), b); err != nil {
		return false, err
	}

	s.mu.Lock()
	s.held[c.SHA256] = true
	s.lastErr = ""
	s.mu.Unlock()

	return true, nil
}

func (s *Syncer) fetchList(ctx context.Context, rel *hubclient.Release) error {
	f := rel.Files.Chunks

	if !ValidPath(f.Path) || !shaRe.MatchString(f.SHA256) || f.Size <= 0 || f.Size > 32<<20 {
		return errors.New("the release's chunk list entry is malformed")
	}

	var static string
	if f.URL != nil {
		static = *f.URL
	}

	b, err := s.download(ctx, rel, f.Path, f.Size, f.SHA256, static, -1)
	if err != nil {
		return fmt.Errorf("chunk list of release %s: %w", rel.Version, err)
	}

	var l hubclient.ChunkList
	if err := json.Unmarshal(b, &l); err != nil {
		return fmt.Errorf("chunk list of release %s: %w", rel.Version, err)
	}

	if err := CheckList(&l); err != nil {
		return err
	}

	if err := writeFile(s.path(listFile), b); err != nil {
		return err
	}

	s.mu.Lock()
	s.setList(&l, f)
	held := 0

	for _, c := range l.Chunks {
		if s.held[c.SHA256] {
			held++
		}
	}
	s.mu.Unlock()

	s.cfg.Logf("hub: metadata release %s: %d levels in %d chunks (%d already here)", l.Version, l.Levels, len(l.Chunks), held)

	return nil
}

// download fetches one release file and checks its size and hash. Sources, in order: peers that hold it (chunk >= 0: by
// their bitmap; the chunk list: any peer), the release's anchors, then the static URL.
func (s *Syncer) download(ctx context.Context, rel *hubclient.Release, path string, size int64, sha, static string, chunk int) ([]byte, error) {
	var tried []string

	for _, src := range s.sources(ctx, rel, path, chunk, static) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		b, err := s.get(ctx, src.url, size)
		if err == nil {
			sum := sha256.Sum256(b)
			if hex.EncodeToString(sum[:]) == sha {
				return b, nil
			}

			err = errors.New("wrong SHA-256")
		}

		s.markBad(src.key)
		tried = append(tried, fmt.Sprintf("%s: %v", src.name, err))
	}

	if len(tried) == 0 {
		return nil, errors.New("no peer, anchor or static copy has it")
	}

	return nil, fmt.Errorf("every source failed (%s)", strings.Join(tried, "; "))
}

type source struct {
	key, name, url string
}

func (s *Syncer) sources(ctx context.Context, rel *hubclient.Release, path string, chunk int, static string) []source {
	anchors := map[string]bool{}
	for _, a := range rel.Anchors {
		anchors[strings.TrimRight(a, "/")] = true
	}

	var peers []string

	for _, p := range s.cfg.Peers() {
		if p.URL == nil || !strings.HasPrefix(*p.URL, "https://") || !s.cfg.Allowed(*p.URL) {
			continue
		}

		if u := strings.TrimRight(*p.URL, "/"); !anchors[u] && !s.isBad(u) {
			peers = append(peers, u)
		}
	}

	shuffle(peers)

	var out []source

	// * peers first: by bitmap for a chunk (asking at most 3 peers for theirs per download), any 3 for the list
	asked := 0

	for _, u := range peers {
		if len(out) >= 3 {
			break
		}

		if chunk < 0 {
			out = append(out, source{u, "peer " + hostOf(u), u + "/release/" + path})
			continue
		}

		h, ok := s.peerHave(u)
		if !ok && asked < 3 {
			asked++
			h, ok = s.fetchHave(ctx, u)
		}

		if ok && h.has(chunk, s.listSHA()) {
			out = append(out, source{u, "peer " + hostOf(u), u + "/release/" + path})
		}
	}

	var as []string

	for a := range anchors {
		if s.cfg.Allowed(a) && strings.HasPrefix(a, "https://") && !s.isBad(a) {
			as = append(as, a)
		}
	}

	sort.Strings(as)
	shuffle(as)

	for _, a := range as {
		out = append(out, source{a, "anchor " + hostOf(a), a + "/release/" + path})
	}

	if static != "" && s.cfg.Allowed(static) && !s.isBad(static) {
		out = append(out, source{static, "static copy " + hostOf(static), static})
	}

	return out
}

func (h peerHave) has(chunk int, list string) bool {
	return h.list == list && chunk/8 < len(h.have) && h.have[chunk/8]&(1<<(chunk%8)) != 0
}

func (s *Syncer) listSHA() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.listFile == nil {
		return ""
	}

	return s.listFile.SHA256
}

func (s *Syncer) peerHave(u string) (peerHave, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	h, ok := s.have[u]

	return h, ok && s.cfg.Now().Sub(h.at) < haveFor
}

func (s *Syncer) fetchHave(ctx context.Context, u string) (peerHave, bool) {
	b, err := s.get(ctx, u+"/chunks", 64<<10)
	h := peerHave{at: s.cfg.Now()}

	var res hubclient.ChunksHeld
	if err == nil && json.Unmarshal(b, &res) == nil {
		if bits, err := base64.StdEncoding.DecodeString(res.Have); err == nil {
			h.list, h.have = res.List, bits
		}
	}

	s.mu.Lock()
	s.have[u] = h
	s.mu.Unlock()

	return h, true
}

// get downloads at most limit bytes; a longer reply is an error.
func (s *Syncer) get(ctx context.Context, u string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}

	if s.cfg.UserAgent != "" {
		req.Header.Set("User-Agent", s.cfg.UserAgent)
	}

	res, err := s.cfg.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}

	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}

	if int64(len(b)) > limit {
		return nil, errors.New("too large")
	}

	return b, nil
}

func (s *Syncer) markBad(key string) {
	s.mu.Lock()
	s.bad[key] = s.cfg.Now().Add(badFor)
	s.mu.Unlock()
}

func (s *Syncer) isBad(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.cfg.Now().Before(s.bad[key])
}

// rebuild builds a new index from the held chunks of the current list when the copy has grown by a quarter since the
// last build, is complete, or has no index yet (force: whenever there is anything new).
func (s *Syncer) rebuild(force bool) (bool, error) {
	s.mu.Lock()

	if s.list == nil || s.building {
		s.mu.Unlock()
		return false, nil
	}

	var (
		paths  []string
		levels int64
	)

	for _, c := range s.list.Chunks {
		if s.held[c.SHA256] {
			paths = append(paths, s.chunkPath(c.SHA256))
			levels += c.Levels
		}
	}

	st := s.state
	sameList := st.List == s.listFile.SHA256
	complete := len(paths) == len(s.list.Chunks)
	grown := levels >= st.Levels+max(st.Levels/4, 1)

	due := len(paths) > 0 && (st.Index == "" || !sameList || grown || (complete && levels != st.Levels))
	if force {
		due = len(paths) > 0 && (st.Index == "" || !sameList || levels != st.Levels)
	}

	if !due {
		s.mu.Unlock()
		return false, nil
	}

	s.building = true
	listSHA := s.listFile.SHA256
	st.Counter++
	name := "index-" + strconv.Itoa(st.Counter) + ".sqlite"
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.building = false
		s.mu.Unlock()
	}()

	started := s.cfg.Now()

	stats, err := BuildIndex(paths, s.path(name))
	if err != nil {
		return false, fmt.Errorf("building the index from %d metadata chunks: %w", len(paths), err)
	}

	s.mu.Lock()
	s.state = syncState{Index: name, List: listSHA, Chunks: len(paths), Levels: levels, Counter: st.Counter}
	saved := s.state
	s.mu.Unlock()

	if b, err := json.MarshalIndent(saved, "", "  "); err == nil {
		_ = writeFile(s.path(stateFile), append(b, '\n'))
	}

	s.cfg.Logf("hub: index rebuilt from %d of %d metadata chunks: %d levels (%s)", len(paths), s.chunkCount(), stats.Total, s.cfg.Now().Sub(started).Round(time.Second))

	if s.cfg.OnIndex != nil {
		s.cfg.OnIndex(s.path(name))
	}

	s.removeOldIndexes()

	return true, nil
}

func (s *Syncer) chunkCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.list == nil {
		return 0
	}

	return len(s.list.Chunks)
}

// removeOldIndexes deletes index files other than the current one (a file still open elsewhere is left for next time).
func (s *Syncer) removeOldIndexes() {
	s.mu.Lock()
	cur := s.state.Index
	s.mu.Unlock()

	ents, _ := os.ReadDir(s.cfg.Dir)
	for _, e := range ents {
		n := e.Name()
		if strings.HasPrefix(n, "index-") && n != cur && !strings.HasPrefix(n, cur+"-") {
			os.Remove(s.path(n))
		}
	}
}

func (s *Syncer) fail(err error) {
	s.mu.Lock()
	repeated := s.lastErr == err.Error()
	s.lastErr = err.Error()
	s.mu.Unlock()

	if !repeated {
		s.cfg.Logf("hub: %v (trying again later)", err)
	}
}

// ---- serving: what Share needs ----

// File returns the local file for a release path this server can serve: the current chunk list or a held chunk.
func (s *Syncer) File(path string) (string, bool) {
	if !ValidPath(path) {
		return "", false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.list == nil {
		return "", false
	}

	rel := s.cfg.Release()
	if rel != nil && rel.Files.Chunks != nil && rel.Files.Chunks.Path == path && rel.Files.Chunks.SHA256 == s.listFile.SHA256 {
		return s.path(listFile), true
	}

	for _, c := range s.list.Chunks {
		if c.Path == path && s.held[c.SHA256] {
			return s.chunkPath(c.SHA256), true
		}
	}

	return "", false
}

// Held returns the bitmap of held chunks of the current list.
func (s *Syncer) Held() hubclient.ChunksHeld {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.list == nil {
		return hubclient.ChunksHeld{}
	}

	bits := make([]byte, (len(s.list.Chunks)+7)/8)
	for i, c := range s.list.Chunks {
		if s.held[c.SHA256] {
			bits[i/8] |= 1 << (i % 8)
		}
	}

	return hubclient.ChunksHeld{List: s.listFile.SHA256, Have: base64.StdEncoding.EncodeToString(bits)}
}

// ---- helpers ----

func writeFile(path string, b []byte) error {
	if err := os.WriteFile(path+".tmp", b, 0o644); err != nil {
		return err
	}

	return os.Rename(path+".tmp", path)
}

func randInt(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}

	return int(v.Int64())
}

func shuffle(s []string) {
	for i := len(s) - 1; i > 0; i-- {
		j := randInt(i + 1)
		s[i], s[j] = s[j], s[i]
	}
}

func hostOf(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	if i := strings.IndexByte(u, '/'); i >= 0 {
		u = u[:i]
	}

	return u
}
