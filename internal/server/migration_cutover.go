package server

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// The cutover of one environment (ADR 0025): pause the Railway apps (optional), copy every
// database once more, point the custom domains here through Cloudflare, wait for their
// certificates, turn Cloudflare's proxy back on where it was. Domains outside a Cloudflare zone the
// token can edit are left to the person, with the record to create. Anything failing before the
// domains are Live puts back what was done: DNS as it was, the Railway apps running.

// certificateWait is how long the cutover waits for the switched domains' certificates.
var certificateWait = 10 * time.Minute

// CutoverPlan is what a cutover would do, for the confirmation.
type CutoverPlan struct {
	Environment string `json:"environment"`
	// HasToken: the Railway token is kept; without it the request must carry one.
	HasToken  bool                `json:"hasToken"`
	Apps      []string            `json:"apps"`      // Railway apps the pause stops
	Databases []string            `json:"databases"` // copied once more
	Domains   []CutoverPlanDomain `json:"domains"`
	// Blocker says why it cannot start (already switched, a copy running).
	Blocker string `json:"blocker,omitempty"`
}

type CutoverPlanDomain struct {
	DomainID uuid.UUID `json:"domainId"`
	Hostname string    `json:"hostname"`
	Service  string    `json:"service"`
	State    string    `json:"state"` // its DNS state now
	Provider string    `json:"provider,omitempty"`
	// Mode: cloudflare (Servera changes the records), manual (the person does, Records says
	// what), here (it already points here).
	Mode    string          `json:"mode"`
	Plan    *CloudflarePlan `json:"plan,omitempty"`
	Records []DNSRecord     `json:"records,omitempty"`
	// Proxy: Cloudflare proxies it now; the proxy goes back on once the certificate is in place.
	Proxy bool `json:"proxy"`
	// Note says why a domain on Cloudflare is still manual (the token cannot edit its zone).
	Note string `json:"note,omitempty"`
}

func (s *Server) cutoverPlan(ctx context.Context, m *Migration, env *MigrationEnv) (*CutoverPlan, error) {
	p := &CutoverPlan{Environment: env.Name, HasToken: m.HasToken, Apps: []string{}, Databases: []string{}, Domains: []CutoverPlanDomain{}}
	names := map[uuid.UUID]string{}
	for _, ms := range env.Services {
		names[ms.ServiceID] = ms.Name
		if ms.Kind == "app" {
			p.Apps = append(p.Apps, ms.Name)
		}
		if ms.Engine != "" {
			p.Databases = append(p.Databases, ms.Name)
		}
	}
	switch {
	case env.switching() && env.Cutover.State == "switched":
		p.Blocker = "This environment already moved. Move Back first to switch again."
	case env.switching():
		p.Blocker = "A cutover or Move Back is running."
	}
	for _, c := range env.Copies {
		if c.State == "running" {
			p.Blocker = "A copy of " + names[c.ServiceID] + " is running; switch once it is done."
		}
	}
	ds, err := s.store.EnvironmentDomains(ctx, env.EnvironmentID)
	if err != nil {
		return nil, err
	}
	ds = s.withRecords(ctx, ds)
	s.withCloudflareZones(ctx, ds)
	for _, d := range ds {
		if d.Kind != "custom" {
			continue
		}
		pd := CutoverPlanDomain{DomainID: d.ID, Hostname: d.Hostname, Service: names[d.ServiceID], State: d.DNS.State, Provider: d.DNS.Provider,
			Mode: "manual", Records: d.Records}
		if pd.Service == "" {
			if sv, err := s.store.GetService(ctx, d.ServiceID); err == nil {
				pd.Service = sv.Name
			}
		}
		if d.CloudflareZone != "" {
			x, err := s.cloudflareDomainFor(ctx, d)
			if err == nil {
				var cp CloudflarePlan
				if cp, err = x.plan(ctx); err == nil {
					pd.Mode, pd.Plan, pd.Records = "cloudflare", &cp, nil
					for _, ch := range cp.Changes {
						if ch.Before != nil && ch.Before.Proxied {
							pd.Proxy = true
						}
					}
					if cp.Done {
						pd.Mode = "here"
					}
				}
			}
			if err != nil {
				pd.Note = err.Error()
			}
		} else if d.DNS.DNSHost == "Cloudflare" {
			pd.Note = "Its DNS is on Cloudflare: connect Cloudflare in Settings and Servera switches it for you."
		}
		if pd.Mode == "manual" && (d.DNS.State == DNSLive || d.DNS.State == DNSReady) {
			pd.Mode = "here"
		}
		p.Domains = append(p.Domains, pd)
	}
	sort.SliceStable(p.Domains, func(i, j int) bool { return p.Domains[i].Hostname < p.Domains[j].Hostname })
	return p, nil
}

type cutoverRequest struct {
	Pause bool `json:"pause"`
	// Hashes are the Cloudflare plans the person reviewed, by domain ID: the cutover refuses if the
	// records changed since.
	Hashes map[string]string `json:"hashes"`
	// Token is the Railway token, when the move no longer keeps one.
	Token string `json:"token,omitempty"`
}

var errPlanChanged = errors.New("the records in Cloudflare changed since you reviewed them; review the cutover again")

// startCutover checks the request against a fresh plan, records the cutover and runs it in the
// background.
func (s *Server) startCutover(ctx context.Context, uid uuid.UUID, m *Migration, envID uuid.UUID, in cutoverRequest) (*Migration, error) {
	env := m.env(envID)
	if env == nil {
		return nil, ErrNotFound
	}
	plan, err := s.cutoverPlan(ctx, m, env)
	if err != nil {
		return nil, err
	}
	if plan.Blocker != "" {
		return nil, conflictError{errors.New(plan.Blocker)}
	}
	token := in.Token
	if token == "" {
		if token, err = s.store.MigrationToken(ctx, m); err != nil {
			return nil, err
		}
	}
	if token == "" && (in.Pause || len(plan.Databases) > 0) {
		return nil, validationError{errors.New("the Railway token is needed to pause the apps and copy the data: paste it again")}
	}
	co := &Cutover{State: "running", Pause: in.Pause && len(plan.Apps) > 0, StartedAt: time.Now().UTC(), Steps: []CutoverStep{},
		Domains: []CutoverDomain{}, Stopped: []string{}}
	cloudflare, proxy := false, false
	for _, d := range plan.Domains {
		switch d.Mode {
		case "cloudflare":
			if in.Hashes[d.DomainID.String()] != d.Plan.Hash {
				return nil, conflictError{errPlanChanged}
			}
			cloudflare, proxy = true, proxy || d.Proxy
			co.Domains = append(co.Domains, CutoverDomain{DomainID: d.DomainID, Hostname: d.Hostname, Mode: "cloudflare", Proxy: d.Proxy})
		case "manual":
			co.Domains = append(co.Domains, CutoverDomain{DomainID: d.DomainID, Hostname: d.Hostname, Mode: "manual"})
		}
	}
	step := func(id, title string) {
		co.Steps = append(co.Steps, CutoverStep{ID: id, Title: title, State: "pending"})
	}
	if co.Pause {
		step("pause", "Pause the apps on Railway")
	}
	if len(plan.Databases) > 0 {
		step("copy", "Copy the data a last time")
	}
	if cloudflare {
		step("dns", "Point the domains here")
		step("certificate", "Wait for the certificates")
	}
	if proxy {
		step("proxy", "Turn Cloudflare's proxy back on")
	}
	m, err = s.store.UpdateMigration(ctx, m.ProjectID, func(m *Migration) error {
		e := m.env(envID)
		if e.switching() {
			return conflictError{errors.New("a cutover is already running")}
		}
		e.Cutover = co
		return nil
	})
	if err != nil {
		return nil, err
	}
	go s.runCutover(uid, m, envID, token)
	return m, nil
}

// cutoverJob is one cutover or Move Back as it runs: it records each step with the move.
type cutoverJob struct {
	s         *Server
	projectID uuid.UUID
	envID     uuid.UUID
	uid       uuid.UUID
	c         *railwayClient
}

func (j *cutoverJob) update(fn func(co *Cutover)) {
	_, err := j.s.store.UpdateMigration(context.Background(), j.projectID, func(m *Migration) error {
		if e := m.env(j.envID); e != nil && e.Cutover != nil {
			fn(e.Cutover)
		}
		return nil
	})
	if err != nil {
		j.s.log.Warn("migration: record the cutover", "project", j.projectID, "err", err)
	}
}

func (j *cutoverJob) step(id, state, detail string) {
	j.update(func(co *Cutover) {
		for i := range co.Steps {
			if co.Steps[i].ID == id {
				co.Steps[i].State, co.Steps[i].Detail = state, detail
			}
		}
	})
}

func (j *cutoverJob) audit(action string, data any) {
	var ws *uuid.UUID
	if p, err := j.s.store.GetProject(context.Background(), j.projectID); err == nil {
		ws = &p.WorkspaceID
	}
	j.s.store.Audit(context.Background(), ws, &j.uid, "user", action, "project", &j.projectID, data)
}

func (j *cutoverJob) current() (*Migration, *MigrationEnv, error) {
	m, err := j.s.store.ProjectMigration(context.Background(), j.projectID)
	if err != nil {
		return nil, nil, err
	}
	e := m.env(j.envID)
	if e == nil || e.Cutover == nil {
		return nil, nil, ErrNotFound
	}
	return m, e, nil
}

func (s *Server) runCutover(uid uuid.UUID, m *Migration, envID uuid.UUID, token string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Hour)
	defer cancel()
	j := &cutoverJob{s: s, projectID: m.ProjectID, envID: envID, uid: uid, c: newRailwayClient(token)}
	env := *m.env(envID)
	co := env.Cutover
	j.audit("migration.cutover.start", map[string]any{"environment": env.Name, "pause": co.Pause})

	// fail puts back what was done and records why it stopped.
	fail := func(stepID string, err error) {
		j.step(stepID, "failed", err.Error())
		reverted, _ := j.revert(ctx)
		j.update(func(co *Cutover) {
			now := time.Now().UTC()
			// What state things are in comes first: it is what the person needs to know.
			co.State, co.FinishedAt, co.Error = "failed", &now, reverted+" "+upperFirst(err.Error())+"."
			for i := range co.Steps {
				if co.Steps[i].State == "pending" {
					co.Steps[i].State = "skipped"
				}
			}
		})
		j.audit("migration.cutover.fail", map[string]any{"environment": env.Name, "error": err.Error()})
	}

	if co.Pause {
		j.step("pause", "running", "")
		n, err := j.pause(ctx, env)
		if err != nil {
			fail("pause", err)
			return
		}
		j.step("pause", "done", fmt.Sprintf("Stopped %s on Railway.", plural(n, "app")))
	}

	if hasStep(co, "copy") {
		j.step("copy", "running", "")
		if err := j.copyAll(ctx, env); err != nil {
			fail("copy", err)
			return
		}
		j.step("copy", "done", "")
	}

	if hasStep(co, "dns") {
		j.step("dns", "running", "")
		if err := j.switchDomains(ctx); err != nil {
			fail("dns", err)
			return
		}
		j.step("dns", "done", "")
		j.step("certificate", "running", "")
		if err := j.waitLive(ctx); err != nil {
			fail("certificate", err)
			return
		}
		j.step("certificate", "done", "")
	}

	if hasStep(co, "proxy") {
		j.step("proxy", "running", "")
		if err := j.proxyOn(ctx); err != nil {
			// Not worth moving back for: the domains work, without Cloudflare's proxy.
			j.step("proxy", "failed", err.Error()+". The domains work; turn the proxy on from each one's settings.")
		} else {
			j.step("proxy", "done", "")
		}
	}

	j.update(func(co *Cutover) {
		now := time.Now().UTC()
		co.State, co.FinishedAt = "switched", &now
	})
	j.audit("migration.cutover.done", map[string]any{"environment": env.Name})
}

func hasStep(co *Cutover, id string) bool {
	for _, st := range co.Steps {
		if st.ID == id {
			return true
		}
	}
	return false
}

// pause stops every running deployment of the environment's apps on Railway, recording each one
// so it can be started again.
func (j *cutoverJob) pause(ctx context.Context, env MigrationEnv) (int, error) {
	n := 0
	for _, ms := range env.Services {
		if ms.Kind != "app" {
			continue
		}
		ids, err := j.c.activeDeployments(ctx, env.RailwayID, ms.RailwayID)
		if err != nil {
			return n, fmt.Errorf("read %s on Railway: %w", ms.Name, err)
		}
		if len(ids) > 0 {
			n++
		}
		for _, id := range ids {
			if err := j.c.stopDeployment(ctx, id); err != nil {
				return n, fmt.Errorf("stop %s on Railway: %w", ms.Name, err)
			}
			j.update(func(co *Cutover) { co.Stopped = append(co.Stopped, id) })
		}
	}
	return n, nil
}

// copyAll copies every database of the environment again, side by side.
func (j *cutoverJob) copyAll(ctx context.Context, env MigrationEnv) error {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failed []string
	for _, ms := range env.Services {
		if ms.Engine == "" {
			continue
		}
		wg.Add(1)
		go func(ms MigrationService) {
			defer wg.Done()
			if err := j.s.copyService(ctx, j.c, j.projectID, env, ms); err != nil {
				mu.Lock()
				failed = append(failed, ms.Name+" ("+err.Error()+")")
				mu.Unlock()
			}
		}(ms)
	}
	wg.Wait()
	if len(failed) > 0 {
		sort.Strings(failed)
		return fmt.Errorf("could not copy %s", strings.Join(failed, "; "))
	}
	return nil
}

// switchDomains applies each Cloudflare domain's plan, as reviewed.
func (j *cutoverJob) switchDomains(ctx context.Context) error {
	_, e, err := j.current()
	if err != nil {
		return err
	}
	for _, cd := range e.Cutover.Domains {
		if cd.Mode != "cloudflare" {
			continue
		}
		d, err := j.s.store.GetDomain(ctx, cd.DomainID)
		if err != nil {
			return fmt.Errorf("%s: %w", cd.Hostname, err)
		}
		x, err := j.s.cloudflareDomainFor(ctx, d)
		if err != nil {
			return fmt.Errorf("%s: %w", cd.Hostname, err)
		}
		p, err := x.plan(ctx)
		if err != nil {
			return fmt.Errorf("%s: %w", cd.Hostname, err)
		}
		if !p.Done {
			if err := j.s.applyDomainPlan(ctx, &x, p); err != nil {
				return fmt.Errorf("%s: %w", cd.Hostname, err)
			}
			j.audit("domain.cloudflare.apply", map[string]any{"hostname": cd.Hostname, "changes": p.Changes})
		}
		id := cd.DomainID
		j.update(func(co *Cutover) {
			for i := range co.Domains {
				if co.Domains[i].DomainID == id {
					co.Domains[i].Switched = true
				}
			}
		})
	}
	return nil
}

// waitLive checks the switched domains until each answers with its certificate.
func (j *cutoverJob) waitLive(ctx context.Context) error {
	deadline := time.Now().Add(certificateWait)
	for {
		_, e, err := j.current()
		if err != nil {
			return err
		}
		var waiting []string
		for _, cd := range e.Cutover.Domains {
			if cd.Mode != "cloudflare" {
				continue
			}
			d, err := j.s.store.GetDomain(ctx, cd.DomainID)
			if err != nil {
				return err
			}
			// Local: a development installation serves it with its own certificate authority.
			if d, _ = j.s.checkDomain(ctx, d); d.DNS.State != DNSLive && d.DNS.State != DNSLocal {
				waiting = append(waiting, cd.Hostname)
			}
		}
		if len(waiting) == 0 {
			return nil
		}
		j.step("certificate", "running", "Waiting for "+strings.Join(waiting, ", ")+".")
		if time.Now().After(deadline) {
			return fmt.Errorf("%s did not get a certificate within %s", strings.Join(waiting, ", "), certificateWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
		}
	}
}

func (j *cutoverJob) proxyOn(ctx context.Context) error {
	_, e, err := j.current()
	if err != nil {
		return err
	}
	for _, cd := range e.Cutover.Domains {
		if !cd.Proxy || !cd.Switched {
			continue
		}
		d, err := j.s.store.GetDomain(ctx, cd.DomainID)
		if err != nil {
			return err
		}
		x, err := j.s.cloudflareDomainFor(ctx, d)
		if err != nil {
			return err
		}
		if x.d.Cloudflare == nil {
			continue
		}
		if err := j.s.setDomainProxy(ctx, &x, true); err != nil {
			return fmt.Errorf("%s: %w", cd.Hostname, err)
		}
	}
	return nil
}

// revert puts DNS back for the switched domains and starts the stopped Railway apps again. It
// says, in a sentence, how things are left, and whether everything was put back.
func (j *cutoverJob) revert(ctx context.Context) (string, bool) {
	ctx = context.WithoutCancel(ctx)
	_, e, err := j.current()
	if err != nil {
		return "", false
	}
	var problems []string
	for _, cd := range e.Cutover.Domains {
		if !cd.Switched {
			continue
		}
		d, err := j.s.store.GetDomain(ctx, cd.DomainID)
		if err == nil {
			var x cfDomainCtx
			if x, err = j.s.cloudflareDomainFor(ctx, d); err == nil {
				err = j.s.revertDomain(ctx, &x)
			}
		}
		if err != nil {
			problems = append(problems, cd.Hostname+": "+err.Error())
			continue
		}
		j.audit("domain.cloudflare.revert", map[string]any{"hostname": cd.Hostname})
		id := cd.DomainID
		j.update(func(co *Cutover) {
			for i := range co.Domains {
				if co.Domains[i].DomainID == id {
					co.Domains[i].Switched = false
				}
			}
		})
	}
	for _, id := range e.Cutover.Stopped {
		if err := j.c.redeploy(ctx, id); err != nil {
			problems = append(problems, "Railway deployment "+id+": "+err.Error())
			continue
		}
		j.update(func(co *Cutover) {
			co.Stopped = removeString(co.Stopped, id)
		})
	}
	if len(problems) > 0 {
		return "Could not put everything back (" + strings.Join(problems, "; ") + "): check DNS and the apps on Railway.", false
	}
	if len(e.Cutover.Stopped) > 0 || hasSwitched(e.Cutover) {
		return "Everything was put back: DNS and the apps on Railway are as they were.", true
	}
	return "Nothing was switched.", true
}

func hasSwitched(co *Cutover) bool {
	for _, d := range co.Domains {
		if d.Switched {
			return true
		}
	}
	return false
}

func removeString(list []string, v string) []string {
	out := list[:0]
	for _, x := range list {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}

// startMoveBack reverses a cutover: DNS as it was, the Railway apps running again. What was
// written on Servera since stays here.
func (s *Server) startMoveBack(ctx context.Context, uid uuid.UUID, m *Migration, envID uuid.UUID, token string) (*Migration, error) {
	env := m.env(envID)
	if env == nil {
		return nil, ErrNotFound
	}
	co := env.Cutover
	if co == nil || co.State == "running" || co.State == "moving-back" || (!hasSwitched(co) && len(co.Stopped) == 0) {
		return nil, conflictError{errors.New("there is nothing to move back")}
	}
	if token == "" && len(co.Stopped) > 0 {
		var err error
		if token, err = s.store.MigrationToken(ctx, m); err != nil {
			return nil, err
		}
		if token == "" {
			return nil, validationError{errors.New("the Railway token is needed to start the apps on Railway again: paste it again")}
		}
	}
	m, err := s.store.UpdateMigration(ctx, m.ProjectID, func(m *Migration) error {
		co := m.env(envID).Cutover
		co.State, co.Error, co.FinishedAt = "moving-back", "", nil
		co.Steps = []CutoverStep{}
		if hasSwitched(co) {
			co.Steps = append(co.Steps, CutoverStep{ID: "revert", Title: "Point the domains back", State: "running"})
		}
		if len(co.Stopped) > 0 {
			co.Steps = append(co.Steps, CutoverStep{ID: "resume", Title: "Start the apps on Railway again", State: "running"})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		j := &cutoverJob{s: s, projectID: m.ProjectID, envID: envID, uid: uid, c: newRailwayClient(token)}
		problems, ok := j.revert(ctx)
		failed := !ok
		j.update(func(co *Cutover) {
			now := time.Now().UTC()
			co.FinishedAt = &now
			for i := range co.Steps {
				co.Steps[i].State = "done"
			}
			if failed {
				co.State, co.Error = "failed", "Move Back did not finish. "+problems
				for i := range co.Steps {
					co.Steps[i].State = "failed"
				}
				return
			}
			co.State = "moved-back"
		})
		j.audit("migration.move-back", map[string]any{"environment": env.Name, "ok": !failed})
	}()
	return m, nil
}

// recoverMigrations ends what a restart interrupted: copies and cutovers say so, and Move Back
// stays available for what was switched.
func (s *Server) recoverMigrations(ctx context.Context) {
	ids, err := s.store.UnfinishedMigrations(ctx)
	if err != nil {
		s.log.Warn("migrations: recover", "err", err)
		return
	}
	for _, id := range ids {
		_, err := s.store.UpdateMigration(ctx, id, func(m *Migration) error {
			now := time.Now().UTC()
			for i := range m.Environments {
				e := &m.Environments[i]
				for k := range e.Copies {
					if e.Copies[k].State == "running" {
						e.Copies[k].State, e.Copies[k].FinishedAt = "failed", &now
						e.Copies[k].Error = "Interrupted by a restart of Servera; copy again."
					}
				}
				if co := e.Cutover; co != nil && (co.State == "running" || co.State == "moving-back") {
					co.State, co.FinishedAt = "failed", &now
					co.Error = "Interrupted by a restart of Servera. Check the domains; Move Back puts DNS and the Railway apps back."
					for k := range co.Steps {
						if co.Steps[k].State == "running" || co.Steps[k].State == "pending" {
							co.Steps[k].State = "skipped"
						}
					}
				}
			}
			return nil
		})
		if err != nil {
			s.log.Warn("migrations: recover", "project", id, "err", err)
		}
	}
}

// ---- Railway deployments ----------------------------------------------------------------------------

// activeDeployments are the deployments of a service that run in an environment.
func (c *railwayClient) activeDeployments(ctx context.Context, envID, serviceID string) ([]string, error) {
	var out struct {
		ServiceInstance *struct {
			ActiveDeployments []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"activeDeployments"`
		} `json:"serviceInstance"`
	}
	if err := c.query(ctx, `query($e:String!,$s:String!){ serviceInstance(environmentId:$e, serviceId:$s){ activeDeployments { id status } } }`,
		map[string]any{"e": envID, "s": serviceID}, &out); err != nil {
		return nil, err
	}
	var ids []string
	if out.ServiceInstance != nil {
		for _, d := range out.ServiceInstance.ActiveDeployments {
			if d.Status == "SUCCESS" || d.Status == "SLEEPING" {
				ids = append(ids, d.ID)
			}
		}
	}
	return ids, nil
}

func (c *railwayClient) stopDeployment(ctx context.Context, id string) error {
	var out map[string]any
	return c.query(ctx, `mutation($id:String!){ deploymentStop(id:$id) }`, map[string]any{"id": id}, &out)
}

// redeploy starts a stopped deployment again from the image it ran (no new build).
func (c *railwayClient) redeploy(ctx context.Context, id string) error {
	var out map[string]any
	return c.query(ctx, `mutation($id:String!){ deploymentRedeploy(id:$id, usePreviousImageTag:true){ id } }`, map[string]any{"id": id}, &out)
}
