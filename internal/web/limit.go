package web

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// limiter conta pedidos por IP na memória. Não sobrevive a um restart, e isso basta
// para a caixa e para a consulta ao Leetify não virarem um loop aberto.
type limiter struct {
	mu     sync.Mutex
	n      int
	window time.Duration
	hits   map[string][]time.Time
}

func (l *limiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = map[string][]time.Time{}
	}
	cut := now.Add(-l.window)
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.n {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	if len(l.hits) > 4000 {
		for k, ts := range l.hits {
			fresh := false
			for _, t := range ts {
				if t.After(cut) {
					fresh = true
					break
				}
			}
			if !fresh {
				delete(l.hits, k)
			}
		}
	}
	return true
}

// clientIP é o IP de quem pediu. O site só recebe conexão do proxy, pela VPN ou pela rede do
// Docker, e aí o IP de verdade vem no X-Real-IP que o proxy monta (já resolvido da Cloudflare).
// Conexão de endereço público não passou pelo proxy, então o cabeçalho dela não vale.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || host == "" {
		host = r.RemoteAddr
	}
	if ip, err := netip.ParseAddr(host); err == nil && trustedProxy(ip) {
		if real, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("X-Real-IP"))); err == nil {
			return real.Unmap().String()
		}
	}
	return host
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

func trustedProxy(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || cgnat.Contains(ip)
}
