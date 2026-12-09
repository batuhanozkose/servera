package server

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// Image garbage collection (ADR 0031): built images (servera/<service>:<deployment>) pile up on
// every node, one per deploy, plus the copies other nodes keep. Every 6 hours, and on demand, each
// node removes the ones the control plane no longer keeps.

// imageGCKeepSQL selects the built images to keep: those of deployments that run or are on their way,
// anything younger than the minimum age ($1 seconds, 24 hours by default), and the last three
// deployments of each service that went live (rollbacks and moves reach for those).
const imageGCKeepSQL = `SELECT DISTINCT image FROM deployments WHERE image LIKE 'servera/%' AND (
	status IN ('queued','building','deploying','active','crashed')
	OR created_at > now() - make_interval(secs => $1)
	OR finished_at > now() - make_interval(secs => $1)
	OR id IN (SELECT id FROM (SELECT id, row_number() OVER (PARTITION BY service_id, environment_id ORDER BY live_at DESC) AS n
		FROM deployments WHERE live_at IS NOT NULL) recent WHERE n <= 3))
UNION
-- the image a deployment on its way will have: a build tags it before the deployment records it
SELECT 'servera/' || service_id || ':' || id FROM deployments WHERE status IN ('queued','building','deploying')`

// ImageGCOutcome is what one node removed.
type ImageGCOutcome struct {
	Node    string `json:"node"`
	Removed int    `json:"removed"`
	Bytes   int64  `json:"bytes"`
	Kept    int    `json:"kept"`
	Error   string `json:"error,omitempty"`
}

func (s *Server) runImageGCLoop(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(15 * time.Minute):
	}
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		s.collectImages(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// collectImages asks every online node that can to remove the built images not kept.
func (s *Server) collectImages(ctx context.Context) []ImageGCOutcome {
	rows, err := s.store.db.Query(ctx, imageGCKeepSQL, s.cfg.ImageGCMinAge.Seconds())
	if err != nil {
		s.log.Warn("image gc: list images to keep", "err", err)
		return nil
	}
	keep := []string{}
	for rows.Next() {
		var img string
		if rows.Scan(&img) == nil && builtImage(img) {
			keep = append(keep, img)
		}
	}
	rows.Close()
	if rows.Err() != nil {
		return nil
	}
	var out []ImageGCOutcome
	for _, id := range s.hub.OnlineNodes() {
		if !s.hub.hasFeature(id, protocol.FeatureImageGC) {
			continue
		}
		o := ImageGCOutcome{Node: id.String()}
		if n, err := s.store.GetNode(ctx, id); err == nil {
			o.Node = n.Name
		}
		rctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		var res protocol.ImageGCResult
		err := s.hub.RequestOK(rctx, id, protocol.RequestImageGC, protocol.ImageGCRequest{Keep: keep, MinAgeSeconds: int(s.cfg.ImageGCMinAge.Seconds())}, nil, &res)
		cancel()
		if err != nil {
			o.Error = err.Error()
			out = append(out, o)
			continue
		}
		o.Removed, o.Bytes, o.Kept = len(res.Removed), res.Bytes, res.Kept
		if len(res.Removed) > 0 {
			s.forgetImages(ctx, id, res.Removed)
			s.log.Info("image gc", "node", o.Node, "removed", o.Removed, "bytes", o.Bytes)
		}
		out = append(out, o)
	}
	return out
}

// forgetImages drops the records of copies a node no longer has.
func (s *Server) forgetImages(ctx context.Context, node uuid.UUID, images []string) {
	_, _ = s.store.db.Exec(ctx, `DELETE FROM deployment_images di USING deployments d
		WHERE di.deployment_id = d.id AND di.node_id = $1 AND d.image = ANY($2)`, node, images)
}

// POST /system/image-gc: remove unused built images on every node now (installation owner).
func (s *Server) imageGCNow(w http.ResponseWriter, r *http.Request) {
	if !s.isInstanceAdmin(r) {
		s.fail(w, errForbidden)
		return
	}
	out := s.collectImages(r.Context())
	if out == nil {
		out = []ImageGCOutcome{}
	}
	s.audit(r, nil, "system.image_gc", "system", nil, out)
	writeJSON(w, http.StatusOK, out)
}
