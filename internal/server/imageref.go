package server

import (
	"time"

	"context"
	"github.com/tayfunerbilen/servera/internal/catalog"
	"strings"
)

// Image references (ADR 0029): a deployment of an image runs it by digest, recorded as
// "tag@sha256:…", so every node, restart and move runs exactly the same image.

// splitImage splits "mysql:9.7@sha256:…" into "mysql:9.7" and "sha256:…".
func splitImage(ref string) (name, digest string) {
	name, digest, _ = strings.Cut(ref, "@")
	return name, digest
}

// imageName is a reference without its digest: what a person configured and reads.
func imageName(ref string) string {
	name, _ := splitImage(ref)
	return name
}

// pinImage is the reference that runs exactly the image of digest.
func pinImage(name, digest string) string {
	if digest == "" {
		return name
	}
	return imageName(name) + "@" + digest
}

// shortDigest is a digest as people read it: "sha256:bed062421302".
func shortDigest(d string) string {
	algo, hex, ok := strings.Cut(d, ":")
	if !ok || len(hex) < 12 {
		return d
	}
	return algo + ":" + hex[:12]
}

// imageToRun is the image a new deployment of an image source runs, and whether the node should
// pull the tag for its newest image:
//   - a tag that names a digest runs it;
//   - a deployment that repeats another (redeploy, rollback, restore) runs its digest;
//   - a database keeps the digest it runs unless the deployment is an image update;
//   - anything else takes the newest image of the tag.
func (d *deployer) imageToRun(ctx context.Context, dep Deployment, sv Service, ref string) (string, bool) {
	if strings.Contains(ref, "@") {
		return ref, false
	}
	if dep.Source.Digest != "" && imageName(dep.Source.Image) == ref {
		return pinImage(ref, dep.Source.Digest), false
	}
	if sv.Kind == "database" && dep.Trigger != "image-update" {
		if cur, err := d.srv.store.ActiveDeployment(ctx, dep.ServiceID, dep.EnvironmentID); err == nil && cur.ID != dep.ID {
			if name, _ := splitImage(cur.Image); name == ref {
				// Its digest; or, for a database deployed before digests were recorded, the image
				// its node already has (no pull), whose digest the node then reports.
				return cur.Image, false
			}
		}
	}
	return ref, true
}

// repeatSource is the source of a deployment that repeats old: the same commit, upload or image.
func repeatSource(old Deployment) DeploymentSource {
	src := DeploymentSource{Commit: old.Source.Commit, Upload: old.Source.Upload, UploadSHA256: old.Source.UploadSHA256, Message: old.Source.Message}
	if name, digest := splitImage(old.Image); digest != "" {
		src.Image, src.Digest = name, digest
	}
	return src
}

// supportOf is how long a running release is supported, or nil when the catalog does not know it.
func supportOf(engine, version string) *catalog.Support {
	if s, ok := catalog.SupportOf(engine, version, time.Now()); ok {
		return &s
	}
	return nil
}
