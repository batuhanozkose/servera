package server

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

type fakeDNS struct {
	cname map[string]string
	ips   map[string][]string
	ns    map[string][]string
	fail  error
}

func (f fakeDNS) LookupNS(_ context.Context, name string) ([]*net.NS, error) {
	var out []*net.NS
	for _, h := range f.ns[name] {
		out = append(out, &net.NS{Host: h})
	}
	if len(out) == 0 {
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
	return out, nil
}

func (f fakeDNS) LookupCNAME(_ context.Context, host string) (string, error) {
	if c, ok := f.cname[host]; ok {
		return c, nil
	}
	return host + ".", nil
}

func (f fakeDNS) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	ips, ok := f.ips[host]
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	out := make([]net.IPAddr, len(ips))
	for i, s := range ips {
		out[i] = net.IPAddr{IP: net.ParseIP(s)}
	}
	return out, nil
}

func TestDomainCheckStates(t *testing.T) {
	expiry := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	dns := fakeDNS{
		cname: map[string]string{
			"api.example.com":   "abc123.up.railway.app.",
			"named.example.com": "api-shop.apps.example.net.",
		},
		ips: map[string][]string{
			"api.example.com":   {"66.33.22.11"},
			"cf.example.com":    {"104.21.5.6"},
			"here.example.com":  {"203.0.113.7"},
			"live.example.com":  {"203.0.113.7"},
			"named.example.com": {"198.51.100.9"},
		},
	}
	c := domainChecker{
		lookup:     dns,
		baseDomain: "apps.example.net",
		ours:       []netip.Addr{netip.MustParseAddr("203.0.113.7")},
		probe: func(_ context.Context, host string) (time.Time, error) {
			if host == "live.example.com" {
				return expiry, nil
			}
			return time.Time{}, errors.New("tls: handshake failure")
		},
		local: func(host string) bool { return strings.HasSuffix(host, ".localhost") },
		now:   time.Now,
	}
	cases := []struct {
		host, state, provider, detail string
	}{
		{"api.servera.localhost", DNSLocal, "", ""},
		{"nothing.example.com", DNSMissing, "", ""},
		{"api.example.com", DNSElsewhere, "Railway", "Still points at Railway."},
		{"cf.example.com", DNSProxied, "Cloudflare", ""},
		{"here.example.com", DNSReady, "", "first HTTPS visit"},
		{"named.example.com", DNSReady, "", ""}, // a CNAME into the base domain points here by name
		{"live.example.com", DNSLive, "", ""},
	}
	for _, tc := range cases {
		got := c.check(context.Background(), tc.host)
		if got.State != tc.state || got.Provider != tc.provider || (tc.detail != "" && !strings.Contains(got.Detail, tc.detail)) {
			t.Errorf("%s: got %s/%q (%s), want %s/%q", tc.host, got.State, got.Provider, got.Detail, tc.state, tc.provider)
		}
	}
	if got := c.check(context.Background(), "live.example.com"); got.CertExpiresAt == nil || !got.CertExpiresAt.Equal(expiry) {
		t.Errorf("live: certificate expiry not recorded: %v", got.CertExpiresAt)
	}
	if got := c.check(context.Background(), "api.example.com"); len(got.Found) != 2 || got.Found[0] != "CNAME abc123.up.railway.app." {
		t.Errorf("found records = %v", got.Found)
	}
	// Records Servera set up and then proxied: live when Cloudflare reaches this server over HTTPS.
	c.ownProxy = func(host string) bool { return host == "cf.example.com" }
	c.through = func(context.Context, string) error { return nil }
	if got := c.check(context.Background(), "cf.example.com"); got.State != DNSLive || got.Provider != "Cloudflare" {
		t.Errorf("own proxied record: %s/%s", got.State, got.Provider)
	}
	c.through = func(context.Context, string) error {
		return errors.New("Cloudflare answers 526 Invalid SSL Certificate")
	}
	if got := c.check(context.Background(), "cf.example.com"); got.State != DNSProxied || !strings.Contains(got.Detail, "526") {
		t.Errorf("own proxied record Cloudflare cannot reach: %s (%s)", got.State, got.Detail)
	}
	c.ownProxy = nil

	c.lookup = fakeDNS{fail: errors.New("i/o timeout")}
	if got := c.check(context.Background(), "api.example.com"); got.State != DNSError {
		t.Errorf("resolver failure: got %s", got.State)
	}
}

func TestDomainRecords(t *testing.T) {
	s := &Server{cfg: Config{TLSMode: "acme", BaseDomain: "apps.example.net"}}
	ours := []netip.Addr{netip.MustParseAddr("203.0.113.7"), netip.MustParseAddr("2001:db8::7")}
	gen := "api-shop.apps.example.net"

	sub := s.records(Domain{Hostname: "api.example.com", Kind: "custom"}, gen, ours)
	if len(sub) != 1 || sub[0] != (DNSRecord{Type: "CNAME", Name: "api", Value: gen}) {
		t.Errorf("subdomain: %+v", sub)
	}
	deep := s.records(Domain{Hostname: "api.shop.example.co.uk", Kind: "custom"}, gen, ours)
	if len(deep) != 1 || deep[0].Name != "api.shop" {
		t.Errorf("multi-label public suffix: %+v", deep)
	}
	apex := s.records(Domain{Hostname: "example.com", Kind: "custom"}, gen, ours)
	if len(apex) != 2 || apex[0] != (DNSRecord{Type: "A", Name: "@", Value: "203.0.113.7"}) || apex[1].Type != "AAAA" {
		t.Errorf("apex: %+v", apex)
	}
	if none := s.records(Domain{Hostname: "example.com", Kind: "custom"}, gen, nil); len(none) != 1 || none[0].Value != "this server's public IP" {
		t.Errorf("apex without known addresses: %+v", none)
	}
	if local := s.records(Domain{Hostname: "api.example.com", Kind: "custom"}, "api-shop.servera.localhost", nil); len(local) != 1 || local[0].Type != "A" {
		t.Errorf("a local generated name is no CNAME target: %+v", local)
	}
	if g := s.records(Domain{Hostname: gen, Kind: "generated"}, gen, ours); g != nil {
		t.Errorf("generated domains need no records: %+v", g)
	}
	if l := s.records(Domain{Hostname: "api.servera.localhost", Kind: "custom"}, gen, ours); l != nil {
		t.Errorf("local domains need no records: %+v", l)
	}
}
