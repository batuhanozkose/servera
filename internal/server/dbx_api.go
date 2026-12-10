package server

import (
	"encoding/json"
	"errors"
	"fmt"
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
	r.Get("/services/{serviceID}/database/databases", s.handleDB(s.dbDatabases, "member"))
	r.Get("/services/{serviceID}/database/documents", s.handleDB(s.dbDocuments, "member"))
	r.Get("/services/{serviceID}/database/document", s.handleDB(s.dbDocument, "member"))
	r.Post("/services/{serviceID}/database/documents", s.handleDB(s.dbWriteDocument, "admin"))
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

// needEngine refuses a request for engines other than the ones named.
func needEngines(t *dbTarget, engines ...string) error {
	for _, e := range engines {
		if t.engine == e {
			return nil
		}
	}
	return validationError{errors.New("not available for this database")}
}

func (s *Server) dbTables(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	var ts []pgTable
	var err error
	switch t.engine {
	case "postgres":
		ts, err = s.pgTables(r.Context(), t)
	case "mysql":
		ts, err = s.myTables(r.Context(), t)
	case "mongo":
		ts, err = s.mongoTables(r.Context(), t)
	default:
		err = validationError{errors.New("not available for this database")}
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ts)
}

func (s *Server) dbRows(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngines(t, "postgres", "mysql"); err != nil {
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
	var page *RowsPage
	if t.engine == "mysql" {
		page, err = s.myRows(r.Context(), t, rq)
	} else {
		page, err = s.pgRows(r.Context(), t, rq)
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) dbApplyRows(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngines(t, "postgres", "mysql"); err != nil {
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
	apply := s.pgApply
	if t.engine == "mysql" {
		apply = s.myApply
	}
	n, err := apply(r.Context(), t, schema, name, in.Changes)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &t.sv.ProjectID, "database.rows.change", "service", &t.sv.ID, map[string]any{"table": in.Table, "changes": n})
	writeJSON(w, http.StatusOK, map[string]int{"applied": n})
}

func (s *Server) dbQuery(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	var in struct {
		Query    string `json:"query"`
		Write    bool   `json:"write"`
		Database string `json:"database"` // MongoDB: the database the expression's db is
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
	var out any
	var err error
	switch t.engine {
	case "postgres":
		out, err = s.pgQuery(r.Context(), t, in.Query, in.Write)
	case "mysql":
		out, err = s.myQuery(r.Context(), t, in.Query, in.Write)
	case "mongo":
		out, err = s.mongoQuery(r.Context(), t, in.Database, in.Query, in.Write)
	default:
		out, err = s.redisCommand(r.Context(), t, in.Query, in.Write)
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) dbHealth(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	var out any
	var err error
	switch t.engine {
	case "postgres":
		out, err = s.pgHealth(r.Context(), t)
	case "mysql":
		out, err = s.myHealth(r.Context(), t)
	case "mongo":
		out, err = s.mongoHealth(r.Context(), t)
	default:
		out, err = s.redisHealth(r.Context(), t)
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) dbAction(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngines(t, "postgres", "mysql", "mongo"); err != nil {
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
	var msg string
	var err error
	if id, ok := strings.CutPrefix(in.Action, "cancel:"); ok && t.engine != "postgres" {
		msg, err = s.cancelOp(r.Context(), t, id)
	} else if in.Action == "enable-binlog" && t.engine == "mysql" {
		if _, err := s.enableMariaDBBinlog(r.Context(), t.sv, t.env.ID); err != nil {
			s.fail(w, err)
			return
		}
		s.audit(r, &t.sv.ProjectID, "database.action", "service", &t.sv.ID, map[string]string{"action": in.Action})
		writeJSON(w, http.StatusOK, map[string]any{"pendingDeploy": true,
			"message": "The binary log turns on when MariaDB restarts: deploy the database. It is copied every minute from then on, and the next backup starts the window it can be restored to."})
		return
	} else if t.engine == "postgres" {
		msg, err = s.pgAction(r.Context(), t, in.Action, in.Table)
	} else {
		err = validationError{fmt.Errorf("unknown action %q", in.Action)}
	}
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

func (s *Server) dbDatabases(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngine(t, "mongo"); err != nil {
		s.fail(w, err)
		return
	}
	names, err := s.mongoDatabases(r.Context(), t)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, names)
}

func (s *Server) dbDocuments(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngine(t, "mongo"); err != nil {
		s.fail(w, err)
		return
	}
	q := r.URL.Query()
	database, collection, err := splitCollection(q.Get("table"))
	if err != nil {
		s.fail(w, err)
		return
	}
	mq := mongoQuery{Database: database, Collection: collection, Filter: q.Get("filter"), Sort: q.Get("sort")}
	mq.Skip, _ = strconv.Atoi(q.Get("skip"))
	mq.Limit, _ = strconv.Atoi(q.Get("limit"))
	page, err := s.mongoDocuments(r.Context(), t, mq)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) dbDocument(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngine(t, "mongo"); err != nil {
		s.fail(w, err)
		return
	}
	q := r.URL.Query()
	database, collection, err := splitCollection(q.Get("table"))
	if err != nil {
		s.fail(w, err)
		return
	}
	doc, err := s.mongoDocument(r.Context(), t, database, collection, q.Get("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(doc)
}

func (s *Server) dbWriteDocument(w http.ResponseWriter, r *http.Request, t *dbTarget) {
	if err := needEngine(t, "mongo"); err != nil {
		s.fail(w, err)
		return
	}
	var in MongoWrite
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	id, err := s.mongoWrite(r.Context(), t, in)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &t.sv.ProjectID, "database.document."+in.Op, "service", &t.sv.ID, map[string]string{"collection": in.Collection})
	writeJSON(w, http.StatusOK, map[string]json.RawMessage{"id": id})
}
