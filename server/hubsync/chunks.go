// Package hubsync keeps a home server's copy of the network's level metadata: the metadata of every archived level, split
// into chunks that any peer can pass on and that are checked against the admin-signed release (hub design section 7).
//
// A server downloads the chunks a few at a time, from peers, then the release's anchors, then a static copy; it rebuilds
// its whole-archive index from the chunks it holds as they arrive, so lists draw from more levels as the copy grows. It
// serves the chunks it holds to other servers (Share).
package hubsync

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PretendoNetwork/super-mario-maker/hubclient"
	"github.com/PretendoNetwork/super-mario-maker/index"
	"github.com/PretendoNetwork/super-mario-maker/upstream"
	"github.com/klauspost/compress/zstd"
)

// DefaultPerChunk is how many levels a chunk holds: about 3 MB compressed, most of it the Wayback signature of each level.
const DefaultPerChunk = 10_000

// record is one line of a chunk: the fields of the metadata API's answer that the index keeps.
type record struct {
	LevelID  int64  `json:"levelid"`
	Name     string `json:"name"`
	Creator  int64  `json:"creatorid"`
	Clears   int64  `json:"clears"`
	Attempts int64  `json:"total_attempts"`
	Stars    int64  `json:"stars"`
	Upload   string `json:"uploadTime"`
	URL      string `json:"url"`
}

// pathRe is what a release path may look like: plain names separated by slashes.
var pathRe = regexp.MustCompile(`^[A-Za-z0-9_+-][A-Za-z0-9._+-]*(/[A-Za-z0-9_+-][A-Za-z0-9._+-]*)*$`)

// ValidPath says whether p is a safe release path (no "..", no leading slash, nothing but letters, digits and . _ + -).
func ValidPath(p string) bool { return len(p) <= 200 && pathRe.MatchString(p) }

var shaRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// CheckList checks a chunk list's shape: paths, hashes, sizes, and data ID ranges that go up without overlapping.
func CheckList(l *hubclient.ChunkList) error {
	if l.BaseURL != nil && !strings.HasSuffix(*l.BaseURL, "/") {
		return errors.New("chunk list: baseUrl must end with /")
	}

	if len(l.Chunks) == 0 || len(l.Chunks) > 100_000 {
		return fmt.Errorf("chunk list: %d chunks", len(l.Chunks))
	}

	var prev, total int64 = 0, 0

	seen := map[string]bool{}

	for i, c := range l.Chunks {
		first, err1 := strconv.ParseInt(c.First, 10, 64)
		last, err2 := strconv.ParseInt(c.Last, 10, 64)

		switch {
		case !ValidPath(c.Path) || seen[c.Path]:
			return fmt.Errorf("chunk %d: bad or repeated path %q", i, c.Path)
		case !shaRe.MatchString(c.SHA256):
			return fmt.Errorf("chunk %d: bad sha256", i)
		case c.Size <= 0 || c.Size > 64<<20 || c.Levels <= 0 || c.Levels > 1_000_000:
			return fmt.Errorf("chunk %d: size %d, %d levels", i, c.Size, c.Levels)
		case err1 != nil || err2 != nil || first <= prev || last < first:
			return fmt.Errorf("chunk %d: data IDs %s..%s do not follow the chunk before", i, c.First, c.Last)
		}

		seen[c.Path] = true
		prev, total = last, total+c.Levels
	}

	if total != l.Levels {
		return fmt.Errorf("chunk list: chunks hold %d levels, the list says %d", total, l.Levels)
	}

	return nil
}

// WriteRelease writes the metadata of every level in x as a release under out:
//
//	out/<version>/chunks/00000.jsonl.zst ...   the chunks
//	out/<version>/chunks.json                  the chunk list
//	out/release.json                           the release document, unsigned (sign and publish it with smmhub's tools/admin.ts)
//
// baseURL, when not empty, is where the out folder will be copied (for example an R2 bucket): files get a static URL there.
// anchors are the peer protocol base URLs of servers that will keep every chunk.
func WriteRelease(x *index.Index, out, version string, perChunk int, baseURL string, anchors []string, now time.Time) (*hubclient.Release, error) {
	if !ValidPath(version) || strings.Contains(version, "/") {
		return nil, fmt.Errorf("version %q: use letters, digits and . _ + - only", version)
	}

	if perChunk <= 0 {
		perChunk = DefaultPerChunk
	}

	if baseURL != "" && !strings.HasSuffix(baseURL, "/") {
		baseURL += "/"
	}

	for _, a := range anchors {
		if !hubclient.IsPublicShareURL(a) || !strings.HasPrefix(a, "https://") {
			return nil, fmt.Errorf("anchor %q is not a public https URL", a)
		}
	}

	if err := os.MkdirAll(filepath.Join(out, version, "chunks"), 0o755); err != nil {
		return nil, err
	}

	list := hubclient.ChunkList{Version: version}
	if baseURL != "" {
		list.BaseURL = &baseURL
	}

	var (
		w     *chunkWriter
		err   error
		first int64
	)

	finish := func(last int64) error {
		c, err := w.close()
		if err != nil {
			return err
		}

		c.First, c.Last = strconv.FormatInt(first, 10), strconv.FormatInt(last, 10)
		list.Chunks = append(list.Chunks, c)
		list.Levels += c.Levels
		w = nil

		return nil
	}

	var last int64

	err = x.Each(func(l index.Level) error {
		if w == nil {
			p := fmt.Sprintf("%s/chunks/%05d.jsonl.zst", version, len(list.Chunks))
			if w, err = newChunkWriter(filepath.Join(out, filepath.FromSlash(p)), p); err != nil {
				return err
			}

			first = l.ID
		}

		if err := w.add(record{
			LevelID: l.ID, Name: l.Name, Creator: l.Creator, Clears: l.Clears, Attempts: l.Attempts, Stars: l.Stars,
			Upload: l.Upload.UTC().Format(time.RFC3339), URL: l.URL,
		}); err != nil {
			return err
		}

		last = l.ID

		if w.levels >= int64(perChunk) {
			return finish(last)
		}

		return nil
	})
	if err == nil && w != nil {
		err = finish(last)
	}

	if err != nil {
		if w != nil {
			w.abort()
		}

		return nil, err
	}

	listPath := version + "/chunks.json"

	lf, err := writeJSONFile(filepath.Join(out, filepath.FromSlash(listPath)), list)
	if err != nil {
		return nil, err
	}

	r := &hubclient.Release{Version: version, CreatedAt: now.Unix(), Levels: list.Levels, Anchors: anchors}
	if r.Anchors == nil {
		r.Anchors = []string{}
	}

	r.Files.Chunks = &hubclient.ReleaseFile{Path: listPath, Size: lf.Size, SHA256: lf.SHA256}
	if baseURL != "" {
		u := baseURL + listPath
		r.Files.Chunks.URL = &u
	}

	if _, err := writeJSONFile(filepath.Join(out, "release.json"), r); err != nil {
		return nil, err
	}

	return r, nil
}

type chunkWriter struct {
	path, rel string
	f         *os.File
	h         hashCounter
	z         *zstd.Encoder
	b         *bufio.Writer
	levels    int64
}

type hashCounter struct {
	sum  hashWriter
	size int64
}

type hashWriter interface {
	io.Writer
	Sum([]byte) []byte
}

func (h *hashCounter) Write(p []byte) (int, error) {
	h.size += int64(len(p))
	return h.sum.Write(p)
}

func newChunkWriter(path, rel string) (*chunkWriter, error) {
	f, err := os.Create(path + ".tmp")
	if err != nil {
		return nil, err
	}

	w := &chunkWriter{path: path, rel: rel, f: f, h: hashCounter{sum: sha256.New()}}

	w.z, err = zstd.NewWriter(io.MultiWriter(f, &w.h), zstd.WithEncoderLevel(zstd.SpeedBetterCompression))
	if err != nil {
		f.Close()
		os.Remove(path + ".tmp")

		return nil, err
	}

	w.b = bufio.NewWriterSize(w.z, 64<<10)

	return w, nil
}

func (w *chunkWriter) add(r record) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}

	w.levels++

	if _, err := w.b.Write(append(b, '\n')); err != nil {
		return err
	}

	return nil
}

func (w *chunkWriter) close() (hubclient.Chunk, error) {
	err := w.b.Flush()
	if err == nil {
		err = w.z.Close()
	}

	if cerr := w.f.Close(); err == nil {
		err = cerr
	}

	if err == nil {
		err = os.Rename(w.path+".tmp", w.path)
	}

	if err != nil {
		os.Remove(w.path + ".tmp")
		return hubclient.Chunk{}, err
	}

	return hubclient.Chunk{Path: w.rel, Levels: w.levels, Size: w.h.size, SHA256: hex.EncodeToString(w.h.sum.Sum(nil))}, nil
}

func (w *chunkWriter) abort() {
	w.z.Close()
	w.f.Close()
	os.Remove(w.path + ".tmp")
}

type fileSum struct {
	Size   int64
	SHA256 string
}

func writeJSONFile(path string, v any) (fileSum, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fileSum{}, err
	}

	b = append(b, '\n')

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fileSum{}, err
	}

	if err := os.WriteFile(path+".tmp", b, 0o644); err != nil {
		return fileSum{}, err
	}

	if err := os.Rename(path+".tmp", path); err != nil {
		return fileSum{}, err
	}

	sum := sha256.Sum256(b)

	return fileSum{Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:])}, nil
}

// readChunk calls fn for every level record in a chunk file.
func readChunk(path string, fn func(index.Record) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	z, err := zstd.NewReader(f, zstd.WithDecoderMaxMemory(256<<20))
	if err != nil {
		return err
	}
	defer z.Close()

	sc := bufio.NewScanner(z)
	sc.Buffer(make([]byte, 64<<10), 1<<20)

	for sc.Scan() {
		l, err := upstream.ParseRecord(sc.Bytes())
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(path), err)
		}

		if err := fn(index.Record{
			ID: l.LevelID, Name: l.Name, Creator: l.CreatorID, Clears: l.Clears, Attempts: l.TotalAttempts, Stars: l.Stars,
			Upload: l.UploadTime, URL: l.URL,
		}); err != nil {
			return err
		}
	}

	return sc.Err()
}

// BuildIndex builds an index at out from chunk files (in any order). Records the index cannot use are skipped, as in
// "index build".
func BuildIndex(chunks []string, out string) (index.Stats, error) {
	b, err := index.Create(out)
	if err != nil {
		return index.Stats{}, err
	}

	for _, p := range chunks {
		err := readChunk(p, func(r index.Record) error {
			var se *index.SkipError
			if err := b.Add(r); err != nil && !errors.As(err, &se) {
				return err
			}

			return nil
		})
		if err != nil {
			b.Abort()
			return index.Stats{}, err
		}
	}

	return b.Finish()
}
