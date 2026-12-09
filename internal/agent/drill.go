package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// RestoreDrill proves that a backup can be restored: it starts a throwaway database container
// from the same image (no network, its own anonymous volume), restores the backup into it,
// counts what came back and removes everything. Production data is never touched.
func (r *Runtime) RestoreDrill(ctx context.Context, backupDir string, req protocol.RestoreDrillRequest, logf LogFunc) (*protocol.RestoreDrillResult, error) {
	start := time.Now()
	res := &protocol.RestoreDrillResult{}
	ref := req.Offsite
	location := req.Location
	if req.PreferOffsite && ref != nil {
		location = "" // force the disaster-recovery path: the copy in off-site storage
	}
	path, cleanup, err := localOrOffsite(ctx, backupDir, location, req.SHA256, ref)
	if err != nil {
		return nil, fmt.Errorf("fetch backup: %w", err)
	}
	defer cleanup()
	res.Source = "local"
	if strings.HasPrefix(filepath.Base(path), "offsite-restore-") {
		res.Source = "off-site"
	}
	if st, err := os.Stat(path); err == nil {
		res.SizeBytes = st.Size()
	}
	logf("system", fmt.Sprintf("Backup %s verified (sha256), source: %s", req.BackupID, res.Source))

	pw := randomHex(16)
	env := map[string][]string{
		"postgres": {"POSTGRES_USER=drill", "POSTGRES_PASSWORD=" + pw, "POSTGRES_DB=drill"},
		"mysql":    {"MYSQL_ROOT_PASSWORD=" + pw, "MYSQL_DATABASE=drill"},
		"mongo":    {"MONGO_INITDB_ROOT_USERNAME=drill", "MONGO_INITDB_ROOT_PASSWORD=" + pw},
		"redis":    {},
	}[req.Engine]
	if env == nil {
		return nil, fmt.Errorf("restore drills are not supported for %q", req.Engine)
	}
	if err := r.ensureImage(ctx, req.Image); err != nil {
		return nil, err
	}
	name := "srv-drill-" + strings.ReplaceAll(req.BackupID, "-", "")
	_, _ = r.docker.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	cfg := &container.Config{Image: req.Image, Env: env, Labels: map[string]string{LabelManaged: "true", LabelKind: "drill"}}
	if req.Engine == "redis" {
		cfg.Entrypoint, cfg.Cmd = []string{"sleep"}, []string{"3600"} // the file is only checked
	}
	host := &container.HostConfig{NetworkMode: "none", SecurityOpt: []string{"no-new-privileges:true"}}
	if req.MemoryMB > 0 {
		host.Resources.Memory = int64(req.MemoryMB) << 20
	}
	created, err := r.docker.ContainerCreate(ctx, client.ContainerCreateOptions{Name: name, Config: cfg, HostConfig: host})
	if err != nil {
		return nil, err
	}
	defer func() {
		_, _ = r.docker.ContainerRemove(context.WithoutCancel(ctx), created.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	}()
	if _, err := r.docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return nil, err
	}

	run := func(cmd string, stdin *os.File) (string, error) {
		var out, errb bytes.Buffer
		var code int
		var err error
		if stdin != nil {
			code, err = r.execIn(ctx, name, []string{"sh", "-c", cmd}, stdin, &out, &errb)
		} else {
			code, err = r.execIn(ctx, name, []string{"sh", "-c", cmd}, nil, &out, &errb)
		}
		if err == nil && code != 0 {
			err = fmt.Errorf("exit %d: %s", code, strings.TrimSpace(lastLines(errb.String()+out.String(), 5)))
		}
		return strings.TrimSpace(out.String()), err
	}

	ready := map[string]string{
		"postgres": `pg_isready -q -h 127.0.0.1 -U drill -d drill`,
		"mysql":    mysqlTools + `MYSQL_PWD="$MYSQL_ROOT_PASSWORD" "$MYSQLADMIN" ping -h 127.0.0.1 -u root --silent`,
		"mongo":    `mongosh --quiet -u drill -p "$MONGO_INITDB_ROOT_PASSWORD" --authenticationDatabase admin --eval 'db.runCommand({ping:1}).ok'`,
		"redis":    `true`,
	}[req.Engine]
	deadline := time.Now().Add(3 * time.Minute)
	for {
		if _, err := run(ready, nil); err == nil {
			break
		}
		if time.Now().After(deadline) {
			return nil, errors.New("the drill database did not start within 3 minutes")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	logf("system", "Drill database is up; restoring")

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	restore := map[string]string{
		"postgres": `PGPASSWORD="$POSTGRES_PASSWORD" pg_restore -h 127.0.0.1 -U drill -d drill --no-owner --no-privileges --single-transaction --exit-on-error`,
		"mysql":    mysqlTools + `gunzip | ` + mysqlStripGTID + ` | MYSQL_PWD="$MYSQL_ROOT_PASSWORD" "$MYSQL" -h 127.0.0.1 -u root`,
		"mongo":    `mongorestore --quiet --archive --gzip -u drill -p "$MONGO_INITDB_ROOT_PASSWORD" --authenticationDatabase admin`,
		"redis":    `cat > /tmp/drill.rdb`,
	}[req.Engine]
	if _, err := run(restore, f); err != nil {
		return nil, fmt.Errorf("restore failed: %w", err)
	}

	// Count what came back.
	var out string
	switch req.Engine {
	case "postgres":
		out, err = run(`PGPASSWORD="$POSTGRES_PASSWORD" psql -h 127.0.0.1 -U drill -d drill -qXAt -c 'ANALYZE' -c "SELECT count(*), coalesce(sum(greatest(c.reltuples, 0)), 0)::bigint FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE c.relkind IN ('r', 'p') AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg_toast%'"`, nil)
	case "mysql":
		out, err = run(mysqlTools+`MYSQL_PWD="$MYSQL_ROOT_PASSWORD" "$MYSQL" -h 127.0.0.1 -u root -N -B -e "SELECT count(*), coalesce(sum(table_rows),0) FROM information_schema.tables WHERE table_schema NOT IN ('mysql','sys','information_schema','performance_schema')" | tr '\t' '|'`, nil)
	case "mongo":
		out, err = run(`mongosh --quiet -u drill -p "$MONGO_INITDB_ROOT_PASSWORD" --authenticationDatabase admin --eval 'let c=0,n=0; db.adminCommand({listDatabases:1}).databases.filter(d=>!["admin","local","config"].includes(d.name)).forEach(d=>{const x=db.getSiblingDB(d.name); x.getCollectionNames().forEach(k=>{c++; n+=x.getCollection(k).estimatedDocumentCount()})}); print(c+"|"+n)'`, nil)
	case "redis":
		out, err = run(`(valkey-check-rdb /tmp/drill.rdb || redis-check-rdb /tmp/drill.rdb) 2>&1 | tail -20`, nil)
	}
	if err != nil {
		return nil, fmt.Errorf("verification failed: %w", err)
	}
	if req.Engine == "redis" {
		if !strings.Contains(strings.ToLower(out), "is valid") && !strings.Contains(out, "OK") {
			return nil, fmt.Errorf("RDB check did not pass: %s", lastLines(out, 3))
		}
		for _, l := range strings.Split(out, "\n") {
			if i := strings.Index(l, "keys read"); i > 0 {
				f := strings.Fields(l[:i])
				if len(f) > 0 {
					res.Rows, _ = strconv.ParseInt(f[len(f)-1], 10, 64)
				}
			}
		}
	} else {
		// The counts are on the last line as "tables|rows"; anything else means the check
		// did not really run, which must not pass as a successful drill.
		lines := strings.Split(strings.TrimSpace(out), "\n")
		parts := strings.Split(strings.TrimSpace(lines[len(lines)-1]), "|")
		var perr error
		if len(parts) == 2 {
			res.Tables, perr = strconv.Atoi(strings.TrimSpace(parts[0]))
			if perr == nil {
				var f float64
				f, perr = strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
				res.Rows = int64(f)
			}
		} else {
			perr = errors.New("unexpected output")
		}
		if perr != nil {
			return nil, fmt.Errorf("verification output not understood (%q): %v", lastLines(out, 3), perr)
		}
	}
	res.DurationMS = time.Since(start).Milliseconds()
	logf("system", fmt.Sprintf("Restored %d tables/collections, about %d rows/keys, in %s", res.Tables, res.Rows, time.Since(start).Round(time.Second)))
	return res, nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
