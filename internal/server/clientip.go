package server

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// edgeHost is the edge proxy's name on the system network; requests from it carry the real
// client address in X-Forwarded-For.
const edgeHost = "servera-edge"

// trustedProxies resolves the edge's addresses, refreshed every minute.
type trustedProxies struct {
	mu      sync.Mutex
	host    string
	addrs   []netip.Addr
	fetched time.Time
	lookup  func(ctx context.Context, host string) ([]netip.Addr, error)
}

func newTrustedProxies(host string) *trustedProxies {
	return &trustedProxies{host: host, lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	}}
}

func (t *trustedProxies) contains(ip netip.Addr) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if time.Since(t.fetched) > time.Minute {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if addrs, err := t.lookup(ctx, t.host); err == nil {
			t.addrs = addrs
		}
		cancel()
		t.fetched = time.Now()
	}
	for _, a := range t.addrs {
		if a.Unmap() == ip.Unmap() {
			return true
		}
	}
	return false
}

// clientIP is the address of the person making the request: the last X-Forwarded-For entry
// when the request came through the edge (which sets it), else the TCP peer. A client that
// reaches the control plane directly cannot choose its address by sending the header.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" && s.proxies != nil && s.proxies.contains(peer) {
		parts := strings.Split(xff, ",")
		if ip, err := netip.ParseAddr(strings.TrimSpace(parts[len(parts)-1])); err == nil {
			return ip.Unmap().String()
		}
	}
	return peer.Unmap().String()
}
