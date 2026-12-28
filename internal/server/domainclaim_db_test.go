package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A name under a wildcard of another workspace is not a member's to take: visitors of the wildcard's
// service, with their cookies, would reach the member's. Nor is the apps domain itself.
func TestDomainsOfOthers(t *testing.T) {
	f := newAskFixture(t)
	ctx := t.Context()
	f.s.cfg.BaseDomain, f.s.cfg.DNSResolvers = "apps.example.net", []string{"127.0.0.1:9"}
	wild, err := f.store.CreateDomain(ctx, f.web.ID, f.env.ID, "*.corp.example.com", "custom", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.SetDomainProtected(ctx, wild.ID, true); err != nil {
		t.Fatal(err)
	}
	// Another workspace, with a member who is not in the first.
	other := f.person(t, "other@example.com", "")
	ws, err := f.store.CreateWorkspace(ctx, other, "Other")
	if err != nil {
		t.Fatal(err)
	}
	p, env, err := f.store.CreateProject(ctx, ws.ID, "Theirs", "")
	if err != nil {
		t.Fatal(err)
	}
	sv, err := f.store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "theirs", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	theirs := "/services/" + sv.ID.String() + "/domains?environment=" + env.ID.String()
	ours := "/services/" + f.web.ID.String() + "/domains?environment=" + f.env.ID.String()
	colleague := f.signIn(t, f.person(t, "colleague@example.com", "member"))
	outsider := f.signIn(t, other)
	host := "admin.corp.example.com"

	// What a cookie of the wildcard's visitor is worth once the name is given up again.
	s := f.s
	access := s.sealEdgeToken(edgeToken{Kind: "access", Host: host, User: f.owner.ID, Session: hashToken(f.session), Expiry: time.Now().Add(edgeAccessTTL).Unix()})
	check := func() int {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/edge/check", nil)
		req.Header.Set("X-Servera-Host", host)
		req.Header.Set("X-Servera-Uri", "/")
		req.AddCookie(&http.Cookie{Name: edgeCookie, Value: access})
		w := httptest.NewRecorder()
		s.edgeCheck(w, req)
		return w.Code
	}
	if a := f.call(t, outsider, http.MethodPost, theirs, `{"hostname":"`+host+`"}`); a.code != http.StatusConflict {
		t.Errorf("a name under another workspace's wildcard: %d %s", a.code, a.body)
		var d struct{ ID uuid.UUID }
		_ = json.Unmarshal([]byte(a.body), &d)
		del := f.call(t, outsider, http.MethodDelete, "/domains/"+d.ID.String(), "")
		t.Logf("given up: %d; the cookie then opens the protected service: %d", del.code, check())
	}
	for _, h := range []string{"apps.example.net", "x.apps.example.net", "*.apps.example.net"} {
		if a := f.call(t, outsider, http.MethodPost, theirs, `{"hostname":"`+h+`"}`); a.code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", h, a.code, a.body)
		}
	}
	// Two labels down is not the wildcard's; nor is the name above it.
	for _, h := range []string{"a.b.corp.example.com", "corp.example.com"} {
		if a := f.call(t, outsider, http.MethodPost, theirs, `{"hostname":"`+h+`"}`); a.code != http.StatusCreated {
			t.Errorf("%s: %d %s", h, a.code, a.body)
		}
	}
	// The wildcard's own workspace, and the administrator, may.
	if a := f.call(t, colleague, http.MethodPost, ours, `{"hostname":"blog.corp.example.com"}`); a.code != http.StatusCreated {
		t.Errorf("a colleague: %d %s", a.code, a.body)
	}
	f.exec(t, `UPDATE users SET admin=true WHERE id=$1`, other)
	for _, h := range []string{host, "apps.example.net"} {
		if a := f.call(t, outsider, http.MethodPost, theirs, `{"hostname":"`+h+`"}`); a.code != http.StatusCreated {
			t.Errorf("the administrator, %s: %d %s", h, a.code, a.body)
		}
	}
}
