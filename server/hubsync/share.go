package hubsync

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/PretendoNetwork/super-mario-maker/hubclient"
)

// Share serves the read-only peer routes this server supports so far, for its share listener (SMM_SHARE_PORT):
//
//	GET /p2p/v1/info            PeerInfo
//	GET /p2p/v1/chunks          ChunksHeld: which metadata chunks it holds
//	GET /p2p/v1/release/<path>  the chunk list or a held chunk
//
// Nothing else is served, so the LAN services are never reachable through it. Each caller may make 120 requests a minute,
// and at most 4 files are sent at once.
type Share struct {
	Sync *Syncer
	Info func() hubclient.PeerInfo

	once  sync.Once
	slots chan struct{}
	mu    sync.Mutex
	calls map[string]*bucket
}

type bucket struct {
	start time.Time
	n     int
}

const perMinute = 120

func (h *Share) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.once.Do(func() {
		h.slots = make(chan struct{}, 4)
		h.calls = map[string]*bucket{}
	})

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if !h.allow(caller(r)) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "rate limited", http.StatusTooManyRequests)

		return
	}

	switch p := r.URL.Path; {
	case p == "/p2p/v1/info" && h.Info != nil:
		writeJSON(w, h.Info())
	case p == "/p2p/v1/chunks":
		writeJSON(w, h.Sync.Held())
	case strings.HasPrefix(p, "/p2p/v1/release/"):
		file, ok := h.Sync.File(strings.TrimPrefix(p, "/p2p/v1/release/"))
		if !ok {
			http.NotFound(w, r)
			return
		}

		select {
		case h.slots <- struct{}{}:
			defer func() { <-h.slots }()
		default:
			w.Header().Set("Retry-After", "30")
			http.Error(w, "busy", http.StatusServiceUnavailable)

			return
		}

		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeFile(w, r, file)
	default:
		http.NotFound(w, r)
	}
}

func (h *Share) allow(who string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	now := time.Now()

	if len(h.calls) > 10_000 {
		for k, b := range h.calls {
			if now.Sub(b.start) > time.Minute {
				delete(h.calls, k)
			}
		}
	}

	b := h.calls[who]
	if b == nil || now.Sub(b.start) > time.Minute {
		b = &bucket{start: now}
		h.calls[who] = b
	}

	b.n++

	return b.n <= perMinute
}

// caller is the remote address; behind a Cloudflare Tunnel (a connection from this PC) it is the address Cloudflare saw.
func caller(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}

	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if cf := r.Header.Get("CF-Connecting-IP"); cf != "" {
			return cf
		}
	}

	return host
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
