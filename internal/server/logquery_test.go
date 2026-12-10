package server

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseLogLine(t *testing.T) {
	cases := []struct {
		stream, line string
		level, msg   string
		attrs        map[string]any
	}{
		{"stdout", `{"level":"info","msg":"scheduler: job ok","name":"post_fanout","durationMs":43}`, "info", "scheduler: job ok",
			map[string]any{"name": "post_fanout", "durationMs": 43.0}},
		{"stdout", `{"level":50,"message":"db down"}`, "error", "db down", nil},
		{"stdout", `{"severity":"WARNING","event":"slow"}`, "warn", "slow", nil},
		{"stdout", `{"route":"/x"}`, "info", `{"route":"/x"}`, map[string]any{"route": "/x"}},
		{"stderr", "2026-12-08 08:31:15 UTC [58] LOG:  checkpoint starting: time", "info", "2026-12-08 08:31:15 UTC [58] LOG:  checkpoint starting: time", nil},
		{"stderr", "panic: nil map", "error", "panic: nil map", nil},
		{"stdout", "warning: disk almost full", "warn", "warning: disk almost full", nil},
		{"stdout", "{not json", "info", "{not json", nil},
	}
	for _, c := range cases {
		level, msg, attrs := parseLogLine(c.stream, c.line)
		if level != c.level || msg != c.msg || !reflect.DeepEqual(attrs, c.attrs) {
			t.Fatalf("%q: got %q %q %v", c.line, level, msg, attrs)
		}
	}
}

func TestParseLogQuery(t *testing.T) {
	got := parseLogQuery(`timeout @service:api -@level:info "connection reset" OR @route:/api/*`)
	want := [][]logTerm{
		{{Value: "timeout"}, {Key: "service", Value: "api"}, {Negate: true, Key: "level", Value: "info"}, {Value: "connection reset"}},
		{{Key: "route", Value: "/api/*"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	if g := parseLogQuery("  AND  "); len(g) != 0 {
		t.Fatalf("empty query: %+v", g)
	}
}

func TestSQLFilter(t *testing.T) {
	ids := func(name string) []string {
		if name == "api" {
			return []string{"11111111-1111-1111-1111-111111111111"}
		}
		return nil
	}
	where, args, err := sqlFilter(parseLogQuery(`50%_off @service:api OR -@route:/api/* @ghost:x`), []any{"env"}, ids)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(where, "message ILIKE $2") || !strings.Contains(where, "service_id = ANY($3::uuid[])") ||
		!strings.Contains(where, "NOT COALESCE(attributes->>$4 ILIKE $5, FALSE)") || !strings.Contains(where, " OR ") {
		t.Fatalf("where: %s", where)
	}
	if args[1] != `%50\%\_off%` || args[4] != "/api/%" {
		t.Fatalf("args escaped and wildcarded: %#v", args)
	}
	// An unknown service matches nothing rather than everything.
	where, _, _ = sqlFilter(parseLogQuery(`@service:nope`), nil, ids)
	if !strings.Contains(where, "FALSE") {
		t.Fatalf("unknown service: %s", where)
	}
	// Field names cannot carry SQL.
	if _, _, err := sqlFilter(parseLogQuery(`@a'b:1`), nil, ids); err == nil {
		t.Fatal("bad field name accepted")
	}
}

func TestLineText(t *testing.T) {
	if got := lineText("plain", nil); got != "plain" {
		t.Fatal(got)
	}
	got := lineText("scheduler: job ok", []byte(`{"name":"post_fanout","durationMs":43,"note":"two words"}`))
	if got != `scheduler: job ok durationMs=43 name=post_fanout note="two words"` {
		t.Fatalf("got %q", got)
	}
}
