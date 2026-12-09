package agent

import (
	"testing"
	"time"

	"github.com/moby/moby/api/types/network"
)

func TestPrunableNetwork(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	old := now.Add(-time.Hour)
	system := []string{"servera-edge", "servera-agent"}
	net := func(name string, created time.Time, members ...string) network.Inspect {
		n := network.Inspect{Network: network.Network{Name: name, Created: created}, Containers: map[string]network.EndpointResource{}}
		for i, m := range members {
			n.Containers[string(rune('a'+i))] = network.EndpointResource{Name: m}
		}
		return n
	}
	want := map[string]bool{"servera-env-live": true}
	cases := []struct {
		name string
		n    network.Inspect
		ok   bool
	}{
		{"gone, only system containers", net("servera-env-gone", old, "servera-edge", "servera-agent"), true},
		{"gone, empty", net("servera-env-gone", old), true},
		{"desired", net("servera-env-live", old), false},
		{"too new: a one-off may have made it", net("servera-env-gone", now.Add(-time.Minute)), false},
		{"unknown age", net("servera-env-gone", time.Time{}), false},
		{"a workload is still attached", net("servera-env-gone", old, "servera-edge", "srv-web-x-0"), false},
		{"not an environment network", net("servera-mesh", old), false},
	}
	for _, c := range cases {
		if got := prunableNetwork(c.n, want, system, now, DefaultNetworkGrace); got != c.ok {
			t.Errorf("%s: got %v, want %v", c.name, got, c.ok)
		}
	}
}
