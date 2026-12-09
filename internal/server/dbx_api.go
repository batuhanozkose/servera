package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// The database browser over the API (ADR 0026). Reading needs a project member; changing data,
// running a query with writes, actions and extensions need an admin, and are audited (without
// the values or the query text, which may hold personal data).

func (s *Server) dbxRoutes(r interface {
	Get(string, http.HandlerFunc)
	Post(string, http.HandlerFunc)
}) {
	r.Get("/services/{serviceID}/database/tables", s.handleDB(s.dbTables, "member"))
	r.Get("/services/{serviceID}/database/rows", s.handleDB(s.dbRows, "member"))
	r.Post("/services/{serviceID}/database/rows", s.handleDB(s.dbApplyRows, "admin"))
	r.Post("/services/{serviceID}/database/query", s.handleDB(s.dbQuery, "member"))
	r.Get("/services/{serviceID}/database/health", s.handleDB(s.dbHealth, "member"))
	r.Post("/services/{serviceID}/database/actions", s.handleDB(s.dbAction, "admin"))
	r.Get("/services/{serviceID}/database/extensions", s.handleDB(s.dbExtensions, "member"))
	r.Post("/services/{serviceID}/database/extensions", s.handleDB(s.dbSetExtension, "admin"))
	r.Get("/services/{serviceID}/database/keys", s.handleDB(s.dbKeys, "member"))
	r.Get("/services/{serviceID}/database/key", s.handleDB(s.dbKey, "member"))
	r.Post("/services/{serviceID}/database/key", s.handleDB(s.dbWriteKey, "admin"))
	r.Get("/services/{serviceID}/database/version", s.handleDB(s.dbVersion, "member"))
	r.Post("/services/{serviceID}/database/rebuild", s.handleDB(s.dbRebuild, "admin"))
	r.Post("/services/{serviceID}/database/rebuild/rollback", s.handleDB(s.dbRebuildRollback, "admin"))
	r.Post("/services/{serviceID}/database/rebuild/finish", s.handleDB(s.dbRebuildFinish, "admin"))
	r.Post("/services/{serviceID}/database/update-image", s.handleDB(s.dbUpdateImage, "admin"))
}

func needEngine(t *dbTarget, engine string) error {
	if t.engine != engine {
		return validationError{errors.New("not available for this database")}
	}
	return nil
}

func splitTable(v string) (string, string, error) {
	schema, name, ok := strings.Cut(v, ".")
	if !ok || schema == "" || name == "" {
		return "", "", validationError{errors.New("table must be schema.name")}
	}
	return schema, name, nil
}

func (s *Server) dbTables(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngine(t, "postgres"); err != nil {
		s.fail(w, err)
		return
	}
	ts, err := s.pgTables(r.Context(), t)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ts)
}

func (s *Server) dbRows(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngine(t, "postgres"); err != nil {
		s.fail(w, err)
		return
	}
	q := r.URL.Query()
	schema, name, err := splitTable(q.Get("table"))
	if err != nil {
		s.fail(w, err)
		return
	}
	rq := rowsQuery{Schema: schema, Name: name, Sort: q.Get("sort"), Desc: q.Get("desc") == "true", Full: q.Get("full") == "true"}
	rq.Offset, _ = strconv.Atoi(q.Get("offset"))
	rq.Limit, _ = strconv.Atoi(q.Get("limit"))
	if f := q.Get("filters"); f != "" {
		if err := json.Unmarshal([]byte(f), &rq.Filters); err != nil {
			s.fail(w, validationError{errors.New("filters must be a JSON list")})
			return
		}
	}
	page, err := s.pgRows(r.Context(), t, rq)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) dbApplyRows(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngine(t, "postgres"); err != nil {
		s.fail(w, err)
		return
	}
	var in struct {
		Table   string      `json:"table"`
		Changes []RowChange `json:"changes"`
	}
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	schema, name, err := splitTable(in.Table)
	if err != nil {
		s.fail(w, err)
		return
	}
	if len(in.Changes) == 0 || len(in.Changes) > 500 {
		s.fail(w, validationError{errors.New("send between 1 and 500 changes")})
		return
	}
	n, err := s.pgApply(r.Context(), t, schema, name, in.Changes)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &t.sv.ProjectID, "database.rows.change", "service", &t.sv.ID, map[string]any{"table": in.Table, "changes": n})
	writeJSON(w, http.StatusOK, map[string]int{"applied": n})
}

func (s *Server) dbQuery(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	var in struct {
		Query string `json:"query"`
		Write bool   `json:"write"`
	}
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if in.Write {
		if err := s.authorizeProject(r, t.sv.ProjectID, "admin"); err != nil {
			s.fail(w, err)
			return
		}
		s.audit(r, &t.sv.ProjectID, "database.query.write", "service", &t.sv.ID, nil)
	}
	if err := needBrowser(t); err != nil {
		s.fail(w, err)
		return
	}
	var out any
	var err error
	if t.engine == "postgres" {
		out, err = s.pgQuery(r.Context(), t, in.Query, in.Write)
	} else {
		out, err = s.redisCommand(r.Context(), t, in.Query, in.Write)
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) dbHealth(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needBrowser(t); err != nil {
		s.fail(w, err)
		return
	}
	var out any
	var err error
	if t.engine == "postgres" {
		out, err = s.pgHealth(r.Context(), t)
	} else {
		out, err = s.redisHealth(r.Context(), t)
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) dbAction(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngine(t, "postgres"); err != nil {
		s.fail(w, err)
		return
	}
	var in struct {
		Action string `json:"action"`
		Table  string `json:"table,omitempty"`
	}
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	msg, err := s.pgAction(r.Context(), t, in.Action, in.Table)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &t.sv.ProjectID, "database.action", "service", &t.sv.ID, map[string]string{"action": in.Action, "table": in.Table})
	writeJSON(w, http.StatusOK, actionResult(msg))
}

// actionResult says what happened; pendingDeploy means a change to the start command waits for
// a deploy (shown as a change, like any other).
func actionResult(msg string) map[string]any {
	if msg == "pending-deploy" {
		return map[string]any{"pendingDeploy": true, "message": "It loads when PostgreSQL starts: deploy the database, and Servera creates it once the deployment is live."}
	}
	return map[string]any{"pendingDeploy": false, "message": msg}
}

func (s *Server) dbExtensions(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngine(t, "postgres"); err != nil {
		s.fail(w, err)
		return
	}
	exts, err := s.pgExtensions(r.Context(), t)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, exts)
}

func (s *Server) dbSetExtension(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngine(t, "postgres"); err != nil {
		s.fail(w, err)
		return
	}
	var in struct {
		Name    string `json:"name"`
		Install bool   `json:"install"`
	}
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	msg, err := s.pgSetExtension(r.Context(), t, in.Name, in.Install)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &t.sv.ProjectID, "database.extension", "service", &t.sv.ID, map[string]any{"name": in.Name, "install": in.Install})
	writeJSON(w, http.StatusOK, actionResult(msg))
}

func (s *Server) dbKeys(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngine(t, "redis"); err != nil {
		s.fail(w, err)
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	keys, err := s.redisKeys(r.Context(), t, q.Get("pattern"), q.Get("cursor"), limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, keys)
}

func (s *Server) dbKey(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngine(t, "redis"); err != nil {
		s.fail(w, err)
		return
	}
	d, err := s.redisKey(r.Context(), t, r.URL.Query().Get("key"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) dbWriteKey(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngine(t, "redis"); err != nil {
		s.fail(w, err)
		return
	}
	var in RedisWrite
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if err := s.redisWrite(r.Context(), t, in); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &t.sv.ProjectID, "database.key."+in.Op, "service", &t.sv.ID, nil)
	w.WriteHeader(http.StatusNoContent)
}
