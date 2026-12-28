package agent

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/protocol"
)

// Image garbage collection (ADR 0031). Every deploy of a built service leaves an image
// (servera/<service>:<deployment>), and with several nodes a copy too; nothing removed them. The
// control plane says which built images to keep; the rest go once they are old enough. What was fetched
// from a registry, and Servera's own images, are in imagesunused.go.

// builtTag reports whether a tag is an image Servera built: servera/<uuid>:<uuid>.
func builtTag(tag string) bool {
	rest, ok := strings.CutPrefix(tag, "servera/")
	if !ok {
		return false
	}
	svc, dep, ok := strings.Cut(rest, ":")
	if !ok {
		return false
	}
	_, err1 := uuid.Parse(svc)
	_, err2 := uuid.Parse(dep)
	return err1 == nil && err2 == nil
}

type gcCandidate struct {
	id, tag string
	size    int64
	own     int64 // what no other image has too
}

// removableImages picks the built tags not kept and older than minAge.
func removableImages(images []image.Summary, keep map[string]bool, minAge time.Duration, now time.Time) (out []gcCandidate, kept int) {
	for _, im := range images {
		for _, tag := range im.RepoTags {
			if !builtTag(tag) {
				continue
			}
			if keep[tag] || now.Sub(time.Unix(im.Created, 0)) < minAge {
				kept++
				continue
			}
			out = append(out, gcCandidate{id: im.ID, tag: tag, size: im.Size, own: im.Size - max(im.SharedSize, 0)})
		}
	}
	return out, kept
}

// ImageGC removes the built images the control plane does not keep, and the unused ones Servera fetched or
// released (imagesunused.go). An image a container uses, running or stopped, is refused by Docker and stays.
// A dry run removes nothing and says what would go.
func (r *Runtime) ImageGC(ctx context.Context, req protocol.ImageGCRequest) (*protocol.ImageGCResult, error) {
	opts := client.ImageListOptions{SharedSize: req.DryRun}
	if req.Fetched == nil {
		opts.Filters = client.Filters{}.Add("reference", "servera/*")
	}
	list, err := r.docker.ImageList(ctx, opts)
	if err != nil {
		return nil, err
	}
	used, err := r.usedImages(ctx)
	if err != nil {
		return nil, err
	}
	var built []gcCandidate
	res := &protocol.ImageGCResult{Removed: []string{}}
	// A control plane that keeps nothing more likely lost track than means it: never empty a node on that
	// word. Built images stay until a list names what to keep.
	if len(req.Keep) > 0 {
		keep := map[string]bool{}
		for _, k := range req.Keep {
			keep[k] = true
		}
		minAge := time.Duration(req.MinAgeSeconds) * time.Second
		if minAge <= 0 {
			minAge = time.Hour
		}
		built, res.Kept = removableImages(list.Items, keep, minAge, time.Now())
	}
	var unused []unusedImage
	if req.Fetched != nil {
		unused = unusedImages(list.Items, used, req.Fetched, r.agentImage)
	}
	if req.DryRun {
		// A build that changed nothing gives an image one more tag: it goes with its last one.
		tags := map[string]int{}
		for _, im := range list.Items {
			tags[im.ID] = len(im.RepoTags)
		}
		for _, c := range built {
			if tags[c.id]--; tags[c.id] == 0 && !used[c.id] {
				res.Bytes += c.own
			}
		}
		for _, im := range unused {
			// Also one of a registry that is quiet now: the run asks again.
			if im.ask != "" && !r.images.isRefused(im.ask) {
				res.Ask = append(res.Ask, im.ask)
			}
		}
		for _, im := range r.removable(unused) {
			res.Bytes += im.size
		}
		return res, nil
	}
	if len(built)+len(unused) == 0 {
		return res, nil
	}

	before := r.imagesSize(ctx)
	var sum int64
	for _, c := range built {
		if ctx.Err() != nil {
			break
		}
		// Not forced: Docker refuses an image a container still uses.
		if _, err := r.docker.ImageRemove(ctx, c.tag, client.ImageRemoveOptions{PruneChildren: true}); err != nil {
			r.log.Info("image kept: in use", "image", c.tag, "reason", err)
			res.Kept++
			continue
		}
		res.Removed = append(res.Removed, c.tag)
		sum += c.size
	}
	removed, kept := r.removeUnused(ctx, unused, req.Fetched.Auths())
	res.Removed, res.Kept = append(res.Removed, removed...), res.Kept+kept
	if len(res.Removed) > 0 {
		// What the disk has more of: images share layers, and their sizes together say more than that.
		res.Bytes = sum
		if after := r.imagesSize(ctx); before >= 0 && after >= 0 {
			res.Bytes = max(before-after, 0)
		}
		r.measureSoon()
		r.log.Info("removed unused images", "count", len(res.Removed), "bytes", res.Bytes)
	}
	return res, nil
}

// imagesSize is what all images take on the disk, or -1 when Docker does not say.
func (r *Runtime) imagesSize(ctx context.Context) int64 {
	du, err := r.diskUsage(ctx, client.DiskUsageOptions{Images: true})
	if err != nil {
		return -1
	}
	return du.Images.TotalSize
}
