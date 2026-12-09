package server

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// Turning a database's standby on or off changes its restart policy in place: the planner hashes the
// service's own policy and applies supervision after, so the container's hash never changes for it.
func TestSupervisionKeepsTheHash(t *testing.T) {
	db, env := uuid.New(), uuid.New()
	for _, policy := range []string{"always", "on-failure"} {
		w := protocol.Workload{Name: "srv-postgres-x-0", Image: "postgres:18", Restart: policy}
		w.ConfigHash = hashWorkload(w)
		without := w.ConfigHash
		w.Restart = restartFor(w.Restart, Service{ID: db}, env, map[[2]uuid.UUID]bool{{db, env}: true})
		if w.Restart != "supervised" || w.ConfigHash != without {
			t.Fatalf("%s: restart %q, hash changed %v", policy, w.Restart, w.ConfigHash != without)
		}
	}
}

func TestRestartFor(t *testing.T) {
	db, env := uuid.New(), uuid.New()
	primaries := map[[2]uuid.UUID]bool{{db, env}: true}
	if got := restartFor("on-failure", Service{ID: db}, env, primaries); got != "supervised" {
		t.Errorf("a database with a standby: %q", got)
	}
	if got := restartFor("on-failure", Service{ID: db}, uuid.New(), primaries); got != "on-failure" {
		t.Errorf("the same database in another environment, without a standby: %q", got)
	}
	if got := restartFor("on-failure", Service{ID: uuid.New(), StandbyOf: &db}, env, primaries); got != "supervised" {
		t.Errorf("a standby: %q", got)
	}
	if got := restartFor("always", Service{ID: uuid.New()}, env, primaries); got != "always" {
		t.Errorf("any other service keeps its policy: %q", got)
	}
}

// The standby's preparation is a shell script built in Go: it must parse, and keep its guards.
func TestStandbyPrepareParses(t *testing.T) {
	script := standbyPrepare() + "exec true"
	out, err := exec.Command("sh", "-n", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("sh -n: %v: %s\n%s", err, out, script)
	}
	for _, want := range []string{`mv "$tmp" "$PGDATA"`, "standby.signal", "refusing to start a second primary", "pg_isready"} {
		if !strings.Contains(script, want) {
			t.Errorf("the script lost %q", want)
		}
	}
}
