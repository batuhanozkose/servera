package agent

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/distribution/reference"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// Unused images Servera did not build (ADR 0140): those it fetched from a registry for a service, and its
// own of earlier versions. Neither can be told from what a person brought here by looking at Docker alone,
// so an image goes only when the control plane knows its digest from a deployment on this server, or its name
// is Servera's own; and only when its registry hands it over again, unless it was built from source.

const (
	// askedPerRun is how many images one run asks Docker Hub about: it counts such a question as a pull,
	// and deploys need theirs.
	askedPerRun = 30
	// askingTime is how long one run asks registries at all, so that it ends and says what it removed.
	askingTime = 4 * time.Minute
	// justUsed is how long an image stays after something on this server asked for it: between a pull and
	// the container that runs it, nothing else says that it is wanted.
	justUsed = 2 * time.Hour
)

// imageUse is what this server was asked to have lately, and which images their registries did not give
// again. Who asks for an image either finds it kept, or waits until it is gone and fetches it.
type imageUse struct {
	mu      sync.Mutex
	asked   map[string]time.Time     // by imageKeys
	refused map[string]time.Time     // by "repository@digest", until when it is not asked about
	quiet   map[string]time.Time     // until when a registry is left alone that did not answer, or wanted that
	going   map[string]chan struct{} // by imageKeys, closed once the image is gone
}

// want notes that something is about to use ref, and waits for one that is being removed.
func (u *imageUse) want(ctx context.Context, ref string) {
	if gone := u.note(ref); gone != nil {
		select {
		case <-gone:
		case <-ctx.Done():
		}
	}
}

func (u *imageUse) note(ref string) <-chan struct{} {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.asked == nil {
		u.asked = map[string]time.Time{}
	}
	now := time.Now()
	for k, at := range u.asked {
		if now.Sub(at) > justUsed {
			delete(u.asked, k)
		}
	}
	u.asked[imageKey(ref)] = now
	return u.going[imageKey(ref)]
}

// leave marks an image as being removed, unless something asked for it lately. done says that it is over.
func (u *imageUse) leave(refs []string) (done func(), ok bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.wanted(refs) {
		return nil, false
	}
	if u.going == nil {
		u.going = map[string]chan struct{}{}
	}
	gone := make(chan struct{})
	for _, ref := range refs {
		u.going[imageKey(ref)] = gone
	}
	return func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		for _, ref := range refs {
			delete(u.going, imageKey(ref))
		}
		close(gone)
	}, true
}

// justWanted is wanted for who does not hold the lock.
func (u *imageUse) justWanted(refs []string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.wanted(refs)
}

// wanted reports whether something asked for the image lately. The lock is held.
func (u *imageUse) wanted(refs []string) bool {
	return slices.ContainsFunc(refs, func(ref string) bool {
		at, ok := u.asked[imageKey(ref)]
		return ok && time.Since(at) <= justUsed
	})
}

func (u *imageUse) refuse(ref string, d time.Duration) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.refused == nil {
		u.refused = map[string]time.Time{}
	}
	u.refused[ref] = time.Now().Add(d)
}

func (u *imageUse) isRefused(ref string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	until, ok := u.refused[ref]
	if ok && time.Now().After(until) {
		delete(u.refused, ref)
		return false
	}
	return ok
}

// quietTime is how long the promised figure leaves out a registry that did not answer: nothing asks it again before
// somebody presses the button, which is only there when there is something to free.
const quietTime = time.Hour

// hush notes whether a registry answers.
func (u *imageUse) hush(host string, quiet bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.quiet == nil {
		u.quiet = map[string]time.Time{}
	}
	if delete(u.quiet, host); quiet {
		u.quiet[host] = time.Now().Add(quietTime)
	}
}

func (u *imageUse) isQuiet(host string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return time.Now().Before(u.quiet[host])
}

// imageKey is what two references to one image have in common: the digest, or else the full name.
func imageKey(ref string) string {
	if _, digest, ok := strings.Cut(ref, "@"); ok {
		return digest
	}
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return ref
	}
	return reference.TagNameOnly(named).String()
}

// unusedImage is an image to remove: every reference it has here, and what to ask its registry for first
// ("" for one that nothing can ask for any more).
type unusedImage struct {
	refs []string
	ask  string
	size int64
}

// ownRepository says which of Servera's images a repository holds ("agent", "postgres", …), and whether it
// was built on a server instead of released. from is the prefix of this server's own images.
func ownRepository(repo, from string) (kind string, built bool) {
	for _, p := range []string{from, officialImages, "ghcr.io/tayfunerbilen/servera", "servera/"} {
		sep := "-"
		if p == "servera/" {
			sep = ""
		}
		rest, ok := strings.CutPrefix(repo, p+sep)
		if ok && (slices.Contains([]string{"agent", "server", "postgres", "edge"}, rest) || strings.HasPrefix(rest, "function-")) {
			return rest, p == "servera/"
		}
	}
	return "", false
}

// releasedFrom is the prefix of this server's own images, or "" when its agent was built from source (or
// copied here as a witness): then Servera's images here are somebody's work, or in no registry.
func releasedFrom(agentImage string) string {
	from, ok := strings.CutSuffix(imageRepository(agentImage), "/servera-agent")
	if !ok || !strings.ContainsAny(from, ".:") {
		return ""
	}
	return from + "/servera"
}

// unusedImages picks from the images of a server those nothing needs. used are the IDs containers have.
func unusedImages(images []image.Summary, used map[string]bool, f *protocol.FetchedImages, agentImage string) []unusedImage {
	known, keep := map[string]bool{}, map[string]bool{}
	for _, d := range f.Known {
		known[d] = true
	}
	for _, ref := range f.Keep {
		keep[imageKey(ref)] = true
	}
	from := releasedFrom(agentImage)

	type own struct {
		created int64
		used    bool
	}
	versions := map[string][]own{} // of each repository of ours
	type candidate struct {
		unusedImage
		repo    string
		own     bool
		created int64
	}
	var found []candidate
	for _, im := range images {
		c := candidate{created: im.Created}
		repos := map[string]bool{}
		digest := ""
		for _, ref := range append(slices.Clone(im.RepoTags), im.RepoDigests...) {
			if strings.HasPrefix(ref, "<none>") {
				continue
			}
			c.refs = append(c.refs, ref)
			c.repo = imageRepository(ref)
			repos[c.repo] = true
			if _, d, ok := strings.Cut(ref, "@"); ok {
				digest = d
			}
		}
		// One with a name of another repository too was tagged by a person.
		if len(repos) != 1 {
			continue
		}
		if _, ok := model.BuiltFor(c.repo); ok {
			continue // a service's build: removableImages
		}
		inUse := used[im.ID] || digest != "" && used[digest]
		kind, built := "", false
		if from != "" {
			kind, built = ownRepository(c.repo, from)
		}
		switch {
		case kind != "":
			c.own = true
			versions[c.repo] = append(versions[c.repo], own{im.Created, inUse})
			if !built {
				c.ask = c.repo + "@" + digest
			}
		case digest != "" && known[digest] && !localOnly(c.repo):
			c.ask = c.repo + "@" + digest
		default:
			continue
		}
		if inUse || strings.HasSuffix(c.ask, "@") || slices.ContainsFunc(c.refs, func(ref string) bool { return keep[imageKey(ref)] }) {
			continue
		}
		c.size = im.Size - max(im.SharedSize, 0)
		found = append(found, c)
	}

	// Of its own, Servera keeps the version that runs, the one before it to go back to, and whatever is
	// newer: that was fetched to be installed. Where none runs, the newest two.
	oldest := map[string]int64{}
	for repo, vs := range versions {
		slices.SortFunc(vs, func(a, b own) int { return cmp.Compare(b.created, a.created) })
		i := max(slices.IndexFunc(vs, func(v own) bool { return v.used }), 0)
		oldest[repo] = vs[min(i+1, len(vs)-1)].created
	}
	var out []unusedImage
	for _, c := range found {
		if !c.own || c.created < oldest[c.repo] {
			out = append(out, c.unusedImage)
		}
	}
	return out
}

// usedImages are the images containers have, running or not, by ID and by the digest they were named by.
func (r *Runtime) usedImages(ctx context.Context) (map[string]bool, error) {
	list, err := r.docker.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for _, c := range list.Items {
		used[c.ImageID] = true
		if _, digest, ok := strings.Cut(c.Image, "@"); ok {
			used[digest] = true
		}
	}
	return used, nil
}

// removable is the part of the unused images a run would remove now: not those something asked for lately,
// nor those whose registry does not give them, does not answer, or is asked about no more in one run.
func (r *Runtime) removable(unused []unusedImage) (out []unusedImage) {
	hub := 0
	for _, im := range unused {
		if im.ask != "" {
			host := registryOf(im.ask)
			if r.images.isRefused(im.ask) || r.images.isQuiet(host) || host == "docker.io" && hub == askedPerRun {
				continue
			}
			if host == "docker.io" {
				hub++
			}
		}
		if !r.images.justWanted(im.refs) {
			out = append(out, im)
		}
	}
	return out
}

// removeUnused removes the images nothing needs, and says how many stayed after all.
func (r *Runtime) removeUnused(ctx context.Context, unused []unusedImage, auth map[string]string) (removed []string, kept int) {
	hub, until := 0, time.Now().Add(askingTime)
	quiet := map[string]bool{} // for the rest of this run; the next asks again
	for _, im := range unused {
		if ctx.Err() != nil {
			break
		}
		if im.ask != "" {
			host := registryOf(im.ask)
			if quiet[host] || host == "docker.io" && hub == askedPerRun || time.Now().After(until) || r.images.isRefused(im.ask) {
				kept++ // the next run goes on
				continue
			}
			if host == "docker.io" {
				hub++
			}
			if err := r.registryHas(ctx, im.ask, auth[im.ask]); err != nil {
				r.log.Info("image kept: its registry does not give it now", "image", im.ask, "reason", err)
				kept++
				quiet[host] = limitedPull(err.Error()) || notAsked(err)
				r.images.hush(host, quiet[host])
				continue
			}
			r.images.hush(host, false)
		}
		if err := r.removeImage(ctx, im.refs); err != nil {
			r.log.Info("image kept: in use", "image", im.refs[0], "reason", err)
			kept++
			continue
		}
		removed = append(removed, im.refs[0])
	}
	return removed, kept
}

// registryHas asks an image's registry whether it still gives it. An image it does not give (made on this
// server, loaded from a file, removed there since) is not asked about for a day; one it could not be asked
// about, for an hour.
func (r *Runtime) registryHas(ctx context.Context, ref, auth string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, err := r.docker.DistributionInspect(ctx, ref, client.DistributionInspectOptions{EncodedRegistryAuth: auth})
	if err != nil && !errors.Is(ctx.Err(), context.Canceled) {
		again := 24 * time.Hour
		if notAsked(err) || limitedPull(err.Error()) {
			again = time.Hour
		}
		r.images.refuse(ref, again)
	}
	return err
}

// registryOf is the registry a reference names.
func registryOf(ref string) string {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return ""
	}
	return reference.Domain(named)
}

var errJustUsed = errors.New("something asked for it a moment ago")

// removeImage removes an image by each of its references, so that Docker is never forced: it refuses one a
// container uses.
func (r *Runtime) removeImage(ctx context.Context, refs []string) error {
	done, ok := r.images.leave(refs)
	if !ok {
		return errJustUsed
	}
	defer done()
	for _, ref := range refs {
		// Its last tag takes the digests with it.
		if _, err := r.docker.ImageRemove(ctx, ref, client.ImageRemoveOptions{PruneChildren: true}); err != nil && !cerrdefs.IsNotFound(err) {
			return err
		}
	}
	return nil
}
