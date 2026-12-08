package agent

import (
	"strings"
	"testing"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// Packets Docker DNATs to a published port (the edge's 80/443) must reach Docker's own rules:
// servera-system's subnet (10.200.1.0/24) lies inside the container range, and a drop of that range
// before them closed every real server's edge to the internet. The mesh interface stays filtered.
func TestMeshRulesLetPublishedPortsThrough(t *testing.T) {
	rules := meshFilterRules(protocol.Mesh{})
	index := func(want string) int {
		for i, r := range rules {
			if strings.Join(r, " ") == want {
				return i
			}
		}
		t.Fatalf("rule %q missing from %v", want, rules)
		return -1
	}
	dnat := index("-m conntrack --ctstate DNAT -j RETURN")
	meshDrop := index("-i " + MeshInterface + " -j DROP")
	rangeDrop := index("-d " + ContainerRange + " ! -i br-+ -j DROP")
	if !(meshDrop < dnat && dnat < rangeDrop) {
		t.Fatalf("order: mesh drop %d, published ports %d, container range drop %d", meshDrop, dnat, rangeDrop)
	}
}
