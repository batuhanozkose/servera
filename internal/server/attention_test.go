package server

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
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

	gone := uuid.New()
	got := serviceAttention(attentionInput{
		service: app,
		config:  model.ServiceConfig{},
		domains: []Domain{
			dom("shop.example.com", DNSElsewhere, "Railway", "example.com", ""),
			dom("api.example.com", DNSProxied, "Cloudflare", "", "Cloudflare"),
			dom("new.example.com", DNSMissing, "", "", ""),
		},
		replicas: []protocol.WorkloadStatus{{}, {SilentPort: 8080, Listening: []int{9000}}},
		warnings: []string{`reference to unknown service "PostgreSQL"`, `reference to unknown service "api"`, `reference to unknown service "api"`},
		deleted:  map[string]GoneService{"postgresql": {ID: gone, Name: "PostgreSQL"}},
		resolved: map[string]string{"VITE_API_URL": "https://api-production-1a2b.up.railway.app", "OK": "x"},
	})
	want := []string{
		"source|No source connected|settings|source|",
		"domain|shop.example.com still points at Railway|settings|networking|shop.example.com",
		"domain|api.example.com is behind Cloudflare's proxy|settings|networking|api.example.com",
		"domain|new.example.com has no DNS record|settings|networking|new.example.com",
		"port|Nothing answers on port 8080|settings|networking|networking.port",
		"variables|PostgreSQL was deleted|variables||",
		"variables|No service is called api|variables||",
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
	if got[5].Deleted == nil || got[5].Deleted.ID != gone || got[6].Deleted != nil {
		t.Errorf("only the deleted service can be put back: %v, %v", got[5].Deleted, got[6].Deleted)
	}
	if got[7].Detail != "VITE_API_URL names a Railway address, which stops working when the Railway project is removed." {
		t.Errorf("the Railway item names the variable: %q", got[7].Detail)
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
		probe:      func(context.Context, string, bool) (time.Time, error) { return time.Time{}, errors.New("no") },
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
	if len(got) != 1 || got[0].Kind != "database" || got[0].Section != "database" || !strings.Contains(got[0].Detail, "3 GB") {
		t.Fatalf("an old rebuild: %+v", got)
	}
	rolling := switched(8 * 24 * time.Hour)
	rolling.Step = "rolling-back"
	if got := serviceAttention(attentionInput{service: db, rebuild: rolling, now: now}); len(got) != 0 {
		t.Fatalf("a rebuild rolling back is listed: %+v", got)
	}
}

func TestDatabaseImageAttention(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }
	db := Service{Kind: "database", Template: "mysql"}
	cur := "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	next := "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	up := &ImageUpdate{Image: "mysql:8.4", CurrentDigest: cur, LatestDigest: next, CurrentVersion: "8.4.7", LatestVersion: "8.4.8"}

	got := serviceAttention(attentionInput{service: db, image: "mysql:8.4@" + cur, update: up, now: day("2026-12-09")})
	if len(got) != 1 || !got[0].Idea || got[0].Title != "A newer image is available" || !strings.Contains(got[0].Detail, "8.4.7 → 8.4.8") || got[0].Section != "database" {
		t.Fatalf("update: %+v", got)
	}
	// Deployed before digests were recorded: the node's answer stands in.
	if got := serviceAttention(attentionInput{service: db, image: "mysql:8.4", update: up, now: day("2026-12-09")}); len(got) != 1 {
		t.Errorf("tag only: %+v", got)
	}
	// Taken already: what runs is the newest.
	if got := serviceAttention(attentionInput{service: db, image: "mysql:8.4@" + next, update: up, now: day("2026-12-09")}); len(got) != 0 {
		t.Errorf("taken: %+v", got)
	}
	// MySQL 8.4's support ends on 2032-04-30.
	got = serviceAttention(attentionInput{service: db, image: "mysql:8.4@" + next, now: day("2032-01-10")})
	if len(got) != 1 || !strings.Contains(got[0].Title, "MySQL 8.4's support ends soon") {
		t.Errorf("ending: %+v", got)
	}
	got = serviceAttention(attentionInput{service: db, image: "mysql:8.4@" + next, now: day("2032-06-01")})
	if len(got) != 1 || got[0].Idea || got[0].Title != "MySQL 8.4 is no longer supported" || got[0].Section != "database" {
		t.Errorf("ended: %+v", got)
	}
	// An app with an update is not listed: apps on :latest move all the time.
	if got := serviceAttention(attentionInput{service: Service{Kind: "app"}, config: model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage, Image: "nginx:1"}},
		image: "nginx:1@" + cur, update: &ImageUpdate{Image: "nginx:1", CurrentDigest: cur, LatestDigest: next}, now: day("2026-12-09")}); len(got) != 0 {
		t.Errorf("app: %+v", got)
	}
}

func TestImageRelease(t *testing.T) {
	for _, c := range [][4]string{
		{"postgres", "ghcr.io/servera-build/servera-postgres:17-v0.4.0", "postgres", "17"},
		{"postgres", "postgres:16-alpine", "postgres", "16"},
		{"mysql", "mysql:8.4", "mysql", "8.4"},
		{"mariadb", "mariadb:11.8.5", "mariadb", "11.8.5"},
		{"valkey", "valkey/valkey-bundle:9-alpine", "valkey", "9"},
		{"valkey", "redis:7.4", "redis", "7.4"},
		{"mongo", "mongo:latest", "mongo", ""},
		{"postgres", "citusdata/citus:13.0", "postgres", ""},
	} {
		if e, v := imageRelease(c[0], c[1]); e != c[2] || v != c[3] {
			t.Errorf("%s: %s %s, want %s %s", c[1], e, v, c[2], c[3])
		}
	}
}

// A service deployed from an upload (servera up, a folder dropped on the Mac) has its source, so it
// is not listed as having none (ADR 0083).
func TestUploadedServiceHasASource(t *testing.T) {
	app := Service{Name: "web", Kind: "app"}
	if got := serviceAttention(attentionInput{service: app, config: model.ServiceConfig{}}); len(got) != 1 || got[0].Kind != "source" {
		t.Fatalf("without a source or an upload: %+v", got)
	}
	if got := serviceAttention(attentionInput{service: app, config: model.ServiceConfig{}, uploaded: true}); len(got) != 0 {
		t.Fatalf("deployed from an upload: %+v", got)
	}
}

// Overview and the list of variables say the same about a reference that leads nowhere.
func TestWarningTitle(t *testing.T) {
	for w, want := range map[string]string{
		`reference to unknown service "a \"b\""`:            `No service is called a "b"`,
		"reference to unknown variable Postgres.STRIPE_KEY": "Postgres has no variable called STRIPE_KEY",
		"reference to unknown variable shared.REGON":        "No shared variable is called REGON",
		"circular variable reference: api.HOST":             "api.HOST leads back to itself",
		"variable references nested too deeply":             "A variable leads nowhere",
	} {
		if got := warningTitle(w); got != want {
			t.Errorf("%q: %q, want %q", w, got, want)
		}
	}
}

// A port nothing listens on is worth a word only where visits are sent to it.
func TestSilentPortNeedsAVisitor(t *testing.T) {
	port := func(p int) *int { return &p }
	in := attentionInput{service: Service{Name: "web", Kind: "app"}, config: model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage, Image: "nginx"}}, replicas: []protocol.WorkloadStatus{{SilentPort: 8080, Listening: []int{9000}}}}
	for _, c := range []struct {
		what    string
		targets []*int
		says    bool
	}{
		{"no domain", nil, false},
		{"a domain on the service's port", []*int{port(9000), nil}, true},
		{"a domain sent to it", []*int{port(8080)}, true},
		{"every domain sent elsewhere", []*int{port(9000)}, false},
	} {
		in.domains = nil
		for _, p := range c.targets {
			in.domains = append(in.domains, Domain{Hostname: "a.example.com", Kind: "custom", TargetPort: p, DNS: DomainDNS{State: DNSLive}})
		}
		got := serviceAttention(in)
		if (len(got) == 1) != c.says {
			t.Errorf("%s: %+v", c.what, got)
		} else if c.says && got[0].Detail != "It listens on 9000." {
			t.Errorf("%s: %q", c.what, got[0].Detail)
		}
	}
}
