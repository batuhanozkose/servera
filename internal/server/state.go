package server

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/words"
)

// How a service is, decided here and nowhere else (ADR 0101). The API sends it wherever a service
// appears, and every screen only puts it into words.
type ServiceState struct {
	Is string `json:"is" enum:"none,online,scheduled,idle,asleep,down,stopped,unknown" description:"How the service is: online, scheduled (a cron job), idle (a function with nothing running), asleep (a preview nobody asked for in a while), down, stopped, none when it was never deployed, or unknown while its server, or a bucket's storage, does not answer."`
	// Doing is what a newer deployment on its way is at; it is shown before Is.
	Doing string `json:"doing,omitempty" enum:"waiting,moving,queued,building,deploying" description:"What a newer deployment is doing, if one is on its way."`
	// LastFailed: the newest deployment failed and the one before it still serves.
	LastFailed bool `json:"lastFailed,omitempty" description:"The newest deployment failed; the one before it still serves."`
	// LastHeld, always beside LastFailed: it did not fail by itself, it was held back (ADR 0105).
	LastHeld bool `json:"lastHeld,omitempty" description:"Set beside lastFailed when the newest deployment was held back, because a page or a secret would have been broken for visitors."`
}

const (
	isNone      = "none"
	isOnline    = "online"
	isScheduled = "scheduled"
	isIdle      = "idle"
	isAsleep    = "asleep"
	isDown      = "down"
	isStopped   = "stopped"
	isUnknown   = "unknown"
)

// stateInput is what the state follows from.
type stateInput struct {
	live    bool             // a deployment serves
	lost    bool             // the server it runs on, or a bucket's storage, does not answer: nobody can say
	settled DeploymentStatus // the newest deployment, or the one that ended last when none serves; not skipped, not cancelled
	held    bool             // that one was held back (ADR 0105)
	doing   DeploymentStatus // the newest deployment on its way
	image   bool             // it runs an image as it is: nothing is built, whatever the status is called
	cron    bool
	asleep  bool
	idle    bool
}

func serviceState(in stateInput) ServiceState {
	out := ServiceState{Is: isNone, Doing: string(in.doing)}
	if in.image && in.doing == StatusBuilding {
		out.Doing = string(StatusDeploying)
	}
	failed := in.settled == StatusFailed || in.settled == StatusCrashed
	switch {
	case in.live && in.lost:
		out.Is = isUnknown
	case in.live && in.idle:
		out.Is = isIdle
	case in.live && in.asleep:
		out.Is = isAsleep
	case in.live && in.cron:
		out.Is = isScheduled
	case in.live:
		out.Is = isOnline
	case failed:
		out.Is = isDown
	case in.settled == StatusRemoved:
		out.Is = isStopped
	}
	out.LastFailed = in.live && failed
	out.LastHeld = out.LastFailed && in.held
	return out
}

// serves: visitors, or whoever uses it, get an answer.
func (st ServiceState) serves() bool {
	switch st.Is {
	case isOnline, isScheduled, isIdle, isAsleep:
		return true
	}
	return false
}

// status is the state as a deployment's status, for apps from before ADR 0101.
func (st ServiceState) status() string {
	switch {
	case st.Doing != "":
		return st.Doing
	case st.serves(), st.Is == isUnknown:
		return string(StatusActive)
	case st.Is == isDown:
		return string(StatusFailed)
	case st.Is == isStopped:
		return string(StatusRemoved)
	}
	return ""
}

// instanceState is a service in one environment, and how it is there.
type instanceState struct {
	ProjectID     uuid.UUID
	ServiceID     uuid.UUID
	EnvironmentID uuid.UUID
	Preview       bool // a pull request's environment: listed, never counted for its project
	State         ServiceState
	// The newest deployment that says something about the service (settled or on its way).
	DeploymentID *uuid.UUID
	Trigger      string
	At           *time.Time
	// Why the settled one failed, and when; empty when it did not.
	Reason   string
	FailedAt *time.Time
	// The server the settled one was put on.
	node *uuid.UUID
}

// instanceStates reads the state of every service in every live environment; of one project, with
// a project given.
func (s *Server) instanceStates(ctx context.Context, project *uuid.UUID) ([]instanceState, error) {
	idle, lost := s.idleFunctions(uuid.Nil), s.lostNodes()
	storageAway, gone := s.bucketTrouble()
	rows, err := s.store.db.Query(ctx, `SELECT sv.project_id, i.service_id, i.environment_id,
		EXISTS (SELECT 1 FROM previews p WHERE p.environment_id = i.environment_id),
		coalesce(live.id IS NOT NULL OR bucket.id IS NOT NULL, false), live.node_id, bucket.id,
		coalesce(settled.status, ''), coalesce(settled.held, false), coalesce(settled.status_detail, ''), coalesce(settled.finished_at, settled.updated_at), coalesce(doing.status, ''),
		coalesce(doing.image, false),
		coalesce(live.cron, false), i.asleep_at IS NOT NULL,
		coalesce(doing.id, settled.id), coalesce(doing.trigger, settled.trigger, ''), coalesce(doing.created_at, settled.created_at), settled.node_id
		FROM service_instances i
		JOIN services sv ON sv.id = i.service_id AND sv.deleted_at IS NULL
		JOIN environments e ON e.id = i.environment_id AND e.deleted_at IS NULL
		-- Nothing of a bucket runs: it is there once the storage made it.
		LEFT JOIN LATERAL (SELECT garage_bucket_id AS id FROM bucket_instances b
			WHERE b.service_id = i.service_id AND b.environment_id = i.environment_id AND b.revoked_at IS NULL) bucket ON sv.kind = 'bucket'
		-- On a schedule once one is deployed, not when it is only saved.
		LEFT JOIN LATERAL (SELECT id, node_id, coalesce(config->'deploy'->>'cronSchedule', '') <> '' AS cron FROM deployments d
			WHERE d.service_id = i.service_id AND d.environment_id = i.environment_id AND d.status = 'active'
			ORDER BY created_at DESC LIMIT 1) live ON true
		LEFT JOIN LATERAL (SELECT id, node_id, status, coalesce(page_check->>'result', '') = 'held' AS held, status_detail, trigger, created_at, updated_at, finished_at
			FROM deployments d WHERE d.service_id = i.service_id AND d.environment_id = i.environment_id AND NOT d.status = ANY($2)
			-- One that was held back never served: what is down is the one before it.
			AND (live.id IS NOT NULL OR coalesce(page_check->>'result', '') <> 'held')
			-- While nothing serves, the one that ended last: a service stopped after a failed deploy is stopped.
			ORDER BY CASE WHEN live.id IS NULL THEN finished_at END DESC NULLS LAST, created_at DESC LIMIT 1) settled ON true
		LEFT JOIN LATERAL (SELECT id, status, trigger, created_at,
				d.config->'source'->>'type' IN ('image', 'http') AND coalesce(d.source->>'upload', '') = '' AS image FROM deployments d
			WHERE d.service_id = i.service_id AND d.environment_id = i.environment_id AND d.status = ANY($3)
			ORDER BY created_at DESC LIMIT 1) doing ON true
		WHERE $1::uuid IS NULL OR sv.project_id = $1
		ORDER BY e.created_at, sv.created_at`,
		project, append(shownAsDeployingStatuses(), StatusSkipped, StatusCancelled), shownAsDeployingStatuses())
	if err != nil {
		return nil, err
	}
	states, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (instanceState, error) {
		var n instanceState
		var in stateInput
		var reason string
		var ended *time.Time
		var node *uuid.UUID
		var bucket *string
		if err := r.Scan(&n.ProjectID, &n.ServiceID, &n.EnvironmentID, &n.Preview, &in.live, &node, &bucket, &in.settled, &in.held, &reason, &ended, &in.doing,
			&in.image, &in.cron, &in.asleep, &n.DeploymentID, &n.Trigger, &n.At, &n.node); err != nil {
			return n, err
		}
		in.lost = node != nil && lost[*node] || bucket != nil && storageAway
		if bucket != nil && gone[*bucket] {
			in.live, in.settled, reason, ended = false, StatusCrashed, "The storage no longer has this bucket", nil
		}
		in.idle = idle[[2]uuid.UUID{n.ServiceID, n.EnvironmentID}]
		n.State = serviceState(in)
		if n.State.LastFailed || n.State.Is == isDown {
			n.Reason, n.FailedAt = reason, ended
		}
		return n, nil
	})
	if err != nil {
		return nil, err
	}
	for i := range states {
		n := &states[i]
		if n.State.LastFailed && n.State.Doing == "" && n.DeploymentID != nil && s.takenBack(ctx, n.ServiceID, n.EnvironmentID, *n.DeploymentID) {
			n.State.LastFailed, n.Reason, n.FailedAt = false, "", nil
		}
	}
	return states, nil
}

// firstSentence is the start of a reason, short enough for a card: up to the first full stop that
// ends a sentence, or the first line.
func firstSentence(s string) string { return words.FirstSentence(s) }

// lostAfter is how long a server may be away before what runs on it is called unknown: an agent
// that restarts, or a line that drops for a moment, changes nothing on any screen.
const lostAfter = time.Minute

// lostNodes are the servers that have not answered for lostAfter.
func (s *Server) lostNodes() map[uuid.UUID]bool {
	out := map[uuid.UUID]bool{}
	if s.platform == nil {
		return out
	}
	s.platform.mu.Lock()
	defer s.platform.mu.Unlock()
	for id, since := range s.platform.offlineSeen {
		if time.Since(since) >= lostAfter {
			out[id] = true
		}
	}
	return out
}

// openingEnvironments are the environments the projects open with: production, else the oldest.
func (s *Store) openingEnvironments(ctx context.Context) map[uuid.UUID]uuid.UUID {
	out := map[uuid.UUID]uuid.UUID{}
	rows, err := s.db.Query(ctx, `SELECT DISTINCT ON (project_id) project_id, id FROM environments
		WHERE deleted_at IS NULL ORDER BY project_id, (slug='production') DESC, created_at`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var p, e uuid.UUID
		if rows.Scan(&p, &e) == nil {
			out[p] = e
		}
	}
	return out
}

// withStates says how each service and each environment of the projects page is. A service shows how
// it is in the environment its project opens with, or in the oldest one that has it, and then the card, which
// draws the project as it opens, leaves it out.
func withStates(services map[uuid.UUID][]ServicePreview, envs map[uuid.UUID][]EnvironmentSummary, states []instanceState, opening map[uuid.UUID]uuid.UUID) {
	shown := map[uuid.UUID]instanceState{}
	byEnv := map[uuid.UUID]*EnvironmentSummary{}
	for _, es := range envs {
		for i := range es {
			byEnv[es[i].ID] = &es[i]
		}
	}
	for _, n := range states {
		if have, ok := shown[n.ServiceID]; !ok || n.EnvironmentID == opening[n.ProjectID] && have.EnvironmentID != n.EnvironmentID {
			shown[n.ServiceID] = n
		}
		e := byEnv[n.EnvironmentID]
		if e == nil {
			continue
		}
		e.Services++
		if n.State.serves() {
			e.Running++
		}
		if n.State.Doing != "" {
			e.Deploying++
		} else if n.State.Is == isDown {
			e.Failing++
		} else if n.State.LastFailed {
			e.LastFailed++
		}
	}
	for project, list := range services {
		for i := range list {
			n, ok := shown[list[i].ID]
			list[i].Elsewhere = !ok || n.EnvironmentID != opening[project]
			if !list[i].Elsewhere {
				list[i].Volume = slices.ContainsFunc(list[i].Volumes, func(v VolumePreview) bool { return v.EnvironmentID == n.EnvironmentID })
			}
			if !ok {
				list[i].State = ServiceState{Is: isNone}
				continue
			}
			list[i].State, list[i].Status, list[i].Trigger, list[i].At = n.State, n.State.status(), n.Trigger, n.At
		}
	}
}
