package server

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"time"
)

// A domain that was behind Cloudflare's proxy before Set Up gets it back once it is live (ADR 0023), and
// only then, and only while its records are the ones Servera made.
func TestProxyGoesBackOn(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	s := &Server{store: store, log: slog.New(slog.DiscardHandler), outbound: http.DefaultClient, cfg: Config{PublicIPs: []string{"203.0.113.10"}}}
	s.hub = newHub(s)
	if err := s.saveSealed(ctx, settingCloudflare, cloudflareSettings{Token: "good-token"}); err != nil {
		t.Fatal(err)
	}
	_, workspace, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "x")
	if err != nil {
		t.Fatal(err)
	}
	p, env, err := store.CreateProject(ctx, workspace.ID, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	sv, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "web", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	// setUp is Set Up with Cloudflare for a name that has one record there.
	setUp := func(t *testing.T, host string, proxied bool) (*fakeCloudflare, Domain) {
		t.Helper()
		f, srv := newFakeCloudflare(cfRecord{Type: "CNAME", Name: host, Content: "abc.up.railway.app", Proxied: proxied, TTL: 1})
		t.Cleanup(srv.Close)
		s.cfg.CloudflareAPI = srv.URL
		s.cfCache.token = "" // each has a Cloudflare of its own
		d, err := store.CreateDomain(ctx, sv.ID, env.ID, host, "custom", nil)
		if err != nil {
			t.Fatal(err)
		}
		x, err := s.cloudflareDomainFor(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := x.plan(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if plan.Proxy != proxied {
			t.Errorf("the plan says proxy %v, the record %v", plan.Proxy, proxied)
		}
		if err := s.applyDomainPlan(ctx, &x, plan); err != nil {
			t.Fatal(err)
		}
		if rs := f.byName(host); len(rs) != 1 || rs[0].Content != "203.0.113.10" || rs[0].Proxied {
			t.Fatalf("after Set Up, want DNS only: %+v", rs)
		}
		return f, x.d
	}
	// checked is the domain after a check that found it in this state.
	checked := func(d Domain, state string) Domain {
		d.DNS.State = state
		return s.proxyBack(ctx, d)
	}
	isOn := func(f *fakeCloudflare, host string) bool {
		rs := f.byName(host)
		return len(rs) == 1 && rs[0].Proxied
	}
	stored := func(t *testing.T, d Domain) *DomainCloudflare {
		t.Helper()
		d, err := store.GetDomain(ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		return d.Cloudflare
	}

	t.Run("once it is live", func(t *testing.T) {
		f, d := setUp(t, "app.example.com", true)
		for _, state := range []string{DNSUnchecked, DNSMissing, DNSElsewhere, DNSProxied, DNSReady, DNSError} {
			if checked(d, state); isOn(f, d.Hostname) {
				t.Errorf("on while %s", state)
			}
		}
		now := checked(d, DNSLive)
		if !isOn(f, d.Hostname) {
			t.Fatalf("live: %+v", f.byName(d.Hostname))
		}
		if !now.ownProxy() || now.Cloudflare.Proxy {
			t.Errorf("the domain as answered: %+v", now.Cloudflare)
		}
		if st := stored(t, d); st.Proxy || !st.Created[0].Proxied || len(st.Previous) != 1 {
			t.Errorf("stored: %+v", st)
		}
		var n int
		if err := store.db.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action='domain.cloudflare.proxy' AND actor_kind='system' AND target_id=$1 AND workspace_id=$2`,
			d.ID, workspace.ID).Scan(&n); err != nil || n != 1 {
			t.Errorf("%d lines in the activity log, %v", n, err)
		}
		// Whoever turns it off afterwards keeps it off.
		x := cfDomainCtx{d: now, c: &cfClient{base: s.cfg.CloudflareAPI, token: "good-token", http: http.DefaultClient}}
		if err := s.setDomainProxy(ctx, &x, false); err != nil {
			t.Fatal(err)
		}
		if checked(d, DNSLive); isOn(f, d.Hostname) {
			t.Error("on again, though a person turned it off")
		}
	})

	t.Run("not where it was off", func(t *testing.T) {
		f, d := setUp(t, "plain.example.com", false)
		if checked(d, DNSLive); isOn(f, d.Hostname) {
			t.Error("on")
		}
	})

	t.Run("again after a refusal", func(t *testing.T) {
		f, d := setUp(t, "later.example.com", true)
		f.failOn = http.MethodPut
		if now := checked(d, DNSLive); isOn(f, d.Hostname) || now.Cloudflare.ProxyTrouble == "" {
			t.Errorf("refused: on %v, %+v", isOn(f, d.Hostname), now.Cloudflare)
		}
		if st := stored(t, d); !st.Proxy || st.ProxyTrouble == "" {
			t.Errorf("it is not said: %+v", st)
		}
		// Without a token, and with one that is no longer good.
		if _, err := store.db.Exec(ctx, `DELETE FROM settings WHERE key=$1`, settingCloudflare); err != nil {
			t.Fatal(err)
		}
		if now := checked(d, DNSLive); now.Cloudflare.ProxyTrouble != "Cloudflare is not connected any more." {
			t.Errorf("no token: %+v", now.Cloudflare)
		}
		if err := s.saveSealed(ctx, settingCloudflare, cloudflareSettings{Token: "revoked"}); err != nil {
			t.Fatal(err)
		}
		if now := checked(d, DNSLive); now.Cloudflare.ProxyTrouble != "The token is not accepted any more. Replace it." {
			t.Errorf("a revoked token: %+v", now.Cloudflare)
		}
		if err := s.saveSealed(ctx, settingCloudflare, cloudflareSettings{Token: "good-token"}); err != nil {
			t.Fatal(err)
		}
		if now := checked(d, DNSLive); !isOn(f, d.Hostname) || now.Cloudflare.ProxyTrouble != "" {
			t.Errorf("the next check: on %v, %+v", isOn(f, d.Hostname), now.Cloudflare)
		}
	})

	// Applied, and the browser went away before the answer: what was done is known all the same.
	t.Run("remembered though nobody waits", func(t *testing.T) {
		_, srv := newFakeCloudflare(cfRecord{Type: "CNAME", Name: "gone.example.com", Content: "abc.up.railway.app", Proxied: true, TTL: 1})
		defer srv.Close()
		s.cfg.CloudflareAPI, s.cfCache.token = srv.URL, ""
		d, err := store.CreateDomain(ctx, sv.ID, env.ID, "gone.example.com", "custom", nil)
		if err != nil {
			t.Fatal(err)
		}
		x, err := s.cloudflareDomainFor(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := x.plan(ctx)
		if err != nil {
			t.Fatal(err)
		}
		left, leave := context.WithCancel(ctx)
		leave()
		if err := s.applyDomainPlan(left, &x, plan); err != nil || stored(t, d) == nil || !stored(t, d).Proxy {
			t.Errorf("%+v, %v", stored(t, d), err)
		}
	})

	// The check began before Move Back and ends after it.
	t.Run("not over a Move Back", func(t *testing.T) {
		f, d := setUp(t, "back.example.com", true)
		x, err := s.cloudflareDomainFor(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.revertDomain(ctx, &x); err != nil {
			t.Fatal(err)
		}
		now := checked(d, DNSLive)
		if rs := f.byName(d.Hostname); len(rs) != 1 || rs[0].Content != "abc.up.railway.app" || now.Cloudflare != nil || stored(t, d) != nil {
			t.Errorf("%+v, %+v", rs, now.Cloudflare)
		}
	})

	t.Run("not over a hand edit", func(t *testing.T) {
		for host, edit := range map[string]func(f *fakeCloudflare, id string){
			"edited.example.com":  func(f *fakeCloudflare, id string) { r := f.records[id]; r.Content = "198.51.100.9"; f.records[id] = r },
			"removed.example.com": func(f *fakeCloudflare, id string) { delete(f.records, id) },
		} {
			f, d := setUp(t, host, true)
			edit(f, d.Cloudflare.Created[0].ID)
			before := f.byName(host)
			if checked(d, DNSLive); !slices.Equal(f.byName(host), before) || stored(t, d).Proxy {
				t.Errorf("%s: %+v", host, f.byName(host))
			}
		}
	})

	// While it waits, it is looked at every minute, also when the domain itself is old.
	t.Run("looked for often", func(t *testing.T) {
		due := func(d Domain) bool {
			ds, err := store.DomainsToCheck(ctx)
			if err != nil {
				t.Fatal(err)
			}
			return slices.ContainsFunc(ds, func(o Domain) bool { return o.ID == d.ID })
		}
		_, waits := setUp(t, "waits.example.com", true)
		_, plain := setUp(t, "none.example.com", false)
		for _, d := range []Domain{waits, plain} {
			if _, err := store.db.Exec(ctx, `UPDATE domains SET created_at=now()-interval '3 days', dns_state='elsewhere', dns_checked_at=now()-interval '1 minute' WHERE id=$1`, d.ID); err != nil {
				t.Fatal(err)
			}
		}
		if !due(waits) || due(plain) {
			t.Errorf("due: waiting %v, without a proxy %v", due(waits), due(plain))
		}
		st := *waits.Cloudflare
		st.AppliedAt = time.Now().Add(-2 * time.Hour)
		if err := store.SaveDomainCloudflare(context.WithoutCancel(ctx), waits.ID, &st); err != nil {
			t.Fatal(err)
		}
		if due(waits) {
			t.Error("still every minute after two hours")
		}
	})
}
