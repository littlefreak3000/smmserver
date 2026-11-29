package hubclient

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Made by smmhub/protocol/sign.ts with the Ed25519 seed 01 02 ... 20 (hex): signRequest('POST', '/v1/announce',
// '{"url":null,"mode":"outbound"}', key, '43FB', 1764200000) and signDocument('{"version":1}', key). Go must produce the same
// bytes, or the directory refuses every request.
const (
	vectorRequestSignature  = "l4xO1BzHLAqhwn/rgRRIZAKuXIKwiT8ohN/He+ErPHLwDvkfoT3qyoFrScGcDtJCK80k/DNYGtZQeDD837ceAg=="
	vectorDocumentSignature = "pklyPEJ594UKZS2B5pulqM7rMfp7lMzPdEJW6L2DvZtqE/w1fkrDHTG6xQEiSNjw1ynMdLzoXkbZZyZV/eiqDA=="
)

func vectorKey() ed25519.PrivateKey {
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i + 1)
	}

	return ed25519.NewKeyFromSeed(seed)
}

func TestSigningMatchesTheTypeScriptSide(t *testing.T) {
	key := vectorKey()

	h := SignHeaders(key, "POST", "/v1/announce", []byte(`{"url":null,"mode":"outbound"}`), "43FB", 1764200000)
	if h[HeaderSignature] != vectorRequestSignature || h[HeaderTimestamp] != "1764200000" || h[HeaderServer] != "43FB" {
		t.Fatalf("headers %v", h)
	}

	if !VerifyDocument(`{"version":1}`, vectorDocumentSignature, key.Public().(ed25519.PublicKey)) {
		t.Fatal("the TypeScript document signature does not verify")
	}

	if VerifyDocument(`{"version":2}`, vectorDocumentSignature, key.Public().(ed25519.PublicKey)) {
		t.Fatal("a changed document verifies")
	}

	if _, ok := SignHeaders(key, "POST", "/v1/join", nil, "", 1)[HeaderServer]; ok {
		t.Fatal("a join must not carry a server ID")
	}
}

// fakeDirectory answers like the Worker, checking signatures, and records what it was sent.
type fakeDirectory struct {
	mu        sync.Mutex
	keys      map[string]ed25519.PublicKey // server ID -> key
	assign    string                       // the ID a join gets
	announces []announceRequest
	peers     []Peer
	docs      documentsResponse
	banned    bool
}

func (d *fakeDirectory) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()

	body, _ := io.ReadAll(r.Body)
	verify := func(key ed25519.PublicKey) bool {
		ts := r.Header.Get(HeaderTimestamp)
		sig, _ := base64.StdEncoding.DecodeString(r.Header.Get(HeaderSignature))
		var n int64
		_ = json.Unmarshal([]byte(ts), &n)

		return len(sig) == 64 && ed25519.Verify(key, SignedText(r.Method, r.URL.RequestURI(), n, body), sig)
	}

	switch r.Method + " " + r.URL.Path {
	case "POST /v1/join":
		var req joinRequest
		_ = json.Unmarshal(body, &req)
		raw, _ := base64.StdEncoding.DecodeString(req.PublicKey)

		if r.Header.Get(HeaderServer) != "" || !verify(raw) {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"ok":false,"error":"bad_signature","message":"bad signature"}`))

			return
		}

		for id, k := range d.keys {
			if k.Equal(ed25519.PublicKey(raw)) {
				_ = json.NewEncoder(w).Encode(joinResponse{OK: true, ServerID: id})
				return
			}
		}

		id := d.assign
		if id == "" {
			id = *req.WantedServerID
		}

		d.keys[id] = raw
		_ = json.NewEncoder(w).Encode(joinResponse{OK: true, ServerID: id})
	case "POST /v1/announce":
		key, ok := d.keys[r.Header.Get(HeaderServer)]
		if !ok || !verify(key) {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"ok":false,"error":"bad_signature","message":"bad signature"}`))

			return
		}

		var req announceRequest
		_ = json.Unmarshal(body, &req)
		d.announces = append(d.announces, req)
		_ = json.NewEncoder(w).Encode(announceResponse{OK: !d.banned, NextAnnounceSeconds: 21600, Banned: d.banned})
	case "GET /v1/peers":
		_ = json.NewEncoder(w).Encode(peersResponse{Peers: d.peers})
	case "GET /v1/documents":
		_ = json.NewEncoder(w).Encode(d.docs)
	default:
		w.WriteHeader(404)
	}
}

func newClient(t *testing.T, dir string, url string, id *uint16, admin ed25519.PublicKey) (*Client, *[]string) {
	t.Helper()

	var logs []string

	c, err := New(Config{
		URL: url, DataDir: dir, Version: "test", Mode: ModeOutbound,
		ServerID:    func() uint16 { return *id },
		SetServerID: func(v uint16) error { *id = v; return nil },
		AdminKey:    admin,
		Logf:        func(f string, a ...any) { logs = append(logs, f) },
	})
	if err != nil {
		t.Fatal(err)
	}

	return c, &logs
}

func TestJoinAnnounceAndRejoin(t *testing.T) {
	dir := t.TempDir()
	d := &fakeDirectory{keys: map[string]ed25519.PublicKey{}}
	srv := httptest.NewServer(d)
	defer srv.Close()

	id := uint16(0x43FB)
	c, _ := newClient(t, dir, srv.URL, &id, nil)
	ctx := context.Background()

	if err := c.Join(ctx); err != nil {
		t.Fatal(err)
	}

	if st := c.Status(); !st.Joined || st.ServerID != "43FB" {
		t.Fatalf("status %+v", st)
	}

	if every, err := c.Announce(ctx); err != nil || every != 6*time.Hour {
		t.Fatalf("announce: %v %v", every, err)
	}

	if a := d.announces[0]; a.Mode != ModeOutbound || a.URL != nil || a.AcceptsPush || a.Version != "test" {
		t.Fatalf("announced %+v", a)
	}

	// * a new run reads the saved state and key: same ID, no new join needed, and the directory knows the key
	id2 := uint16(0x1111)
	c2, _ := newClient(t, dir, srv.URL, &id2, nil)

	if id2 != 0x43FB || !c2.Status().Joined || c2.PublicKey() != c.PublicKey() {
		t.Fatalf("after restart: id %04X, status %+v", id2, c2.Status())
	}

	if _, err := c2.Announce(ctx); err != nil {
		t.Fatal(err)
	}

	// * a saved state for another directory URL is not used
	id3 := uint16(0x2222)
	c3, _ := newClient(t, dir, "https://other.example", &id3, nil)

	if id3 != 0x2222 || c3.Status().Joined {
		t.Fatal("the state of another directory was applied")
	}
}

func TestATakenServerIDIsReplacedByTheOneTheDirectoryGives(t *testing.T) {
	d := &fakeDirectory{keys: map[string]ed25519.PublicKey{}, assign: "0A11"}
	srv := httptest.NewServer(d)
	defer srv.Close()

	id := uint16(0x43FB)
	c, logs := newClient(t, t.TempDir(), srv.URL, &id, nil)

	if err := c.Join(context.Background()); err != nil {
		t.Fatal(err)
	}

	if id != 0x0A11 {
		t.Fatalf("server ID %04X, want 0A11", id)
	}

	if !strings.Contains(strings.Join(*logs, "\n"), "used by another server") {
		t.Fatal("the change was not explained in the log")
	}
}

func TestPeersArePinnedAndThisServerIsLeftOut(t *testing.T) {
	dir := t.TempDir()
	keyA, keyB := vectorKey().Public().(ed25519.PublicKey), make(ed25519.PublicKey, 32)
	b64 := base64.StdEncoding.EncodeToString
	seedURL := "https://seed.smmhub-test.net/p2p/v1"

	d := &fakeDirectory{keys: map[string]ed25519.PublicKey{}, peers: []Peer{
		{ServerID: "0A11", PublicKey: b64(keyA), URL: &seedURL, FullArchive: true},
		{ServerID: "43FB", PublicKey: b64(keyB)}, // this server
		{ServerID: "BEEF", PublicKey: "not a key"},
	}}
	srv := httptest.NewServer(d)
	defer srv.Close()

	id := uint16(0x43FB)
	c, logs := newClient(t, dir, srv.URL, &id, nil)
	ctx := context.Background()

	if err := c.Join(ctx); err != nil {
		t.Fatal(err)
	}

	if err := c.RefreshPeers(ctx); err != nil {
		t.Fatal(err)
	}

	if p := c.Peers(); len(p) != 1 || p[0].ServerID != "0A11" || c.Status().Seeds != 1 {
		t.Fatalf("peers %+v", p)
	}

	// * 0A11 shows up with another key: left out, and said so once
	d.peers[0].PublicKey = b64(keyB)
	_ = c.RefreshPeers(ctx)
	_ = c.RefreshPeers(ctx)

	if p := c.Peers(); len(p) != 0 {
		t.Fatalf("a peer with a changed key was kept: %+v", p)
	}

	if n := strings.Count(strings.Join(*logs, "\n"), "another key"); n != 1 {
		t.Fatalf("warned %d times, want once", n)
	}

	// * the pin survives a restart
	var pins map[string]string
	if b, _ := os.ReadFile(filepath.Join(dir, pinsFile)); json.Unmarshal(b, &pins) != nil || pins["0A11"] != b64(keyA) {
		t.Fatalf("pins %v", pins)
	}
}

func TestOnlyDocumentsSignedByTheAdminAreKept(t *testing.T) {
	admin := vectorKey()
	other := ed25519.NewKeyFromSeed(make([]byte, 32))
	sign := func(k ed25519.PrivateKey, s string) *SignedDocument {
		return &SignedDocument{JSON: s, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(k, []byte(s)))}
	}

	d := &fakeDirectory{keys: map[string]ed25519.PublicKey{}}
	srv := httptest.NewServer(d)
	defer srv.Close()

	dir := t.TempDir()
	id := uint16(1)
	c, _ := newClient(t, dir, srv.URL, &id, admin.Public().(ed25519.PublicKey))
	ctx := context.Background()

	d.docs = documentsResponse{Moderation: sign(other, `{"version":5,"bannedServers":[],"bannedPlayers":[],"hiddenLevels":[]}`)}
	_ = c.RefreshDocuments(ctx)

	if c.Moderation() != nil {
		t.Fatal("a list signed by another key was kept")
	}

	d.docs = documentsResponse{Moderation: sign(admin, `{"version":2,"bannedServers":[],"bannedPlayers":[{"pnid":"Cheater99"}],"hiddenLevels":[]}`)}
	_ = c.RefreshDocuments(ctx)

	if m := c.Moderation(); m == nil || m.Version != 2 || m.BannedPlayers[0].PNID != "Cheater99" {
		t.Fatalf("moderation %+v", m)
	}

	// * an older version is not taken; a reply without it does not erase the saved one
	d.docs = documentsResponse{Moderation: sign(admin, `{"version":1,"bannedServers":[],"bannedPlayers":[],"hiddenLevels":[]}`)}
	_ = c.RefreshDocuments(ctx)
	d.docs = documentsResponse{}
	_ = c.RefreshDocuments(ctx)

	if m := c.Moderation(); m == nil || m.Version != 2 {
		t.Fatalf("moderation went back to %+v", m)
	}

	c2, _ := newClient(t, dir, srv.URL, &id, admin.Public().(ed25519.PublicKey))
	if m := c2.Moderation(); m == nil || m.Version != 2 {
		t.Fatalf("after restart: %+v", m)
	}
}

func TestReleaseWithChunksAndAnchorsIsKept(t *testing.T) {
	admin := vectorKey()

	// * smmhub/protocol/examples/release.json
	const doc = `{"version":"2027-01-15.1","createdAt":1768435200,"levels":10282530,"files":{"chunks":{"path":"2027-01-15.1/chunks.json",` +
		`"url":"https://releases.example.r2.dev/2027-01-15.1/chunks.json","size":196608,"sha256":"4c2a9e7d1b6f3a8c5e2d9b4f7a1c6e3d8b5f2a9c4e7d1b6a3f8c5e2d9b4a7f1c"},` +
		`"index":null,"manifest":null,"snapshot":null},"snapshotHeads":null,"anchors":["https://anchor1.smmhub-test.net/p2p/v1"]}`

	d := &fakeDirectory{keys: map[string]ed25519.PublicKey{}}
	srv := httptest.NewServer(d)
	defer srv.Close()

	dir := t.TempDir()
	id := uint16(1)
	c, _ := newClient(t, dir, srv.URL, &id, admin.Public().(ed25519.PublicKey))

	d.docs = documentsResponse{Release: &SignedDocument{JSON: doc, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(admin, []byte(doc)))}}
	if err := c.RefreshDocuments(context.Background()); err != nil {
		t.Fatal(err)
	}

	for _, cl := range []*Client{c, func() *Client {
		c2, _ := newClient(t, dir, srv.URL, &id, admin.Public().(ed25519.PublicKey))
		return c2
	}()} {
		r := cl.Release()
		if r == nil || r.Files.Chunks == nil || r.Files.Chunks.Path != "2027-01-15.1/chunks.json" || r.Files.Chunks.Size != 196608 ||
			r.Files.Index != nil || len(r.Anchors) != 1 {
			t.Fatalf("release %+v", r)
		}
	}
}

func TestPlainHTTPIsOnlyAllowedForADirectoryOnThisPC(t *testing.T) {
	id := uint16(1)

	for url, ok := range map[string]bool{
		"https://hub.example": true, "http://127.0.0.1:8787": true, "http://localhost:8787": true,
		"http://hub.example": false, "ftp://hub.example": false, "": false,
	} {
		_, err := New(Config{URL: url, DataDir: t.TempDir(), ServerID: func() uint16 { return id }})
		if (err == nil) != ok {
			t.Errorf("%q: %v", url, err)
		}
	}
}

// TestAgainstARealDirectory runs against the real directory code when SMMHUB_TEST_URL is set, for example the local one from
// smmhub (cd worker && ADMIN_PUBLIC_KEY=... node test/local-server.ts 8787; SMMHUB_TEST_URL=http://127.0.0.1:8787). Never
// point it at the network's directory: it joins with throwaway keys.
func TestAgainstARealDirectory(t *testing.T) {
	url := os.Getenv("SMMHUB_TEST_URL")
	if url == "" {
		t.Skip("SMMHUB_TEST_URL is not set")
	}

	ctx := context.Background()
	idA, idB := uint16(0x7E57), uint16(0x7E57) // both ask for the same ID

	a, _ := newClient(t, t.TempDir(), url, &idA, nil)
	b, logsB := newClient(t, t.TempDir(), url, &idB, nil)

	for _, c := range []*Client{a, b} {
		if err := c.Join(ctx); err != nil {
			t.Fatal(err)
		}

		if _, err := c.Announce(ctx); err != nil {
			t.Fatal(err)
		}
	}

	if idA == idB {
		t.Fatalf("both servers got %04X", idA)
	}

	if !strings.Contains(strings.Join(*logsB, "\n"), "used by another server") {
		t.Logf("server A got %04X, B got %04X (A may have joined in an earlier run)", idA, idB)
	}

	if err := b.RefreshPeers(ctx); err != nil {
		t.Fatal(err)
	}

	found := false

	for _, p := range b.Peers() {
		if p.ServerID == a.Status().ServerID && p.PublicKey == a.PublicKey() && p.URL == nil {
			found = true
		}
	}

	if !found {
		t.Fatalf("server A is not in B's peer list: %+v", b.Peers())
	}

	if err := b.RefreshDocuments(ctx); err != nil {
		t.Fatal(err)
	}

	t.Logf("A = %04X, B = %04X, B sees %d peers", idA, idB, len(b.Peers()))
}

func TestBannedIsReportedOnce(t *testing.T) {
	d := &fakeDirectory{keys: map[string]ed25519.PublicKey{}, banned: true}
	srv := httptest.NewServer(d)
	defer srv.Close()

	id := uint16(0x0BAD)
	c, logs := newClient(t, t.TempDir(), srv.URL, &id, nil)
	ctx := context.Background()
	_ = c.Join(ctx)
	_, _ = c.Announce(ctx)
	_, _ = c.Announce(ctx)

	if !c.Status().Banned || strings.Count(strings.Join(*logs, "\n"), "banned") != 1 {
		t.Fatalf("status %+v, logs %v", c.Status(), *logs)
	}
}
