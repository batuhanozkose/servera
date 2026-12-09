package server

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/tayfunerbilen/servera/internal/model"
)

func TestServiceAttention(t *testing.T) {
	app := Service{Name: "web", Kind: "app"}
	repo := model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceRepo, Repo: "o/r"}}
	dom := func(host, state, provider, zone, dnsHost string) Domain {
		return Domain{Hostname: host, Kind: "custom", CloudflareZone: zone, DNS: DomainDNS{State: state, Provider: provider, DNSHost: dnsHost}}
	}

	// A healthy service has nothing to say; neither do generated domains, nor custom ones that
	// work, wait for their first check, or are getting their certificate.
	quiet := serviceAttention(attentionInput{service: app, config: repo, domains: []Domain{
		{Hostname: "web.apps.example.com", Kind: "generated", DNS: DomainDNS{State: DNSMissing}},
		dom("a.example.com", DNSLive, "", "", ""), dom("b.example.com", DNSUnchecked, "", "", ""),
		dom("c.example.com", DNSReady, "", "", ""), dom("d.example.com", DNSError, "", "", ""),
	}, resolved: map[string]string{"API": "https://api.example.com"}})
	if len(quiet) != 0 {
		t.Fatalf("a healthy service has attention items: %+v", quiet)
	}

	got := serviceAttention(attentionInput{
		service: app,
		config:  model.ServiceConfig{},
		domains: []Domain{
			dom("shop.example.com", DNSElsewhere, "Railway", "example.com", ""),
			dom("api.example.com", DNSProxied, "Cloudflare", "", "Cloudflare"),
			dom("new.example.com", DNSMissing, "", "", ""),
		},
		warnings: []string{`reference to unknown service "api"`, `reference to unknown service "api"`},
		resolved: map[string]string{"VITE_API_URL": "https://api-production-1a2b.up.railway.app", "OK": "x"},
	})
	want := []string{
		"source|No source connected|settings|source|",
		"domain|shop.example.com still points at Railway|settings|networking|shop.example.com",
		"domain|api.example.com is behind Cloudflare's proxy|settings|networking|api.example.com",
		"domain|new.example.com has no DNS record|settings|networking|new.example.com",
		"variables|A variable does not resolve|variables||",
		"variables|A variable still points at Railway|variables||",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d items, want %d: %+v", len(got), len(want), got)
	}
	for i, a := range got {
		if s := strings.Join([]string{a.Kind, a.Title, a.Tab, a.Section, a.Target}, "|"); s != want[i] {
			t.Errorf("item %d = %q, want %q", i, s, want[i])
		}
	}
	// The next step fits what Servera can do: set up with Cloudflare, connect Cloudflare first,
	// or create the record by hand.
	if !strings.Contains(got[1].Detail, "Set it up with Cloudflare") {
		t.Errorf("a domain in a connected zone: %q", got[1].Detail)
	}
	if !strings.Contains(got[2].Detail, "connect Cloudflare") {
		t.Errorf("a Cloudflare-hosted domain without a token: %q", got[2].Detail)
	}
	if !strings.Contains(got[3].Detail, "Create the DNS record") {
		t.Errorf("a domain elsewhere: %q", got[3].Detail)
	}
	if got[5].Detail != "VITE_API_URL names a Railway address, which stops working when the Railway project is removed." {
		t.Errorf("the Railway item names the variable: %q", got[5].Detail)
	}
	two := serviceAttention(attentionInput{service: Service{Kind: "database"}, resolved: map[string]string{
		"B_URL": "https://b.up.railway.app", "A_URL": "https://a.up.railway.app",
	}})
	if len(two) != 1 || two[0].Title != "Variables still point at Railway" || !strings.HasPrefix(two[0].Detail, "A_URL, B_URL name ") {
		t.Errorf("two Railway variables: %+v", two)
	}
}

// The zone's nameservers tell whether the domain's DNS is on Cloudflare, even without a token.
func TestDomainCheckDNSHost(t *testing.T) {
	c := testChecker(fakeDNS{
		ips: map[string][]string{"app.shop.example.com": {"203.0.113.9"}, "x.other.org": {"203.0.113.9"}},
		ns:  map[string][]string{"shop.example.com": {"amy.ns.cloudflare.com."}, "other.org": {"ns1.registrar.net."}},
	})
	if got := c.check(t.Context(), "app.shop.example.com"); got.DNSHost != "Cloudflare" {
		t.Errorf("Cloudflare zone: DNSHost = %q", got.DNSHost)
	}
	if got := c.check(t.Context(), "x.other.org"); got.DNSHost != "" {
		t.Errorf("other zone: DNSHost = %q", got.DNSHost)
	}
}

func testChecker(dns fakeDNS) domainChecker {
	return domainChecker{
		lookup:     dns,
		baseDomain: "apps.example.net",
		ours:       []netip.Addr{netip.MustParseAddr("203.0.113.7")},
		probe:      func(context.Context, string) (time.Time, error) { return time.Time{}, errors.New("no") },
		local:      func(string) bool { return false },
		now:        time.Now,
	}
}

// A rebuild that was switched a while ago and never finished keeps the previous data on the volume.
func TestRebuildAttention(t *testing.T) {
	db := Service{Kind: "database", Template: "postgres"}
	now := time.Now()
	switched := func(ago time.Duration) *Rebuild {
		at := now.Add(-ago)
		return &Rebuild{Status: "switched", SwitchedAt: &at, Doc: rebuildDoc{SizeBytes: 3 << 30}}
	}
	if got := serviceAttention(attentionInput{service: db, rebuild: switched(2 * 24 * time.Hour), now: now}); len(got) != 0 {
		t.Fatalf("a fresh rebuild is listed: %+v", got)
	}
	got := serviceAttention(attentionInput{service: db, rebuild: switched(8 * 24 * time.Hour), now: now})
	if len(got) != 1 || got[0].Kind != "database" || got[0].Section != "database" || !strings.Contains(got[0].Detail, "3.0 GB") {
		t.Fatalf("an old rebuild: %+v", got)
	}
	rolling := switched(8 * 24 * time.Hour)
	rolling.Step = "rolling-back"
	if got := serviceAttention(attentionInput{service: db, rebuild: rolling, now: now}); len(got) != 0 {
		t.Fatalf("a rebuild rolling back is listed: %+v", got)
	}
}
