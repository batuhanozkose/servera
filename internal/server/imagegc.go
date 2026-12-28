package server

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/protocol"
)

// Image garbage collection (ADR 0031): built images (servera/<service>:<deployment>) pile up on
// every node, one per deploy, plus the copies other nodes keep. So do the images deployments fetched from
// registries, and Servera's own of earlier versions (ADR 0140). Every 6 hours, and on demand, each node
// removes the ones the control plane no longer keeps.

// imageGCKeepSQL selects the built images to keep: those of deployments that run or are on their way,
// anything younger than the minimum age ($1 seconds, 24 hours by default), the last three
// deployments of each service that went live (rollbacks and moves reach for those, and putting a
// deleted service back does), and one held back that nothing has replaced: deploying it anyway takes
// seconds (ADR 0105). $2 is inUseStatuses().
var imageGCKeepSQL = `SELECT DISTINCT image FROM deployments WHERE image LIKE 'servera/%' AND (
	status = ANY($2)
	OR created_at > now() - make_interval(secs => $1)
	OR finished_at > now() - make_interval(secs => $1)
	OR id IN (SELECT id FROM (SELECT d.id, row_number() OVER (PARTITION BY d.service_id, d.environment_id ORDER BY d.live_at DESC) AS n
		FROM deployments d JOIN services sv ON sv.id = d.service_id JOIN environments e ON e.id = d.environment_id
		WHERE d.live_at IS NOT NULL AND ((sv.deleted_at IS NULL AND e.deleted_at IS NULL)
			OR EXISTS (SELECT 1 FROM deletions x WHERE x.id IN (sv.deletion_id, e.deletion_id) AND x.gone_at IS NULL))) recent WHERE n <= 3)
	OR status = 'failed' AND page_check->>'result' = 'held' AND NOT EXISTS (SELECT 1 FROM deployments n
		WHERE n.service_id = deployments.service_id AND n.environment_id = deployments.environment_id AND n.created_at > deployments.created_at))
UNION
-- the image a deployment on its way will have: a build tags it before the deployment records it
SELECT 'servera/' || service_id || ':' || id FROM deployments WHERE status ` + sqlIn(inProgressStatuses())

// fetchedKeepSQL selects the images from registries to keep: those of deployments that run or are on their
// way ($1), of the last three of each service that went live (also of a deleted one that can still be put
// back), and of what was deployed, or ran until, less than $2 seconds ago. Servera's own images that were
// built from source are in no registry: every one a service had stays with it.
const fetchedKeepSQL = `WITH here AS (
	SELECT d.*, row_number() OVER (PARTITION BY d.service_id, d.environment_id, d.live_at IS NULL ORDER BY d.live_at DESC) AS n
	FROM deployments d JOIN services sv ON sv.id = d.service_id JOIN environments e ON e.id = d.environment_id
	WHERE (sv.deleted_at IS NULL AND e.deleted_at IS NULL)
		OR EXISTS (SELECT 1 FROM deletions x WHERE x.id IN (sv.deletion_id, e.deletion_id) AND x.gone_at IS NULL))
SELECT DISTINCT image FROM deployments WHERE image <> '' AND (
	status = ANY($1)
	OR greatest(created_at, finished_at) > now() - make_interval(secs => $2)
	OR id IN (SELECT id FROM here WHERE live_at IS NOT NULL AND n <= 3 OR image LIKE 'servera/%'))`

// fetchedImageAge is how long an image from a registry stays unused before a server removes it by itself:
// who tries something for a few days does not wait for the same download twice. Free Up Space does not
// wait.
const fetchedImageAge = 3 * 24 * time.Hour

// freeableNow is what a server said it could free, and when.
type freeableNow struct {
	mu      sync.Mutex
	bytes   int64
	known   bool // it said it once
	failed  bool // it was asked, and did not say
	asked   time.Time
	running bool
}

// freeableAge is how long a server's word on what it could free holds while somebody looks.
const freeableAge = 5 * time.Minute

// leastFreed is what Free Up Space is worth offering for.
const leastFreed = 50 << 20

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
		s.collectImages(ctx, fetchedImageAge)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// imageGCRequest is what a server is told to keep; images from registries nothing has used for wait may go.
// Those are known by what this very server ran: the same image on another may be a person's.
func (s *Server) imageGCRequest(ctx context.Context, node uuid.UUID, wait time.Duration) (protocol.ImageGCRequest, error) {
	req := protocol.ImageGCRequest{Keep: []string{}, MinAgeSeconds: int(s.cfg.ImageGCMinAge.Seconds()), Fetched: &protocol.FetchedImages{Keep: []string{}}}
	list := func(sql string, args ...any) ([]string, error) {
		rows, err := s.store.db.Query(ctx, sql, args...)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[string])
	}
	built, err := list(imageGCKeepSQL, s.cfg.ImageGCMinAge.Seconds(), inUseStatuses())
	if err != nil {
		return req, err
	}
	for _, img := range built {
		if builtImage(img) {
			req.Keep = append(req.Keep, img)
		}
	}
	fetched, err := list(fetchedKeepSQL, inUseStatuses(), wait.Seconds())
	if err != nil {
		return req, err
	}
	for _, img := range fetched {
		if !builtImage(img) {
			req.Fetched.Keep = append(req.Fetched.Keep, img)
		}
	}
	req.Fetched.Known, err = list(`SELECT DISTINCT split_part(image, '@', 2) FROM deployments
		WHERE strpos(image, '@') > 0 AND (node_id = $1 OR $1 = ANY(replica_nodes))`, node)
	return req, err
}

// collectImages asks every online node that can to remove the images not kept, all at the same time. Those
// from registries go once nothing has used them for wait.
func (s *Server) collectImages(ctx context.Context, wait time.Duration) []ImageGCOutcome {
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		out = []ImageGCOutcome{}
	)
	for _, id := range s.hub.connected() {
		if !s.hub.hasFeature(id, protocol.FeatureImageGC) {
			continue
		}
		wg.Go(func() {
			o := ImageGCOutcome{Node: id.String()}
			if n, err := s.store.GetNode(ctx, id); err == nil {
				o.Node = n.Name
			}
			res, err := s.collectImagesOn(ctx, id, wait)
			if err != nil {
				o.Error = err.Error()
				s.log.Warn("image gc", "node", o.Node, "err", err)
			}
			o.Removed, o.Bytes, o.Kept = len(res.Removed), res.Bytes, res.Kept
			if len(res.Removed) > 0 {
				s.forgetImages(ctx, id, res.Removed)
				s.log.Info("image gc", "node", o.Node, "removed", o.Removed, "bytes", o.Bytes)
			}
			s.freeable.Delete(id)
			mu.Lock()
			defer mu.Unlock()
			out = append(out, o)
		})
	}
	wg.Wait()
	slices.SortFunc(out, func(a, b ImageGCOutcome) int { return strings.Compare(a.Node, b.Node) })
	return out
}

func (s *Server) collectImagesOn(ctx context.Context, node uuid.UUID, wait time.Duration) (protocol.ImageGCResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	var res protocol.ImageGCResult
	req, err := s.imageGCRequest(ctx, node, wait)
	if err != nil {
		return res, err
	}
	ask := func() error { return s.hub.RequestOK(ctx, node, protocol.RequestImageGC, req, nil, &res) }
	if !s.hub.hasFeature(node, protocol.FeatureUnusedImages) {
		req.Fetched = nil
		return res, ask()
	}
	// What would go first: a private registry is asked for an image only with an account.
	req.DryRun = true
	if err := ask(); err != nil {
		return res, err
	}
	auth, err := s.imageAuths(ctx, node, res.Ask)
	if err != nil {
		return res, err
	}
	fetched := *req.Fetched
	fetched.Auth = auth
	req.DryRun, req.Fetched, res = false, &fetched, protocol.ImageGCResult{}
	return res, ask()
}

// imageAuths are the registry accounts to ask about images ("repository@digest") with: of a workspace that
// ran the image, by that name, on this very server, as every deployment of it there is given.
func (s *Server) imageAuths(ctx context.Context, node uuid.UUID, refs []string) (map[string]string, error) {
	digests, names := map[string]string{}, map[string]string{}
	for _, ref := range refs {
		repo, _ := imageRepository(ref)
		_, digest := splitImage(ref)
		digests[digest], names[repo+"@"+digest] = ref, ref
	}
	rows, err := s.store.db.Query(ctx, `SELECT DISTINCT p.workspace_id, d.image FROM deployments d
		JOIN services sv ON sv.id = d.service_id JOIN projects p ON p.id = sv.project_id
		WHERE split_part(d.image, '@', 2) = ANY($1) AND (d.node_id = $2 OR $2 = ANY(d.replica_nodes))`, slices.Collect(maps.Keys(digests)), node)
	if err != nil {
		return nil, err
	}
	type ran struct {
		Workspace uuid.UUID
		Image     string
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ran])
	if err != nil {
		return nil, err
	}
	auth := map[string]string{}
	for _, r := range all {
		repo, _ := imageRepository(r.Image)
		_, digest := splitImage(r.Image)
		if ref := names[repo+"@"+digest]; ref != "" && auth[ref] == "" {
			if a, _ := s.pullAuthFor(ctx, r.Workspace, ref); a != "" {
				auth[ref] = a
			}
		}
	}
	return auth, nil
}

// freeableOn is what Free Up Space would free on a server, at least, in bytes: 0 when it is not worth the
// press, and nil when it cannot say: an earlier agent, or one that failed. A server is asked in the
// background, at most every few minutes, and its last word holds until the next.
func (s *Server) freeableOn(node uuid.UUID) *int64 {
	if !s.hub.hasFeature(node, protocol.FeatureUnusedImages) {
		return nil
	}
	v, _ := s.freeable.LoadOrStore(node, &freeableNow{})
	f := v.(*freeableNow)
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.running && time.Since(f.asked) > freeableAge {
		f.running, f.asked = true, time.Now()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			var res protocol.ImageGCResult
			req, err := s.imageGCRequest(ctx, node, 0)
			if err == nil {
				req.DryRun = true
				err = s.hub.RequestOK(ctx, node, protocol.RequestImageGC, req, nil, &res)
			}
			// The button removes the volumes nobody can put back too.
			var volumes int64
			if err == nil {
				err = s.store.db.QueryRow(ctx, `SELECT coalesce(sum(v.used_bytes), 0)::bigint FROM (`+volumeGCSQL+`) due(id, node, moved)
					JOIN volumes v ON v.id = due.id WHERE due.node = $2`, s.cfg.VolumeGCGrace.Seconds(), node).Scan(&volumes)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			f.running, f.failed = false, err != nil
			if err != nil {
				s.log.Warn("what a server could free", "node", node, "err", err)
				return
			}
			f.bytes, f.known = res.Bytes+volumes, true
		}()
	}
	if f.failed && !f.known {
		return nil
	}
	bytes := f.bytes
	if bytes < leastFreed {
		bytes = 0
	}
	return &bytes
}

// forgetImages drops the records of copies a node no longer has.
func (s *Server) forgetImages(ctx context.Context, node uuid.UUID, images []string) {
	_, _ = s.store.db.Exec(ctx, `DELETE FROM deployment_images di USING deployments d
		WHERE di.deployment_id = d.id AND di.node_id = $1 AND d.image = ANY($2)`, node, images)
}

// POST /system/image-gc: remove unused images on every node now (installation owner).
func (s *Server) imageGCNow(w http.ResponseWriter, r *http.Request) {
	// Goes on when the page is closed: what a server removed has to be written down.
	out := s.collectImages(context.WithoutCancel(r.Context()), 0)
	s.audit(r, nil, "system.image_gc", "system", nil, out)
	writeJSON(w, http.StatusOK, out)
}
