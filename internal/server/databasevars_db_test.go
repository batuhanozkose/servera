package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

// A variable that a shell or a program loader takes code from is a command in the database's container.
func TestDatabaseLoaderVariablesAreAnAdmins(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	owner, ws, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused")
	must(err)
	invite, err := store.CreateInvite(ctx, ws.ID, "member@example.com", "member", owner.ID, hashToken("member@example.com"), nil)
	must(err)
	member, err := store.CreateInvitedUser(ctx, invite, "member", "unused")
	must(err)
	p, env, err := store.CreateProject(ctx, ws.ID, "Shop", "")
	must(err)
	db, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: "db", Kind: "database", Template: "postgres"})
	must(err)
	staging, err := store.CreateEnvironment(ctx, p.ID, "staging", &env.ID)
	must(err)
	mux := (&Server{store: store}).routes()
	bearer := func(id uuid.UUID) string {
		token, hash := newToken(tokenPrefix)
		_, err := store.CreateAPIToken(ctx, id, "test", hash, token[:8])
		must(err)
		return token
	}
	m, o := bearer(member.ID), bearer(owner.ID)
	call := func(token, method, path, body string) int {
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path, bytes.NewReader([]byte(body)))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	vars := "/services/" + db.ID.String() + "/variables?environment="
	if c := call(m, http.MethodPatch, vars+env.ID.String(), `{"set":{"BASH_ENV":"$(id)"}}`); c != http.StatusForbidden {
		t.Errorf("a member set BASH_ENV on a database: %d", c)
	}
	if c := call(m, http.MethodPatch, vars+env.ID.String(), `{"set":{"TZ":"UTC"}}`); c != http.StatusNoContent {
		t.Errorf("ordinary: %d", c)
	}
	if c := call(o, http.MethodPatch, vars+staging.ID.String(), `{"set":{"LD_PRELOAD":"/x"}}`); c != http.StatusNoContent {
		t.Errorf("owner: %d", c)
	}
	if c := call(m, http.MethodPost, "/projects/"+p.ID.String()+"/environments/sync", `{"from":"`+staging.ID.String()+`","to":"`+env.ID.String()+`","services":[{"serviceId":"`+db.ID.String()+`","keys":["LD_PRELOAD"]}]}`); c != http.StatusForbidden {
		t.Errorf("a member synced it: %d", c)
	}
}
