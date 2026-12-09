package agent

import (
	"testing"
	"time"

	"github.com/moby/moby/api/types/image"
)

func TestRemovableImages(t *testing.T) {
	now := time.Now()
	old, recent := now.Add(-48*time.Hour).Unix(), now.Add(-10*time.Minute).Unix()
	const svc = "01a25b90-0770-7a79-b12d-ef2c494ba697"
	tag := func(dep string) string { return "servera/" + svc + ":" + dep }
	images := []image.Summary{
		{RepoTags: []string{tag("01a25b90-10d2-7309-b717-0330d6a1c556")}, Created: old, Size: 100},    // kept by the control plane
		{RepoTags: []string{tag("01a25b90-10d2-7309-b717-0330d6a1c557")}, Created: old, Size: 200},    // removable
		{RepoTags: []string{tag("01a25b90-10d2-7309-b717-0330d6a1c558")}, Created: recent, Size: 300}, // too young
		{RepoTags: []string{"servera/postgres:18-dev"}, Created: old},                                 // not built by Servera
		{RepoTags: []string{"servera/agent:dev", "postgres:18"}, Created: old},                        // neither
	}
	keep := map[string]bool{tag("01a25b90-10d2-7309-b717-0330d6a1c556"): true}
	got, kept := removableImages(images, keep, time.Hour, now)
	if len(got) != 1 || got[0].tag != tag("01a25b90-10d2-7309-b717-0330d6a1c557") || got[0].size != 200 {
		t.Fatalf("removable = %+v", got)
	}
	if kept != 2 {
		t.Errorf("kept = %d, want 2 (the kept one and the young one)", kept)
	}
}
