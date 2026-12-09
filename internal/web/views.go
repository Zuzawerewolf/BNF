package web

import (
	"context"
	"hash/fnv"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"
)

// serveView conta um play: POST /v/c-<id do Allstar> ou /v/m-<id do clipe mandado>.
// Só conta clip que está no site, e o mesmo endereço conta uma vez a cada views.Repeat.
func (s *Site) serveView(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, "/v/")
	if s.Views == nil || len(key) > 120 || !s.knownClip(key) {
		http.NotFound(w, r)
		return
	}
	s.Views.Hit(key, visitorIP(r), time.Now())
	w.WriteHeader(http.StatusNoContent)
}

func (s *Site) knownClip(key string) bool {
	kind, id, ok := strings.Cut(key, "-")
	if !ok || id == "" {
		return false
	}
	switch kind {
	case "c":
		v := withLatest(s.view.Load())
		if v == nil {
			return false
		}
		for _, c := range v.Clips {
			if c.ID == id {
				return true
			}
		}
		if v.Week != nil && v.Week.Clip.ID == id {
			return true
		}
	case "m":
		if s.Subs != nil {
			_, found := s.Subs.Get(id)
			return found
		}
	}
	return false
}

// visitorIP usa o endereço que a Cloudflare e o proxy repassam; sem eles, o da conexão.
func visitorIP(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); ip != "" {
		return ip
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		return strings.TrimSpace(first)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// WatchViews grava as views a cada minuto e refaz as páginas quando o número muda.
func (s *Site) WatchViews(ctx context.Context) {
	if s.Views == nil {
		return
	}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			s.Views.Flush()
			return
		case <-t.C:
		}
		if err := s.Views.Flush(); err != nil {
			s.Log.Warn("não consegui gravar as views", "err", err)
		}
		if sigOf(s.Views.Snapshot()) != s.seenSig.Load() {
			s.Refresh()
		}
	}
}

func sigOf(m map[string]int) int64 {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := fnv.New64a()
	for _, k := range keys {
		h.Write([]byte(k))
		var b [8]byte
		n := m[k]
		for i := range b {
			b[i] = byte(n >> (8 * i))
		}
		h.Write(b[:])
	}
	return int64(h.Sum64())
}
