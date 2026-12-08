package agent

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
)

// WAL segment names are TTTTTTTTLLLLLLLLSSSSSSSS: timeline, then the log and segment numbers.
// With the default 16 MB segments there are 256 segments per log number.
var walSegmentName = regexp.MustCompile(`^[0-9A-F]{24}$`)

const segmentsPerLog = 0x100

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

// walRun reports how far recovery can replay: the WAL must be contiguous from the base
// backup's start segment, because replay stops at the first segment it cannot fetch. last is
// the last segment of the unbroken run from start; missing lists the gaps before the newest
// segment present (segments after a gap cannot be replayed).
func walRun(names []string, start string) (last string, missing []string) {
	tl, from, ok := walOrdinal(start)
	if !ok {
		return "", nil
	}
	have := map[uint64]bool{}
	var newest uint64
	for _, n := range names {
		t, o, ok := walOrdinal(n)
		if !ok || t != tl || o < from {
			continue
		}
		have[o] = true
		if o > newest {
			newest = o
		}
	}
	if !have[from] {
		missing = append(missing, start)
	}
	run := true
	for o := from; o <= newest; o++ {
		if !have[o] {
			if o != from {
				missing = append(missing, walName(tl, o))
			}
			run = false
			continue
		}
		if run {
			last = walName(tl, o)
		}
	}
	sort.Strings(missing)
	return last, missing
}
