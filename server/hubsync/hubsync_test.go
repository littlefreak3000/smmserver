package hubsync

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PretendoNetwork/super-mario-maker/hubclient"
	"github.com/PretendoNetwork/super-mario-maker/index"
)

func testRecord(id int64) index.Record {
	sig := make([]byte, 256)
	for i := range sig {
		sig[i] = byte(id*31 + int64(i)*7)
	}

	s := strings.NewReplacer("+", "-", "=", "_", "/", "~").Replace(base64.StdEncoding.EncodeToString(sig))
	attempts := 10 + id%500

	return index.Record{
		ID: id, Name: fmt.Sprintf("Level %d ミ \"q\"", id), Creator: 1_000_000_000 + id%1000, Clears: (id * 37) % (attempts + 1),
		Attempts: attempts, Stars: 1 + id%30, Upload: time.Date(2015, 9, 10, 0, 0, 0, 0, time.UTC).Add(time.Duration(id) * time.Minute),
		URL: fmt.Sprintf("https://cdn.example/ds/1/data/%011d-%05d?Expires=1624143146&Signature=%s&Key-Pair-Id=KP1", id, 1, s),
	}
}

// sourceIndex builds an index of n levels.
func sourceIndex(t *testing.T, n int) *index.Index {
	t.Helper()

	path := filepath.Join(t.TempDir(), "index.sqlite")

	b, err := index.Create(path)
	if err != nil {
		t.Fatal(err)
	}

	for i := range n {
		if err := b.Add(testRecord(int64(1000 + i*3))); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := b.Finish(); err != nil {
		t.Fatal(err)
	}

	x, err := index.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { x.Close() })

	return x
}

type release struct {
	dir string
	rel *hubclient.Release
	srv *httptest.Server // serves dir (the static copy)
	hit atomic.Int64
}

func writeRelease(t *testing.T, x *index.Index, perChunk int, anchors ...string) *release {
	t.Helper()

	r := &release{dir: t.TempDir()}
	files := http.FileServer(http.Dir(r.dir))
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.hit.Add(1)
		files.ServeHTTP(w, req)
	}))
	t.Cleanup(r.srv.Close)

	rel, err := WriteRelease(x, r.dir, "2026-11-28.1", perChunk, r.srv.URL+"/", anchors, time.Unix(1_800_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}

	r.rel = rel

	return r
}

func newSyncer(t *testing.T, rel func() *hubclient.Release, peers func() []hubclient.Peer, onIndex func(string)) *Syncer {
	t.Helper()

	if peers == nil {
		peers = func() []hubclient.Peer { return nil }
	}

	s, err := New(Config{
		Dir: t.TempDir(), Release: rel, Peers: peers, OnIndex: onIndex, HTTP: http.DefaultClient,
		Allowed: func(string) bool { return true }, Logf: t.Logf,
	})
	if err != nil {
		t.Fatal(err)
	}

	return s
}

// syncAll steps until nothing changes.
func syncAll(t *testing.T, s *Syncer) {
	t.Helper()

	for range 1000 {
		progressed, err := s.Step(context.Background())
		if err != nil {
			t.Fatal(err)
		}

		if !progressed {
			return
		}
	}

	t.Fatal("sync did not finish")
}

func TestReleaseRoundTripGivesTheSameIndex(t *testing.T) {
	x := sourceIndex(t, 2500)
	r := writeRelease(t, x, 300)

	if r.rel.Levels != 2500 || r.rel.Files.Chunks == nil || *r.rel.Files.Chunks.URL != r.srv.URL+"/2026-11-28.1/chunks.json" {
		t.Fatalf("release: %+v", r.rel)
	}

	var paths []string

	ents, _ := os.ReadDir(filepath.Join(r.dir, "2026-11-28.1", "chunks"))
	for _, e := range ents {
		paths = append(paths, filepath.Join(r.dir, "2026-11-28.1", "chunks", e.Name()))
	}

	if len(paths) != 9 { // 8 x 300 + 100
		t.Fatalf("%d chunk files", len(paths))
	}

	out := filepath.Join(t.TempDir(), "rebuilt.sqlite")
	if _, err := BuildIndex(paths, out); err != nil {
		t.Fatal(err)
	}

	y, err := index.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer y.Close()

	if y.Fingerprint() != x.Fingerprint() || y.Total() != x.Total() {
		t.Fatalf("rebuilt %s/%d, source %s/%d", y.Fingerprint(), y.Total(), x.Fingerprint(), x.Total())
	}

	for _, id := range []int64{1000, 1003, 8497} {
		a, _ := x.ByID(id)
		b, _ := y.ByID(id)

		if a == nil || b == nil || *a != *b {
			t.Fatalf("level %d: %+v vs %+v", id, a, b)
		}
	}
}

func TestSyncFromTheStaticCopyGrowsTheIndexThenCompletesIt(t *testing.T) {
	x := sourceIndex(t, 3000)
	r := writeRelease(t, x, 100) // 30 chunks

	var built []string

	s := newSyncer(t, func() *hubclient.Release { return r.rel }, nil, func(p string) { built = append(built, p) })

	if s.IndexPath() != "" {
		t.Fatal("an index before any sync")
	}

	syncAll(t, s)

	st := s.Status()
	if st.Held != 30 || st.HeldLevel != 3000 || st.Indexed != 3000 {
		t.Fatalf("status %+v", st)
	}

	// * rebuilt as the copy grows by a quarter, and once complete: far fewer builds than chunks
	if len(built) < 3 || len(built) > 20 {
		t.Fatalf("%d builds for 30 chunks", len(built))
	}

	y, err := index.Open(s.IndexPath())
	if err != nil {
		t.Fatal(err)
	}
	defer y.Close()

	if y.Fingerprint() != x.Fingerprint() {
		t.Fatalf("synced index %s, source %s", y.Fingerprint(), x.Fingerprint())
	}

	// * only the current index file is left
	ents, _ := os.ReadDir(s.cfg.Dir)

	n := 0

	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "index-") {
			n++
		}
	}

	if n != 1 {
		t.Fatalf("%d index files left", n)
	}

	// * a restart picks up where it was
	s2, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}

	if s2.IndexPath() != s.IndexPath() || s2.Status().Held != 30 {
		t.Fatalf("after restart: %s %+v", s2.IndexPath(), s2.Status())
	}

	if p, _ := s2.Step(context.Background()); p {
		t.Fatal("a complete copy did more work after a restart")
	}
}

func TestBootstrapGivesAFirstIndexFromAFewChunks(t *testing.T) {
	r := writeRelease(t, sourceIndex(t, 1000), 100)
	s := newSyncer(t, func() *hubclient.Release { return r.rel }, nil, nil)

	if err := s.Bootstrap(context.Background(), 3); err != nil {
		t.Fatal(err)
	}

	if st := s.Status(); st.Held != 2 || st.Indexed != 200 || s.IndexPath() == "" {
		t.Fatalf("after bootstrap (list + 2 chunks): %+v", st) // the first step fetches the list
	}
}

func TestPeersAreTriedFirstAndABadOneIsSkipped(t *testing.T) {
	x := sourceIndex(t, 1000)
	r := writeRelease(t, x, 100)
	rel := func() *hubclient.Release { return r.rel }

	// * a server that already holds everything, serving it with Share
	full := newSyncer(t, rel, nil, nil)
	syncAll(t, full)

	staticHits := r.hit.Load()

	var shareHits atomic.Int64

	share := &Share{Sync: full}
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		shareHits.Add(1)
		http.StripPrefix("", share).ServeHTTP(w, req)
	}))
	defer good.Close()

	// * a peer that claims every chunk and serves garbage
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/chunks") {
			writeJSON(w, hubclient.ChunksHeld{List: full.listSHA(), Have: base64.StdEncoding.EncodeToString([]byte{255, 255})})
			return
		}

		w.Write([]byte("not a chunk"))
	}))
	defer evil.Close()

	peerURL := func(u string) *string { s := u + "/p2p/v1"; return &s }
	peers := func() []hubclient.Peer {
		return []hubclient.Peer{{ServerID: "0A01", URL: peerURL(evil.URL)}, {ServerID: "0A02", URL: peerURL(good.URL)}}
	}

	// * the test servers are http; the syncer only takes https peers, so map the scheme in a transport
	s := newSyncer(t, rel, func() []hubclient.Peer {
		var out []hubclient.Peer
		for _, p := range peers() {
			u := strings.Replace(*p.URL, "http://", "https://", 1)
			p.URL = &u
			out = append(out, p)
		}

		return out
	}, nil)
	s.cfg.HTTP = &http.Client{Transport: httpsToHTTP{}}

	syncAll(t, s)

	if st := s.Status(); st.Held != 10 {
		t.Fatalf("status %+v", st)
	}

	if r.hit.Load() != staticHits {
		t.Fatalf("the static copy was used (%d requests) although a good peer had everything", r.hit.Load()-staticHits)
	}

	if shareHits.Load() == 0 {
		t.Fatal("the good peer was never asked")
	}

	if !s.isBad(strings.Replace(evil.URL, "http://", "https://", 1) + "/p2p/v1") {
		t.Fatal("the peer that sent garbage is not skipped")
	}
}

func TestAnchorThenStaticCopyWhenNoPeerAnswers(t *testing.T) {
	x := sourceIndex(t, 500)

	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer down.Close()

	r := writeRelease(t, x, 100, "https://anchor.smmhub-test.net/p2p/v1")
	anchor := strings.Replace(down.URL, "http://", "https://", 1) + "/p2p/v1"
	r.rel.Anchors = []string{anchor} // the anchor is down

	s := newSyncer(t, func() *hubclient.Release { return r.rel }, nil, nil)
	s.cfg.HTTP = &http.Client{Transport: httpsToHTTP{}}
	syncAll(t, s)

	if st := s.Status(); st.Held != 5 || st.Indexed != 500 {
		t.Fatalf("status %+v", st)
	}

	if !s.isBad(anchor) {
		t.Fatal("the anchor that failed is not skipped")
	}
}

func TestShareServesOnlyListedFiles(t *testing.T) {
	r := writeRelease(t, sourceIndex(t, 300), 100)
	s := newSyncer(t, func() *hubclient.Release { return r.rel }, nil, nil)
	syncAll(t, s)

	srv := httptest.NewServer(&Share{Sync: s, Info: func() hubclient.PeerInfo { return hubclient.PeerInfo{ServerID: "0A01"} }})
	defer srv.Close()

	for path, want := range map[string]int{
		"/p2p/v1/info":   200,
		"/p2p/v1/chunks": 200,
		"/p2p/v1/release/2026-11-28.1/chunks.json":            200,
		"/p2p/v1/release/2026-11-28.1/chunks/00002.jsonl.zst": 200,
		"/p2p/v1/release/2026-11-28.1/chunks/00003.jsonl.zst": 404,
		"/p2p/v1/release/../sync.json":                        404,
		"/p2p/v1/release/sync.json":                           404,
		"/p2p/v1/heads":                                       404,
		"/":                                                   404,
	} {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}

		res.Body.Close()

		if res.StatusCode != want {
			t.Errorf("%s: HTTP %d, want %d", path, res.StatusCode, want)
		}
	}
}

func TestCheckListRefusesBadLists(t *testing.T) {
	ok := func() *hubclient.ChunkList {
		return &hubclient.ChunkList{Version: "v", Levels: 3, Chunks: []hubclient.Chunk{
			{Path: "v/chunks/0.jsonl.zst", First: "1", Last: "5", Levels: 2, Size: 10, SHA256: strings.Repeat("a", 64)},
			{Path: "v/chunks/1.jsonl.zst", First: "6", Last: "6", Levels: 1, Size: 10, SHA256: strings.Repeat("b", 64)},
		}}
	}

	if err := CheckList(ok()); err != nil {
		t.Fatal(err)
	}

	for name, change := range map[string]func(*hubclient.ChunkList){
		"dotdot path":   func(l *hubclient.ChunkList) { l.Chunks[0].Path = "../x" },
		"abs path":      func(l *hubclient.ChunkList) { l.Chunks[0].Path = "/etc/x" },
		"backslash":     func(l *hubclient.ChunkList) { l.Chunks[0].Path = `v\x` },
		"same path":     func(l *hubclient.ChunkList) { l.Chunks[1].Path = l.Chunks[0].Path },
		"bad sha":       func(l *hubclient.ChunkList) { l.Chunks[0].SHA256 = "x" },
		"overlap":       func(l *hubclient.ChunkList) { l.Chunks[1].First = "5" },
		"count":         func(l *hubclient.ChunkList) { l.Levels = 4 },
		"huge":          func(l *hubclient.ChunkList) { l.Chunks[0].Size = 1 << 40 },
		"base no slash": func(l *hubclient.ChunkList) { b := "https://x.example"; l.BaseURL = &b },
		"empty":         func(l *hubclient.ChunkList) { l.Chunks, l.Levels = nil, 0 },
	} {
		l := ok()
		change(l)

		if CheckList(l) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// httpsToHTTP sends https:// requests to the http test servers.
type httpsToHTTP struct{}

func (httpsToHTTP) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.URL.Scheme = "http"

	return http.DefaultTransport.RoundTrip(r2)
}
