package server

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/robfig/cron/v3"

	"github.com/tayfunerbilen/servera/internal/model"
	"github.com/tayfunerbilen/servera/internal/protocol"
)

// The deployer runs the deployment pipeline:
//
//	queued → building (clone + build, or use the given image) → [pre-deploy command]
//	       → deploying (containers start next to the current ones, health checks run)
//	       → active (traffic switches; the previous deployment drains and is removed)
//
// A failure at any step leaves the previous deployment serving traffic. State lives in
// the database, so a control-plane restart requeues interrupted builds and resumes
// watching deployments that were starting.

const maxConcurrentBuilds = 2

type deployer struct {
	srv  *Server
	wake chan struct{}

	mu      sync.Mutex
	running map[uuid.UUID]context.CancelFunc
}

func newDeployer(s *Server) *deployer {
	return &deployer{srv: s, wake: make(chan struct{}, 1), running: map[uuid.UUID]context.CancelFunc{}}
}

func (d *deployer) kick() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *deployer) cancel(id uuid.UUID) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if c, ok := d.running[id]; ok {
		c()
	}
}

func (d *deployer) run(ctx context.Context) {
	if n, err := d.srv.store.RequeueInterrupted(ctx); err == nil && n > 0 {
		d.srv.log.Info("requeued interrupted builds", "count", n)
	}
	// Resume watching deployments that were starting when we stopped.
	if deps, err := d.srv.store.DeploymentsByStatus(ctx, "deploying"); err == nil {
		for _, dep := range deps {
			go d.watch(ctx, dep)
		}
	}
	sem := make(chan struct{}, maxConcurrentBuilds)
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		for {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			dep, err := d.srv.store.ClaimQueuedDeployment(ctx)
			if err != nil {
				<-sem
				if !errors.Is(err, ErrNotFound) {
					d.srv.log.Error("claim deployment", "err", err)
				}
				break
			}
			go func() {
				defer func() { <-sem }()
				d.process(ctx, dep)
			}()
		}
		select {
		case <-ctx.Done():
			return
		case <-d.wake:
		case <-t.C:
		}
	}
}

func (d *deployer) logf(dep uuid.UUID, stream, format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	_ = d.srv.store.AppendLogs(context.Background(), dep, stream, []LogLine{{TS: time.Now(), Stream: stream, Line: line}})
}

func (d *deployer) fail(dep Deployment, err error) {
	d.srv.log.Warn("deployment failed", "deployment", dep.ID, "err", err)
	d.logf(dep.ID, "deploy", "✖ %s", err)
	_ = d.srv.store.SetDeploymentStatus(context.Background(), dep.ID, "failed", err.Error())
	d.srv.hub.PushAll(context.Background())
}

func (d *deployer) process(parent context.Context, dep Deployment) {
	ctx, cancel := context.WithTimeout(parent, 60*time.Minute)
	d.mu.Lock()
	d.running[dep.ID] = cancel
	d.mu.Unlock()
	defer func() {
		cancel()
		d.mu.Lock()
		delete(d.running, dep.ID)
		d.mu.Unlock()
	}()

	if ids, err := d.srv.store.SupersedeQueued(ctx, dep); err == nil {
		for _, id := range ids {
			d.cancel(id)
		}
	}
	sv, err := d.srv.store.GetService(ctx, dep.ServiceID)
	if err != nil {
		d.fail(dep, fmt.Errorf("service not found"))
		return
	}
	cfg := dep.Config.Defaults()

	nodeID, err := d.srv.placeService(ctx, dep.ServiceID, dep.EnvironmentID)
	if err != nil {
		d.fail(dep, err)
		return
	}
	dep.NodeID = &nodeID
	_ = d.srv.store.SetDeploymentNode(ctx, dep.ID, nodeID)

	env, warnings, err := d.srv.ResolvedEnv(ctx, sv.ProjectID, dep.EnvironmentID, dep.ServiceID, &dep.ID)
	if err != nil {
		d.fail(dep, fmt.Errorf("resolve variables: %w", err))
		return
	}
	for _, w := range warnings {
		d.logf(dep.ID, "build", "warning: %s", w)
	}
	portDefaulted := false
	if cfg.Networking.Port == 0 && sv.Kind == "app" {
		if _, ok := env["PORT"]; !ok {
			env["PORT"], portDefaulted = "8080", true
		}
	}

	// Build or resolve the image.
	switch cfg.Source.Type {
	case model.SourceRepo:
		repoURL, _ := model.NormalizeRepoURL(cfg.Source.Repo)
		image := fmt.Sprintf("servera/%s:%s", dep.ServiceID, dep.ID)
		req := protocol.BuildRequest{
			DeploymentID: dep.ID.String(), RepoURL: repoURL, Branch: cfg.Source.Branch, Commit: dep.Source.Commit,
			RootDir: cfg.Source.RootDir, Builder: cfg.Build.Builder, DockerfilePath: cfg.Build.DockerfilePath,
			BuildCommand: cfg.Build.BuildCommand, StartCommand: cfg.Deploy.StartCommand, Env: env, Image: image,
			GitToken: d.srv.cfg.GitHubToken,
		}
		var res protocol.BuildResult
		err := d.srv.hub.RequestOK(ctx, nodeID, protocol.RequestBuild, req, func(lines []protocol.LogLine) {
			out := make([]LogLine, len(lines))
			for i, l := range lines {
				out[i] = LogLine{TS: l.TS, Stream: "build", Line: l.Line}
			}
			_ = d.srv.store.AppendLogs(context.Background(), dep.ID, "build", out)
		}, &res)
		if err != nil {
			if ctx.Err() != nil {
				d.logf(dep.ID, "build", "Build cancelled")
				return
			}
			d.fail(dep, err)
			return
		}
		dep.Image = res.Image
		dep.Source = DeploymentSource{Repo: cfg.Source.Repo, Branch: cfg.Source.Branch, Commit: res.Commit, Message: res.Message}
	case model.SourceImage:
		dep.Image = cfg.Source.Image
		dep.Source = DeploymentSource{Image: cfg.Source.Image}
		d.logf(dep.ID, "build", "Using image %s", cfg.Source.Image)
		var insp protocol.InspectImageResult
		if err := d.srv.hub.RequestOK(ctx, nodeID, protocol.RequestInspectImage, protocol.InspectImageRequest{Image: cfg.Source.Image},
			func(lines []protocol.LogLine) {
				for _, l := range lines {
					d.logf(dep.ID, "build", "%s", l.Line)
				}
			}, &insp); err != nil {
			d.fail(dep, fmt.Errorf("pull image: %w", err))
			return
		}
		// Without a configured port or PORT variable, use the port the image exposes.
		if portDefaulted && len(insp.ExposedPorts) > 0 {
			env["PORT"] = strconv.Itoa(insp.ExposedPorts[0])
			d.logf(dep.ID, "build", "Image exposes port %d; routing traffic there (set a port in settings to override)", insp.ExposedPorts[0])
		}
	default:
		d.fail(dep, errors.New("the service has no source; connect a repository or an image"))
		return
	}
	if err := d.srv.store.SetDeploymentBuilt(ctx, dep.ID, dep.Image, dep.Source); err != nil {
		d.fail(dep, err)
		return
	}
	if err := d.srv.store.SetDeploymentEnv(ctx, dep.ID, env); err != nil {
		d.fail(dep, err)
		return
	}

	// Check the deployment was not superseded or cancelled while building.
	if cur, err := d.srv.store.GetDeployment(ctx, dep.ID); err != nil || cur.Status != "building" {
		return
	}

	if cfg.Deploy.PreDeployCommand != "" {
		d.logf(dep.ID, "deploy", "Running pre-deploy command: %s", cfg.Deploy.PreDeployCommand)
		var res protocol.ExecResult
		err := d.srv.hub.RequestOK(ctx, nodeID, protocol.RequestExec, protocol.ExecRequest{
			Name: "srv-predeploy-" + compactID(dep.ID), Image: dep.Image, Command: []string{cfg.Deploy.PreDeployCommand},
			Env: env, Network: networkName(dep.EnvironmentID), Timeout: 1800, MemoryMB: cfg.Deploy.Resources.MemoryMB,
		}, func(lines []protocol.LogLine) {
			out := make([]LogLine, len(lines))
			for i, l := range lines {
				out[i] = LogLine{TS: l.TS, Stream: "deploy", Line: l.Line}
			}
			_ = d.srv.store.AppendLogs(context.Background(), dep.ID, "deploy", out)
		}, &res)
		if err == nil && res.ExitCode != 0 {
			err = fmt.Errorf("pre-deploy command exited with code %d", res.ExitCode)
		}
		if err != nil {
			d.fail(dep, err)
			return
		}
	}

	if cfg.Deploy.CronSchedule != "" {
		// Cron services have no long-running container: the image is ready for the scheduler.
		_ = d.srv.store.ActivateDeployment(ctx, dep)
		d.logf(dep.ID, "deploy", "Cron schedule %q is active", cfg.Deploy.CronSchedule)
		return
	}

	if err := d.srv.store.SetDeploymentStatus(ctx, dep.ID, "deploying", "starting containers"); err != nil {
		d.fail(dep, err)
		return
	}
	d.logf(dep.ID, "deploy", "Starting %d container(s)", max(cfg.Deploy.Replicas, 1))
	// The old deployment of a service with a volume must stop before the new one starts:
	// two database processes must never open the same data directory.
	if vols, _ := d.srv.store.ServiceVolumes(ctx, dep.ServiceID, dep.EnvironmentID); len(vols) > 0 {
		if err := d.stopPrevious(ctx, dep); err != nil {
			d.fail(dep, err)
			return
		}
	}
	d.srv.hub.Push(ctx, nodeID)
	dep.Status = "deploying"
	d.watch(parent, dep)
}

// stopPrevious marks the currently active deployment removed and waits until its
// containers are gone from the node.
func (d *deployer) stopPrevious(ctx context.Context, dep Deployment) error {
	prev, err := d.srv.store.ActiveDeployment(ctx, dep.ServiceID, dep.EnvironmentID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	d.logf(dep.ID, "deploy", "Stopping the previous deployment (the service has a volume)")
	if err := d.srv.store.SetDeploymentStatus(ctx, prev.ID, "removed", "replaced by a newer deployment"); err != nil {
		return err
	}
	// Remove the drain window for this deployment: it must stop now.
	_, _ = d.srv.store.db.Exec(ctx, `UPDATE deployments SET finished_at=now() - interval '1 hour' WHERE id=$1`, prev.ID)
	if prev.NodeID != nil {
		d.srv.hub.Push(ctx, *prev.NodeID)
	}
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		if len(d.srv.hub.WorkloadStatuses(prev.ID)) == 0 {
			return nil
		}
		time.Sleep(time.Second)
	}
	return errors.New("the previous deployment did not stop within 2 minutes")
}

// watch waits for a deploying deployment's containers to become healthy, then switches
// traffic. It returns when the deployment is active, failed or superseded.
func (d *deployer) watch(ctx context.Context, dep Deployment) {
	cfg := dep.Config.Defaults()
	timeout := time.Duration(cfg.Deploy.HealthcheckTimeout+60) * time.Second
	deadline := time.Now().Add(timeout)
	want := max(cfg.Deploy.Replicas, 1)
	if vols, _ := d.srv.store.ServiceVolumes(ctx, dep.ServiceID, dep.EnvironmentID); len(vols) > 0 {
		want = 1
	}
	lastDetail := ""
	for {
		cur, err := d.srv.store.GetDeployment(ctx, dep.ID)
		if err != nil || cur.Status != "deploying" {
			return
		}
		healthy, failed, detail := 0, false, ""
		for _, w := range d.srv.hub.WorkloadStatuses(dep.ID) {
			switch w.State {
			case protocol.StateHealthy:
				healthy++
			case protocol.StateFailed, protocol.StateExited:
				failed = true
				detail = firstNonEmpty(w.Detail, fmt.Sprintf("container exited with code %d", w.ExitCode))
				if w.OOMKilled {
					detail = "container was killed: out of memory"
				}
			default:
				detail = w.Detail
			}
		}
		if detail != "" && detail != lastDetail && detail != "starting" {
			d.logf(dep.ID, "deploy", "%s", detail)
			lastDetail = detail
		}
		switch {
		case failed:
			d.fail(cur, fmt.Errorf("deployment failed: %s", detail))
			return
		case healthy >= want:
			if err := d.srv.store.ActivateDeployment(ctx, cur); err != nil {
				d.fail(cur, err)
				return
			}
			d.logf(dep.ID, "deploy", "✔ Deployment is live")
			d.srv.hub.PushAll(ctx)
			go func() {
				// Remove the drained previous deployment once its grace period is over.
				time.Sleep(time.Duration(cfg.Deploy.DrainSeconds+2) * time.Second)
				d.srv.hub.PushAll(context.Background())
			}()
			return
		case time.Now().After(deadline):
			d.fail(cur, errors.New("deployment did not become healthy in time"))
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

// onNodeStatus reacts to a node's reported workload states: an active deployment whose
// containers stopped is marked crashed (and back to active when it recovers).
func (s *Server) onNodeStatus(nodeID uuid.UUID, st protocol.NodeStatus) {
	ctx := context.Background()
	byDep := map[string][]protocol.WorkloadStatus{}
	for _, w := range st.Workloads {
		byDep[w.DeploymentID] = append(byDep[w.DeploymentID], w)
	}
	for depID, ws := range byDep {
		id, err := uuid.Parse(depID)
		if err != nil {
			continue
		}
		crashed := true
		for _, w := range ws {
			if w.State == protocol.StateHealthy || w.State == protocol.StateStarting {
				crashed = false
			}
		}
		_, err = s.store.db.Exec(ctx, `UPDATE deployments SET status=CASE WHEN $2 THEN 'crashed' ELSE 'active' END,
			status_detail=CASE WHEN $2 THEN $3 ELSE '' END, updated_at=now()
			WHERE id=$1 AND ((status='active' AND $2) OR (status='crashed' AND NOT $2))`, id, crashed, crashDetail(ws))
		if err != nil {
			s.log.Error("update deployment health", "err", err)
		}
	}
}

func crashDetail(ws []protocol.WorkloadStatus) string {
	for _, w := range ws {
		if w.OOMKilled {
			return "out of memory"
		}
		if w.State == protocol.StateExited || w.State == protocol.StateFailed {
			return firstNonEmpty(w.Detail, fmt.Sprintf("exited with code %d", w.ExitCode))
		}
	}
	return ""
}

// placeService returns the node a service instance runs on. Stateful services stay on
// the node that holds their volume; others keep their node, or go to the least-loaded
// online node.
func (s *Server) placeService(ctx context.Context, serviceID, envID uuid.UUID) (uuid.UUID, error) {
	inst, err := s.store.GetInstance(ctx, serviceID, envID)
	if err != nil {
		return uuid.Nil, err
	}
	vols, err := s.store.ServiceVolumes(ctx, serviceID, envID)
	if err != nil {
		return uuid.Nil, err
	}
	for _, v := range vols {
		if v.NodeID != nil {
			if !s.hub.Online(*v.NodeID) {
				return uuid.Nil, errors.New("the node holding this service's volume is offline")
			}
			return *v.NodeID, nil
		}
	}
	var node uuid.UUID
	if inst.NodeID != nil && s.hub.Online(*inst.NodeID) {
		node = *inst.NodeID
	} else {
		online := s.hub.OnlineNodes()
		if len(online) == 0 {
			return uuid.Nil, errors.New("no node is online to run this deployment")
		}
		node = s.leastLoaded(online)
	}
	if err := s.store.SetInstanceNode(ctx, serviceID, envID, node); err != nil {
		return uuid.Nil, err
	}
	for _, v := range vols {
		if err := s.store.SetVolumeNode(ctx, v.ID, node); err != nil {
			return uuid.Nil, err
		}
	}
	return node, nil
}

func (s *Server) leastLoaded(nodes []uuid.UUID) uuid.UUID {
	best, bestFree := nodes[0], -1.0
	for _, n := range nodes {
		st, ok := s.hub.NodeStatus(n)
		if !ok {
			continue
		}
		var used uint64
		for _, w := range st.Workloads {
			used += w.MemoryBytes
		}
		free := float64(st.Capacity.MemoryBytes) - float64(used)
		if free > bestFree {
			best, bestFree = n, free
		}
	}
	return best
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// ---- scheduler: cron services and backups ------------------------------------------------

func (s *Server) runScheduler(ctx context.Context) {
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)
	last := time.Now().Truncate(time.Minute)
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now().Truncate(time.Minute)
		if !now.After(last) {
			continue
		}
		prev := last
		last = now
		insts, err := s.store.ScheduledInstances(ctx)
		if err != nil {
			s.log.Error("scheduler", "err", err)
			continue
		}
		for _, si := range insts {
			due := func(expr string) bool {
				sch, err := parser.Parse(expr)
				return err == nil && !sch.Next(prev).After(now)
			}
			if si.Config.Backup.Schedule != "" && due(si.Config.Backup.Schedule) {
				go func() {
					if _, err := s.runBackup(context.Background(), si.ServiceID, si.EnvironmentID, "schedule"); err != nil {
						s.log.Warn("scheduled backup failed", "service", si.ServiceID, "err", err)
					}
				}()
			}
			if si.Config.Deploy.CronSchedule != "" && due(si.Config.Deploy.CronSchedule) {
				go s.runCron(context.Background(), si)
			}
		}
		go s.pruneBackups(context.Background())
	}
}

func (s *Server) runCron(ctx context.Context, si ServiceInstance) {
	dep, err := s.store.ActiveDeployment(ctx, si.ServiceID, si.EnvironmentID)
	if err != nil || dep.NodeID == nil {
		return
	}
	env, err := s.store.DeploymentEnv(ctx, dep.ID)
	if err != nil {
		return
	}
	cfg := dep.Config.Defaults()
	cmd := cfg.Deploy.StartCommand
	s.store.AppendLogs(ctx, dep.ID, "deploy", []LogLine{{TS: time.Now(), Stream: "deploy", Line: "Cron run started"}}) //nolint:errcheck
	var res protocol.ExecResult
	err = s.hub.RequestOK(ctx, *dep.NodeID, protocol.RequestExec, protocol.ExecRequest{
		Name: "srv-cron-" + compactID(dep.ID), Image: dep.Image, Command: []string{firstNonEmpty(cmd, "true")},
		Env: env, Network: networkName(dep.EnvironmentID), Timeout: 3600, MemoryMB: cfg.Deploy.Resources.MemoryMB,
	}, func(lines []protocol.LogLine) {
		out := make([]LogLine, len(lines))
		for i, l := range lines {
			out[i] = LogLine{TS: l.TS, Stream: "deploy", Line: l.Line}
		}
		_ = s.store.AppendLogs(context.Background(), dep.ID, "deploy", out)
	}, &res)
	msg := fmt.Sprintf("Cron run finished with exit code %d", res.ExitCode)
	if err != nil {
		msg = "Cron run failed: " + err.Error()
	}
	_ = s.store.AppendLogs(ctx, dep.ID, "deploy", []LogLine{{TS: time.Now(), Stream: "deploy", Line: msg}})
}

// runBackup takes a logical backup of a database service and records it.
func (s *Server) runBackup(ctx context.Context, serviceID, envID uuid.UUID, trigger string) (Backup, error) {
	sv, err := s.store.GetService(ctx, serviceID)
	if err != nil {
		return Backup{}, err
	}
	engine := engineOf(sv.Template)
	if engine == "" {
		return Backup{}, errors.New("backups are available for database services")
	}
	dep, err := s.store.ActiveDeployment(ctx, serviceID, envID)
	if err != nil || dep.NodeID == nil {
		return Backup{}, errors.New("the database is not running")
	}
	b, err := s.store.CreateBackup(ctx, serviceID, envID, trigger)
	if err != nil {
		return b, err
	}
	_ = s.store.SetBackupRunning(ctx, b.ID)
	env, err := s.store.DeploymentEnv(ctx, dep.ID)
	if err != nil {
		return b, err
	}
	ext := map[string]string{"postgres": "dump", "mysql": "sql.gz", "mongo": "archive.gz", "redis": "rdb"}[engine]
	// The full backup id makes the name unique; a time prefix alone is not (UUIDv7 prefixes are timestamps).
	target := fmt.Sprintf("%s/%s/%s-%s.%s", envID, serviceID, time.Now().UTC().Format("20060102T150405Z"), b.ID, ext)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	var res protocol.BackupResult
	err = s.hub.RequestOK(ctx, *dep.NodeID, protocol.RequestBackup, protocol.BackupRequest{
		BackupID: b.ID.String(), Engine: engine, Container: workloadName(sv.Slug, dep.ID, 0), Env: env, Target: target,
	}, nil, &res)
	if err != nil {
		_ = s.store.FinishBackup(context.Background(), b.ID, "failed", err.Error(), "", "", 0)
		b.Status, b.StatusDetail = "failed", err.Error()
		return b, err
	}
	_ = s.store.FinishBackup(context.Background(), b.ID, "succeeded", "", res.Location, res.SHA256, res.SizeBytes)
	return s.store.GetBackup(context.Background(), b.ID)
}

// restoreBackup takes a safety backup first, then restores the chosen one.
func (s *Server) restoreBackup(ctx context.Context, b Backup) error {
	if b.Status != "succeeded" {
		return errors.New("only successful backups can be restored")
	}
	sv, err := s.store.GetService(ctx, b.ServiceID)
	if err != nil {
		return err
	}
	if _, err := s.runBackup(ctx, b.ServiceID, b.EnvironmentID, "pre-restore"); err != nil {
		return fmt.Errorf("safety backup before restore failed, restore aborted: %w", err)
	}
	dep, err := s.store.ActiveDeployment(ctx, b.ServiceID, b.EnvironmentID)
	if err != nil || dep.NodeID == nil {
		return errors.New("the database is not running")
	}
	env, err := s.store.DeploymentEnv(ctx, dep.ID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	return s.hub.RequestOK(ctx, *dep.NodeID, protocol.RequestRestore, protocol.RestoreRequest{
		BackupID: b.ID.String(), Engine: engineOf(sv.Template), Container: workloadName(sv.Slug, dep.ID, 0),
		Env: env, Location: b.Location, SHA256: b.SHA256,
	}, nil, nil)
}

// pruneBackups removes scheduled backups past their retention. Manual, pre-delete and
// pre-restore backups are never pruned automatically.
func (s *Server) pruneBackups(ctx context.Context) {
	expired, err := s.store.ExpiredBackups(ctx)
	if err != nil {
		return
	}
	for _, b := range expired {
		dep, err := s.store.ActiveDeployment(ctx, b.ServiceID, b.EnvironmentID)
		if err != nil || dep.NodeID == nil {
			continue
		}
		if b.Location != "" {
			if err := s.hub.RequestOK(ctx, *dep.NodeID, "delete_backup", map[string]string{"location": b.Location}, nil, nil); err != nil {
				continue
			}
		}
		_ = s.store.DeleteBackupRow(ctx, b.ID)
	}
}
