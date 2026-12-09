package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// pgProbeScript prints what a Postgres image is and, given a mount path as $1, the clusters on
// the volume: a directory counts when it has both PG_VERSION and global/pg_control (every
// database directory inside a cluster has a PG_VERSION of its own).
const pgProbeScript = `
echo "major=${PG_MAJOR:-}"
pg=$(command -v postgres 2>/dev/null)
[ -n "$pg" ] || pg=$(ls /usr/lib/postgresql/*/bin/postgres /usr/local/pgsql/bin/postgres /usr/local/bin/postgres 2>/dev/null | sort | tail -n 1)
[ -n "$pg" ] && echo "version=$("$pg" --version 2>/dev/null | head -n 1)"
if [ -e /etc/alpine-release ] || ldd --version 2>&1 | grep -qi musl; then echo "libc=musl"; else echo "libc=glibc"; fi
command -v bash >/dev/null 2>&1 && echo "bash=1"
echo "pgdata=${PGDATA:-}"
for f in /usr/share/postgresql/postgresql.conf.sample /usr/share/postgresql/*/postgresql.conf.sample /usr/local/share/postgresql/postgresql.conf.sample; do
  [ -f "$f" ] && sed -n "s/^[[:space:]]*shared_preload_libraries[[:space:]]*=[[:space:]]*'\([^']*\)'.*/preload=\1/p" "$f"
done | tail -n 1
for d in /usr/share/postgresql /usr/local/share/postgresql /usr/local/pgsql/share /usr/share/postgresql-*; do
  [ -d "$d" ] && find "$d" -maxdepth 3 -path '*/extension/*.control' 2>/dev/null
done | sed 's|.*/||; s|\.control$||; s|^|ext=|' | sort -u
if [ -n "${1:-}" ]; then
  find "$1" -maxdepth 4 -name PG_VERSION -type f 2>/dev/null | while read -r f; do
    c=$(dirname "$f")
    [ -f "$c/global/pg_control" ] && echo "cluster=$c|$(head -n 1 "$f")"
  done
fi
`

var probeMajorRe = regexp.MustCompile(`\(PostgreSQL\)\s+(\d+)`)

// PGProbe runs an image once, without a network and with the volume read-only, to learn its
// PostgreSQL major, its libc, the extensions it ships and the clusters the volume holds (ADR 0027).
// Nothing is written: the check runs before a deployment stops the database.
func (r *Runtime) PGProbe(ctx context.Context, req protocol.PGProbeRequest, logf LogFunc) (*protocol.PGProbeResult, error) {
	var env []string
	if req.PGData != "" {
		env = append(env, "PGDATA="+req.PGData)
	}
	out, errOut, err := r.runProbe(ctx, req.Image, env, pgProbeScript, req.Volume, 2*time.Minute)
	if err != nil {
		return nil, err
	}
	res := parsePGProbe(out)
	for i, c := range res.Clusters {
		if rest, ok := strings.CutPrefix(c.Dir, probeMount); ok {
			res.Clusters[i].Dir = path.Join(req.MountPath, rest)
		}
	}
	// An image can also load libraries from its command: postgres -c shared_preload_libraries=...
	if insp, err := r.docker.ImageInspect(ctx, req.Image); err == nil && insp.Config != nil {
		for _, a := range insp.Config.Cmd {
			if v, ok := strings.CutPrefix(strings.TrimPrefix(a, "-c"), "shared_preload_libraries="); ok {
				res.Preload = splitLibs(v)
			}
		}
	}
	if res.Major == "" && res.Version == "" {
		msg := strings.TrimSpace(lastLines(errOut, 3))
		if msg != "" {
			msg = ": " + msg
		}
		return nil, fmt.Errorf("%s has no PostgreSQL server (no PG_MAJOR and no postgres binary)%s", req.Image, msg)
	}
	return res, nil
}

// probeMount is where a probe sees the volume. It is a path of its own: an image that declares a
// VOLUME inside the database's mount path (the official PostgreSQL 17 and older declare
// /var/lib/postgresql/data) cannot have its mount point created in a read-only mount.
const probeMount = "/servera-probe-volume"

// runProbe runs a script in an image once, as root without a network and with no capability but
// reading any file, the volume mounted read-only at probeMount (passed as $1). It returns what the
// script printed. Nothing is written: probes run before a deployment stops a database.
func (r *Runtime) runProbe(ctx context.Context, image string, env []string, script, volume string, limit time.Duration) (string, string, error) {
	if err := r.ensureImage(ctx, image); err != nil {
		return "", "", err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	mountArg := ""
	if volume != "" {
		mountArg = probeMount
	}
	cfg := &container.Config{
		Image: image, Env: env, User: "0",
		Entrypoint: []string{"/bin/sh", "-c", script, "probe"}, Cmd: []string{mountArg},
		Labels: map[string]string{LabelManaged: "true", LabelKind: "probe"},
	}
	host := &container.HostConfig{
		NetworkMode: "none", SecurityOpt: []string{"no-new-privileges:true"}, CapDrop: []string{"ALL"},
		CapAdd: []string{"DAC_READ_SEARCH"}, // root reads data owned by the database's own user
	}
	if volume != "" {
		host.Mounts = []mount.Mount{{Type: mount.TypeVolume, Source: volume, Target: probeMount, ReadOnly: true}}
	}
	created, err := r.docker.ContainerCreate(ctx, client.ContainerCreateOptions{Config: cfg, HostConfig: host})
	if err != nil {
		return "", "", err
	}
	defer func() {
		// RemoveVolumes: the anonymous volumes of the image's VOLUME lines go with it.
		_, _ = r.docker.ContainerRemove(context.WithoutCancel(ctx), created.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	}()
	wait := r.docker.ContainerWait(ctx, created.ID, client.ContainerWaitOptions{Condition: container.WaitConditionNextExit})
	if _, err := r.docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return "", "", err
	}
	select {
	case res := <-wait.Result:
		if res.Error != nil && res.Error.Message != "" {
			return "", "", errors.New(res.Error.Message)
		}
	case err := <-wait.Error:
		return "", "", err
	case <-ctx.Done():
		return "", "", fmt.Errorf("the image did not answer within %s", limit)
	}
	rc, err := r.docker.ContainerLogs(ctx, created.ID, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true})
	if err != nil {
		return "", "", err
	}
	defer rc.Close()
	var out, errb bytes.Buffer
	if _, err := stdcopy.StdCopy(&out, &errb, rc); err != nil {
		return "", "", err
	}
	return out.String(), errb.String(), nil
}

func parsePGProbe(out string) *protocol.PGProbeResult {
	res := &protocol.PGProbeResult{Extensions: []string{}, Clusters: []protocol.PGCluster{}, Preload: []string{}}
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "major":
			res.Major = strings.TrimSpace(v)
		case "version":
			res.Version = strings.TrimSpace(v)
		case "libc":
			res.Musl = v == "musl"
		case "bash":
			res.Bash = true
		case "pgdata":
			res.PGData = strings.TrimSpace(v)
		case "preload":
			res.Preload = splitLibs(v)
		case "ext":
			if v != "" {
				res.Extensions = append(res.Extensions, v)
			}
		case "cluster":
			if dir, major, ok := strings.Cut(v, "|"); ok {
				res.Clusters = append(res.Clusters, protocol.PGCluster{Dir: dir, Major: strings.TrimSpace(major)})
			}
		}
	}
	// PG_MAJOR is the official image's word; the binary's own version decides for the rest.
	if m := probeMajorRe.FindStringSubmatch(res.Version); m != nil {
		res.Major = m[1]
	}
	sort.Strings(res.Extensions)
	sort.Slice(res.Clusters, func(i, j int) bool { return res.Clusters[i].Dir < res.Clusters[j].Dir })
	return res
}

// splitLibs reads a shared_preload_libraries value: 'citus, pg_stat_statements' → [citus pg_stat_statements].
func splitLibs(v string) []string {
	out := []string{}
	for _, l := range strings.Split(strings.Trim(strings.TrimSpace(v), `'"`), ",") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}
