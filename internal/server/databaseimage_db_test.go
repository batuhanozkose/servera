package server

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
)

// A deployment of a database that ran another image is an admin's to repeat: it is the image update undone.
func TestMemberCannotPutBackADatabaseImage(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	f := newDeletionFixture(t, store, StatusRemoved)
	invite, err := store.CreateInvite(ctx, f.project.WorkspaceID, "member@example.com", "member", f.owner.ID, hashToken("m"), nil)
	if err != nil {
		t.Fatal(err)
	}
	member, err := store.CreateInvitedUser(ctx, invite, "member", "x")
	if err != nil {
		t.Fatal(err)
	}
	env := f.deployment.EnvironmentID
	srv := &Server{store: store, log: slog.New(slog.DiscardHandler)}
	srv.hub, srv.deployer = newHub(srv), newDeployer(srv)
	mux := srv.routes()
	made := func(tag, digest string) uuid.UUID {
		t.Helper()
		cfg := model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage, Image: tag}}
		if err := store.UpdateInstanceConfig(ctx, f.service.ID, env, cfg); err != nil {
			t.Fatal(err)
		}
		d := Deployment{ServiceID: f.service.ID, EnvironmentID: env, Trigger: "manual", Config: cfg}
		if err := store.CreateDeployment(ctx, &d); err != nil {
			t.Fatal(err)
		}
		if err := store.SetDeploymentBuilt(ctx, d.ID, tag+"@sha256:"+strings.Repeat(digest, 64), DeploymentSource{Image: tag, Digest: "sha256:" + strings.Repeat(digest, 64)}); err != nil {
			t.Fatal(err)
		}
		if err := store.ActivateDeployment(ctx, d); err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	ask := func(u uuid.UUID, d uuid.UUID, q string) int {
		t.Helper()
		token, hash := newToken(tokenPrefix)
		if _, err := store.CreateAPIToken(ctx, u, "t", hash, token[:8]); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/deployments/"+d.String()+"/redeploy"+q, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	tag, digest, now := made("postgres:17.1", "a"), made("postgres:17", "b"), made("postgres:17", "c")
	for name, d := range map[string]uuid.UUID{"tag": tag, "digest": digest} {
		for _, q := range []string{"", "?rollback=true", "?unchecked=true"} {
			if code := ask(member.ID, d, q); code != http.StatusForbidden && !(q == "?unchecked=true" && code == http.StatusConflict) {
				t.Errorf("member, another %s %q: %d", name, q, code)
			}
		}
	}
	if code := ask(member.ID, now, ""); code != http.StatusCreated {
		t.Errorf("member, the image it runs: %d", code)
	}
	// One that failed before its image was known runs what is saved, as Deploy would: with a digest in the
	// settings, or with a tag that an admin has just chosen. What is no longer saved stays an admin's.
	failed := func(image string) uuid.UUID {
		t.Helper()
		cfg := model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage, Image: image}}
		if err := store.UpdateInstanceConfig(ctx, f.service.ID, env, cfg); err != nil {
			t.Fatal(err)
		}
		d := Deployment{ServiceID: f.service.ID, EnvironmentID: env, Trigger: "manual", Config: cfg}
		if err := store.CreateDeployment(ctx, &d); err != nil {
			t.Fatal(err)
		}
		if err := store.SetDeploymentStatus(ctx, d.ID, StatusFailed, "pull"); err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	pinned := failed("postgres:17@sha256:" + strings.Repeat("c", 64))
	if code := ask(member.ID, pinned, ""); code != http.StatusCreated {
		t.Errorf("member, a failed one with a digest: %d", code)
	}
	if code := ask(member.ID, failed("postgres:17.5"), ""); code != http.StatusCreated {
		t.Errorf("member, a failed one with a new tag: %d", code)
	}
	if code := ask(member.ID, pinned, ""); code != http.StatusForbidden {
		t.Errorf("member, a failed one of other settings: %d", code)
	}
	// Stopped, it is started again the same way.
	if _, err := store.db.Exec(ctx, `UPDATE deployments SET status='removed' WHERE service_id=$1`, f.service.ID); err != nil {
		t.Fatal(err)
	}
	if code := ask(member.ID, now, ""); code != http.StatusCreated {
		t.Errorf("member, stopped: %d", code)
	}
	if code := ask(f.owner.ID, digest, ""); code != http.StatusCreated {
		t.Errorf("owner: %d", code)
	}
}
