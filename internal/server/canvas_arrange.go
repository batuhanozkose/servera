package server

import (
	"errors"
	"net/http"
)

// POST /projects/{projectID}/arrange?environment=: lay the canvas out again from the services'
// connections in that environment (layeredLayout), as an import does. It answers the positions
// the cards had, so the dashboard can undo it.
func (s *Server) arrangeCanvas(w http.ResponseWriter, r *http.Request) {
	p, err := s.projectFromURL(r, "member")
	if err != nil {
		s.fail(w, err)
		return
	}
	envID, err := envQuery(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if env, err := s.store.GetEnvironment(r.Context(), envID); err != nil || env.ProjectID != p.ID {
		s.fail(w, ErrNotFound)
		return
	}
	svcs, err := s.store.ListServices(r.Context(), p.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	var present []Service
	for _, sv := range svcs {
		if _, err := s.store.GetInstance(r.Context(), sv.ID, envID); err == nil {
			present = append(present, sv)
		} else if !errors.Is(err, ErrNotFound) {
			s.fail(w, err)
			return
		}
	}
	vars, err := s.store.ListVariables(r.Context(), envID, nil, true)
	if err != nil {
		s.fail(w, err)
		return
	}
	nodes := make([]layoutNode, 0, len(present))
	for _, sv := range present {
		// Buckets hold data, as databases do: they sit with them.
		nodes = append(nodes, layoutNode{ID: sv.ID.String(), Name: sv.Name, Database: sv.Kind == "database" || sv.Kind == "bucket"})
	}
	var edges [][2]string
	for _, c := range serviceConnections(present, vars) {
		edges = append(edges, [2]string{c.From.String(), c.To.String()})
	}
	layout := layeredLayout(nodes, edges)
	type xy struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	}
	before := map[string]xy{}
	for _, sv := range present {
		before[sv.ID.String()] = xy{sv.CanvasX, sv.CanvasY}
		pos := layout[sv.ID.String()]
		if err := s.store.UpdateService(r.Context(), sv.ID, "", "", &pos[0], &pos[1]); err != nil {
			s.fail(w, err)
			return
		}
	}
	s.audit(r, &p.ID, "project.arrange", "project", &p.ID, nil)
	writeJSON(w, http.StatusOK, map[string]any{"before": before})
}
