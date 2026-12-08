package server

import (
	"context"
	"net/http"
)

// The first-run checklist: what an owner should set up after creating the installation. Each
// item is read from the real state (a backup target exists, a channel exists…), never from a
// record of clicks, so it stays true when something is set up from Settings instead of the
// welcome steps, or removed again later.

const settingChecklistDismissed = "setup_checklist_dismissed"

type checklistItem struct {
	ID   string `json:"id"`
	Done bool   `json:"done"`
}

type checklist struct {
	Items     []checklistItem `json:"items"`
	Dismissed bool            `json:"dismissed"`
}

func (s *Server) exists(ctx context.Context, query string, args ...any) bool {
	var ok bool
	_ = s.store.db.QueryRow(ctx, `SELECT EXISTS (`+query+`)`, args...).Scan(&ok)
	return ok
}

func (s *Server) setupChecklist(ctx context.Context) checklist {
	setting := func(key string) bool { return s.exists(ctx, `SELECT 1 FROM settings WHERE key=$1`, key) }
	c := checklist{Items: []checklistItem{
		{ID: "backups", Done: setting(settingBackupTarget)},
		{ID: "recovery-key", Done: s.exists(ctx, `SELECT 1 FROM audit_log WHERE action='settings.recovery_key.reveal'`)},
		{ID: "notifications", Done: s.exists(ctx, `SELECT 1 FROM notification_channels`)},
		{ID: "cloudflare", Done: setting(settingCloudflare)},
		{ID: "github", Done: setting(settingGitHubApp)},
		{ID: "project", Done: s.exists(ctx, `SELECT 1 FROM projects WHERE deleted_at IS NULL`)},
	}}
	var dismissed bool
	if err := s.store.GetSetting(ctx, settingChecklistDismissed, &dismissed); err == nil {
		c.Dismissed = dismissed
	}
	return c
}

// GET /setup/checklist (owners).
func (s *Server) getChecklist(w http.ResponseWriter, r *http.Request) {
	if !s.isInstanceAdmin(r) {
		s.fail(w, errForbidden)
		return
	}
	writeJSON(w, http.StatusOK, s.setupChecklist(r.Context()))
}

// PUT /setup/checklist {dismissed}: hide the checklist on Projects (or show it again).
func (s *Server) putChecklist(w http.ResponseWriter, r *http.Request) {
	if !s.isInstanceAdmin(r) {
		s.fail(w, errForbidden)
		return
	}
	var in struct {
		Dismissed bool `json:"dismissed"`
	}
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if err := s.store.SetSetting(r.Context(), settingChecklistDismissed, in.Dismissed); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.setupChecklist(r.Context()))
}
