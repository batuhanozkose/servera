package server

import (
	"math"
	"testing"
	"time"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

func TestParseStatusFilter(t *testing.T) {
	cases := map[string][2]int{"": {0, 0}, "404": {404, 404}, "5xx": {500, 599}, ">=400": {400, 0}, ">499": {500, 0}, "<500": {0, 499}, "<=399": {0, 399}, "500..599": {500, 599}}
	for in, want := range cases {
		lo, hi, err := parseStatusFilter(in)
		if err != nil || lo != want[0] || hi != want[1] {
			t.Errorf("%q: got %d,%d,%v want %v", in, lo, hi, err, want)
		}
	}
	for _, bad := range []string{"abc", "5..x", ">=x"} {
		if _, _, err := parseStatusFilter(bad); err == nil {
			t.Errorf("%q: expected an error", bad)
		}
	}
}

func TestHistogramQuantile(t *testing.T) {
	hist := make([]int, len(protocol.HTTPLatencyBoundsMS)+1)
	hist[0] = 50 // ≤5ms
	hist[4] = 50 // 50..100ms
	if got := histogramQuantile(hist, 0.5); got != 5 {
		t.Errorf("p50 = %v, want 5", got)
	}
	if got := histogramQuantile(hist, 0.9); math.Abs(got-90) > 0.001 {
		t.Errorf("p90 = %v, want 90", got)
	}
	if got := histogramQuantile(make([]int, len(hist)), 0.5); got != 0 {
		t.Errorf("empty = %v", got)
	}
}

func TestMergeHTTPMetrics(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 10, 30, 0, time.UTC)
	since := now.Add(-10 * time.Minute)
	b := func(min int, reqs, s5 int) protocol.HTTPMetricBucket {
		h := make([]int, len(protocol.HTTPLatencyBoundsMS)+1)
		h[2] = reqs
		st := [6]int{}
		st[2], st[5] = reqs-s5, s5
		return protocol.HTTPMetricBucket{Minute: time.Date(2026, 12, 7, 12, min, 0, 0, time.UTC), Requests: reqs, Status: st, DurationSumMS: float64(reqs) * 20, Histogram: h}
	}
	// Two nodes report the same minute; they must add up.
	old := b(0, 99, 99)
	old.Minute = since.Add(-2 * time.Minute).Truncate(time.Minute) // before the window: ignored
	sum, pts := mergeHTTPMetrics([]protocol.HTTPMetricBucket{b(5, 10, 1), b(5, 10, 1), b(9, 20, 0), old}, since, time.Minute, now)
	if len(pts) != 11 {
		t.Fatalf("points = %d, want 11 continuous steps", len(pts))
	}
	if sum.Requests != 40 || sum.Status5xx != 2 || math.Abs(sum.ErrorRate-0.05) > 1e-9 || sum.AvgMS != 20 {
		t.Fatalf("summary = %+v", sum)
	}
	if pts[5].Requests != 20 || pts[9].Requests != 20 || pts[0].Requests != 0 {
		t.Fatalf("points = %+v", pts)
	}
}
