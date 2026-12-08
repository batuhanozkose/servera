package server

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBucketSamples(t *testing.T) {
	a := uuid.New()
	t0 := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	i64 := func(v int64) *int64 { return &v }
	times := grid(t0, t0.Add(4*time.Minute), 2*time.Minute) // 09:00, 09:02, 09:04
	if len(times) != 3 {
		t.Fatalf("grid: %v", times)
	}
	samples := []sample{
		{TS: t0.Add(-time.Minute), Target: a, CPU: 50, Memory: 100, Tx: i64(1000)}, // before the window: a starting counter only
		{TS: t0, Target: a, CPU: 100, Memory: 200, Tx: i64(1500)},
		{TS: t0.Add(time.Minute), Target: a, CPU: 300, Memory: 400, Tx: i64(2500)},
		{TS: t0.Add(2 * time.Minute), Target: a, CPU: 0, Memory: 600, Tx: i64(300)}, // restarted: counter began again
		// nothing at 09:04: the service was not running
	}
	get := func(metric string) []*float64 { return bucketSamples(metric, samples, times, 2*time.Minute)[a] }
	val := func(p *float64) float64 {
		if p == nil {
			return -1
		}
		return *p
	}

	cpu := get(MetricCPU)
	if val(cpu[0]) != 2 || val(cpu[1]) != 0 || cpu[2] != nil {
		t.Fatalf("cpu (vCPU, averaged): %v %v %v", val(cpu[0]), val(cpu[1]), val(cpu[2]))
	}
	mem := get(MetricMemory)
	if val(mem[0]) != 300 || val(mem[1]) != 600 {
		t.Fatalf("memory averaged: %v %v", val(mem[0]), val(mem[1]))
	}
	eg := get(MetricEgress)
	// 09:00 step: 500 + 1000 bytes; 09:02 step: the restart counts its 300 bytes.
	if val(eg[0]) != 1500 || val(eg[1]) != 300 || eg[2] != nil {
		t.Fatalf("egress summed from counters: %v %v %v", val(eg[0]), val(eg[1]), val(eg[2]))
	}
}

func TestValidateBlocks(t *testing.T) {
	ok := []Block{{ID: "a", Kind: "cpu", Title: "CPU"}, {ID: "b", Kind: "http_logs", Title: "5xx", Status: "5xx"}}
	if err := validateBlocks(ok); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string][]Block{
		"duplicate id": {{ID: "a", Kind: "cpu"}, {ID: "a", Kind: "memory"}},
		"unknown kind": {{ID: "a", Kind: "shell"}},
		"bad status":   {{ID: "a", Kind: "http_logs", Status: "teapot"}},
		"no id":        {{Kind: "cpu"}},
	} {
		if validateBlocks(bad) == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}

func TestIsErrorLine(t *testing.T) {
	for line, want := range map[string]bool{
		"ERROR: relation does not exist": true,
		"panic: runtime error":           true,
		"GET /health 200":                false,
		"checkpoint starting: time":      false,
	} {
		if got := isErrorLine("stdout", line); got != want {
			t.Fatalf("%q: got %v", line, got)
		}
	}
	if !isErrorLine("stderr", "something went wrong") {
		t.Fatal("stderr lines are errors")
	}
	if isErrorLine("stderr", "2026-12-08 08:31:15 UTC [58] LOG:  checkpoint starting: time") {
		t.Fatal("Postgres LOG lines on stderr are not errors")
	}
	if !isErrorLine("stderr", "2026-12-08 08:31:15 UTC [58] ERROR:  relation \"x\" does not exist") {
		t.Fatal("Postgres ERROR lines are errors")
	}
}
