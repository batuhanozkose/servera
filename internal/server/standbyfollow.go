package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/tayfunerbilen/servera/internal/model"
	"github.com/tayfunerbilen/servera/internal/protocol"
)

// A standby follows its database (ADR 0032): it runs the database's exact image, start command and
// extensions. A deployment of the database that changes them moves the standby first, PostgreSQL's
// order for an update (a newer standby replays an older primary's WAL, not the other way round),
// and refuses to stop the database if the standby cannot run them. Moving back to an older release
// goes the other way: the database first, then the standby. standbyWatch catches up whatever did
// not happen then (the standby's server was offline, the database was restored after a failed
// deployment), and restarts a standby whose replay paused because the database now runs with
// higher settings than it has.

const (
	// followHealthTimeout bounds how long a standby that already has its data may take to start on
	// a new image or settings before the database's deployment gives up.
	followHealthTimeout = 15 * 60
	// standbyWatchEvery is how often standbyWatch looks at every standby.
	standbyWatchEvery = 30 * time.Second
	// followRetryAfter: a follow that failed is not tried again for the same image and settings
	// sooner than this.
	followRetryAfter = time.Hour
)

// noStandbyFirst are the deployments of a database that never wait for its standby: they bring a
// database back (a restore after a failed deployment, a failover, a recovery) or move it.
var noStandbyFirst = []string{"restore", "failover", "rebuild", "recover", "move", "move-rollback", "standby-follow"}

func pgExtensions(cfg model.ServiceConfig) []string {
	if cfg.Database == nil {
		return nil
	}
	return cfg.Database.Extensions
}

// standbyLags says how the standby's deployment differs from what its database's deployment db
// runs, or "" when it runs the same.
func standbyLags(standby, db Deployment) string {
	if db.Image == "" {
		return ""
	}
	if standby.Image != db.Image {
		return "image"
	}
	want := standbyConfigOf(db.Config)
	if startManaged.ReplaceAllString(standby.Config.Deploy.StartCommand, "") != startManaged.ReplaceAllString(want.Deploy.StartCommand, "") {
		return "start command"
	}
	if !slices.Equal(pgExtensions(standby.Config), pgExtensions(db.Config)) {
		return "extensions"
	}
	return ""
}

// syncStandbyConfig records, as the standby's settings, what it runs once it follows the database's
// deployment db: a later deployment of the standby (a restart elsewhere, a restore) starts from them.
// Only a standby that runs them gets them, so a follow that failed leaves nothing half-changed.
func (s *Server) syncStandbyConfig(ctx context.Context, sb Service, envID uuid.UUID, db Deployment) {
	inst, err := s.store.GetInstance(ctx, sb.ID, envID)
	if err != nil {
		return
	}
	want := standbyConfigOf(db.Config)
	have, _ := json.Marshal(inst.Config)
	next, _ := json.Marshal(want)
	if string(have) != string(next) {
		if err := s.store.UpdateInstanceConfig(ctx, sb.ID, envID, want); err != nil {
			s.log.Warn("standby: could not record its settings", "standby", sb.Name, "err", err)
		}
	}
}

// newStandbyFollow creates the standby's deployment of the database's deployment db: its exact
// image, with the standby's configuration from db's (standbyConfigOf), on node. claimed creates it
// already building, for the deployer to run at once in the caller's goroutine; otherwise it is
// queued.
func (s *Server) newStandbyFollow(ctx context.Context, sb Service, envID uuid.UUID, db Deployment, node uuid.UUID, claimed bool) (Deployment, error) {
	dcfg := standbyConfigOf(db.Config)
	dcfg.Deploy.HealthcheckTimeout = followHealthTimeout // the data is there: no copy to wait for
	name, digest := splitImage(db.Image)
	d := Deployment{ServiceID: sb.ID, EnvironmentID: envID, Trigger: "standby-follow", Config: dcfg,
		Source: DeploymentSource{Image: name, Digest: digest}, NodeID: &node}
	var err error
	if claimed {
		err = s.store.CreateClaimedDeployment(ctx, &d)
	} else {
		err = s.store.CreateDeployment(ctx, &d)
	}
	if err != nil {
		return d, err
	}
	if eff := effectiveConfig(sb, dcfg); eff.Deploy.StartCommand != dcfg.Deploy.StartCommand {
		d.Config = eff
		if err := s.store.SetDeploymentConfig(ctx, d.ID, eff); err != nil {
			return d, err
		}
	}
	return d, nil
}

// standbyBusy says whether a deployment of the service is under way.
func (s *Server) standbyBusy(ctx context.Context, serviceID, envID uuid.UUID) bool {
	var n int
	_ = s.store.db.QueryRow(ctx, `SELECT count(*) FROM deployments WHERE service_id=$1 AND environment_id=$2
		AND status IN ('queued','building','deploying')`, serviceID, envID).Scan(&n)
	return n > 0
}

// pgRelease is the PostgreSQL release an image runs, as major and minor, from a probe on node.
func (s *Server) pgRelease(ctx context.Context, node uuid.UUID, image string) (int, int, bool) {
	pctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	probe, err := s.pgProbe(pctx, node, protocol.PGProbeRequest{Image: image})
	if err != nil {
		return 0, 0, false
	}
	m := pgReleaseRe.FindStringSubmatch(strings.TrimPrefix(probe.Version, "postgres (PostgreSQL) "))
	if m == nil {
		return 0, 0, false
	}
	return mustAtoi(m[1]), mustAtoi(m[2]), true
}

// olderRelease says whether the database's deployment dep goes back to an older PostgreSQL release
// than the standby runs. Unknown counts as not older: an update is the usual case.
func (d *deployer) olderRelease(ctx context.Context, dep Deployment, dbNode uuid.UUID, standby Deployment) bool {
	if standby.Image == dep.Image || standby.NodeID == nil {
		return false
	}
	newMaj, newMin, ok1 := d.srv.pgRelease(ctx, dbNode, dep.Image)
	oldMaj, oldMin, ok2 := d.srv.pgRelease(ctx, *standby.NodeID, standby.Image)
	return ok1 && ok2 && newMaj == oldMaj && newMin < oldMin
}

// standbyFirst moves the database's standby to what the deployment dep runs before the database is
// stopped (see above). An error fails dep, and the database keeps running as it was. It returns nil
// when there is nothing to move, or when the standby is not running or moves after the database.
func (d *deployer) standbyFirst(ctx context.Context, dep Deployment, sv Service, dbNode uuid.UUID) error {
	if sv.Kind != "database" || engineOf(sv.Template) != "postgres" || sv.StandbyOf != nil || slices.Contains(noStandbyFirst, dep.Trigger) {
		return nil
	}
	sb, err := d.srv.store.StandbyOf(ctx, sv.ID, dep.EnvironmentID)
	if err != nil {
		return nil
	}
	cur, err := d.srv.store.GetDeployment(ctx, dep.ID)
	if err != nil {
		return err
	}
	dep.Config = cur.Config // as the image checks left it
	sdep, err := d.srv.store.ActiveDeployment(ctx, sb.ID, dep.EnvironmentID)
	if err != nil || sdep.Status != "active" || sdep.NodeID == nil || !d.srv.hub.Online(*sdep.NodeID) {
		d.logf(dep.ID, "deploy", "The standby %s is not running: it follows the database once it runs again", sb.Name)
		return nil
	}
	what := standbyLags(sdep, dep)
	if what == "" {
		return nil
	}
	if d.srv.standbyBusy(ctx, sb.ID, dep.EnvironmentID) {
		d.logf(dep.ID, "deploy", "The standby %s is being deployed: it follows the database after it", sb.Name)
		return nil
	}
	if d.olderRelease(ctx, dep, dbNode, sdep) {
		d.logf(dep.ID, "deploy", "Going back to an older PostgreSQL release: the database first, then its standby %s", sb.Name)
		return nil
	}
	d.logf(dep.ID, "deploy", "The standby %s moves to this %s first (PostgreSQL's order: a standby is updated before its database)", sb.Name, what)
	follow, err := d.srv.newStandbyFollow(ctx, sb, dep.EnvironmentID, dep, *sdep.NodeID, true)
	if err != nil {
		return fmt.Errorf("move the standby first: %w", err)
	}
	d.logf(follow.ID, "build", "Following the database %s, before it is deployed", sv.Name)
	// The standby's deployment runs to its end even if the database's is cancelled meanwhile: cut
	// short, it would be left starting, with nothing watching it.
	d.process(context.WithoutCancel(ctx), follow)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	got, err := d.srv.store.GetDeployment(ctx, follow.ID)
	if err != nil || got.Status != "active" {
		detail := "it did not start"
		if err == nil && got.StatusDetail != "" {
			detail = got.StatusDetail
		}
		return fmt.Errorf("the standby %s could not run this deployment's image and settings (%s); the database keeps running as it was. "+
			"See the standby's deployment log, or remove the standby to update the database without it", sb.Name, detail)
	}
	d.srv.syncStandbyConfig(ctx, sb, dep.EnvironmentID, dep)
	d.logf(dep.ID, "deploy", "The standby %s runs it; now the database", sb.Name)
	return nil
}

// standbyWatch is the control plane's look at every standby, every standbyWatchEvery.
type standbyWatch struct {
	mu sync.Mutex
	// followed is the image and command last followed per standby, and when: a failed follow is
	// not tried again at once.
	followed map[uuid.UUID]followTry
	// restarted is when a standby was last restarted for its settings.
	restarted map[uuid.UUID]time.Time
}

type followTry struct {
	target string
	at     time.Time
}

func (s *Server) runStandbyWatch(ctx context.Context) {
	w := &standbyWatch{followed: map[uuid.UUID]followTry{}, restarted: map[uuid.UUID]time.Time{}}
	t := time.NewTicker(standbyWatchEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		rows, err := s.store.db.Query(ctx, `SELECT s.id, i.environment_id FROM services s
			JOIN service_instances i ON i.service_id = s.id
			JOIN environments e ON e.id = i.environment_id AND e.deleted_at IS NULL
			WHERE s.standby_of IS NOT NULL AND s.deleted_at IS NULL`)
		if err != nil {
			continue
		}
		type pair struct{ sb, env uuid.UUID }
		var all []pair
		for rows.Next() {
			var p pair
			if rows.Scan(&p.sb, &p.env) == nil {
				all = append(all, p)
			}
		}
		rows.Close()
		for _, p := range all {
			if ctx.Err() != nil {
				return
			}
			s.watchStandby(ctx, w, p.sb, p.env)
		}
	}
}

// watchStandby brings one standby in step with its database, or restarts it when its replay paused
// for the database's higher settings. Both need the database and the standby running, on servers
// that are connected, and no deployment of either under way.
func (s *Server) watchStandby(ctx context.Context, w *standbyWatch, sbID, envID uuid.UUID) {
	sb, err := s.store.GetService(ctx, sbID)
	if err != nil || sb.StandbyOf == nil {
		return
	}
	db, err := s.store.GetService(ctx, *sb.StandbyOf)
	if err != nil {
		return
	}
	ddep, err1 := s.store.ActiveDeployment(ctx, db.ID, envID)
	sdep, err2 := s.store.ActiveDeployment(ctx, sb.ID, envID)
	if err1 != nil || err2 != nil || ddep.Status != "active" || sdep.Status != "active" || ddep.NodeID == nil || sdep.NodeID == nil ||
		!s.hub.Online(*ddep.NodeID) || !s.hub.Online(*sdep.NodeID) || s.standbyBusy(ctx, db.ID, envID) || s.standbyBusy(ctx, sb.ID, envID) {
		return
	}
	if what := standbyLags(sdep, ddep); what != "" {
		target := ddep.Image + "\x00" + standbyConfigOf(ddep.Config).Deploy.StartCommand + "\x00" + strings.Join(pgExtensions(ddep.Config), ",")
		w.mu.Lock()
		last := w.followed[sb.ID]
		if last.target == target && time.Since(last.at) < followRetryAfter {
			w.mu.Unlock()
			return
		}
		w.followed[sb.ID] = followTry{target: target, at: time.Now()}
		w.mu.Unlock()
		d, err := s.newStandbyFollow(ctx, sb, envID, ddep, *sdep.NodeID, false)
		if err != nil {
			s.log.Warn("standby: could not follow its database", "standby", sb.Name, "err", err)
			return
		}
		s.deployer.logf(d.ID, "build", "Following the database %s, which runs another %s", db.Name, what)
		s.deployer.kick()
		return
	}
	s.syncStandbyConfig(ctx, sb, envID, ddep)
	s.restartPausedStandby(ctx, w, sb, db, sdep, ddep, envID)
}

// restartPausedStandby restarts a standby whose replay paused because its database now runs with a
// higher value of one of hotStandbySettings (set with ALTER SYSTEM and a restart): PostgreSQL pauses
// replay then, and the standby reads the database's values as it starts again.
func (s *Server) restartPausedStandby(ctx context.Context, w *standbyWatch, sb, db Service, sdep, ddep Deployment, envID uuid.UUID) {
	env, err := s.store.GetEnvironment(ctx, envID)
	if err != nil {
		return
	}
	settings := func(t *dbTarget, paused string) []string {
		q := `\pset format unaligned
\pset tuples_only on
SELECT ` + paused
		for _, hs := range hotStandbySettings {
			q += ` || '|' || current_setting(` + pgLit(hs[0]) + `)`
		}
		out, _, err := s.pgRun(ctx, t, q+";\n", 10*time.Second)
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimSpace(out), "|")
	}
	have := settings(&dbTarget{sv: sb, env: env, dep: sdep, engine: "postgres"},
		`(pg_is_in_recovery() AND pg_get_wal_replay_pause_state() <> 'not paused')::text`)
	if len(have) != len(hotStandbySettings)+1 || have[0] != "true" {
		return
	}
	want := settings(&dbTarget{sv: db, env: env, dep: ddep, engine: "postgres"}, `'db'`)
	if len(want) != len(hotStandbySettings)+1 {
		return
	}
	var higher []string
	for i, hs := range hotStandbySettings {
		if mustAtoi(want[i+1]) > mustAtoi(have[i+1]) {
			higher = append(higher, fmt.Sprintf("%s %s (the standby has %s)", hs[0], want[i+1], have[i+1]))
		}
	}
	if len(higher) == 0 {
		return // paused by hand: left as it is
	}
	w.mu.Lock()
	if time.Since(w.restarted[sb.ID]) < 5*time.Minute {
		w.mu.Unlock()
		return
	}
	w.restarted[sb.ID] = time.Now()
	w.mu.Unlock()
	s.deployer.logf(sdep.ID, "deploy", "Replay paused: the database %s now runs with %s. Restarting the standby, which takes the database's settings as it starts",
		db.Name, strings.Join(higher, ", "))
	rctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := s.hub.RequestOK(rctx, *sdep.NodeID, protocol.RequestRestart, protocol.RestartRequest{DeploymentID: sdep.ID.String()}, nil, nil); err != nil {
		s.deployer.logf(sdep.ID, "deploy", "Could not restart the standby: %v", err)
	}
}
