package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeCloudflareAPI answers GET /domains/d1/cloudflare with plan and counts the applies.
func fakeCloudflareAPI(t *testing.T, plan string, status int, applied *int) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/domains/d1/cloudflare" {
			http.NotFound(w, r)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"forbidden"}`))
			return
		}
		if r.Method == http.MethodPost {
			var in struct{ Hash string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Hash != "h1" {
				w.WriteHeader(http.StatusConflict)
				return
			}
			*applied++
			_, _ = w.Write([]byte(`{"id":"d1"}`))
			return
		}
		_, _ = w.Write([]byte(plan))
	}))
	t.Cleanup(srv.Close)
	return &Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}
}

func TestSetUpDomainDNS(t *testing.T) {
	const adds = `{"zone":"example.com","hash":"h1","changes":[{"action":"create","after":{"type":"CNAME","content":"web.example.net"}}]}`
	const replaces = `{"zone":"example.com","hash":"h1","changes":[{"action":"update","before":{"type":"CNAME","content":"x.up.railway.app"},"after":{"type":"CNAME","content":"web.example.net"}}]}`
	const done = `{"zone":"example.com","hash":"h1","done":true,"changes":[{"action":"keep"}]}`
	for _, c := range []struct {
		name, plan  string
		status      int
		replace     bool
		wantStatus  string
		wantApplies int
	}{
		{"a new name is set up at once", adds, 0, false, "set-up", 1},
		{"records in use wait for the person", replaces, 0, false, "needs-confirmation", 0},
		{"records in use change when asked", replaces, 0, true, "set-up", 1},
		{"records that point here are left", done, 0, false, "already", 0},
		{"a token that may not is told why", "", http.StatusForbidden, false, "manual", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			applied := 0
			cl := fakeCloudflareAPI(t, c.plan, c.status, &applied)
			got := setUpDomainDNS(context.Background(), cl, "d1", c.replace)
			if got.Status != c.wantStatus || applied != c.wantApplies {
				t.Fatalf("status %q, applied %d times; want %q, %d (%s)", got.Status, applied, c.wantStatus, c.wantApplies, got.Detail)
			}
			if c.status == http.StatusForbidden && !strings.Contains(got.Detail, "owner") {
				t.Errorf("detail does not say who can: %q", got.Detail)
			}
		})
	}
}
