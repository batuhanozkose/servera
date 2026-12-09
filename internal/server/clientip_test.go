package server

import (
	"context"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestClientIP(t *testing.T) {
	s := &Server{proxies: newTrustedProxies("edge")}
	s.proxies.lookup = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("172.21.0.3")}, nil
	}
	cases := []struct{ remote, xff, want string }{
		{"172.21.0.3:4000", "203.0.113.7", "203.0.113.7"},          // through the edge
		{"172.21.0.3:4000", "1.2.3.4, 203.0.113.7", "203.0.113.7"}, // spoofed first entry ignored
		{"172.21.0.9:4000", "203.0.113.7", "172.21.0.9"},           // direct: header not trusted
		{"[2001:db8::1]:443", "", "2001:db8::1"},                   // IPv6 peer
		{"172.21.0.3:4000", "not-an-ip", "172.21.0.3"},             // garbage header
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := s.clientIP(r); got != c.want {
			t.Errorf("clientIP(%s, %q) = %s, want %s", c.remote, c.xff, got, c.want)
		}
	}
}

func TestCLIInstaller(t *testing.T) {
	got := string(cliInstaller("v0.2.0", "https://servera.example.com/"))
	if !strings.Contains(got, `VERSION="v0.2.0"`) || !strings.Contains(got, `URL="https://servera.example.com"`) || strings.Contains(got, "__SERVERA_") {
		t.Fatalf("placeholders not filled:\n%s", got[:400])
	}
}

func TestRequestHostRe(t *testing.T) {
	for host, want := range map[string]bool{
		"servera.example.com": true, "localhost:8080": true, "10.0.0.1:443": true, "[::1]:8080": true,
		`x$(id)`: false, `a"b`: false, "a b": false, "": false, "x;y": false, "h:99999999": false,
	} {
		if got := requestHostRe.MatchString(host); got != want {
			t.Errorf("%q: %v, want %v", host, got, want)
		}
	}
}
