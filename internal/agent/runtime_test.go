package agent

import (
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

func TestSharesVolume(t *testing.T) {
	old := container.Summary{Mounts: []container.MountPoint{{Type: mount.TypeVolume, Name: "servera-vol-1"}}}
	if !sharesVolume(old, protocol.Workload{Mounts: []protocol.Mount{{Volume: "servera-vol-1", Path: "/data"}}}) {
		t.Fatal("the same volume is shared")
	}
	if sharesVolume(old, protocol.Workload{Mounts: []protocol.Mount{{Volume: "servera-vol-2", Path: "/data"}}}) {
		t.Fatal("another volume is not shared")
	}
	if sharesVolume(old, protocol.Workload{}) {
		t.Fatal("a workload without volumes shares nothing")
	}
}

func TestAddressRules(t *testing.T) {
	none := addressRules(nil)
	if strings.Contains(none, "-j DNAT") || !strings.Contains(none, "MASQUERADE") {
		t.Fatalf("without targets nothing is forwarded (the holder refuses): %s", none)
	}
	three := addressRules([]string{"10.0.0.2", "10.0.0.3", "10.0.0.4"})
	for _, want := range []string{
		"-A SERVERA-ADDR -i eth0 -p tcp -m statistic --mode random --probability 0.333333 -j DNAT --to-destination 10.0.0.2\n",
		"-A SERVERA-ADDR -i eth0 -p tcp -m statistic --mode random --probability 0.500000 -j DNAT --to-destination 10.0.0.3\n",
		"-A SERVERA-ADDR -i eth0 -p tcp -j DNAT --to-destination 10.0.0.4\n",
		"-A SERVERA-ADDR -i eth0 -p udp -j DNAT --to-destination 10.0.0.4\n",
		"COMMIT\n",
	} {
		if !strings.Contains(three, want) {
			t.Fatalf("missing %q in\n%s", want, three)
		}
	}
}
