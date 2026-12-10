package agent

import (
	"slices"
	"testing"
)

func last(run []string) string {
	if len(run) == 0 {
		return ""
	}
	return run[len(run)-1]
}

func TestWALRun(t *testing.T) {
	seg := func(n string) string { return "00000001000000000000000" + n }
	// The restore that failed: 08 had moved to .shipped while the archive was copied.
	files := []string{seg("1"), seg("2"), seg("3"), seg("3") + ".00000028.backup", seg("4"), seg("5"), seg("6"), seg("7"), seg("9"), seg("A")}
	run, missing := walRun(files, seg("3"), nil)
	if last(run) != seg("7") || !slices.Equal(missing, []string{seg("8")}) {
		t.Errorf("gap: run %v, missing %v", run, missing)
	}
	if !slices.Equal(run, []string{seg("3"), seg("4"), seg("5"), seg("6"), seg("7")}) {
		t.Errorf("gap: run %v", run)
	}

	full := append(files, seg("8"))
	if run, missing := walRun(full, seg("3"), nil); last(run) != seg("A") || len(missing) != 0 {
		t.Errorf("complete: run %v, missing %v", run, missing)
	}

	if run, missing := walRun([]string{seg("4"), seg("5")}, seg("3"), nil); len(run) != 0 || !slices.Equal(missing, []string{seg("3")}) {
		t.Errorf("the start segment itself missing: run %v, missing %v", run, missing)
	}
	if run, missing := walRun(nil, seg("3"), nil); len(run) != 0 || !slices.Equal(missing, []string{seg("3")}) {
		t.Errorf("no WAL at all: run %v, missing %v", run, missing)
	}

	// Across a log boundary: ...0000000FF is followed by ...100000000.
	a, b := "0000000100000000000000FF", "000000010000000100000000"
	if run, missing := walRun([]string{a, b}, a, nil); last(run) != b || len(missing) != 0 {
		t.Errorf("log boundary: run %v, missing %v", run, missing)
	}

	// Older timelines do not count.
	if run, _ := walRun([]string{"000000010000000000000004", "000000020000000000000003"}, "000000020000000000000003", nil); last(run) != "000000020000000000000003" {
		t.Errorf("older timeline: run %v", run)
	}
}

// A standby promoted in segment 5 (ADR 0032): timeline 2 begins there, and its copy of 5 holds the
// end of timeline 1. The old primary's 5 and 6, if they were archived, are not on the way.
func TestWALRunAcrossATakeover(t *testing.T) {
	t1 := func(n string) string { return "00000001000000000000000" + n }
	t2 := func(n string) string { return "00000002000000000000000" + n }
	starts := map[string]uint64{"00000002": 5}

	files := []string{t1("3"), t1("4"), t1("5"), t1("6"), t2("5"), t2("6"), t2("7"), "00000002.history"}
	run, missing := walRun(files, t1("3"), starts)
	if !slices.Equal(run, []string{t1("3"), t1("4"), t2("5"), t2("6"), t2("7")}) || len(missing) != 0 {
		t.Errorf("takeover: run %v, missing %v", run, missing)
	}

	// The new timeline's first segment missing: the parent's copy is read instead.
	files = []string{t1("3"), t1("4"), t1("5"), t2("6"), t2("7")}
	if run, missing := walRun(files, t1("3"), starts); !slices.Equal(run, []string{t1("3"), t1("4"), t1("5"), t2("6"), t2("7")}) || len(missing) != 0 {
		t.Errorf("parent's copy of the branch segment: run %v, missing %v", run, missing)
	}

	// Past the branch, the old timeline's segments do not fill a gap of the new one.
	files = []string{t1("3"), t1("4"), t2("5"), t1("6"), t2("7")}
	if run, missing := walRun(files, t1("3"), starts); last(run) != t2("5") || !slices.Equal(missing, []string{t2("6")}) {
		t.Errorf("gap on the new timeline: run %v, missing %v", run, missing)
	}

	// The old primary's unshipped end of timeline 1 missing: the run stops before the branch.
	files = []string{t1("3"), t2("5"), t2("6")}
	if run, missing := walRun(files, t1("3"), starts); last(run) != t1("3") || !slices.Equal(missing, []string{t1("4")}) {
		t.Errorf("gap before the branch: run %v, missing %v", run, missing)
	}

	// Without the history file, the new timeline begins at its oldest segment present.
	files = []string{t1("3"), t1("4"), t2("5"), t2("6")}
	if run, _ := walRun(files, t1("3"), nil); last(run) != t2("6") {
		t.Errorf("no history file: run %v", run)
	}
}

func TestHistoryStart(t *testing.T) {
	// Timeline 3's history: branched from 1 at 0/5000A28, then from 2 at 0/9000060.
	o, ok := historyStart("1\t0/5000A28\tno recovery target specified\n\n2\t0/9000060\tno recovery target specified\n")
	if !ok || o != 9 {
		t.Errorf("history: %d %v", o, ok)
	}
	if o, ok := historyStart("1\t1/2000000\tbefore 2026-12-10\n"); !ok || o != 0x100+2 {
		t.Errorf("history across a log number: %d %v", o, ok)
	}
	if _, ok := historyStart("# nothing\n"); ok {
		t.Error("history without entries")
	}
}
