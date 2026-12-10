package agent

import (
	"fmt"
	"testing"
	"time"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

func TestAccessLogAttributesAndFilters(t *testing.T) {
	a := NewAccessLog("", nil)
	a.SetRoutes([]protocol.Route{{Host: "web.example.com", ServiceID: "svc", EnvironmentID: "env"}, {Host: "panel.example.com"}})
	now := float64(time.Now().Unix())
	line := func(host, method, uri string, status int, dur float64) []byte {
		return []byte(fmt.Sprintf(`{"ts":%f,"request":{"client_ip":"1.2.3.4","proto":"HTTP/1.1","method":%q,"host":%q,"uri":%q,"headers":{"User-Agent":["curl/8"]}},"duration":%f,"size":12,"status":%d,"resp_headers":{"X-Request-Id":["rid-%d"]}}`,
			now, method, host, uri, dur, status, status))
	}
	a.ingest(line("web.example.com:443", "GET", "/ok", 200, 0.004))
	a.ingest(line("WEB.example.com", "POST", "/fail", 503, 0.3))
	a.ingest(line("panel.example.com", "GET", "/", 200, 0.001)) // no service: ignored
	a.ingest(line("other.example.com", "GET", "/", 200, 0.001)) // unknown host: ignored
	a.ingest([]byte(`not json`))

	all := a.Logs(protocol.HTTPLogsRequest{ServiceID: "svc", EnvironmentID: "env"})
	if len(all) != 2 || all[0].Path != "/fail" {
		t.Fatalf("want 2 entries newest first, got %+v", all)
	}
	if all[0].RequestID != "rid-503" || all[0].UserAgent != "curl/8" || all[0].ClientIP != "1.2.3.4" {
		t.Fatalf("fields not parsed: %+v", all[0])
	}
	if got := a.Logs(protocol.HTTPLogsRequest{ServiceID: "svc", EnvironmentID: "env", StatusMin: 500, StatusMax: 599}); len(got) != 1 {
		t.Fatalf("status filter: %+v", got)
	}
	if got := a.Logs(protocol.HTTPLogsRequest{ServiceID: "svc", EnvironmentID: "env", Method: "get", Path: "/o"}); len(got) != 1 {
		t.Fatalf("method/path filter: %+v", got)
	}
	m := a.Metrics(protocol.HTTPMetricsRequest{ServiceID: "svc", EnvironmentID: "env", Since: time.Now().Add(-time.Hour)})
	if len(m) != 1 || m[0].Requests != 2 || m[0].Status[2] != 1 || m[0].Status[5] != 1 {
		t.Fatalf("metrics: %+v", m)
	}
	if m[0].Histogram[0] != 1 || m[0].Histogram[6] != 1 { // 4ms → ≤5 (bucket 0), 300ms → ≤500 (bucket 6)
		t.Fatalf("histogram: %v", m[0].Histogram)
	}
}

func TestEntryRingWraps(t *testing.T) {
	r := &entryRing{}
	for i := 0; i < accessRecentPerService+10; i++ {
		r.add(protocol.HTTPLogEntry{Status: i})
	}
	s := r.snapshot()
	if len(s) != accessRecentPerService || s[0].Status != 10 || s[len(s)-1].Status != accessRecentPerService+9 {
		t.Fatalf("ring order wrong: first %d last %d len %d", s[0].Status, s[len(s)-1].Status, len(s))
	}
}

func TestAccessLogWildcardAndPrune(t *testing.T) {
	a := NewAccessLog("", nil)
	a.SetRoutes([]protocol.Route{
		{Host: "*.example.com", ServiceID: "broad", EnvironmentID: "env"},
		{Host: "*.dev.example.com", ServiceID: "dev", EnvironmentID: "env"},
		{Host: "api.dev.example.com", ServiceID: "exact", EnvironmentID: "env"},
	})
	now := float64(time.Now().Unix())
	line := func(host string) []byte {
		return []byte(fmt.Sprintf(`{"ts":%f,"request":{"method":"GET","host":%q,"uri":"/"},"duration":0.01,"status":200}`, now, host))
	}

	a.ingest(line("api.dev.example.com"))
	a.ingest(line("foo.dev.example.com"))
	a.ingest(line("tenant.example.com"))
	a.ingest(line("a.b.example.com")) // multi-label must NOT match *.example.com (Caddy single-label semantics)
	a.ingest(line("example.com"))     // bare apex must NOT match *.example.com

	if got := len(a.Logs(protocol.HTTPLogsRequest{ServiceID: "exact", EnvironmentID: "env"})); got != 1 {
		t.Fatalf("exact host: got %d, want 1", got)
	}
	if got := len(a.Logs(protocol.HTTPLogsRequest{ServiceID: "dev", EnvironmentID: "env"})); got != 1 {
		t.Fatalf("more-specific wildcard: got %d, want 1", got)
	}
	if got := len(a.Logs(protocol.HTTPLogsRequest{ServiceID: "broad", EnvironmentID: "env"})); got != 1 {
		t.Fatalf("broad wildcard: got %d, want 1", got)
	}

	// Remove all routes and prune past the window: recent rings must be released.
	a.SetRoutes(nil)
	a.pruneOnce(time.Now().Add(time.Hour).Unix())
	a.mu.Lock()
	remaining := len(a.recent)
	a.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected 0 recent rings after pruning removed services, got %d", remaining)
	}
}
