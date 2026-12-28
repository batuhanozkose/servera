package agent

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/protocol"
)

// Against a real Docker, with images it pulls: what is unused goes, and what a container has, what was just
// asked for, and what no registry gives again stays. Runs where SERVERA_TEST_DOCKER is set, on a Docker
// that is there for tests.
func TestUnusedImagesOnDocker(t *testing.T) {
	if os.Getenv("SERVERA_TEST_DOCKER") == "" {
		t.Skip("SERVERA_TEST_DOCKER is not set")
	}
	docker, err := client.New(client.FromEnv)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	r := NewRuntime(docker, slog.New(slog.DiscardHandler), nil)
	r.agentImage = "servera/agent:dev" // whatever of Servera this Docker has is left alone
	here := func(ref string) bool { _, err := docker.ImageInspect(ctx, ref); return err == nil }
	pull := func(ref string) string {
		t.Helper()
		res, err := docker.ImagePull(ctx, ref, client.ImagePullOptions{})
		if err == nil {
			err = res.Wait(ctx)
		}
		if err != nil {
			t.Fatal(err)
		}
		img, err := docker.ImageInspect(ctx, ref)
		if err != nil || len(img.RepoDigests) == 0 {
			t.Fatalf("%s: %v %v", ref, img.RepoDigests, err)
		}
		_, digest, _ := strings.Cut(img.RepoDigests[0], "@")
		return digest
	}
	const unused, run, asked, own, others = "hello-world:linux", "busybox:1.36.1", "busybox:1.35.0", "trial.test/made-here:1", "alpine:3.19"
	digests := []string{pull(unused), pull(run), pull(asked)}
	pull(others)
	byDigest := "hello-world@" + digests[0]
	// Made here: the same as any other image to Docker, but no registry has it.
	c, err := docker.ContainerCreate(ctx, client.ContainerCreateOptions{Config: &container.Config{Image: run, Cmd: []string{"touch", "/x"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = docker.ContainerRemove(ctx, c.ID, client.ContainerRemoveOptions{Force: true})
		for _, ref := range []string{unused, run, asked, own, others} {
			_, _ = docker.ImageRemove(ctx, ref, client.ImageRemoveOptions{})
		}
	})
	made, err := docker.ContainerCommit(ctx, c.ID, client.ContainerCommitOptions{Reference: own})
	if err != nil {
		t.Fatal(err)
	}
	digests = append(digests, made.ID)
	r.images.want(ctx, asked)

	req := protocol.ImageGCRequest{DryRun: true, Fetched: &protocol.FetchedImages{Known: digests}}
	res, err := r.ImageGC(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	ask := strings.Join(res.Ask, " ")
	if !strings.Contains(ask, byDigest) || strings.Contains(ask, digests[1]) || strings.Contains(ask, digests[2]) || strings.Contains(ask, "alpine") || len(res.Removed) > 0 || res.Bytes <= 0 || !here(unused) {
		t.Fatalf("a dry run says %+v", res)
	}
	t.Logf("would go: %s, %d bytes", ask, res.Bytes)
	req.DryRun = false
	if res, err = r.ImageGC(ctx, req); err != nil {
		t.Fatal(err)
	}
	t.Logf("went: %+v", res)
	if here(unused) || here(byDigest) || res.Bytes <= 0 {
		t.Error("the unused image is still here")
	}
	for _, ref := range []string{run, asked, own, others} {
		if !here(ref) {
			t.Errorf("%s went", ref)
		}
	}
	// Fetched again when something needs it, and not offered again what its registry did not give.
	if err := r.ensureImage(ctx, unused); err != nil || !here(unused) {
		t.Errorf("fetched again: %v", err)
	}
	req.DryRun = true
	if res, _ := r.ImageGC(ctx, req); strings.Contains(strings.Join(res.Ask, " "), "made-here") {
		t.Errorf("still offered: %v", res.Ask)
	}
}
