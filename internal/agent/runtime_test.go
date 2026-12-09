package agent

import (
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
