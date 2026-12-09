package agent

import (
	"testing"
	"time"
)

func TestSyncDecision(t *testing.T) {
	now := time.Now()
	long, short := now.Add(-11*time.Second), now.Add(-3*time.Second)
	const app = "servera_standby"
	for _, c := range []struct {
		name          string
		want, current string
		streaming     bool
		lag           int64
		since         time.Time
		expect        string
	}{
		{"streaming long enough: wait for it", app, "", true, 0, long, app},
		{"streaming briefly: not yet", app, "", true, 0, short, ""},
		{"already synchronous and streaming: stays", app, app, true, 0, short, app},
		{"standby gone: stop waiting at once", app, app, false, 0, time.Time{}, ""},
		{"standby far behind: stop waiting", app, app, true, 64 << 20, long, ""},
		{"no standby any more: stop waiting", "", app, true, 0, long, ""},
		{"nothing to do", "", "", false, 0, time.Time{}, ""},
	} {
		if got := syncDecision(c.want, c.current, c.streaming, c.lag, c.since, now); got != c.expect {
			t.Errorf("%s: got %q, want %q", c.name, got, c.expect)
		}
	}
}
