package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/protocol"
)

// Of the images from registries, a server keeps those of what runs and of a service's last three live
// deployments, and for a few days what was used; a private registry is asked with the account of a workspace
// that ran the image on that server.
func TestUnusedFetchedImages(t *testing.T) {
	f := newKeptFixture(t)
	ctx := t.Context()
	node := *f.deployment.NodeID
	digest := func(n string) string { return "sha256:" + strings.Repeat(n, 64) }
	ref := func(n string) string { return "ghcr.io/acme/app:" + n + "@" + digest(n) }
	// It has run 1 to 5, a day apart, each until the next came; 6 failed long ago, 0 is running now.
	f.exec(t, `UPDATE deployments SET image=$2 WHERE id=$1`, f.deployment.ID, ref("0"))
	add := func(n, status string, live, ended time.Duration) {
		f.exec(t, `INSERT INTO deployments (id, service_id, environment_id, node_id, status, trigger, config, source, image, created_at, live_at, finished_at)
			SELECT $2, service_id, environment_id, node_id, $3, trigger, config, source, $4, now() - $5::interval, CASE WHEN $3 = 'removed' THEN now() - $5::interval END, now() - $6::interval
			FROM deployments WHERE id=$1`, f.deployment.ID, ids.New(), status, ref(n), live, ended)
	}
	day := 24 * time.Hour
	for i, n := range []string{"1", "2", "3", "4", "5"} {
		add(n, "removed", time.Duration(4+i)*day, time.Duration(3+i)*day+time.Hour)
	}
	add("6", "failed", 30*day, 30*day)
	add("7", "failed", 2*day, 2*day)

	kept := func(wait time.Duration) []string {
		t.Helper()
		req, err := f.s.imageGCRequest(ctx, node, wait)
		if err != nil {
			t.Fatal(err)
		}
		if len(req.Fetched.Known) != 8 || len(req.Keep) != 0 {
			t.Errorf("known %v, built to keep %v", req.Fetched.Known, req.Keep)
		}
		var got []string
		for _, img := range req.Fetched.Keep {
			name, _ := splitImage(img)
			got = append(got, strings.TrimPrefix(name, "ghcr.io/acme/app:"))
		}
		slices.Sort(got)
		return got
	}
	if got := kept(0); !slices.Equal(got, []string{"0", "1", "2"}) {
		t.Errorf("Free Up Space keeps %v", got)
	}
	if got := kept(fetchedImageAge); !slices.Equal(got, []string{"0", "1", "2", "7"}) {
		t.Errorf("the six-hourly run keeps %v", got)
	}

	// What a server never ran itself is not known there: it may be a person's.
	if req, err := f.s.imageGCRequest(ctx, uuid.New(), 0); err != nil || len(req.Fetched.Known) != 0 || len(req.Fetched.Keep) != 3 {
		t.Errorf("on another server %+v, %v", req.Fetched, err)
	}
	// An image of Servera's own built from source is in no registry: it stays with its service.
	f.exec(t, `UPDATE deployments SET image='servera/postgres:17-a1b2' WHERE image=$1`, ref("6"))
	req, err := f.s.imageGCRequest(ctx, node, 0)
	if err != nil || !slices.Contains(req.Fetched.Keep, "servera/postgres:17-a1b2") {
		t.Errorf("built from source: %v, %v", req.Fetched.Keep, err)
	}

	if _, err := f.store.SaveRegistryCredential(ctx, RegistryCredential{workspaceID: workspaceOf(t, f), Registry: "ghcr.io/acme", Username: "bot", secret: "x"}); err != nil {
		t.Fatal(err)
	}
	ask := "ghcr.io/acme/app@" + digest("5")
	for on, want := range map[uuid.UUID]int{node: 1, uuid.New(): 0} {
		if auth, err := f.s.imageAuths(ctx, on, []string{ask, "ghcr.io/other/app@" + digest("e")}); err != nil || len(auth) != want || want == 1 && auth[ask] == "" {
			t.Errorf("accounts for %s: %d %v", on, len(auth), err)
		}
	}

	// A server gets an account only for the image it was given it for, whatever it asks about.
	if auth, err := f.s.imageAuths(ctx, node, []string{"ghcr.io/acme/secret@" + digest("5")}); err != nil || len(auth) != 0 {
		t.Errorf("accounts for another image: %d %v", len(auth), err)
	}

	// The server is asked what would go before it is told to, and with the account.
	var asked []protocol.ImageGCRequest
	fakeAgent(t, f.s, node, func(kind string, payload json.RawMessage) (any, error) {
		var req protocol.ImageGCRequest
		_ = json.Unmarshal(payload, &req)
		asked = append(asked, req)
		return protocol.ImageGCResult{Removed: []string{}, Bytes: 7 << 30, Ask: []string{ask}}, nil
	})
	f.s.hub.mu.Lock()
	ac := f.s.hub.agents[node]
	ac.features = append(ac.features, protocol.FeatureImageGC)
	f.s.hub.mu.Unlock()
	if f.s.freeableOn(node) != nil {
		t.Error("an agent that cannot say has a figure")
	}
	if f.s.collectImages(ctx, 0); len(asked) != 1 || asked[0].Fetched != nil || asked[0].DryRun {
		t.Errorf("an older agent was asked %+v", asked)
	}
	f.s.hub.mu.Lock()
	ac.features = append(ac.features, protocol.FeatureUnusedImages)
	f.s.hub.mu.Unlock()
	asked = nil
	out := f.s.collectImages(ctx, 0)
	if len(out) != 1 || out[0].Error != "" || len(asked) != 2 || !asked[0].DryRun || len(asked[0].Fetched.Auth) != 0 || asked[1].DryRun || asked[1].Fetched.Auth[ask] == "" {
		t.Errorf("outcome %+v, asked %+v", out, asked)
	}
	if v := f.s.freeableOn(node); v == nil || *v != 0 {
		t.Errorf("freeable before the server said it: %v", v)
	}
	// It was asked and could not say: the button stands without a figure.
	f.s.freeable.Store(node, &freeableNow{failed: true, asked: time.Now()})
	if v := f.s.freeableOn(node); v != nil {
		t.Errorf("freeable after a failure: %d", *v)
	}
	f.s.freeable.Store(node, &freeableNow{failed: true, known: true, bytes: 1 << 30, asked: time.Now()})
	if v := f.s.freeableOn(node); v == nil || *v != 1<<30 {
		t.Errorf("its last word after a failure: %v", v)
	}
	f.s.freeable.Delete(node)
	for i := 0; *f.s.freeableOn(node) != 7<<30; i++ {
		if i == 100 {
			t.Fatal("what the server could free never came")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// A deleted service that can be put back keeps its images; one that cannot has none.
	if err := f.store.SoftDeleteService(ctx, f.service.ID, f.drop(deletedService, f.service.ID, f.service.Name)); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE deployments SET status='removed', finished_at=now() WHERE service_id=$1 AND status='active'`, f.service.ID)
	left := func() int {
		t.Helper()
		req, err := f.s.imageGCRequest(ctx, node, 0)
		if err != nil {
			t.Fatal(err)
		}
		return len(req.Fetched.Keep)
	}
	if n := left(); n != 4 {
		t.Errorf("%d images kept for putting it back", n)
	}
	f.exec(t, `UPDATE deletions SET gone_at=now()`)
	if n := left(); n != 0 {
		t.Errorf("%d images kept of what is gone", n)
	}

	// The button frees its volume too, and says so.
	f.exec(t, `UPDATE volumes SET used_bytes=$2, node_id=$3, deleted_at=now() - interval '30 days' WHERE service_id=$1`, f.service.ID, int64(3<<30), node)
	f.s.freeable.Delete(node)
	for i := 0; *f.s.freeableOn(node) != 10<<30; i++ {
		if i == 100 {
			t.Fatalf("with the volume %d can be freed", *f.s.freeableOn(node))
		}
		time.Sleep(20 * time.Millisecond)
	}
}
