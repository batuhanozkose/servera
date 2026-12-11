package server

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// Volume garbage collection. Deleting a volume (or its service, environment or project) marks it
// deleted; its Docker volume stays on the server for a grace period (SERVERA_VOLUME_GC_GRACE, a day
// by default), in which an administrator can still copy the data out by hand, and is then removed.
// The copy a moved volume leaves on its old server goes the same way a day after the move. The
// agent removes only the names it is given, never "everything else", so a control plane that lost
// track of its volumes cannot empty a server.

// volumeGCSQL lists what to remove, one row per copy: a deleted volume past the grace period on its
// server (purged_at records that copy gone), and the copy a move left on the old server
// (moved_from_node is cleared once it is gone), a day after the move or the deletion.
const volumeGCSQL = `SELECT id, node_id, false FROM volumes
	WHERE deleted_at IS NOT NULL AND purged_at IS NULL AND deleted_at < now() - make_interval(secs => $1) AND node_id IS NOT NULL
UNION ALL
SELECT id, moved_from_node, true FROM volumes
	WHERE moved_from_node IS NOT NULL AND moved_from_node IS DISTINCT FROM node_id
	AND (moved_at < now() - make_interval(secs => $1) OR deleted_at < now() - make_interval(secs => $1))`

// VolumeGCOutcome is what one server removed.
type VolumeGCOutcome struct {
	Node    string            `json:"node"`
	Removed int               `json:"removed"`
	Bytes   int64             `json:"bytes"`
	Failed  map[string]string `json:"failed,omitempty"`
	Error   string            `json:"error,omitempty"`
}

func (s *Server) runVolumeGCLoop(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(10 * time.Minute):
	}
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		s.collectVolumes(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// gcVolume is one copy to remove: the volume's id, and whether it is the copy a move left behind.
type gcVolume struct {
	id    uuid.UUID
	moved bool
}

// collectVolumes asks every online server that can to remove the Docker volumes due.
func (s *Server) collectVolumes(ctx context.Context) []VolumeGCOutcome {
	rows, err := s.store.db.Query(ctx, volumeGCSQL, s.cfg.VolumeGCGrace.Seconds())
	if err != nil {
		s.log.Warn("volume gc: list volumes", "err", err)
		return nil
	}
	due := map[uuid.UUID][]gcVolume{}
	for rows.Next() {
		var id, node uuid.UUID
		var moved bool
		if rows.Scan(&id, &node, &moved) == nil {
			due[node] = append(due[node], gcVolume{id: id, moved: moved})
		}
	}
	rows.Close()
	if rows.Err() != nil {
		return nil
	}
	out := []VolumeGCOutcome{}
	for _, nodeID := range s.hub.OnlineNodes() {
		vols := due[nodeID]
		if len(vols) == 0 || !s.hub.hasFeature(nodeID, protocol.FeatureVolumeGC) {
			continue
		}
		o := VolumeGCOutcome{Node: nodeID.String()}
		if n, err := s.store.GetNode(ctx, nodeID); err == nil {
			o.Node = n.Name
		}
		names := make([]string, len(vols))
		byName := map[string]gcVolume{}
		for i, v := range vols {
			names[i] = Volume{ID: v.id}.DockerName()
			byName[names[i]] = v
		}
		rctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		var res protocol.VolumeGCResult
		err := s.hub.RequestOK(rctx, nodeID, protocol.RequestVolumeGC, protocol.VolumeGCRequest{Remove: names}, nil, &res)
		cancel()
		if err != nil {
			o.Error = err.Error()
			out = append(out, o)
			continue
		}
		// Removed or never there: either way this server holds nothing of it any more.
		for _, name := range append(res.Removed, res.Missing...) {
			s.forgetVolumeCopy(ctx, byName[name], nodeID)
		}
		o.Removed, o.Bytes, o.Failed = len(res.Removed), res.Bytes, res.Failed
		if len(res.Removed) > 0 || len(res.Failed) > 0 {
			s.log.Info("volume gc", "node", o.Node, "removed", o.Removed, "bytes", o.Bytes, "failed", len(res.Failed))
		}
		out = append(out, o)
	}
	return out
}

// forgetVolumeCopy records that a server no longer holds a copy of a volume's data.
func (s *Server) forgetVolumeCopy(ctx context.Context, v gcVolume, nodeID uuid.UUID) {
	switch {
	case v.id == uuid.Nil:
	case v.moved:
		_, _ = s.store.db.Exec(ctx, `UPDATE volumes SET moved_from_node = NULL, moved_at = NULL WHERE id = $1 AND moved_from_node = $2`, v.id, nodeID)
	default:
		_, _ = s.store.db.Exec(ctx, `UPDATE volumes SET purged_at = now() WHERE id = $1 AND node_id = $2 AND deleted_at IS NOT NULL`, v.id, nodeID)
	}
}

// POST /system/volume-gc: remove the data of deleted volumes past the grace period now
// (installation owner).
func (s *Server) volumeGCNow(w http.ResponseWriter, r *http.Request) {
	if !s.isInstanceAdmin(r) {
		s.fail(w, errForbidden)
		return
	}
	out := s.collectVolumes(r.Context())
	if out == nil {
		out = []VolumeGCOutcome{}
	}
	s.audit(r, nil, "system.volume_gc", "system", nil, out)
	writeJSON(w, http.StatusOK, out)
}
