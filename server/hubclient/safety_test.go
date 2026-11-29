package hubclient

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

// The same cases as the directory's test (worker.test.ts), so the two checks agree.
func TestShareURLsArePublicNamesOrPublicIPs(t *testing.T) {
	for _, ok := range []string{
		"https://seed.smmhub-test.net/p2p/v1", "https://abc.trycloudflare.com/p2p/v1", "https://my.ddns.net:8443/p2p/v1",
		"https://8.8.8.8/p2p/v1", "https://1.1.1.1:8443/p2p/v1", "https://[2606:4700:4700::1111]/p2p/v1",
		"quic://8.8.8.8:4433", "quic://[2606:4700:4700::1111]:4433", "quic://9.9.9.9:4433/",
	} {
		if !IsPublicShareURL(ok) {
			t.Errorf("%s refused", ok)
		}
	}

	for _, bad := range []string{
		"http://seed.smmhub-test.net/", "http://8.8.8.8/", "https://192.168.1.1/p2p/v1", "https://10.0.0.1/", "https://127.0.0.1/", "https://[::1]/",
		"https://[fe80::1]/", "https://0x7f000001/", "https://2130706433/", "https://127.1/", "https://localhost/", "https://router/",
		"https://nas.local/", "https://box.lan/", "https://x.home.arpa/", "https://x.internal/", "https://u:p@seed.smmhub-test.net/",
		"https://seed.smmhub-test.net/?a=1", "https://seed.smmhub-test.net/#x", "https://" + strings.Repeat("a", 300) + ".net/",
		"https://bad_name.net/", "not a url", "",
		// * reserved ranges, as IP literals
		"https://100.64.1.1/", "https://169.254.169.254/", "https://172.16.0.1/", "https://0.0.0.0/", "https://224.0.0.1/",
		"https://255.255.255.255/", "https://192.0.2.1/", "https://198.18.0.1/", "https://[fd12:3456::1]/", "https://[ff02::1]/",
		"https://[2001:db8::1]/", "https://[::ffff:8.8.8.8]/", "https://[::]/", "https://[64:ff9b:1::1]/", "https://[fe80::1%25eth0]/",
		// * quic: public IP and an explicit port only
		"quic://seed.smmhub-test.net:4433", "quic://8.8.8.8", "quic://8.8.8.8:0", "quic://8.8.8.8:4433/p2p", "quic://192.168.1.1:4433",
		"quic://127.0.0.1:4433", "quic://2130706433:4433", "quic://008.8.8.8:4433", "quic://[::1]:4433", "quic://8.8.8.8:4433?x=1",
		"quic://8.8.8.8:4433?",
	} {
		if IsPublicShareURL(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestOnlyPublicAddressesCountAsPublic(t *testing.T) {
	for _, s := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"} {
		if !IsPublicAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s is public", s)
		}
	}

	for _, s := range []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0", "224.0.0.1",
		"255.255.255.255", "::1", "fe80::1", "fc00::1", "fd12:3456::1", "::ffff:192.168.1.1", "::", "ff02::1", "2001:db8::1",
	} {
		if IsPublicAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s counted as public", s)
		}
	}
}

func TestThePeerClientRefusesToConnectIntoThisNetwork(t *testing.T) {
	reached := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer srv.Close()

	// * the httptest server is on 127.0.0.1, just like a router or NAS would be on a private address
	_, err := PeerHTTPClient(5 * time.Second).Get(srv.URL + "/p2p/v1/info")
	if err == nil || !errors.Is(err, ErrNotPublic) || reached {
		t.Fatalf("err %v, reached %v: the client must refuse a loopback address", err, reached)
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.Path)
		if r.URL.Path == "/v1/join" {
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
		}
	}))
	defer srv.Close()

	id := uint16(1)
	c, _ := newClient(t, t.TempDir(), srv.URL, &id, nil)

	if err := c.Join(context.Background()); err == nil {
		t.Fatal("a redirected join succeeded")
	}

	if len(hits) != 1 {
		t.Fatalf("the signed request was sent on: %v", hits)
	}
}

func TestTextFromTheNetworkCannotForgeLogLines(t *testing.T) {
	got := clean("bad\nhub: joined as server 0001\x1b[31m x", 100)
	if strings.ContainsAny(got, "\n\r\x1b ") {
		t.Fatalf("%q", got)
	}

	if got := clean(strings.Repeat("a", 500), 10); got != "aaaaaaaaaa..." {
		t.Fatalf("%q", got)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"ok":false,"error":"x","message":"nope\nhub: fake line"}`))
	}))
	defer srv.Close()

	id := uint16(1)
	c, _ := newClient(t, t.TempDir(), srv.URL, &id, nil)

	if err := c.Join(context.Background()); err == nil || strings.Contains(err.Error(), "\n") {
		t.Fatalf("error %q", err)
	}
}

func TestPeersWithPrivateURLsAreKeptButNeverFetchedFrom(t *testing.T) {
	lan, odd := "https://192.168.1.1/p2p/v1", "1.0\n<script>"
	key := base64.StdEncoding.EncodeToString(vectorKey().Public().(ed25519.PublicKey))
	d := &fakeDirectory{keys: map[string]ed25519.PublicKey{}, peers: []Peer{
		{ServerID: "0A11", PublicKey: key, URL: &lan, FullArchive: true, AcceptsPush: true, ManifestVersion: &odd},
	}}
	srv := httptest.NewServer(d)
	defer srv.Close()

	id := uint16(0x43FB)
	c, _ := newClient(t, t.TempDir(), srv.URL, &id, nil)
	_ = c.Join(context.Background())

	if err := c.RefreshPeers(context.Background()); err != nil {
		t.Fatal(err)
	}

	p := c.Peers()
	if len(p) != 1 || p[0].URL != nil || p[0].AcceptsPush || p[0].ManifestVersion != nil || c.Status().Seeds != 0 {
		t.Fatalf("peer %+v, seeds %d", p, c.Status().Seeds)
	}
}
