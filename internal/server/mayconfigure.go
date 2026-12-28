package server

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
)

// forbiddenError is a request the caller's role does not allow; its message says what it takes (403).
type forbiddenError struct{ error }

var (
	errWeakensBackups  = errors.New("only a project admin can lower what is kept: the backup schedule, how long backups are kept, point-in-time recovery or how often restores are tested")
	errRunsOnDatabase  = errors.New("only a project admin can change what runs on a database's data: its image or source, its commands, its user, its working directory or its schedule")
	errMovesFork       = errors.New("this preview is of a pull request from a fork: only a project admin can change the repository or the branch its services are built from")
	runsOnDatabaseData = []string{
		"source.type", "source.repo", "source.branch", "source.rootDir", "source.image", "source.runtime", "source.runtimeVersion", "source.bundle", "source.mode",
		"build.",
		"deploy.startCommand", "deploy.healthcheckCommand", "deploy.preDeployCommand", "deploy.user", "deploy.workingDir", "deploy.cronSchedule",
	}
)

// decidesWhatRuns says whether a setting chooses what runs in a service's container. On a database that
// is what runs on its data, as its superuser: an admin's change, as its version and the browser's writes
// are (ADR 0042). A health check or a pre-deploy command is a shell in the database's container as much
// as the terminal is.
func decidesWhatRuns(path string) bool {
	return slices.ContainsFunc(runsOnDatabaseData, func(p string) bool {
		return path == p || strings.HasSuffix(p, ".") && strings.HasPrefix(path, p)
	})
}

// mayConfigure refuses settings the caller may not give a service in an environment, whichever way they
// come: saved in its settings, copied from another environment, or put back.
func (s *Server) mayConfigure(r *http.Request, sv Service, envID uuid.UUID, cur, next model.ServiceConfig) error {
	if next.Source.Type == model.SourceImage {
		if err := mayRunImage(next.Source.Image, sv.ID); err != nil {
			return validationError{err}
		}
	}
	// Servera reads a database's start command and adds to it (pgextensions.go, redisimage.go): that is text.
	if sv.Kind == "database" && len(next.Deploy.StartArgs) > 0 {
		return validationError{errors.New("a database starts with deploy.startCommand: it takes no deploy.startArgs")}
	}
	var why error
	switch {
	case sv.Kind == "database" && slices.ContainsFunc(settingChanges(cur, next), func(c SettingChange) bool { return decidesWhatRuns(c.Path) }):
		why = errRunsOnDatabase
	// What can be recovered later is an admin's to lower, whoever holds the member's token: thinner
	// backups are deleted within the hour, off-site copies too, and nothing brings them back.
	case cur.Weakens(next):
		why = errWeakensBackups
	default:
		// What a fork's preview is built from is what an admin approved (ADR 0059).
		was, will := cur.Source, next.Source
		if !will.FromRepo() || will.Type == was.Type && will.Repo == was.Repo && will.Branch == was.Branch {
			return nil
		}
		if sha, err := s.store.ApprovedCommit(r.Context(), envID); err != nil || sha == "" {
			return err
		}
		why = errMovesFork
	}
	err := s.authorizeProject(r, sv.ProjectID, "admin")
	if errors.Is(err, errForbidden) {
		return forbiddenError{why}
	}
	return err
}

// maySetVariables refuses a member the variables that run something in a database's container, as its start
// command does.
func (s *Server) maySetVariables(r *http.Request, sv Service, set map[string]string) error {
	if sv.Kind != "database" {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(set)) {
		if !runsFromVariables.MatchString(name) {
			continue
		}
		err := s.authorizeProject(r, sv.ProjectID, "admin")
		if errors.Is(err, errForbidden) {
			return forbiddenError{fmt.Errorf("only a project admin can set %s on a database: it can run a command on its data", name)}
		}
		return err
	}
	return nil
}

// mayRepeat refuses a member an earlier deployment of a database whose image is not the one its data was
// last run with: it is a change of the image, whatever the settings say, as an image update is.
func (s *Server) mayRepeat(r *http.Request, sv Service, old Deployment) error {
	if sv.Kind != "database" {
		return nil
	}
	if r.URL.Query().Get("unchecked") != "true" { // that one brings its commands too
		last, err := s.store.lastLiveImage(r.Context(), old.ServiceID, old.EnvironmentID)
		if err != nil {
			return err
		}
		if last == "" || last == old.Image {
			return nil
		}
		// One that failed before its image was known, of the source that is saved: Deploy would run the same.
		if old.Image == "" {
			inst, err := s.store.GetInstance(r.Context(), old.ServiceID, old.EnvironmentID)
			if err != nil {
				return err
			}
			if reflect.DeepEqual(inst.Config.Source, old.Config.Source) {
				return nil
			}
		}
	}
	err := s.authorizeProject(r, sv.ProjectID, "admin")
	if errors.Is(err, errForbidden) {
		return forbiddenError{errRunsOnDatabase}
	}
	return err
}

// lastLiveImage is the image of the newest deployment that went live, or empty when none did.
func (s *Store) lastLiveImage(ctx context.Context, serviceID, envID uuid.UUID) (image string, err error) {
	err = s.db.QueryRow(ctx, `SELECT COALESCE((SELECT image FROM deployments WHERE service_id=$1 AND environment_id=$2
		AND live_at IS NOT NULL ORDER BY created_at DESC, id DESC LIMIT 1), '')`, serviceID, envID).Scan(&image)
	return image, err
}
