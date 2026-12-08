package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// ---- observability ---------------------------------------------------------------------------
//
// An environment-wide view of the services in it (docs/design/experience.md, "Observability"):
// series of one metric for every service on one time grid, logs and HTTP logs merged across
// services, a summary of what the environment uses, and the dashboard of blocks the person built
// from these. Resource series come from metric_samples (kept 7 days); HTTP series from the edge
// proxies' own buckets (kept 24 hours).

// Metric names a block can chart.
const (
	MetricCPU      = "cpu"      // vCPU (1 = one full core)
	MetricMemory   = "memory"   // bytes in use
	MetricEgress   = "egress"   // bytes sent per step
	MetricIngress  = "ingress"  // bytes received per step
	MetricDisk     = "disk"     // bytes used, per volume
	MetricRequests = "requests" // HTTP requests per step
	MetricErrors   = "errors"   // share of HTTP responses that were 5xx, in percent
	MetricLatency  = "latency"  // HTTP p95 latency, ms
)

var resourceMetrics = map[string]bool{MetricCPU: true, MetricMemory: true, MetricEgress: true, MetricIngress: true, MetricDisk: true}
var httpMetrics = map[string]bool{MetricRequests: true, MetricErrors: true, MetricLatency: true}

// Series is one line of a chart: a service (or a volume, for disk) and its value per step.
// A nil value means there was nothing to measure then (the service was not running).
type Series struct {
	ID     uuid.UUID  `json:"id"`
	Name   string     `json:"name"`
	Values []*float64 `json:"values"`
}

// SeriesResult is a chart's data: the steps' start times and one series per item.
type SeriesResult struct {
	Metric string      `json:"metric"`
	Since  time.Time   `json:"since"`
	Step   string      `json:"step"`
	Times  []time.Time `json:"times"`
	Series []Series    `json:"series"`
	// Warnings say what could not be read (a node that did not answer).
	Warnings []string `json:"warnings"`
}

// grid returns the start of every step from since to now.
func grid(since, now time.Time, step time.Duration) []time.Time {
	start := since.Truncate(step)
	var out []time.Time
	for t := start; !t.After(now); t = t.Add(step) {
		out = append(out, t)
	}
	return out
}

// stepFor picks the step of a window: about 15 to 90 points whatever its length.
func stepFor(span time.Duration) time.Duration {
	switch {
	case span > 48*time.Hour:
		return time.Hour
	case span > 12*time.Hour:
		return 15 * time.Minute
	case span > 3*time.Hour:
		return 5 * time.Minute
	}
	return time.Minute
}

// sample is one stored per-minute measurement of a service or volume.
type sample struct {
	TS     time.Time
	Target uuid.UUID
	CPU    float64
	Memory int64
	Rx, Tx *int64
	Disk   *int64
}

// bucketSamples turns per-minute samples into one value per step for each target, oldest
// first. Gauges (CPU, memory, disk) average over the step; traffic sums the bytes moved in it,
// from the cumulative counters (a counter that went down means the container restarted and
// started counting again).
func bucketSamples(metric string, samples []sample, times []time.Time, step time.Duration) map[uuid.UUID][]*float64 {
	type acc struct {
		sum float64
		n   int
	}
	byTarget := map[uuid.UUID][]sample{}
	for _, s := range samples {
		byTarget[s.Target] = append(byTarget[s.Target], s)
	}
	out := map[uuid.UUID][]*float64{}
	if len(times) == 0 {
		return out
	}
	start := times[0]
	for target, ss := range byTarget {
		sort.Slice(ss, func(i, j int) bool { return ss[i].TS.Before(ss[j].TS) })
		accs := make([]acc, len(times))
		var prev *int64
		for _, s := range ss {
			var v float64
			ok := true
			switch metric {
			case MetricCPU:
				v = s.CPU / 100
			case MetricMemory:
				v = float64(s.Memory)
			case MetricDisk:
				ok = s.Disk != nil
				if ok {
					v = float64(*s.Disk)
				}
			case MetricEgress, MetricIngress:
				cur := s.Tx
				if metric == MetricIngress {
					cur = s.Rx
				}
				ok = cur != nil && prev != nil
				if ok {
					d := *cur - *prev
					if d < 0 {
						d = *cur
					}
					v = float64(d)
				}
				prev = cur
			}
			i := int(s.TS.Sub(start) / step)
			if !ok || s.TS.Before(start) || i >= len(times) {
				continue
			}
			accs[i].sum += v
			accs[i].n++
		}
		vals := make([]*float64, len(times))
		for i, a := range accs {
			if a.n == 0 {
				continue
			}
			v := a.sum
			if metric != MetricEgress && metric != MetricIngress {
				v /= float64(a.n)
			}
			vals[i] = &v
		}
		out[target] = vals
	}
	return out
}

// obsContext resolves the project and environment of an observability request.
func (s *Server) obsContext(r *http.Request, min string) (Project, uuid.UUID, error) {
	p, err := s.projectFromURL(r, min)
	if err != nil {
		return p, uuid.Nil, err
	}
	envID, err := envQuery(r)
	if err != nil {
		return p, uuid.Nil, err
	}
	if env, err := s.store.GetEnvironment(r.Context(), envID); err != nil || env.ProjectID != p.ID {
		return p, uuid.Nil, ErrNotFound
	}
	return p, envID, nil
}

// presentServices lists the project's services that exist in the environment, optionally only
// those named in ?services=id,id.
func (s *Server) presentServices(ctx context.Context, r *http.Request, projectID, envID uuid.UUID) ([]Service, error) {
	svcs, err := s.store.ListServices(ctx, projectID)
	if err != nil {
		return nil, err
	}
	want := map[uuid.UUID]bool{}
	for _, raw := range strings.Split(r.URL.Query().Get("services"), ",") {
		if id, err := uuid.Parse(strings.TrimSpace(raw)); err == nil {
			want[id] = true
		}
	}
	out := make([]Service, 0, len(svcs))
	for _, sv := range svcs {
		if len(want) > 0 && !want[sv.ID] {
			continue
		}
		if _, err := s.store.GetInstance(ctx, sv.ID, envID); errors.Is(err, ErrNotFound) {
			continue
		} else if err != nil {
			return nil, err
		}
		out = append(out, sv)
	}
	return out, nil
}

// GET /projects/{id}/observability?environment=&metric=cpu&since=1h&services=id,id
func (s *Server) observabilitySeries(w http.ResponseWriter, r *http.Request) {
	p, envID, err := s.obsContext(r, "viewer")
	if err != nil {
		s.fail(w, err)
		return
	}
	metric := r.URL.Query().Get("metric")
	if !resourceMetrics[metric] && !httpMetrics[metric] {
		writeError(w, http.StatusUnprocessableEntity, "unknown metric")
		return
	}
	since, err := parseSince(r.URL.Query().Get("since"), time.Hour)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	res, err := s.series(r.Context(), r, p.ID, envID, metric, since)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) series(ctx context.Context, r *http.Request, projectID, envID uuid.UUID, metric string, since time.Time) (SeriesResult, error) {
	now := time.Now()
	limit := metricsRetention
	if httpMetrics[metric] {
		limit = 24 * time.Hour
	}
	if now.Sub(since) > limit {
		since = now.Add(-limit)
	}
	step := stepFor(now.Sub(since))
	times := grid(since, now, step)
	res := SeriesResult{Metric: metric, Since: since, Step: step.String(), Times: times, Series: []Series{}, Warnings: []string{}}
	svcs, err := s.presentServices(ctx, r, projectID, envID)
	if err != nil {
		return res, err
	}
	if httpMetrics[metric] {
		return s.httpSeries(ctx, res, svcs, envID, since, step, now)
	}

	type item struct {
		id   uuid.UUID
		name string
	}
	var items []item
	kind := "service"
	if metric == MetricDisk {
		kind = "volume"
		vols, err := s.store.ListVolumes(ctx, envID)
		if err != nil {
			return res, err
		}
		keep := map[uuid.UUID]bool{}
		for _, sv := range svcs {
			keep[sv.ID] = true
		}
		for _, v := range vols {
			if v.ServiceID != nil && keep[*v.ServiceID] {
				items = append(items, item{v.ID, v.Name})
			}
		}
	} else {
		for _, sv := range svcs {
			items = append(items, item{sv.ID, sv.Name})
		}
	}
	if len(items) == 0 {
		return res, nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, it := range items {
		ids[i] = it.id
	}
	// One minute earlier than the window, so traffic in its first step has a counter to start from.
	rows, err := s.store.db.Query(ctx, `SELECT ts, target_id, cpu_percent, memory_bytes, net_rx_bytes, net_tx_bytes, disk_used
		FROM metric_samples WHERE kind=$1 AND environment_id=$2 AND target_id = ANY($3) AND ts >= $4 ORDER BY ts`,
		kind, envID, ids, times[0].Add(-time.Minute))
	if err != nil {
		return res, err
	}
	samples, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (sample, error) {
		var s sample
		return s, r.Scan(&s.TS, &s.Target, &s.CPU, &s.Memory, &s.Rx, &s.Tx, &s.Disk)
	})
	if err != nil {
		return res, err
	}
	values := bucketSamples(metric, samples, times, step)
	for _, it := range items {
		vals := values[it.id]
		if vals == nil {
			vals = make([]*float64, len(times))
		}
		res.Series = append(res.Series, Series{ID: it.id, Name: it.name, Values: vals})
	}
	return res, nil
}

// httpSeries asks the edge proxies for each service's request buckets.
func (s *Server) httpSeries(ctx context.Context, res SeriesResult, svcs []Service, envID uuid.UUID, since time.Time, step time.Duration, now time.Time) (SeriesResult, error) {
	type answer struct {
		points   []HTTPMetricPoint
		problems []string
	}
	answers := make([]answer, len(svcs))
	var wg sync.WaitGroup
	for i, sv := range svcs {
		wg.Add(1)
		go func(i int, sv Service) {
			defer wg.Done()
			raw, problems := s.askAllNodes(ctx, protocol.RequestHTTPMetrics, protocol.HTTPMetricsRequest{ServiceID: sv.ID.String(), EnvironmentID: envID.String(), Since: since})
			var all []protocol.HTTPMetricBucket
			for _, r := range raw {
				var bs []protocol.HTTPMetricBucket
				if json.Unmarshal(r, &bs) == nil {
					all = append(all, bs...)
				}
			}
			_, pts := mergeHTTPMetrics(all, since, step, now)
			answers[i] = answer{pts, problems}
		}(i, sv)
	}
	wg.Wait()
	seen := map[string]bool{}
	for i, sv := range svcs {
		for _, p := range answers[i].problems {
			if !seen[p] {
				seen[p] = true
				res.Warnings = append(res.Warnings, p)
			}
		}
		vals := make([]*float64, len(res.Times))
		for j := range vals {
			if j >= len(answers[i].points) {
				break
			}
			pt := answers[i].points[j]
			var v float64
			switch res.Metric {
			case MetricRequests:
				v = float64(pt.Requests)
			case MetricErrors:
				if pt.Requests == 0 {
					continue
				}
				v = pt.ErrorRate * 100
			case MetricLatency:
				if pt.Requests == 0 {
					continue
				}
				v = pt.P95MS
			}
			vals[j] = &v
		}
		res.Series = append(res.Series, Series{ID: sv.ID, Name: sv.Name, Values: vals})
	}
	return res, nil
}

// Usage is what an environment uses now and moved over a window.
type Usage struct {
	CPU         float64 `json:"cpu"`         // vCPU in use now
	MemoryBytes float64 `json:"memoryBytes"` // in use now
	DiskBytes   float64 `json:"diskBytes"`   // volumes, now
	EgressBytes float64 `json:"egressBytes"` // sent over the window
	Requests    float64 `json:"requests"`    // HTTP requests over the window
	Errors      float64 `json:"errors"`      // 5xx share over the window, percent
	Running     int     `json:"running"`     // services with a running deployment
	Services    int     `json:"services"`
}

// latest returns the last value of a series that has one.
func latest(vals []*float64) float64 {
	for i := len(vals) - 1; i >= 0; i-- {
		if vals[i] != nil {
			return *vals[i]
		}
	}
	return 0
}

// GET /projects/{id}/observability/usage?environment=&since=1h
func (s *Server) observabilityUsage(w http.ResponseWriter, r *http.Request) {
	p, envID, err := s.obsContext(r, "viewer")
	if err != nil {
		s.fail(w, err)
		return
	}
	since, err := parseSince(r.URL.Query().Get("since"), time.Hour)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	var u Usage
	results := map[string]SeriesResult{}
	for _, m := range []string{MetricCPU, MetricMemory, MetricDisk, MetricEgress, MetricRequests} {
		res, err := s.series(r.Context(), r, p.ID, envID, m, since)
		if err != nil {
			s.fail(w, err)
			return
		}
		results[m] = res
	}
	for _, sr := range results[MetricCPU].Series {
		u.CPU += latest(sr.Values)
	}
	for _, sr := range results[MetricMemory].Series {
		u.MemoryBytes += latest(sr.Values)
	}
	for _, sr := range results[MetricDisk].Series {
		u.DiskBytes += latest(sr.Values)
	}
	for _, sr := range results[MetricEgress].Series {
		for _, v := range sr.Values {
			if v != nil {
				u.EgressBytes += *v
			}
		}
	}
	for _, sr := range results[MetricRequests].Series {
		for _, v := range sr.Values {
			if v != nil {
				u.Requests += *v
			}
		}
	}
	// The 5xx share over the whole window, weighted by requests.
	errs, err := s.series(r.Context(), r, p.ID, envID, MetricErrors, since)
	if err == nil && u.Requests > 0 {
		var bad float64
		reqs := results[MetricRequests]
		for i, sr := range errs.Series {
			for j, v := range sr.Values {
				if v != nil && i < len(reqs.Series) && reqs.Series[i].Values[j] != nil {
					bad += *v / 100 * *reqs.Series[i].Values[j]
				}
			}
		}
		u.Errors = bad / u.Requests * 100
	}
	svcs, err := s.presentServices(r.Context(), r, p.ID, envID)
	if err == nil {
		u.Services = len(svcs)
		for _, sv := range svcs {
			if _, err := s.store.ActiveDeployment(r.Context(), sv.ID, envID); err == nil {
				u.Running++
			}
		}
	}
	writeJSON(w, http.StatusOK, u)
}

// LogEntry is one line of a service's output, merged across services.
type LogEntry struct {
	TS        time.Time `json:"ts"`
	ServiceID uuid.UUID `json:"serviceId"`
	Service   string    `json:"service"`
	Stream    string    `json:"stream"`
	Line      string    `json:"line"`
}

var (
	errorLine = regexp.MustCompile(`(?i)\b(error|err|fatal|panic|exception|traceback|crit(ical)?)\b`)
	// A line that names a calm level of its own (Postgres writes "LOG:" to stderr, many servers
	// log "INFO" there) is not an error just because of where it was written.
	calmLevel = regexp.MustCompile(`(?i)(\b(info|debug|notice|trace)\b|\bLOG:|\bwarn(ing)?\b)`)
)

// isErrorLine says whether a line reads as an error: it says so, or it was written to stderr
// without naming a calmer level.
func isErrorLine(stream, line string) bool {
	if errorLine.MatchString(line) {
		return true
	}
	return stream == "stderr" && !calmLevel.MatchString(line)
}

// GET /projects/{id}/observability/logs?environment=&services=&q=&errors=true&limit=200
func (s *Server) observabilityLogs(w http.ResponseWriter, r *http.Request) {
	p, envID, err := s.obsContext(r, "viewer")
	if err != nil {
		s.fail(w, err)
		return
	}
	svcs, err := s.presentServices(r.Context(), r, p.ID, envID)
	if err != nil {
		s.fail(w, err)
		return
	}
	q := strings.ToLower(r.URL.Query().Get("q"))
	errorsOnly := r.URL.Query().Get("errors") == "true"
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	entries := []LogEntry{}
	warnings := []string{}
	for _, sv := range svcs {
		d, err := s.store.ActiveDeployment(ctx, sv.ID, envID)
		if err != nil || d.NodeID == nil {
			continue
		}
		wg.Add(1)
		go func(sv Service, d Deployment) {
			defer wg.Done()
			var lines []protocol.LogLine
			var lmu sync.Mutex
			_, err := s.hub.Request(ctx, *d.NodeID, protocol.RequestLogs, protocol.LogsRequest{DeploymentID: d.ID.String(), Tail: 500},
				func(ls []protocol.LogLine) {
					lmu.Lock()
					lines = append(lines, ls...)
					lmu.Unlock()
				})
			mu.Lock()
			defer mu.Unlock()
			if err != nil && !errors.Is(err, context.DeadlineExceeded) {
				warnings = append(warnings, sv.Name+": "+err.Error())
			}
			for _, l := range lines {
				if errorsOnly && !isErrorLine(l.Stream, l.Line) {
					continue
				}
				if q != "" && !strings.Contains(strings.ToLower(l.Line), q) {
					continue
				}
				entries = append(entries, LogEntry{TS: l.TS, ServiceID: sv.ID, Service: sv.Name, Stream: l.Stream, Line: l.Line})
			}
		}(sv, d)
	}
	wg.Wait()
	sort.Slice(entries, func(i, j int) bool { return entries[i].TS.After(entries[j].TS) })
	if len(entries) > limit {
		entries = entries[:limit]
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "warnings": warnings})
}

// HTTPLogRow is one request with the service that answered it.
type HTTPLogRow struct {
	protocol.HTTPLogEntry
	ServiceID uuid.UUID `json:"serviceId"`
	Service   string    `json:"service"`
}

// GET /projects/{id}/observability/http-logs?environment=&services=&status=5xx&since=1h&limit=200
func (s *Server) observabilityHTTPLogs(w http.ResponseWriter, r *http.Request) {
	p, envID, err := s.obsContext(r, "viewer")
	if err != nil {
		s.fail(w, err)
		return
	}
	svcs, err := s.presentServices(r.Context(), r, p.ID, envID)
	if err != nil {
		s.fail(w, err)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	smin, smax, err := parseStatusFilter(r.URL.Query().Get("status"))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	var since time.Time
	if v := r.URL.Query().Get("since"); v != "" {
		if since, err = parseSince(v, 0); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	rows := []HTTPLogRow{}
	warnings := map[string]bool{}
	for _, sv := range svcs {
		wg.Add(1)
		go func(sv Service) {
			defer wg.Done()
			req := protocol.HTTPLogsRequest{ServiceID: sv.ID.String(), EnvironmentID: envID.String(), Limit: limit, StatusMin: smin, StatusMax: smax, Since: since}
			answers, problems := s.askAllNodes(r.Context(), protocol.RequestHTTPLogs, req)
			mu.Lock()
			defer mu.Unlock()
			for _, p := range problems {
				warnings[p] = true
			}
			for _, raw := range answers {
				var es []protocol.HTTPLogEntry
				if json.Unmarshal(raw, &es) == nil {
					for _, e := range es {
						rows = append(rows, HTTPLogRow{HTTPLogEntry: e, ServiceID: sv.ID, Service: sv.Name})
					}
				}
			}
		}(sv)
	}
	wg.Wait()
	sort.Slice(rows, func(i, j int) bool { return rows[i].TS.After(rows[j].TS) })
	if len(rows) > limit {
		rows = rows[:limit]
	}
	ws := []string{}
	for w := range warnings {
		ws = append(ws, w)
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": rows, "warnings": ws})
}

// ---- dashboards ------------------------------------------------------------------------------

// Block kinds a dashboard can hold.
var blockKinds = map[string]bool{
	"usage": true, "cpu": true, "memory": true, "egress": true, "ingress": true, "disk": true,
	"requests": true, "errors": true, "latency": true, "logs": true, "http_logs": true,
}

// Block is one tile of a dashboard. The dashboard stores it as the browser sends it, after
// checking what matters for safety and shape.
type Block struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Services    []string `json:"services,omitempty"` // empty: every service
	Wide        bool     `json:"wide,omitempty"`     // spans both columns
	Query       string   `json:"query,omitempty"`    // logs: text to look for
	ErrorsOnly  bool     `json:"errorsOnly,omitempty"`
	Status      string   `json:"status,omitempty"` // http_logs: "5xx", "4xx", "500-599"…
}

func validateBlocks(blocks []Block) error {
	if len(blocks) > 50 {
		return validationError{errors.New("a dashboard holds at most 50 blocks")}
	}
	seen := map[string]bool{}
	for _, b := range blocks {
		if b.ID == "" || len(b.ID) > 64 || seen[b.ID] {
			return validationError{errors.New("every block needs its own id")}
		}
		seen[b.ID] = true
		if !blockKinds[b.Kind] {
			return validationError{errors.New("unknown block kind " + strconv.Quote(b.Kind))}
		}
		if len(b.Title) > 120 || len(b.Description) > 500 || len(b.Query) > 200 || len(b.Services) > 100 {
			return validationError{errors.New("block " + strconv.Quote(b.Title) + " is too long")}
		}
		if b.Status != "" {
			if _, _, err := parseStatusFilter(b.Status); err != nil {
				return validationError{err}
			}
		}
	}
	return nil
}

// GET /projects/{id}/dashboard?environment= — the environment's blocks; an empty list when it
// has none yet (the page offers a starting dashboard then).
func (s *Server) getDashboard(w http.ResponseWriter, r *http.Request) {
	_, envID, err := s.obsContext(r, "viewer")
	if err != nil {
		s.fail(w, err)
		return
	}
	var raw []byte
	err = s.store.db.QueryRow(r.Context(), `SELECT blocks FROM dashboards WHERE environment_id=$1`, envID).Scan(&raw)
	blocks := []Block{}
	if err == nil {
		_ = json.Unmarshal(raw, &blocks)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"blocks": blocks})
}

// PUT /projects/{id}/dashboard?environment= {blocks}
func (s *Server) putDashboard(w http.ResponseWriter, r *http.Request) {
	p, envID, err := s.obsContext(r, "member")
	if err != nil {
		s.fail(w, err)
		return
	}
	var in struct {
		Blocks []Block `json:"blocks"`
	}
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if in.Blocks == nil {
		in.Blocks = []Block{}
	}
	if err := validateBlocks(in.Blocks); err != nil {
		s.fail(w, err)
		return
	}
	raw, _ := json.Marshal(in.Blocks)
	if _, err := s.store.db.Exec(r.Context(), `INSERT INTO dashboards (environment_id, blocks) VALUES ($1,$2)
		ON CONFLICT (environment_id) DO UPDATE SET blocks=EXCLUDED.blocks, updated_at=now()`, envID, raw); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &p.ID, "dashboard.update", "environment", &envID, map[string]int{"blocks": len(in.Blocks)})
	writeJSON(w, http.StatusOK, map[string]any{"blocks": in.Blocks})
}
