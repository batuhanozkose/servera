package agent

import (
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/image"

	"github.com/servera-build/servera/internal/protocol"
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

func TestUnusedImages(t *testing.T) {
	d := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	const ours = "ghcr.io/servera-build/servera"
	img := func(created int64, id string, refs ...string) image.Summary {
		im := image.Summary{ID: id, Created: created, Size: 100, SharedSize: 40}
		for _, r := range refs {
			if strings.Contains(r, "@") {
				im.RepoDigests = append(im.RepoDigests, r)
			} else {
				im.RepoTags = append(im.RepoTags, r)
			}
		}
		return im
	}
	images := []image.Summary{
		img(1, d("1"), "mysql:8.4", "mysql@"+d("1")),                                                        // fetched, unused
		img(1, d("2"), "ghost:6", "ghost@"+d("2")),                                                          // still needed, by its digest
		img(1, d("3"), "redis:8", "redis@"+d("3")),                                                          // still needed, by its tag
		img(1, d("4"), "wordpress@"+d("4")),                                                                 // a container has it
		img(1, d("5"), "caddy:2", "caddy@"+d("5")),                                                          // not from Servera
		img(1, d("6"), "mariadb:11", "mine/mariadb:11", "mariadb@"+d("6")),                                  // somebody gave it a name
		img(1, d("7"), "servera/01a25b90-0770-7a79-b12d-ef2c494ba697:01a25b90-10d2-7309-b717-0330d6a1c556"), // a build
		img(1, d("8"), "<none>:<none>", "<none>@<none>"),

		img(50, d("a"), ours+"-agent@"+d("a")), // newer than what runs: about to be installed
		img(40, d("b"), ours+"-agent@"+d("b")), // runs
		img(30, d("c"), ours+"-agent@"+d("c")), // the one before
		img(20, d("d"), ours+"-agent@"+d("d")),
		img(10, d("e"), ours+"-agent:v0.1.0", ours+"-agent@"+d("e")), // an address holder of a volume has it
		img(5, d("f"), ours+"-agent@"+d("f")),
		img(30, d("10")[:71], ours+"-server@"+d("9")), // none runs here: the newest two stay
		img(20, d("20")[:71], ours+"-server@"+d("0")),
		img(10, d("30")[:71], ours+"-server@sha256:"+strings.Repeat("ab", 32)),
		img(9, "sha256:x", "servera/agent:f5fe579", "servera/agent@sha256:"+strings.Repeat("cd", 32)),
		img(8, "sha256:y", "servera/agent:55876d9", "servera/agent@sha256:"+strings.Repeat("ce", 32)),
		img(7, "sha256:z", "servera/agent:915bbd2", "servera/agent@sha256:"+strings.Repeat("cf", 32)),
		img(3, "sha256:p3", ours+"-postgres@sha256:"+strings.Repeat("a3", 32)),
		img(2, "sha256:p2", ours+"-postgres@sha256:"+strings.Repeat("a2", 32)),
		img(1, "sha256:p1", ours+"-postgres@sha256:"+strings.Repeat("a1", 32)),
	}
	used := map[string]bool{d("4"): true, d("b"): true, d("e"): true, "sha256:p3": true}
	f := &protocol.FetchedImages{Known: []string{d("1"), d("2"), d("3"), d("4"), d("6")}, Keep: []string{"ghost:6@" + d("2"), "docker.io/library/redis:8"}}

	names := func(agent string) map[string]string {
		out := map[string]string{}
		for _, u := range unusedImages(images, used, f, agent) {
			out[u.refs[0]] = u.ask
			if u.size != 60 {
				t.Errorf("%s frees %d, want what no other image has too", u.refs[0], u.size)
			}
		}
		return out
	}
	old := ours + "-postgres@sha256:" + strings.Repeat("a1", 32)
	want := map[string]string{
		"mysql:8.4":               "mysql@" + d("1"),
		ours + "-agent@" + d("d"): ours + "-agent@" + d("d"),
		ours + "-agent@" + d("f"): ours + "-agent@" + d("f"),
		ours + "-server@sha256:" + strings.Repeat("ab", 32): ours + "-server@sha256:" + strings.Repeat("ab", 32),
		"servera/agent:915bbd2":                             "", // in no registry
		old:                                                 old,
	}
	if got := names(ours + "-agent@" + d("b")); !maps.Equal(got, want) {
		t.Errorf("unused = %v\nwant %v", got, want)
	}
	// Built from source: Servera's own images are somebody's work, and in no registry.
	if got := names("servera/agent:dev"); !maps.Equal(got, map[string]string{"mysql:8.4": "mysql@" + d("1")}) {
		t.Errorf("unused on an installation from source = %v", got)
	}
}

// What was asked for a moment ago stays, whichever way it was named.
func TestImageUse(t *testing.T) {
	var u imageUse
	ctx := t.Context()
	u.want(ctx, "mysql:8.4")
	u.want(ctx, "ghost:6@sha256:aa")
	for ref, want := range map[string]bool{"docker.io/library/mysql:8.4": true, "mysql:8": false, "ghost@sha256:aa": true, "ghost:6": false} {
		if got := u.wanted([]string{ref}); got != want {
			t.Errorf("wanted(%s) = %v", ref, got)
		}
	}
	u.asked[imageKey("mysql:8.4")] = time.Now().Add(-justUsed - time.Minute)
	if u.wanted([]string{"mysql:8.4"}) {
		t.Error("still wanted after a while")
	}
	u.refuse("a@sha256:bb", time.Hour)
	u.refuse("b@sha256:cc", -time.Second)
	if !u.isRefused("a@sha256:bb") || u.isRefused("b@sha256:cc") || u.isRefused("c@sha256:dd") {
		t.Error("refused for the wrong time")
	}

	// Who asks for an image that is just being removed waits until it is gone; who asks for another does not.
	if _, ok := u.leave([]string{"other:1", "ghost@sha256:aa"}); ok {
		t.Error("an image just asked for may go")
	}
	done, ok := u.leave([]string{"redis:8", "redis@sha256:ee"})
	if !ok {
		t.Fatal("an unused image may not go")
	}
	u.want(ctx, "redis:7")
	came := make(chan struct{})
	go func() {
		u.want(ctx, "redis:8@sha256:ee")
		close(came)
	}()
	select {
	case <-came:
		t.Error("did not wait for the removal")
	case <-time.After(50 * time.Millisecond):
	}
	done()
	<-came
	if _, ok := u.leave([]string{"redis@sha256:ee"}); ok {
		t.Error("asked for meanwhile, and may go")
	}
	if len(u.going) != 0 {
		t.Errorf("still going: %v", u.going)
	}
}

// What a dry run says could be freed is what a run would remove.
func TestRemovable(t *testing.T) {
	r := &Runtime{}
	var unused []unusedImage
	for i := range askedPerRun + 5 {
		ref := fmt.Sprintf("app%d@sha256:%064d", i, i)
		unused = append(unused, unusedImage{refs: []string{ref}, ask: ref, size: 1})
	}
	theirs := "registry.example.com/app@sha256:" + strings.Repeat("a", 64)
	unused = append(unused, unusedImage{refs: []string{theirs}, ask: theirs, size: 1}, unusedImage{refs: []string{"servera/agent:1"}, size: 1})
	if got := len(r.removable(unused)); got != askedPerRun+2 {
		t.Errorf("%d of %d, want Docker Hub's %d and both others", got, len(unused), askedPerRun)
	}
	r.images.hush("registry.example.com", true)
	if got := len(r.removable(unused)); got != askedPerRun+1 {
		t.Errorf("%d while a registry is quiet", got)
	}
	r.images.quiet["registry.example.com"] = time.Now().Add(-time.Second)
	if r.images.isQuiet("registry.example.com") {
		t.Error("still quiet after its time")
	}
	r.images.hush("registry.example.com", false)
	r.images.refuse(unused[0].ask, time.Hour)
	if got := r.removable(unused); len(got) != askedPerRun+2 || got[0].ask == unused[0].ask {
		t.Errorf("%d with one refused", len(got))
	}
}
