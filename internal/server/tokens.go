package server

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ---- API tokens -------------------------------------------------------------------------------
//
// A token acts as its user, optionally narrowed: Role caps the user's role on every project
// (viewer, member, admin) and Projects limits it to some projects. Restricted tokens cannot
// administer the installation, create projects or create further tokens, and projects outside
// their scope look like they do not exist.

type APIToken struct {
	ID         uuid.UUID   `json:"id"`
	Name       string      `json:"name"`
	Prefix     string      `json:"prefix"`
	Role       *string     `json:"role"`
	Projects   []uuid.UUID `json:"projects"`
	CreatedAt  time.Time   `json:"createdAt"`
	LastUsedAt *time.Time  `json:"lastUsedAt"`
	ExpiresAt  *time.Time  `json:"expiresAt"`
}

// TokenScope is the narrowing of a token; the zero value means none.
type TokenScope struct {
	TokenID  uuid.UUID
	Role     string      // "" = no ceiling
	Projects []uuid.UUID // nil = all
}

func (t *TokenScope) restricted() bool { return t != nil && (t.Role != "" || t.Projects != nil) }

func (t *TokenScope) allowsProject(id uuid.UUID) bool {
	return t == nil || t.Projects == nil || slices.Contains(t.Projects, id)
}

// capRole returns the lower of the user's role and the token's ceiling.
func (t *TokenScope) capRole(role string) string {
	if t == nil || t.Role == "" || roleRank[role] <= roleRank[t.Role] {
		return role
	}
	return t.Role
}

func (s *Store) APITokenScope(ctx context.Context, hash []byte) (uuid.UUID, *TokenScope, error) {
	var uid uuid.UUID
	sc := &TokenScope{}
	var role *string
	err := s.db.QueryRow(ctx, `UPDATE api_tokens SET last_used_at=now() WHERE token_hash=$1
		AND (expires_at IS NULL OR expires_at > now()) RETURNING user_id, id, role, project_ids`, hash).Scan(&uid, &sc.TokenID, &role, &sc.Projects)
	if role != nil {
		sc.Role = *role
	}
	return uid, sc, mapErr(err)
}

func (s *Store) CreateScopedToken(ctx context.Context, userID uuid.UUID, name string, hash []byte, prefix string, role *string, projects []uuid.UUID, expires *time.Time) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	_, err := s.db.Exec(ctx, `INSERT INTO api_tokens (id,user_id,name,token_hash,prefix,role,project_ids,expires_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		id, userID, name, hash, prefix, role, projects, expires)
	return id, err
}

func (s *Store) ListAPITokens(ctx context.Context, userID uuid.UUID) ([]APIToken, error) {
	rows, err := s.db.Query(ctx, `SELECT id,name,prefix,role,project_ids,created_at,last_used_at,expires_at FROM api_tokens WHERE user_id=$1 ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (APIToken, error) {
		var t APIToken
		return t, r.Scan(&t.ID, &t.Name, &t.Prefix, &t.Role, &t.Projects, &t.CreatedAt, &t.LastUsedAt, &t.ExpiresAt)
	})
}

func (s *Store) DeleteAPIToken(ctx context.Context, userID, id uuid.UUID) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM api_tokens WHERE id=$1 AND user_id=$2`, id, userID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// POST /tokens {name, role?, projects?: [id or name], expiresInDays?}
func (s *Server) createToken(w http.ResponseWriter, r *http.Request) {
	p := principal(r.Context())
	if p.Scope.restricted() {
		writeError(w, http.StatusForbidden, "a restricted token cannot create tokens")
		return
	}
	var in struct {
		Name          string   `json:"name"`
		Role          string   `json:"role"`
		Projects      []string `json:"projects"`
		ExpiresInDays int      `json:"expiresInDays"`
	}
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 100 {
		writeError(w, http.StatusUnprocessableEntity, "name must be 1-100 characters")
		return
	}
	var role *string
	switch in.Role {
	case "":
	case "viewer", "member", "admin":
		role = &in.Role
	default:
		writeError(w, http.StatusUnprocessableEntity, "role must be viewer, member or admin")
		return
	}
	var projects []uuid.UUID
	if len(in.Projects) > 0 {
		mine, err := s.store.ListProjects(r.Context(), p.UserID)
		if err != nil {
			s.fail(w, err)
			return
		}
		for _, ref := range in.Projects {
			found := false
			for _, pr := range mine {
				if pr.ID.String() == ref || strings.EqualFold(pr.Name, ref) || strings.EqualFold(pr.Slug, ref) {
					if !slices.Contains(projects, pr.ID) {
						projects = append(projects, pr.ID)
					}
					found = true
				}
			}
			if !found {
				writeError(w, http.StatusUnprocessableEntity, "unknown project "+ref)
				return
			}
		}
	}
	var expires *time.Time
	if in.ExpiresInDays < 0 || in.ExpiresInDays > 3650 {
		writeError(w, http.StatusUnprocessableEntity, "expiresInDays must be between 0 (never) and 3650")
		return
	}
	if in.ExpiresInDays > 0 {
		t := time.Now().Add(time.Duration(in.ExpiresInDays) * 24 * time.Hour)
		expires = &t
	}
	tok, hash := newToken(tokenPrefix)
	id, err := s.store.CreateScopedToken(r.Context(), p.UserID, in.Name, hash, tok[:8], role, projects, expires)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.store.Audit(r.Context(), nil, &p.UserID, p.Kind, "token.create", "api_token", &id, map[string]any{"name": in.Name, "role": in.Role, "projects": projects, "expiresInDays": in.ExpiresInDays})
	writeJSON(w, http.StatusCreated, map[string]any{"id": id.String(), "token": tok, "role": role, "projects": projects, "expiresAt": expires})
}

func (s *Server) listTokens(w http.ResponseWriter, r *http.Request) {
	p := principal(r.Context())
	if p.Scope.restricted() {
		writeError(w, http.StatusForbidden, "a restricted token cannot manage tokens")
		return
	}
	ts, err := s.store.ListAPITokens(r.Context(), p.UserID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ts)
}

func (s *Server) deleteToken(w http.ResponseWriter, r *http.Request) {
	p := principal(r.Context())
	id, err := uuidParam(r, "tokenID")
	if err != nil {
		s.fail(w, err)
		return
	}
	// A restricted token may revoke only itself (e.g. `servera logout`).
	if p.Scope.restricted() && p.Scope.TokenID != id {
		writeError(w, http.StatusForbidden, "a restricted token can only revoke itself")
		return
	}
	if err := s.store.DeleteAPIToken(r.Context(), p.UserID, id); err != nil {
		s.fail(w, err)
		return
	}
	s.store.Audit(r.Context(), nil, &p.UserID, p.Kind, "token.revoke", "api_token", &id, nil)
	w.WriteHeader(http.StatusNoContent)
}

// GET /tokens/current: the token the request was made with (for `servera whoami`).
func (s *Server) currentToken(w http.ResponseWriter, r *http.Request) {
	p := principal(r.Context())
	if p.Scope == nil {
		writeJSON(w, http.StatusOK, map[string]any{"kind": p.Kind})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"kind": p.Kind, "id": p.Scope.TokenID, "role": p.Scope.Role, "projects": p.Scope.Projects})
}

// denyRestricted refuses tokens limited to projects or a role on installation-level endpoints
// (nodes, GitHub): such a token is meant for one project's automation.
func (s *Server) denyRestricted(w http.ResponseWriter, r *http.Request) bool {
	if principal(r.Context()).Scope.restricted() {
		writeError(w, http.StatusForbidden, "this API token is limited to projects or a role; use the dashboard or an unrestricted token")
		return true
	}
	return false
}

// requireSession keeps the most sensitive installation settings (the backup recovery key and
// where backups go) to a signed-in person in the dashboard: an API token, even an
// unrestricted one, cannot read or change them.
func (s *Server) requireSession(w http.ResponseWriter, r *http.Request) bool {
	if principal(r.Context()).Kind != "session" {
		writeError(w, http.StatusForbidden, "this setting can only be used from the dashboard")
		return false
	}
	return true
}
