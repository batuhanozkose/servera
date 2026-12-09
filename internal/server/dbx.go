package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// The database browser (ADR 0026): Data, Query and Health for a database service, run inside its
// running container through the agent (exec_capture), so no port is opened and no client is
// installed. Queries are read-only unless the request says otherwise, time out, and their output
// is capped.

// dbTarget is a running database service in one environment.
type dbTarget struct {
	sv     Service
	env    Environment
	dep    Deployment
	engine string // postgres | redis
}

// errNoBrowser: MySQL and MariaDB have their version and updates here, not the browser yet.
const errNoBrowser = "the database browser supports Postgres and Redis (Valkey) for now"

// needBrowser refuses what only the browser's engines answer (queries, health).
func needBrowser(t *dbTarget) error {
	if t.engine != "postgres" && t.engine != "redis" {
		return validationError{errors.New(errNoBrowser)}
	}
	return nil
}

var errDBNotRunning = conflictError{errors.New("the database is not running: start it to browse its data")}

// dbTarget loads the service and its running deployment; min is the role the request needs.
func (s *Server) dbTarget(r *http.Request, min string) (*dbTarget, error) {
	sv, env, err := s.serviceCtx(r, min, true)
	if err != nil {
		return nil, err
	}
	engine := engineOf(sv.Template)
	if sv.Kind != "database" || (engine != "postgres" && engine != "redis" && engine != "mysql") {
		return nil, validationError{errors.New(errNoBrowser)}
	}
	dep, err := s.store.ActiveDeployment(r.Context(), sv.ID, env.ID)
	if err != nil || dep.NodeID == nil || dep.Status != "active" {
		return nil, errDBNotRunning
	}
	return &dbTarget{sv: sv, env: *env, dep: dep, engine: engine}, nil
}

// dbExec runs a command in the database's container and returns what it printed.
func (s *Server) dbExec(ctx context.Context, t *dbTarget, cmd []string, env map[string]string, stdin string, timeout time.Duration) (*protocol.ExecCaptureResult, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res := &protocol.ExecCaptureResult{}
	err := s.hub.RequestOK(ctx, *t.dep.NodeID, protocol.RequestExecCapture, protocol.ExecCaptureRequest{
		Container: workloadName(t.sv.Slug, t.dep.ID, 0), Cmd: cmd, Env: env, Stdin: stdin,
	}, nil, res)
	if err != nil {
		if strings.Contains(err.Error(), "unknown request kind") {
			return nil, conflictError{errors.New("this server's agent is older than the database browser: upgrade Servera on it")}
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, conflictError{fmt.Errorf("the database did not answer within %s", timeout)}
		}
		return nil, err
	}
	return res, nil
}

// splitSQL splits a script into statements at semicolons outside quotes, dollar quotes and
// comments. Empty statements are dropped.
func splitSQL(sql string) []string {
	var out []string
	start := 0
	flush := func(end int) {
		if st := strings.TrimSpace(sql[start:end]); st != "" && !onlyComments(st) {
			out = append(out, st)
		}
		start = end + 1
	}
	for i := 0; i < len(sql); i++ {
		c := sql[i]
		switch {
		case c == '\'' || c == '"':
			for i++; i < len(sql); i++ {
				if sql[i] == c {
					if i+1 < len(sql) && sql[i+1] == c { // doubled quote
						i++
						continue
					}
					break
				}
			}
		case c == '-' && i+1 < len(sql) && sql[i+1] == '-':
			for i < len(sql) && sql[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(sql) && sql[i+1] == '*':
			end := strings.Index(sql[i+2:], "*/")
			if end < 0 {
				i = len(sql)
			} else {
				i += end + 3
			}
		case c == '$':
			// $tag$ … $tag$
			j := i + 1
			for j < len(sql) && (sql[j] == '_' || sql[j] >= 'a' && sql[j] <= 'z' || sql[j] >= 'A' && sql[j] <= 'Z' || sql[j] >= '0' && sql[j] <= '9') {
				j++
			}
			if j < len(sql) && sql[j] == '$' && (j == i+1 || !(sql[i+1] >= '0' && sql[i+1] <= '9')) {
				tag := sql[i : j+1]
				end := strings.Index(sql[j+1:], tag)
				if end < 0 {
					i = len(sql)
				} else {
					i = j + 1 + end + len(tag) - 1
				}
			}
		case c == ';':
			flush(i)
		}
	}
	if start < len(sql) {
		flush(len(sql))
	}
	return out
}

func onlyComments(st string) bool {
	for _, line := range strings.Split(st, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "--") {
			return strings.HasPrefix(line, "/*") && strings.HasSuffix(st, "*/")
		}
	}
	return true
}
