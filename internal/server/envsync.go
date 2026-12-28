package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/model"
)

// Environment sync (ADR 0057): what differs between two environments of a project, service by
// service, and copying the chosen differences into the target's saved settings and variables.
// Nothing is deployed: the copied changes wait in the target like any edit, for its review and
// deploy as a change set (ADR 0056).

var envSyncRoutes = []route{
	{Method: http.MethodGet, Path: "/projects/{projectID}/environments/compare", Access: accessViewer,
		Description: "What differs between two environments: each service's settings with both values, and variables by name.",
		Request:     envCompareRequest{}, Response: envComparison{}, Handler: (*Server).compareEnvironments},
	{Method: http.MethodPost, Path: "/projects/{projectID}/environments/sync", Access: accessMember, Ask: askSync,
		Description: "Copies the chosen settings and variables of one environment into another. Nothing is deployed.",
		Request:     envSyncRequest{}, Response: envSyncResponse{}, Handler: (*Server).syncEnvironments},
}

type envCompareRequest struct {
	projectParams
	From uuid.UUID `query:"from" required:"true" json:"-" description:"The environment to copy from."`
	To   uuid.UUID `query:"to" required:"true" json:"-" description:"The environment to copy into."`
}

type envComparison struct {
	Services []serviceComparison `json:"services" nullable:"false"`
	Shared   []VariableDiff      `json:"shared" nullable:"false"`
}

type serviceComparison struct {
	ServiceID uuid.UUID      `json:"serviceId"`
	Name      string         `json:"name"`
	Settings  []SettingDiff  `json:"settings" nullable:"false"`
	Variables []VariableDiff `json:"variables" nullable:"false"`
	database  bool
}

// SettingDiff is one setting that differs: From is the source environment's value, To the target's.
type SettingDiff struct {
	Path string          `json:"path"`
	From json.RawMessage `json:"from" description:"Its value in the environment copied from; null when not set."`
	To   json.RawMessage `json:"to" description:"Its value in the environment copied into; null when not set."`
	// Suggested: copied unless unticked. Settings that usually differ on purpose between
	// environments (the branch, replicas, resources) are not.
	Suggested bool `json:"suggested"`
}

// VariableDiff is one variable that differs, by name only.
type VariableDiff struct {
	Key string `json:"key"`
	// Change, from the target's side: added (only in the source), changed (different values),
	// removed (only in the target).
	Change string `json:"change" enum:"added,changed,removed"`
	// Sealed: sealed in the source, so its value is never copied (ADR 0051); set it in the target.
	Sealed    bool `json:"sealed,omitempty"`
	Suggested bool `json:"suggested"`
}

// environmentSpecific are settings that usually differ between environments on purpose.
var environmentSpecific = []string{"source.branch", "deploy.replicas", "deploy.resources.cpus", "deploy.resources.memoryMB"}

func (s *Server) compareEnvironments(w http.ResponseWriter, r *http.Request) {
	p, err := s.projectFromURL(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	from, to, err := s.syncPair(r.Context(), p.ID, r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		s.fail(w, err)
		return
	}
	out, err := s.compare(r.Context(), p.ID, from, to)
	if err != nil {
		s.fail(w, err)
		return
	}
	if s.authorizeProject(r, p.ID, "admin") != nil {
		for _, c := range out.Services { // what the caller may not copy is not ticked for them
			for i, d := range c.Settings {
				c.Settings[i].Suggested = d.Suggested && !(c.database && decidesWhatRuns(d.Path))
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// syncPair checks two environments of the project, different from each other.
func (s *Server) syncPair(ctx context.Context, projectID uuid.UUID, fromS, toS string) (uuid.UUID, uuid.UUID, error) {
	from, err1 := uuid.Parse(fromS)
	to, err2 := uuid.Parse(toS)
	if err1 != nil || err2 != nil {
		return from, to, validationError{errors.New("from and to are environment ids")}
	}
	if from == to {
		return from, to, validationError{errors.New("choose two different environments")}
	}
	for _, id := range []uuid.UUID{from, to} {
		if e, err := s.store.GetEnvironment(ctx, id); err != nil || e.ProjectID != projectID {
			return from, to, ErrNotFound
		}
	}
	return from, to, nil
}

type envVars struct {
	own    map[uuid.UUID]map[string]Variable
	shared map[string]Variable
}

func (s *Server) envVariables(ctx context.Context, envID uuid.UUID) (envVars, error) {
	vars, err := s.store.ListVariables(ctx, envID, nil, true)
	out := envVars{own: map[uuid.UUID]map[string]Variable{}, shared: map[string]Variable{}}
	for _, v := range vars {
		if v.ServiceID == nil {
			out.shared[v.Key] = v
			continue
		}
		if out.own[*v.ServiceID] == nil {
			out.own[*v.ServiceID] = map[string]Variable{}
		}
		out.own[*v.ServiceID][v.Key] = v
	}
	return out, err
}

// diffVariableSets lists how `to` would change to become `from`, by key.
func diffVariableSets(from, to map[string]Variable) []VariableDiff {
	out := []VariableDiff{}
	for k, v := range from {
		t, ok := to[k]
		switch {
		case !ok:
			// A new variable is what a sync is mostly for; a sealed one cannot be copied.
			out = append(out, VariableDiff{Key: k, Change: "added", Sealed: v.Sealed, Suggested: !v.Sealed})
		case v.Sealed || t.Sealed:
			// Sealed values are not compared: saying whether two match would tell something of them.
		case t.Value != v.Value:
			// A different value is often on purpose (a test key and a live one): listed, not suggested.
			out = append(out, VariableDiff{Key: k, Change: "changed"})
		}
	}
	for k := range to {
		if _, ok := from[k]; !ok {
			out = append(out, VariableDiff{Key: k, Change: "removed"})
		}
	}
	slices.SortFunc(out, func(a, b VariableDiff) int { return strings.Compare(a.Key, b.Key) })
	return out
}

func (s *Server) compare(ctx context.Context, projectID, from, to uuid.UUID) (envComparison, error) {
	out := envComparison{Services: []serviceComparison{}, Shared: []VariableDiff{}}
	svcs, err := s.store.ListServices(ctx, projectID)
	if err != nil {
		return out, err
	}
	fv, err := s.envVariables(ctx, from)
	if err != nil {
		return out, err
	}
	tv, err := s.envVariables(ctx, to)
	if err != nil {
		return out, err
	}
	for _, sv := range svcs {
		if sv.StandbyOf != nil {
			continue // a standby belongs to its environment (ADR 0032)
		}
		fi, err1 := s.store.GetInstance(ctx, sv.ID, from)
		ti, err2 := s.store.GetInstance(ctx, sv.ID, to)
		if err1 != nil || err2 != nil {
			continue
		}
		c := serviceComparison{ServiceID: sv.ID, Name: sv.Name, Settings: []SettingDiff{}, database: sv.Kind == "database"}
		for _, d := range settingChanges(ti.Config, fi.Config) {
			c.Settings = append(c.Settings, SettingDiff{Path: d.Path, From: d.To, To: d.From, Suggested: !slices.Contains(environmentSpecific, d.Path)})
		}
		c.Variables = diffVariableSets(fv.own[sv.ID], tv.own[sv.ID])
		if len(c.Settings) > 0 || len(c.Variables) > 0 {
			out.Services = append(out.Services, c)
		}
	}
	out.Shared = diffVariableSets(fv.shared, tv.shared)
	return out, nil
}

type envSyncRequest struct {
	projectParams
	From     uuid.UUID          `json:"from"`
	To       uuid.UUID          `json:"to"`
	Services []serviceSyncItems `json:"services,omitempty"`
	// Shared are the shared variables to copy (or remove, when the source has none).
	Shared []string `json:"shared,omitempty"`
}

type serviceSyncItems struct {
	ServiceID uuid.UUID `json:"serviceId"`
	Paths     []string  `json:"paths,omitempty" description:"Settings to copy, as compare lists them."`
	Keys      []string  `json:"keys,omitempty" description:"Variables to copy, or remove when the source has none."`
}

type envSyncResponse struct {
	// Copied is how many settings and variables were copied or removed.
	Copied int `json:"copied"`
}

func (s *Server) syncEnvironments(w http.ResponseWriter, r *http.Request) {
	p, err := s.projectFromURL(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	var in envSyncRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	from, to, err := s.syncPair(r.Context(), p.ID, in.From.String(), in.To.String())
	if err != nil {
		s.fail(w, err)
		return
	}
	// Only what differs now can be copied: a list made from an older comparison is checked again.
	cmp, err := s.compare(r.Context(), p.ID, from, to)
	if err != nil {
		s.fail(w, err)
		return
	}
	fv, err := s.envVariables(r.Context(), from)
	if err != nil {
		s.fail(w, err)
		return
	}
	writes, copied, err := s.syncWrites(r, cmp, fv, in)
	if err != nil {
		s.fail(w, err)
		return
	}
	if copied == 0 {
		s.fail(w, validationError{errors.New("choose something to copy")})
		return
	}
	if err := s.store.syncEnvironment(r.Context(), p.ID, to, writes); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &p.ID, "environment.sync", "environment", &to, map[string]any{"from": from, "services": in.Services, "shared": in.Shared})
	writeJSON(w, http.StatusOK, envSyncResponse{Copied: copied})
}

// syncWrite is what a sync saves for one service of the target, or for all of them (the shared
// variables) when it names none.
type syncWrite struct {
	serviceID *uuid.UUID
	config    func(*model.ServiceConfig) error // the settings to copy; nil for none
	set       map[string]string
	remove    []string
}

// syncEnvironment saves a sync in one transaction: production never has half of it. The settings that
// were not chosen stay what they are at that moment.
func (s *Store) syncEnvironment(ctx context.Context, projectID, to uuid.UUID, writes []syncWrite) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if err := holdReferences(ctx, tx, projectID); err != nil {
			return err
		}
		for _, x := range writes {
			if x.config != nil {
				if _, err := changeInstanceConfig(ctx, tx, *x.serviceID, to, x.config); err != nil {
					return err
				}
			}
			if err := s.upsertVariables(ctx, tx, projectID, to, x.serviceID, x.set, x.remove, nil); err != nil {
				return err
			}
		}
		return nil
	})
}

// syncWrites checks everything that was chosen and returns what to save, so that a sync that cannot
// be done as a whole changes nothing. copied counts the settings and variables.
func (s *Server) syncWrites(r *http.Request, cmp envComparison, fv envVars, in envSyncRequest) (writes []syncWrite, copied int, err error) {
	ctx := r.Context()
	for _, item := range in.Services {
		if len(item.Paths)+len(item.Keys) == 0 {
			continue
		}
		i := slices.IndexFunc(cmp.Services, func(c serviceComparison) bool { return c.ServiceID == item.ServiceID })
		if i < 0 {
			return nil, 0, conflictError{errors.New("a listed service is the same in both environments")}
		}
		c := cmp.Services[i]
		x := syncWrite{serviceID: &c.ServiceID}
		if len(item.Paths) > 0 {
			fi, err := s.store.GetInstance(ctx, c.ServiceID, in.From)
			if err != nil {
				return nil, 0, err
			}
			ti, err := s.store.GetInstance(ctx, c.ServiceID, in.To)
			if err != nil {
				return nil, 0, err
			}
			for _, path := range item.Paths {
				if !slices.ContainsFunc(c.Settings, func(d SettingDiff) bool { return d.Path == path }) {
					return nil, 0, notDifferent(c.Name, path)
				}
			}
			x.config = func(cfg *model.ServiceConfig) (err error) {
				for _, path := range item.Paths {
					if *cfg, err = restoreSetting(*cfg, fi.Config, path); err != nil {
						return err
					}
				}
				if err := cfg.Validate(); err != nil {
					return validationError{errors.New(c.Name + ": " + err.Error())}
				}
				return nil
			}
			cfg := ti.Config
			if err := x.config(&cfg); err != nil {
				return nil, 0, err
			}
			if err := ti.Config.GivesReservedName(cfg); err != nil {
				return nil, 0, validationError{errors.New(c.Name + ": " + err.Error())}
			}
			sv, err := s.store.GetService(ctx, c.ServiceID)
			if err != nil {
				return nil, 0, err
			}
			if err := s.mayConfigure(r, sv, in.To, ti.Config, cfg); err != nil {
				return nil, 0, err
			}
		}
		if x.set, x.remove, err = syncVariables(c.Name, c.Variables, fv.own[c.ServiceID], item.Keys); err != nil {
			return nil, 0, err
		}
		if len(x.set) > 0 {
			sv, err := s.store.GetService(ctx, c.ServiceID)
			if err != nil {
				return nil, 0, err
			}
			if err := s.maySetVariables(r, sv, x.set); err != nil {
				return nil, 0, err
			}
		}
		writes = append(writes, x)
		copied += len(item.Paths) + len(item.Keys)
	}
	if len(in.Shared) > 0 {
		var x syncWrite
		if x.set, x.remove, err = syncVariables("Shared variables", cmp.Shared, fv.shared, in.Shared); err != nil {
			return nil, 0, err
		}
		writes = append(writes, x)
		copied += len(in.Shared)
	}
	return writes, copied, nil
}

// notDifferent answers a list made from an older comparison.
func notDifferent(owner, what string) error {
	return conflictError{errors.New(owner + ": " + what + " is the same in both environments")}
}

// syncVariables turns chosen keys into the values to set and the keys to remove in the target.
func syncVariables(owner string, diffs []VariableDiff, source map[string]Variable, keys []string) (map[string]string, []string, error) {
	set := map[string]string{}
	var remove []string
	for _, k := range keys {
		i := slices.IndexFunc(diffs, func(d VariableDiff) bool { return d.Key == k })
		switch {
		case i < 0:
			return nil, nil, notDifferent(owner, k)
		case diffs[i].Sealed:
			return nil, nil, validationError{errors.New(owner + ": " + k + " is sealed; set it in this environment by hand")}
		case diffs[i].Change == "removed":
			remove = append(remove, k)
		default:
			set[k] = source[k].Value
		}
	}
	return set, remove, nil
}
