package server

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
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
	seen, broken := true, error(nil) // what a look through the proxy finds
	s.lookThrough = func(context.Context, string, bool) (bool, error) { return seen, broken }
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
		// It is set up as it should be: neither a second Set Up nor a switch takes the proxy off again.
		x, err := s.cloudflareDomainFor(ctx, now)
		if err != nil {
			t.Fatal(err)
		}
		if plan, err := x.plan(ctx); err != nil || !plan.Done || plan.Proxy {
			t.Errorf("the plan with the proxy on: %+v, %v", plan, err)
		}
		// Whoever turns it off afterwards keeps it off.
		if err := s.setDomainProxy(ctx, &x, false); err != nil {
			t.Fatal(err)
		}
		if checked(d, DNSLive); isOn(f, d.Hostname) {
			t.Error("on again, though a person turned it off")
		}
	})

	t.Run("off again when nobody is served through it", func(t *testing.T) {
		defer func() { seen, broken = true, nil }()
		broken = errWithoutHTTPS
		f, d := setUp(t, "flexible.example.com", true)
		now := checked(d, DNSLive)
		if st := stored(t, d); isOn(f, d.Hostname) || !st.Proxy || !st.ProxyHeld || st.ProxyTrial != nil || !strings.Contains(st.ProxyTrouble, "Flexible") || st.Created[0].Proxied {
			t.Fatalf("on %v, stored %+v", isOn(f, d.Hostname), st)
		}
		// Not every ten minutes anew: a person turns it on, once it is put right.
		seen, broken = true, nil
		if checked(now, DNSLive); isOn(f, d.Hostname) {
			t.Error("tried again by itself")
		}
		x, err := s.cloudflareDomainFor(ctx, now)
		if err != nil {
			t.Fatal(err)
		}
		broken = unreachedOrigin{"526"}
		if err := s.setDomainProxy(ctx, &x, true); err == nil || !strings.Contains(err.Error(), "526") || isOn(f, d.Hostname) {
			t.Errorf("by hand, and still wrong: on %v, %v", isOn(f, d.Hostname), err)
		}
		if st := stored(t, d); !st.Proxy || !st.ProxyHeld || !strings.Contains(st.ProxyTrouble, "526") {
			t.Errorf("the domain no longer says that its proxy is off: %+v", st)
		}
		broken = nil
		if err := s.setDomainProxy(ctx, &x, true); err != nil || !isOn(f, d.Hostname) {
			t.Errorf("by hand: on %v, %v", isOn(f, d.Hostname), err)
		}
		if st := stored(t, d); st.Proxy || st.ProxyHeld || st.ProxyTrouble != "" || st.ProxyTrial != nil {
			t.Errorf("stored %+v", st)
		}
	})

	// Nothing could be seen at once: public DNS shows it some minutes later.
	t.Run("on trial until it is seen to serve", func(t *testing.T) {
		defer func() { seen, broken = true, nil }()
		for host, works := range map[string]bool{"good.example.com": true, "bad.example.com": false} {
			seen, broken = false, nil
			f, d := setUp(t, host, true)
			now := checked(d, DNSLive)
			if !isOn(f, host) || now.Cloudflare.ProxyTrial == nil {
				t.Fatalf("%s: %+v", host, now.Cloudflare)
			}
			// The old address is still known: it says nothing about the proxy.
			if now = checked(now, DNSLive); now.Cloudflare.ProxyTrial == nil {
				t.Errorf("%s: the trial ended without a look", host)
			}
			state := DNSLive
			if !works {
				state, seen, broken = DNSProxied, true, unreachedOrigin{"525"}
			}
			now.DNS.Provider = "Cloudflare"
			now = checked(now, state)
			if st := stored(t, d); isOn(f, host) != works || st.ProxyTrial != nil || st.ProxyHeld == works || (st.ProxyTrouble == "") != works {
				t.Errorf("%s: on %v, %+v", host, isOn(f, host), st)
			}
		}
	})

	// The hour ends a trial that no reason was found against, and one that never led to Cloudflare.
	t.Run("a trial has an end", func(t *testing.T) {
		defer func() { seen, broken = true, nil }()
		for host, state := range map[string]string{"unclear.example.com": DNSProxied, "late.example.com": DNSProxied, "direct.example.com": DNSLive} {
			seen, broken = false, nil
			f, d := setUp(t, host, true)
			now := checked(d, DNSLive)
			if now = checked(now, state); now.Cloudflare.ProxyTrial == nil || !isOn(f, host) {
				t.Fatalf("%s: over before its time: %+v", host, now.Cloudflare)
			}
			before := time.Now().Add(-2 * proxyTrial)
			now.Cloudflare.ProxyTrial = &before
			if err := store.SaveDomainCloudflare(ctx, d.ID, now.Cloudflare); err != nil {
				t.Fatal(err)
			}
			off := host == "late.example.com"
			if off {
				seen, broken = true, errNoCertificate
			}
			checked(now, state)
			if st := stored(t, d); st.ProxyTrial != nil || isOn(f, host) == off || st.ProxyHeld != off || off && !strings.Contains(st.ProxyTrouble, "no certificate") {
				t.Errorf("%s: on %v, %+v", host, isOn(f, host), st)
			}
		}
	})

	t.Run("turned on in Cloudflare itself", func(t *testing.T) {
		defer func() { broken = nil }()
		broken = errWithoutHTTPS
		f, d := setUp(t, "there.example.com", true)
		now := checked(d, DNSLive)
		now.DNS.Provider = "Cloudflare"
		if now = checked(now, DNSLive); !now.Cloudflare.ProxyHeld {
			t.Error("public DNS was behind, and the proxy counts as on")
		}
		id := now.Cloudflare.Created[0].ID
		r := f.records[id]
		r.Proxied = true
		f.records[id] = r
		checked(now, DNSLive)
		if st := stored(t, d); st.Proxy || st.ProxyHeld || st.ProxyTrouble != "" || !st.Created[0].Proxied {
			t.Errorf("stored %+v", st)
		}
	})

	t.Run("not with certificates of its own", func(t *testing.T) {
		s.cfg.TLSMode = "internal"
		defer func() { s.cfg.TLSMode = "" }()
		f, d := setUp(t, "own.example.com", true)
		if now := checked(d, DNSLocal); isOn(f, d.Hostname) || !strings.Contains(now.Cloudflare.ProxyTrouble, "its own certificates") {
			t.Errorf("on %v, %+v", isOn(f, d.Hostname), now.Cloudflare)
		}
		if why := s.uselessBecause(d.Hostname, errWithoutHTTPS).Error(); strings.Contains(why, "strict") {
			t.Errorf("strict takes no certificate of its own: %s", why)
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
		if now := checked(d, DNSLive); isOn(f, d.Hostname) || now.Cloudflare.ProxyTrouble == "" || strings.Contains(now.Cloudflare.ProxyTrouble, "token") {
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
		now := time.Now()
		st.ProxyTrial = &now
		if err := store.SaveDomainCloudflare(ctx, waits.ID, &st); err != nil {
			t.Fatal(err)
		}
		if !due(waits) {
			t.Error("one on trial waits ten minutes")
		}
	})
}
