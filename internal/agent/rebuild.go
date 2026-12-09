package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// PGRebuild copies a running Postgres into a new cluster on the same volume (ADR 0027): a
// temporary container of the new image, on the database's network and volume, initialises the new
// data directory and loads every role, database and grant from the running one, which the server
// has made read-only. The rows of every table are counted on both sides. The temporary container
// is stopped cleanly (a checkpoint) and removed; on failure the new directory is removed too, so
// the volume is as it was. The running database is only read.
func (r *Runtime) PGRebuild(ctx context.Context, req protocol.PGRebuildRequest, logf LogFunc) (*protocol.PGRebuildResult, error) {
	insp, err := r.docker.ContainerInspect(ctx, req.Container, client.ContainerInspectOptions{})
	if err != nil {
		return nil, fmt.Errorf("the database's container: %w", err)
	}
	ci := insp.Container
	env := map[string]string{}
	if ci.Config != nil {
		for _, kv := range ci.Config.Env {
			if k, v, ok := strings.Cut(kv, "="); ok {
				env[k] = v
			}
		}
	}
	if env["POSTGRES_PASSWORD"] == "" {
		return nil, errors.New("the database's container has no POSTGRES_PASSWORD")
	}
	user := env["POSTGRES_USER"]
	if user == "" {
		user = "postgres"
	}
	db := env["POSTGRES_DB"]
	if db == "" {
		db = user
	}
	var netName, sourceIP string
	if ci.NetworkSettings != nil {
		for name, ep := range ci.NetworkSettings.Networks {
			if strings.HasPrefix(name, "servera-env-") && ep != nil && ep.IPAddress.IsValid() {
				netName, sourceIP = name, ep.IPAddress.String()
			}
		}
	}
	if netName == "" {
		return nil, errors.New("the database's container is not on its environment network")
	}
	var vol, mountPath string
	for _, m := range ci.Mounts {
		if m.Type == mount.TypeVolume && strings.HasPrefix(path.Clean(req.PGData)+"/", path.Clean(m.Destination)+"/") {
			vol, mountPath = m.Name, m.Destination
		}
	}
	if vol == "" {
		return nil, fmt.Errorf("%s is not on the database's volume", req.PGData)
	}

	run := func(container string, cmd []string, cmdEnv []string) (string, error) {
		var out, errb bytes.Buffer
		ex, err := r.docker.ExecCreate(ctx, container, client.ExecCreateOptions{Cmd: cmd, Env: cmdEnv, AttachStdout: true, AttachStderr: true})
		if err != nil {
			return "", err
		}
		code, err := r.attachExec(ctx, ex.ID, &out, &errb)
		if err == nil && code != 0 {
			msg := importError(errb.String())
			if msg == "" {
				msg = strings.TrimSpace(lastLines(errb.String()+out.String(), 5))
			}
			if len(msg) > 2000 {
				msg = msg[len(msg)-2000:]
			}
			err = fmt.Errorf("exit %d: %s", code, msg)
		}
		return out.String(), err
	}
	// The new directory must not hold anything: a rebuild never writes over data.
	if _, err := run(req.Container, []string{"sh", "-c", `[ ! -e "$1" ] || [ -z "$(ls -A "$1")" ]`, "sh", req.PGData}, nil); err != nil {
		return nil, fmt.Errorf("%s already has files: a rebuild only writes to an empty directory", req.PGData)
	}
	removeDir := func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
		defer cancel()
		ex, err := r.docker.ExecCreate(cctx, req.Container, client.ExecCreateOptions{Cmd: []string{"rm", "-rf", req.PGData}})
		if err == nil {
			_, _ = r.attachExec(cctx, ex.ID, &bytes.Buffer{}, &bytes.Buffer{})
		}
	}

	logf("system", "Pulling "+req.Image)
	if err := r.ensureImage(ctx, req.Image); err != nil {
		return nil, err
	}
	name := req.Container + "-rebuild"
	_, _ = r.docker.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	start := "exec docker-entrypoint.sh postgres -c listen_addresses=127.0.0.1"
	for _, a := range req.Args {
		start += " -c " + a
	}
	cfg := &container.Config{
		Image: req.Image,
		Env: []string{"POSTGRES_USER=" + user, "POSTGRES_PASSWORD=" + env["POSTGRES_PASSWORD"], "POSTGRES_DB=" + db,
			"PGDATA=" + req.PGData, "POSTGRES_INITDB_ARGS=" + req.InitDBArgs},
		Entrypoint: []string{"/bin/sh", "-c"}, Cmd: []string{start},
		Labels: map[string]string{LabelManaged: "true", LabelKind: "rebuild"},
	}
	host := &container.HostConfig{
		Init: boolPtr(true), SecurityOpt: []string{"no-new-privileges:true"}, CapDrop: []string{"NET_RAW"},
		Mounts: []mount.Mount{{Type: mount.TypeVolume, Source: vol, Target: mountPath}},
	}
	netCfg := &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{netName: {}}}
	created, err := r.docker.ContainerCreate(ctx, client.ContainerCreateOptions{Name: name, Config: cfg, HostConfig: host, NetworkingConfig: netCfg})
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		cctx := context.WithoutCancel(ctx)
		if ok {
			// A clean shutdown: the new cluster is checkpointed before the database starts on it.
			timeout := 300
			_, _ = r.docker.ContainerStop(cctx, created.ID, client.ContainerStopOptions{Timeout: &timeout})
		}
		_, _ = r.docker.ContainerRemove(cctx, created.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
		if !ok {
			removeDir()
		}
	}()
	if _, err := r.docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return nil, err
	}
	logf("system", "Initialising "+req.PGData)
	deadline := time.Now().Add(5 * time.Minute)
	for {
		// TCP only: the entrypoint's initialisation server listens on the socket alone.
		if _, err := run(name, []string{"pg_isready", "-q", "-h", "127.0.0.1", "-U", user, "-d", db}, nil); err == nil {
			break
		}
		if time.Now().After(deadline) {
			logs := r.containerTail(ctx, created.ID)
			return nil, fmt.Errorf("the new cluster did not start within 5 minutes: %s", logs)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	logf("system", "Copying every database")
	out, err := run(name, []string{"bash", "-c", pgRebuildScript}, []string{"SOURCE_HOST=" + sourceIP})
	if err != nil {
		return nil, fmt.Errorf("the copy failed: %w", err)
	}
	ok = true
	return &protocol.PGRebuildResult{Counts: parseImportCounts(out)}, nil
}

// attachExec runs a created exec and returns its exit code.
func (r *Runtime) attachExec(ctx context.Context, id string, stdout, stderr io.Writer) (int, error) {
	att, err := r.docker.ExecAttach(ctx, id, client.ExecAttachOptions{})
	if err != nil {
		return -1, err
	}
	defer att.Close()
	if _, err := stdcopy.StdCopy(stdout, stderr, att.Reader); err != nil {
		return -1, err
	}
	insp, err := r.docker.ExecInspect(ctx, id, client.ExecInspectOptions{})
	if err != nil {
		return -1, err
	}
	return insp.ExitCode, nil
}

// containerTail is the end of a container's log, for an error message.
func (r *Runtime) containerTail(ctx context.Context, id string) string {
	rc, err := r.docker.ContainerLogs(ctx, id, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Tail: "5"})
	if err != nil {
		return ""
	}
	defer rc.Close()
	var out, errb bytes.Buffer
	_, _ = stdcopy.StdCopy(&out, &errb, rc)
	return strings.TrimSpace(lastLines(errb.String()+out.String(), 5))
}

// pgRebuildScript runs in the new cluster's container: roles (with their password hashes,
// memberships and settings), then every database with its owner, its objects and data in one
// transaction each, and its own settings and grants; then the rows of every table on both sides.
// The new cluster's collation comes from its initialisation, not from the source: the databases
// are created here, not by pg_dump --create. TimescaleDB is loaded in its restore mode.
const pgRebuildScript = `set -euo pipefail
export PGPASSWORD="$POSTGRES_PASSWORD" PGCONNECT_TIMEOUT=10
U="$POSTGRES_USER"
src() { psql -h "$SOURCE_HOST" -U "$U" -X -q -v ON_ERROR_STOP=1 "$@"; }
tgt() { PGOPTIONS='-c client_min_messages=warning' psql -h 127.0.0.1 -U "$U" -X -q -v ON_ERROR_STOP=1 "$@"; }
pg_dumpall -h "$SOURCE_HOST" -U "$U" --roles-only | grep -v -E "^(CREATE|ALTER) ROLE \"?$U\"?( |;)" | tgt -d postgres >/dev/null
dbs=$(mktemp)
src -d postgres -At -c "select datname from pg_database where datallowconn and not datistemplate order by datname" >"$dbs"
q="select format('%I.%I', n.nspname, c.relname), (xpath('/row/c/text()', query_to_xml(format('select count(*) as c from only %I.%I', n.nspname, c.relname), false, true, '')))[1]::text from pg_class c join pg_namespace n on n.oid = c.relnamespace where c.relkind = 'r' and n.nspname !~ '^pg_' and n.nspname <> 'information_schema' and n.nspname !~ '^_timescaledb_' order by 1"
tab=$(printf '\t'); sc=$(mktemp); tc=$(mktemp)
while IFS= read -r db; do
  owner=$(printf "select pg_get_userbyid(datdba) from pg_database where datname = :'d'\n" | src -d postgres -At -v d="$db")
  exists=$(printf "select 1 from pg_database where datname = :'d'\n" | tgt -d postgres -At -v d="$db")
  if [ -z "$exists" ]; then
    printf 'CREATE DATABASE :"d" OWNER :"o"\n' | tgt -d postgres -v d="$db" -v o="$owner"
  else
    printf 'ALTER DATABASE :"d" OWNER TO :"o"\n' | tgt -d postgres -v d="$db" -v o="$owner"
  fi
  ts=$(src -d "$db" -At -c "select 1 from pg_extension where extname = 'timescaledb'")
  if [ -n "$ts" ]; then tgt -d "$db" -c "create extension if not exists timescaledb" -c "select timescaledb_pre_restore()" >/dev/null; fi
  { echo "BEGIN;"; pg_dump -h "$SOURCE_HOST" -U "$U" -d "$db" --format=plain && echo "COMMIT;"; } | tgt -d "$db" >/dev/null
  if [ -n "$ts" ]; then tgt -d "$db" -c "select timescaledb_post_restore()" >/dev/null; fi
  { pg_dump -h "$SOURCE_HOST" -U "$U" -d "$db" --create --schema-only | grep -E '^(ALTER DATABASE |COMMENT ON DATABASE |(GRANT|REVOKE) .* ON DATABASE )' || true; } | tgt -d postgres >/dev/null
  p=""; [ "$db" = "$POSTGRES_DB" ] || p="$db/"
  src -d "$db" -At -F "$tab" -c "$q" | awk -v p="$p" '{ print p $0 }' >>"$sc"
  tgt -d "$db" -At -F "$tab" -c "$q" | awk -v p="$p" '{ print p $0 }' >>"$tc"
done <"$dbs"
awk -F'\t' 'FILENAME == ARGV[1] { s[$1] = $2; next } { seen[$1] = 1; print "count\t" $1 "\t" (($1 in s) ? s[$1] : -1) "\t" $2 } END { for (k in s) if (!(k in seen)) print "count\t" k "\t" s[k] "\t-1" }' "$sc" "$tc"
rm -f "$dbs" "$sc" "$tc"
`
