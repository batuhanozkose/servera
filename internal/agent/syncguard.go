package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// The sync guard (ADR 0032): a Postgres primary with a standby commits synchronously while the
// standby streams, so a failover loses no committed transaction, and stops waiting for it the moment
// it does not, so the primary never blocks on a standby that is gone. It runs on the primary's own
// node, every 2 seconds, and needs no control plane: a node cut off from everything else must still
// stop waiting.

const (
	syncGuardEvery = 2 * time.Second
	// syncAfter is how long a standby must stream, caught up, before commits wait for it again.
	syncAfter = 10 * time.Second
	// syncMaxLag: a standby further behind than this is still catching up.
	syncMaxLag = 16 << 20
)

type syncGuard struct {
	mu sync.Mutex
	// streamingSince is when each primary's standby was last seen to start streaming caught up.
	streamingSince map[string]time.Time
	// synced are the containers whose synchronous_standby_names the guard set, so it can clear them
	// when they no longer have a standby; apps is each one's standby name. Both are kept in file, so
	// an agent that restarts without a control plane still knows them.
	synced map[string]bool
	apps   map[string]string
	file   string
}

func (g *syncGuard) load() {
	g.apps = map[string]string{}
	raw, err := os.ReadFile(g.file)
	if err != nil {
		return
	}
	_ = json.Unmarshal(raw, &g.apps)
	for name := range g.apps {
		g.synced[name] = true
	}
}

// save writes the synchronous primaries; g.mu must be held.
func (g *syncGuard) save() {
	raw, _ := json.Marshal(g.apps)
	tmp := g.file + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err == nil {
		_ = os.Rename(tmp, g.file)
	}
}

// syncDecision says what synchronous_standby_names should be, from what the primary reports.
// current is its value now; streaming and lag describe the standby; since is when it started
// streaming caught up (zero when it is not). It returns the value to set, or current to leave it.
func syncDecision(want, current string, streaming bool, lag int64, since, now time.Time) string {
	if want == "" || !streaming || lag > syncMaxLag {
		return "" // nothing to wait for: never block on a standby that does not keep up
	}
	if current == want || (!since.IsZero() && now.Sub(since) >= syncAfter) {
		return want
	}
	return current
}

func (a *Agent) syncGuardLoop(ctx context.Context) {
	g := &syncGuard{streamingSince: map[string]time.Time{}, synced: map[string]bool{}, file: filepath.Join(a.cfg.DataDir, "sync-guard.json")}
	g.load()
	t := time.NewTicker(syncGuardEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		a.desiredMu.Lock()
		ds := a.desired
		a.desiredMu.Unlock()
		wanted := map[string]string{}
		if ds != nil {
			for _, w := range ds.Workloads {
				if w.SyncStandby != "" {
					wanted[w.Name] = w.SyncStandby
				}
			}
		}
		// Without a desired state (the agent restarted while the control plane is out of reach), the
		// primaries it made synchronous keep their standby, but stop waiting if it does not stream.
		g.mu.Lock()
		for name, app := range g.apps {
			if _, ok := wanted[name]; !ok && ds == nil {
				wanted[name] = app
			}
		}
		g.mu.Unlock()
		g.mu.Lock()
		for name := range g.synced {
			if _, ok := wanted[name]; !ok {
				wanted[name] = "" // it had a standby and has none now: stop waiting
			}
		}
		g.mu.Unlock()
		// A primary with automatic takeover is its register's guard's (ADR 0033): forget it here,
		// without touching its setting.
		g.mu.Lock()
		forgot := false
		for name := range wanted {
			if a.takeover.Manages(name) {
				delete(wanted, name)
				if g.synced[name] || g.apps[name] != "" {
					delete(g.synced, name)
					delete(g.apps, name)
					forgot = true
				}
			}
		}
		if forgot {
			g.save()
		}
		g.mu.Unlock()
		for name, want := range wanted {
			a.guardOne(ctx, g, name, want)
		}
	}
}

// guardOne reads one primary's standby and sets synchronous_standby_names when it must change.
func (a *Agent) guardOne(ctx context.Context, g *syncGuard, name, want string) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	app := want
	if app == "" {
		app = "-"
	}
	out, err := a.runtime.psqlLocal(ctx, name, `SELECT coalesce((SELECT state || '|' || coalesce(pg_wal_lsn_diff(sent_lsn, replay_lsn), 0)::bigint
		FROM pg_stat_replication WHERE application_name = '`+app+`' LIMIT 1), '') || '#' || current_setting('synchronous_standby_names')`)
	if err != nil {
		return // not running, or not answering: nothing to decide
	}
	repl, current, _ := strings.Cut(strings.TrimSpace(out), "#")
	state, lagS, _ := strings.Cut(repl, "|")
	lag, _ := strconv.ParseInt(lagS, 10, 64)
	streaming := state == "streaming"
	now := time.Now()
	g.mu.Lock()
	since := g.streamingSince[name]
	if streaming && lag <= syncMaxLag {
		if since.IsZero() {
			g.streamingSince[name] = now
			since = now
		}
	} else {
		delete(g.streamingSince, name)
		since = time.Time{}
	}
	g.mu.Unlock()
	next := syncDecision(want, current, streaming, lag, since, now)
	if next == current {
		return
	}
	value := "''"
	if next != "" {
		value = "'" + next + "'"
	}
	if _, err := a.runtime.psqlLocal(ctx, name, `ALTER SYSTEM SET synchronous_standby_names = `+value, `SELECT pg_reload_conf()`); err != nil {
		a.log.Warn("sync guard: could not change synchronous_standby_names", "container", name, "err", err)
		return
	}
	g.mu.Lock()
	if next == "" {
		delete(g.synced, name)
		delete(g.apps, name)
	} else {
		g.synced[name] = true
		g.apps[name] = next
	}
	g.save()
	g.mu.Unlock()
	if next == "" {
		a.log.Warn("standby not streaming: commits no longer wait for it", "container", name, "state", state, "lag", lag)
	} else {
		a.log.Info("standby streaming: commits wait for it", "container", name)
	}
}

// psqlLocal runs statements as the database's own superuser inside its container, over the local
// socket, each in a transaction of its own (ALTER SYSTEM refuses to run inside one with others).
func (r *Runtime) psqlLocal(ctx context.Context, container string, stmts ...string) (string, error) {
	cmd := []string{"sh", "-c", `exec psql -U "$POSTGRES_USER" -d postgres -X -Atq -v ON_ERROR_STOP=1 "$@"`, "sh"}
	for _, st := range stmts {
		cmd = append(cmd, "-c", st)
	}
	res, err := r.ExecCapture(ctx, protocol.ExecCaptureRequest{Container: container, Cmd: cmd})
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", &execError{code: res.ExitCode, stderr: res.Stderr}
	}
	return res.Stdout, nil
}

type execError struct {
	code   int
	stderr string
}

func (e *execError) Error() string {
	return "exit " + strconv.Itoa(e.code) + ": " + strings.TrimSpace(e.stderr)
}
