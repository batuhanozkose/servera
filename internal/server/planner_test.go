package server

import (
	"testing"

	"github.com/tayfunerbilen/servera/internal/ids"
	"github.com/tayfunerbilen/servera/internal/protocol"
)

// Names derived from ids must stay unique for ids created in the same millisecond.
func TestNamesAreUniqueForCloseIDs(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 10000; i++ {
		id := ids.New()
		for _, n := range []string{workloadName("postgres", id, 0), networkName(id)} {
			if seen[n] {
				t.Fatalf("duplicate name %s", n)
			}
			seen[n] = true
		}
	}
	if n := workloadName("a-very-long-service-name-that-goes-on", ids.New(), 9); len(n) > 63 {
		t.Fatalf("container name too long: %d", len(n))
	}
}

func TestHashIgnoresHealthSettings(t *testing.T) {
	w := protocol.Workload{Name: "a", Image: "img", Env: map[string]string{"A": "1"}, Port: 80}
	h1 := hashWorkload(w)
	w.WaitForPort = true
	w.Healthcheck = &protocol.Healthcheck{Path: "/health", Timeout: 60}
	if hashWorkload(w) != h1 {
		t.Fatal("health settings must not change the workload hash")
	}
	w.Env["A"] = "2"
	if hashWorkload(w) == h1 {
		t.Fatal("env changes must change the workload hash")
	}
}
