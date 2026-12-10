package agent

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// WAL segment names are TTTTTTTTLLLLLLLLSSSSSSSS: timeline, then the log and segment numbers.
// With the default 16 MB segments there are 256 segments per log number.
var walSegmentName = regexp.MustCompile(`^[0-9A-F]{24}$`)

// walHistoryName is a timeline's history file, written when a standby is promoted (ADR 0032).
var walHistoryName = regexp.MustCompile(`^([0-9A-F]{8})\.history$`)

const (
	segmentsPerLog = 0x100
	walSegmentSize = 16 << 20
)

func walOrdinal(name string) (timeline string, n uint64, ok bool) {
	if !walSegmentName.MatchString(name) {
		return "", 0, false
	}
	log, err1 := strconv.ParseUint(name[8:16], 16, 32)
	seg, err2 := strconv.ParseUint(name[16:24], 16, 32)
	if err1 != nil || err2 != nil {
		return "", 0, false
	}
	return name[:8], log*segmentsPerLog + seg, true
}

func walName(timeline string, n uint64) string {
	return fmt.Sprintf("%s%08X%08X", timeline, n/segmentsPerLog, n%segmentsPerLog)
}

// historyStart reads a timeline's history file: its last entry is the point where the timeline
// branched off its parent, and the segment holding that point is the timeline's first.
func historyStart(content string) (uint64, bool) {
	var start uint64
	found := false
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		hi, lo, ok := strings.Cut(f[1], "/")
		if !ok {
			continue
		}
		h, err1 := strconv.ParseUint(hi, 16, 32)
		l, err2 := strconv.ParseUint(lo, 16, 32)
		if err1 != nil || err2 != nil {
			continue
		}
		start, found = (h<<32|l)/walSegmentSize, true
	}
	return start, found
}

// walRun reports how far recovery can replay: the WAL must be contiguous from the base backup's
// start segment, because replay stops at the first segment it cannot fetch. A promotion starts a
// new timeline whose first segment also holds the end of the old one, and recovery follows the
// newest timeline (recovery_target_timeline = latest), so from the segment where a newer timeline
// begins on, only that timeline's segments count. starts gives where each timeline begins, from its
// history file; a timeline without one begins at its oldest segment present.
//
// run is the unbroken run of segments from start; missing lists the gaps before the newest
// segment present (segments after a gap cannot be replayed).
func walRun(names []string, start string, starts map[string]uint64) (run []string, missing []string) {
	tl0, from, ok := walOrdinal(start)
	if !ok {
		return nil, nil
	}
	have := map[string]map[uint64]bool{}
	begins := map[string]uint64{}
	var newest uint64
	for _, n := range names {
		t, o, ok := walOrdinal(n)
		if !ok || t < tl0 || o < from {
			continue
		}
		if have[t] == nil {
			have[t] = map[uint64]bool{}
			begins[t] = o
		}
		have[t][o] = true
		begins[t] = min(begins[t], o)
		newest = max(newest, o)
	}
	for t, o := range starts {
		if t > tl0 && have[t] != nil {
			begins[t] = o
		}
	}
	timelines := make([]string, 0, len(have))
	for t := range have {
		if t != tl0 {
			timelines = append(timelines, t)
		}
	}
	sort.Strings(timelines) // fixed-width hex: newest last
	on := func(o uint64) string {
		t := tl0
		for _, c := range timelines {
			if begins[c] <= o {
				t = c
			}
		}
		return t
	}
	// The segment where a timeline begins: PostgreSQL reads the parent's copy when the new
	// timeline's is not there (the parent's holds everything before the branch point).
	parentHas := func(t string, o uint64) (string, bool) {
		for i := len(timelines) - 1; i >= -1; i-- {
			c := tl0
			if i >= 0 {
				c = timelines[i]
			}
			if c < t && have[c][o] {
				return c, true
			}
		}
		return "", false
	}
	newest = max(newest, from)
	unbroken := true
	for o := from; o <= newest; o++ {
		t := on(o)
		name, ok := walName(t, o), have[t][o]
		if !ok && t != tl0 && begins[t] == o {
			if p, found := parentHas(t, o); found {
				name, ok = walName(p, o), true
			}
		}
		if !ok {
			missing = append(missing, name)
			unbroken = false
			continue
		}
		if unbroken {
			run = append(run, name)
		}
	}
	return run, missing
}
