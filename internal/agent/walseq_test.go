package agent

import (
	"slices"
	"testing"
)

func TestWALRun(t *testing.T) {
	seg := func(n string) string { return "00000001000000000000000" + n }
	// The restore that failed: 08 had moved to .shipped while the archive was copied.
	files := []string{seg("1"), seg("2"), seg("3"), seg("3") + ".00000028.backup", seg("4"), seg("5"), seg("6"), seg("7"), seg("9"), seg("A")}
	last, missing := walRun(files, seg("3"))
	if last != seg("7") || !slices.Equal(missing, []string{seg("8")}) {
		t.Errorf("gap: last %s, missing %v", last, missing)
	}

	full := append(files, seg("8"))
	if last, missing := walRun(full, seg("3")); last != seg("A") || len(missing) != 0 {
		t.Errorf("complete: last %s, missing %v", last, missing)
	}

	if last, missing := walRun([]string{seg("4"), seg("5")}, seg("3")); last != "" || !slices.Equal(missing, []string{seg("3")}) {
		t.Errorf("the start segment itself missing: last %q, missing %v", last, missing)
	}

	// Across a log boundary: ...0000000FF is followed by ...100000000.
	a, b := "0000000100000000000000FF", "000000010000000100000000"
	if last, missing := walRun([]string{a, b}, a); last != b || len(missing) != 0 {
		t.Errorf("log boundary: last %s, missing %v", last, missing)
	}

	// Other timelines and history files do not count.
	if last, _ := walRun([]string{seg("3"), "000000020000000000000004", "00000002.history"}, seg("3")); last != seg("3") {
		t.Errorf("other timeline: last %s", last)
	}
}
