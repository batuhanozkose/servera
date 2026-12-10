package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tayfunerbilen/servera/internal/binlog"
	"github.com/tayfunerbilen/servera/internal/protocol"
)

// MySQL and MariaDB point-in-time recovery (ADR 0036): the binary log is copied out every minute,
// and replayed into a new database up to a time.

// mysqlSQL runs SQL in a MySQL or MariaDB container as root and returns its tab-separated output.
func (r *Runtime) mysqlSQL(ctx context.Context, container, sql string) (string, error) {
	var out, stderr strings.Builder
	code, err := r.execIn(ctx, container, []string{"sh", "-c", mysqlTools + `MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec "$MYSQL" -h 127.0.0.1 -u root -N -B -e "$1"`, "sh", sql}, nil, &out, &stderr)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
	}
	return out.String(), nil
}

type logFile struct {
	name string
	size int64
}

// binaryLogs lists the database's binary log files, oldest first; enabled is false when the log is
// off, and dir is where the files are.
func (r *Runtime) binaryLogs(ctx context.Context, container string) (enabled bool, dir string, files []logFile, err error) {
	out, err := r.mysqlSQL(ctx, container, "SELECT @@log_bin, @@log_bin_basename")
	if err != nil {
		return false, "", nil, err
	}
	f := strings.Fields(out)
	if len(f) < 2 || f[0] != "1" {
		return false, "", nil, nil
	}
	dir = path.Dir(f[1])
	out, err = r.mysqlSQL(ctx, container, "SHOW BINARY LOGS")
	if err != nil {
		return true, dir, nil, err
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		c := strings.Split(line, "\t")
		if len(c) < 2 {
			continue
		}
		size, _ := strconv.ParseInt(c[1], 10, 64)
		files = append(files, logFile{name: c[0], size: size})
	}
	return true, dir, files, nil
}

// logNumber is a binary log file's sequence number (binlog.000042 → 42).
func logNumber(name string) int64 {
	n, _ := strconv.ParseInt(name[strings.LastIndexByte(name, '.')+1:], 10, 64)
	return n
}

// ShipBinlogs rotates the log when it grew, then copies the closed files not copied yet.
func (r *Runtime) ShipBinlogs(ctx context.Context, backupDir string, req protocol.BinlogShipRequest) (*protocol.BinlogShipResult, error) {
	enabled, dir, files, err := r.binaryLogs(ctx, req.Container)
	res := &protocol.BinlogShipResult{Enabled: enabled, Files: []protocol.BinlogFile{}}
	if err != nil || !enabled || len(files) == 0 {
		return res, err
	}
	active := files[len(files)-1]
	if req.Flush || req.FreshSize == 0 || active.size > req.FreshSize {
		if _, err := r.mysqlSQL(ctx, req.Container, "FLUSH BINARY LOGS"); err != nil {
			return res, err
		}
		if _, _, files, err = r.binaryLogs(ctx, req.Container); err != nil || len(files) == 0 {
			return res, err
		}
	}
	res.FreshSize = files[len(files)-1].size
	last := int64(-1)
	if req.LastFile != "" {
		last = logNumber(req.LastFile)
	}
	for _, f := range files[:len(files)-1] { // the last one is still being written
		if logNumber(f.name) <= last {
			continue
		}
		bf, err := r.shipBinlog(ctx, backupDir, req, dir, f.name)
		if err != nil {
			res.Error = fmt.Sprintf("%s: %v", f.name, err)
			break // in order: the next run continues from here
		}
		res.Files = append(res.Files, *bf)
	}
	return res, nil
}

func (r *Runtime) shipBinlog(ctx context.Context, backupDir string, req protocol.BinlogShipRequest, dir, name string) (*protocol.BinlogFile, error) {
	location := path.Join(req.ArchiveDir, name)
	// A copy left by a run that never reported it is made again.
	_ = os.Remove(filepath.Join(backupDir, filepath.Clean("/"+location)))
	wr, err := writeBackupFile(backupDir, location, func(w io.Writer) error {
		var stderr strings.Builder
		code, err := r.execIn(ctx, req.Container, []string{"cat", path.Join(dir, name)}, nil, w, &stderr)
		if err == nil && code != 0 {
			err = fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(backupDir, filepath.Clean("/"+location)))
	if err != nil {
		return nil, err
	}
	evs, err := binlog.Events(f)
	f.Close()
	if err != nil {
		return nil, err
	}
	first, lastAt := binlog.Span(evs)
	bf := &protocol.BinlogFile{Name: name, Location: location, SizeBytes: wr.SizeBytes, SHA256: wr.SHA256, FirstAt: int64(first), LastAt: int64(lastAt)}
	if req.Offsite != nil && req.OffsitePrefix != "" {
		bf.OffsiteKey = req.OffsitePrefix + "/" + name + ".age"
		if err := uploadBackupFile(ctx, backupDir, location, bf.OffsiteKey, *req.Offsite); err != nil {
			bf.OffsiteError = err.Error()
		}
	}
	return bf, nil
}

// ---- replay -------------------------------------------------------------------------------------

// replayServerID is the restored database's server id while it applies the log: a replica skips
// events written with its own id, and the source's are 1.
const replayServerID = 4242

// ReplayBinlogs restores the dump into the new database, then applies the log from the dump's
// position up to the first transaction committed after the target.
func (r *Runtime) ReplayBinlogs(ctx context.Context, backupDir string, req protocol.BinlogReplayRequest) (*protocol.BinlogReplayResult, error) {
	if err := r.waitMySQL(ctx, req.Container); err != nil {
		return nil, err
	}
	if err := r.Restore(ctx, backupDir, req.Base); err != nil {
		return nil, fmt.Errorf("restore the dump: %w", err)
	}
	res := &protocol.BinlogReplayResult{}
	if len(req.Files) == 0 {
		return res, nil
	}
	// The files to apply, fetched and checked, and where to stop.
	type local struct {
		name, path string
		size       int64
	}
	var use []local
	stopPos := int64(0)
	for i, ref := range req.Files {
		p, cleanup, err := localOrOffsite(ctx, backupDir, ref.Location, ref.SHA256, ref.Offsite)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", ref.Name, err)
		}
		defer cleanup()
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		evs, err := binlog.Events(f)
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", ref.Name, err)
		}
		st, _ := os.Stat(p)
		use = append(use, local{name: ref.Name, path: p, size: st.Size()})
		from := int64(4)
		if i == 0 {
			from = req.StartPos
		}
		if pos, found := binlog.Stop(evs, from, uint32(req.Target)); found {
			stopPos = pos
			break
		}
	}
	lastFile := use[len(use)-1]
	if stopPos == 0 {
		stopPos = lastFile.size // every file whole
	}
	res.StopFile, res.StopPos = lastFile.name, stopPos
	if len(use) == 1 && stopPos <= req.StartPos {
		return res, nil // nothing committed between the dump and the target
	}
	paths := make([]string, len(use))
	for i, u := range use {
		paths[i] = u.path
	}
	if req.MariaDB {
		return res, r.replayMariaDB(ctx, req, paths, stopPos)
	}
	return res, r.replayMySQL(ctx, req, paths, stopPos)
}

// copyInto writes a local file into the container at dst, owned by mysql.
func (r *Runtime) copyInto(ctx context.Context, container, src, dst string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	var stderr strings.Builder
	code, err := r.execIn(ctx, container, []string{"sh", "-c", `mkdir -p "$(dirname "$1")" && cat > "$1" && chown mysql:mysql "$1"`, "sh", dst}, f, io.Discard, &stderr)
	if err == nil && code != 0 {
		err = errors.New(strings.TrimSpace(stderr.String()))
	}
	return err
}

func (r *Runtime) replayMariaDB(ctx context.Context, req protocol.BinlogReplayRequest, paths []string, stopPos int64) error {
	const dir = "/tmp/servera-binlog"
	var names []string
	for i, p := range paths {
		dst := fmt.Sprintf("%s/%06d", dir, i+1)
		if err := r.copyInto(ctx, req.Container, p, dst); err != nil {
			return err
		}
		names = append(names, dst)
	}
	defer func() {
		var discard bytes.Buffer
		_, _ = r.execIn(context.Background(), req.Container, []string{"rm", "-rf", dir}, nil, &discard, &discard)
	}()
	script := fmt.Sprintf(`set -e -o pipefail; mariadb-binlog --start-position=%d --stop-position=%d "$@" | MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mariadb -h 127.0.0.1 -u root --binary-mode`, req.StartPos, stopPos)
	var stderr strings.Builder
	code, err := r.execIn(ctx, req.Container, append([]string{"bash", "-c", script, "bash"}, names...), nil, io.Discard, &stderr)
	if err == nil && code != 0 {
		err = fmt.Errorf("replay: %s", strings.TrimSpace(stderr.String()))
	}
	return err
}

// replayMySQL places the files as relay logs and lets the server's replication SQL thread apply
// them up to the stop position: the official image has no mysqlbinlog (ADR 0036).
func (r *Runtime) replayMySQL(ctx context.Context, req protocol.BinlogReplayRequest, paths []string, stopPos int64) error {
	out, err := r.mysqlSQL(ctx, req.Container, "SELECT @@relay_log_basename")
	if err != nil {
		return err
	}
	base := strings.TrimSpace(out)
	if base == "" || base == "NULL" {
		return errors.New("the database has no relay log name")
	}
	if _, err := r.mysqlSQL(ctx, req.Container, fmt.Sprintf("SET GLOBAL server_id=%d; STOP REPLICA; RESET REPLICA ALL", replayServerID)); err != nil {
		return err
	}
	var index strings.Builder
	for i, p := range paths {
		dst := fmt.Sprintf("%s.%06d", base, i+1)
		if err := r.copyInto(ctx, req.Container, p, dst); err != nil {
			return err
		}
		index.WriteString(dst + "\n")
	}
	tmp, err := os.CreateTemp("", "relay-index-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, _ = tmp.WriteString(index.String())
	tmp.Close()
	if err := r.copyInto(ctx, req.Container, tmp.Name(), base+".index"); err != nil {
		return err
	}
	first := path.Base(base) + ".000001"
	lastName := fmt.Sprintf("%s.%06d", path.Base(base), len(paths))
	// Replication is reset however the replay ends: the restored database is no replica.
	defer func() {
		_, _ = r.mysqlSQL(context.Background(), req.Container, "STOP REPLICA; RESET REPLICA ALL")
	}()
	if _, err := r.mysqlSQL(ctx, req.Container, fmt.Sprintf(
		"CHANGE REPLICATION SOURCE TO SOURCE_HOST='servera-pitr', RELAY_LOG_FILE='%s', RELAY_LOG_POS=%d; START REPLICA SQL_THREAD UNTIL RELAY_LOG_FILE='%s', RELAY_LOG_POS=%d",
		first, req.StartPos, lastName, stopPos)); err != nil {
		return err
	}
	for {
		// The applier's error, from its workers or its coordinator (whichever the server runs), then
		// its state: OFF once it reached the position.
		out, err := r.mysqlSQL(ctx, req.Container, `SELECT LAST_ERROR_MESSAGE FROM performance_schema.replication_applier_status_by_worker WHERE LAST_ERROR_MESSAGE <> ''
			UNION ALL SELECT LAST_ERROR_MESSAGE FROM performance_schema.replication_applier_status_by_coordinator WHERE LAST_ERROR_MESSAGE <> '' LIMIT 1`)
		if err != nil {
			return err
		}
		if msg := strings.TrimSpace(out); msg != "" {
			return fmt.Errorf("replay: %s", msg)
		}
		state, err := r.mysqlSQL(ctx, req.Container, "SELECT SERVICE_STATE FROM performance_schema.replication_applier_status WHERE CHANNEL_NAME = ''")
		if err != nil {
			return err
		}
		if strings.TrimSpace(state) == "OFF" {
			return nil // stopped at the position
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// waitMySQL waits until a new database answers on TCP twice, a few seconds apart: its image starts
// a temporary server without networking to initialize, then the real one.
func (r *Runtime) waitMySQL(ctx context.Context, container string) error {
	ok := 0
	for deadline := time.Now().Add(5 * time.Minute); time.Now().Before(deadline); {
		if _, err := r.mysqlSQL(ctx, container, "SELECT 1"); err == nil {
			if ok++; ok == 2 {
				return nil
			}
		} else {
			ok = 0
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
	return errors.New("the restored database did not accept connections within 5 minutes")
}
