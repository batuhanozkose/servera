package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// AccessLog collects the edge proxy's access log. Caddy writes one JSON object per request
// to a unix socket the agent listens on; entries are attributed to services through the
// routes the agent configured. The agent keeps the most recent entries of each service and
// per-minute metrics for the last day, in memory: HTTP logs are a debugging aid, not an
// archive, and a restart of the agent starts them afresh.
type AccessLog struct {
	node string
	log  *slog.Logger

	mu        sync.Mutex
	hosts     map[string]accessTarget
	wildcards []wildcardRoute // sorted most-specific first (most dots, then lexicographically)
	recent    map[accessTarget]*entryRing
	buckets   map[accessTarget]map[int64]*protocol.HTTPMetricBucket
}

type accessTarget struct{ service, env string }

type wildcardRoute struct {
	suffix string // e.g. ".example.com" for "*.example.com"
	target accessTarget
}

const (
	accessRecentPerService = 5000
	accessMetricsWindow    = 24 * time.Hour
)

func NewAccessLog(node string, log *slog.Logger) *AccessLog {
	return &AccessLog{node: node, log: log, hosts: map[string]accessTarget{},
		recent: map[accessTarget]*entryRing{}, buckets: map[accessTarget]map[int64]*protocol.HTTPMetricBucket{}}
}

// SetRoutes updates the host → service mapping.
func (a *AccessLog) SetRoutes(routes []protocol.Route) {
	hosts := map[string]accessTarget{}
	var wildcards []wildcardRoute
	for _, r := range routes {
		if r.ServiceID == "" {
			continue
		}
		h := strings.ToLower(r.Host)
		t := accessTarget{r.ServiceID, r.EnvironmentID}
		if strings.HasPrefix(h, "*.") {
			wildcards = append(wildcards, wildcardRoute{suffix: h[1:], target: t})
		} else {
			hosts[h] = t
		}
	}
	sort.SliceStable(wildcards, func(i, j int) bool {
		if ci, cj := strings.Count(wildcards[i].suffix, "."), strings.Count(wildcards[j].suffix, "."); ci != cj {
			return ci > cj
		}
		return wildcards[i].suffix < wildcards[j].suffix
	})
	a.mu.Lock()
	a.hosts = hosts
	a.wildcards = wildcards
	a.mu.Unlock()
}

func (a *AccessLog) matchTargetLocked(host string) (accessTarget, bool) {
	if t, ok := a.hosts[host]; ok {
		return t, true
	}
	for _, w := range a.wildcards {
		if len(host) > len(w.suffix) && strings.HasSuffix(host, w.suffix) {
			prefix := host[:len(host)-len(w.suffix)]
			if !strings.Contains(prefix, ".") {
				return w.target, true
			}
		}
	}
	return accessTarget{}, false
}

// Listen accepts Caddy's log connections on a unix socket until ctx is done.
func (a *AccessLog) Listen(ctx context.Context, path string) error {
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	_ = os.Chmod(path, 0o660)
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	go a.prune(ctx)
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			time.Sleep(200 * time.Millisecond)
			continue
		}
		go func() {
			defer c.Close()
			sc := bufio.NewScanner(c)
			sc.Buffer(make([]byte, 64*1024), 1<<20)
			for sc.Scan() {
				a.ingest(sc.Bytes())
			}
		}()
	}
}

// caddyEntry is the subset of Caddy's access log record we use.
type caddyEntry struct {
	TS      float64 `json:"ts"`
	Request struct {
		ClientIP string              `json:"client_ip"`
		RemoteIP string              `json:"remote_ip"`
		Proto    string              `json:"proto"`
		Method   string              `json:"method"`
		Host     string              `json:"host"`
		URI      string              `json:"uri"`
		Headers  map[string][]string `json:"headers"`
	} `json:"request"`
	Duration    float64             `json:"duration"` // seconds
	Size        int64               `json:"size"`
	Status      int                 `json:"status"`
	RespHeaders map[string][]string `json:"resp_headers"`
}

func first(h map[string][]string, k string) string {
	if v := h[k]; len(v) > 0 {
		return v[0]
	}
	return ""
}

func (a *AccessLog) ingest(line []byte) {
	var e caddyEntry
	if json.Unmarshal(line, &e) != nil || e.Request.Host == "" {
		return
	}
	host := strings.ToLower(e.Request.Host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	sec, frac := math.Modf(e.TS)
	entry := protocol.HTTPLogEntry{
		TS: time.Unix(int64(sec), int64(frac*1e9)).UTC(), Node: a.node, Host: host,
		Method: e.Request.Method, Path: e.Request.URI, Proto: e.Request.Proto, Status: e.Status,
		DurationMS: e.Duration * 1000, Bytes: e.Size, ClientIP: firstNonEmpty(e.Request.ClientIP, e.Request.RemoteIP),
		UserAgent: first(e.Request.Headers, "User-Agent"), RequestID: first(e.RespHeaders, "X-Request-Id"),
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	t, ok := a.matchTargetLocked(host)
	if !ok {
		return
	}
	ring := a.recent[t]
	if ring == nil {
		ring = &entryRing{}
		a.recent[t] = ring
	}
	ring.add(entry)

	minute := entry.TS.Truncate(time.Minute)
	bs := a.buckets[t]
	if bs == nil {
		bs = map[int64]*protocol.HTTPMetricBucket{}
		a.buckets[t] = bs
	}
	b := bs[minute.Unix()]
	if b == nil {
		b = &protocol.HTTPMetricBucket{Minute: minute, Histogram: make([]int, len(protocol.HTTPLatencyBoundsMS)+1)}
		bs[minute.Unix()] = b
	}
	b.Requests++
	if c := entry.Status / 100; c >= 1 && c <= 5 {
		b.Status[c]++
	}
	b.DurationSumMS += entry.DurationMS
	i := sort.SearchFloat64s(protocol.HTTPLatencyBoundsMS, entry.DurationMS)
	b.Histogram[i]++
}

func (a *AccessLog) prune(ctx context.Context) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		a.pruneOnce(time.Now().Add(-accessMetricsWindow).Unix())
	}
}

func (a *AccessLog) pruneOnce(cutoff int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, bs := range a.buckets {
		for m := range bs {
			if m < cutoff {
				delete(bs, m)
			}
		}
		if len(bs) == 0 {
			delete(a.buckets, k)
		}
	}
	active := make(map[accessTarget]bool, len(a.hosts)+len(a.wildcards))
	for _, t := range a.hosts {
		active[t] = true
	}
	for _, w := range a.wildcards {
		active[w.target] = true
	}
	for k := range a.recent {
		if !active[k] && len(a.buckets[k]) == 0 {
			delete(a.recent, k)
		}
	}
}

// Logs returns matching entries, newest first.
func (a *AccessLog) Logs(req protocol.HTTPLogsRequest) []protocol.HTTPLogEntry {
	limit := req.Limit
	if limit <= 0 || limit > accessRecentPerService {
		limit = 500
	}
	a.mu.Lock()
	ring := a.recent[accessTarget{req.ServiceID, req.EnvironmentID}]
	var all []protocol.HTTPLogEntry
	if ring != nil {
		all = ring.snapshot()
	}
	a.mu.Unlock()
	out := []protocol.HTTPLogEntry{}
	for i := len(all) - 1; i >= 0 && len(out) < limit; i-- {
		e := all[i]
		switch {
		case !req.Since.IsZero() && e.TS.Before(req.Since), !req.Until.IsZero() && e.TS.After(req.Until):
		case req.Method != "" && !strings.EqualFold(req.Method, e.Method):
		case req.StatusMin > 0 && e.Status < req.StatusMin, req.StatusMax > 0 && e.Status > req.StatusMax:
		case req.Path != "" && !strings.Contains(e.Path, req.Path):
		case req.RequestID != "" && e.RequestID != req.RequestID:
		default:
			out = append(out, e)
		}
	}
	return out
}

// Metrics returns the service's per-minute buckets since req.Since, oldest first.
func (a *AccessLog) Metrics(req protocol.HTTPMetricsRequest) []protocol.HTTPMetricBucket {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []protocol.HTTPMetricBucket{}
	for _, b := range a.buckets[accessTarget{req.ServiceID, req.EnvironmentID}] {
		if !b.Minute.Before(req.Since.Truncate(time.Minute)) {
			c := *b
			c.Histogram = append([]int(nil), b.Histogram...)
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Minute.Before(out[j].Minute) })
	return out
}

// entryRing keeps the last accessRecentPerService entries.
type entryRing struct {
	buf  []protocol.HTTPLogEntry
	next int
	full bool
}

func (r *entryRing) add(e protocol.HTTPLogEntry) {
	if r.buf == nil {
		r.buf = make([]protocol.HTTPLogEntry, accessRecentPerService)
	}
	r.buf[r.next] = e
	r.next = (r.next + 1) % len(r.buf)
	r.full = r.full || r.next == 0
}

// snapshot returns the entries oldest first.
func (r *entryRing) snapshot() []protocol.HTTPLogEntry {
	if !r.full {
		return append([]protocol.HTTPLogEntry(nil), r.buf[:r.next]...)
	}
	return append(append([]protocol.HTTPLogEntry(nil), r.buf[r.next:]...), r.buf[:r.next]...)
}
