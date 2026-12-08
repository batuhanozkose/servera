package agent

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// Disk health (RAID and SMART). RAID state is global kernel state, readable from /proc/mdstat
// inside the agent's container. SMART needs the raw disks, which the agent must not have: the
// installer adds a host timer (servera-disk-health) that writes `smartctl --json` per disk to
// <data dir>/host-health/smart/, and the agent reads those files.

var (
	mdHeader   = regexp.MustCompile(`^(md\S+)\s*:\s*(\S+)\s+(?:\((?:auto-)?read-only\)\s+)?(raid\d+|linear|multipath)?`)
	mdCounts   = regexp.MustCompile(`\[(\d+)/(\d+)\]\s*\[([U_]+)\]`)
	mdProgress = regexp.MustCompile(`(recovery|resync|reshape|check)\s*=\s*([\d.]+)%`)
)

// parseMdstat reads the arrays in /proc/mdstat. Arrays without redundancy information (raid0,
// linear) report their device counts as equal, so they are never degraded.
func parseMdstat(r io.Reader) []protocol.RAIDArray {
	var out []protocol.RAIDArray
	var cur *protocol.RAIDArray
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		if m := mdHeader.FindStringSubmatch(line); m != nil {
			out = append(out, protocol.RAIDArray{Name: m[1], Level: m[3]})
			cur = &out[len(out)-1]
			if m[2] == "inactive" {
				cur.Sync = "inactive"
			}
			continue
		}
		if cur == nil {
			continue
		}
		if m := mdCounts.FindStringSubmatch(line); m != nil {
			cur.Devices, _ = strconv.Atoi(m[1])
			cur.Active, _ = strconv.Atoi(m[2])
		}
		if m := mdProgress.FindStringSubmatch(line); m != nil {
			cur.Sync = m[1] + " " + m[2] + "%"
		}
	}
	return out
}

// smartReport is the part of `smartctl --json` output we use.
type smartReport struct {
	Device struct {
		Name string `json:"name"`
	} `json:"device"`
	ModelName   string `json:"model_name"`
	SmartStatus *struct {
		Passed bool `json:"passed"`
	} `json:"smart_status"`
	NVMe *struct {
		CriticalWarning int `json:"critical_warning"`
		PercentageUsed  int `json:"percentage_used"`
		MediaErrors     int `json:"media_errors"`
	} `json:"nvme_smart_health_information_log"`
	ATA *struct {
		Table []struct {
			ID  int `json:"id"`
			Raw struct {
				Value int64 `json:"value"`
			} `json:"raw"`
		} `json:"table"`
	} `json:"ata_smart_attributes"`
}

// parseSmart turns one smartctl report into a verdict. ok is false when the report has no
// overall assessment (smartctl could not read the drive), which is reported as unknown.
func parseSmart(raw []byte, fallbackName string) (d protocol.DiskHealth, ok bool) {
	var r smartReport
	if err := json.Unmarshal(raw, &r); err != nil || r.SmartStatus == nil {
		return d, false
	}
	d.Device = strings.TrimPrefix(r.Device.Name, "/dev/")
	if d.Device == "" {
		d.Device = fallbackName
	}
	d.Model = strings.TrimSpace(r.ModelName)
	d.Passed = r.SmartStatus.Passed
	var problems []string
	if !d.Passed {
		problems = append(problems, "the drive reports that it is failing")
	}
	if n := r.NVMe; n != nil {
		wear := n.PercentageUsed
		d.WearPercent = &wear
		if n.CriticalWarning != 0 {
			problems = append(problems, fmt.Sprintf("critical warning flags 0x%02x", n.CriticalWarning))
		}
		if n.MediaErrors > 0 {
			problems = append(problems, fmt.Sprintf("%d media errors", n.MediaErrors))
		}
		if wear >= 90 {
			problems = append(problems, fmt.Sprintf("%d%% of its rated endurance used", wear))
		}
	}
	if a := r.ATA; a != nil {
		for _, attr := range a.Table {
			switch {
			case attr.ID == 5 && attr.Raw.Value > 0:
				problems = append(problems, fmt.Sprintf("%d reallocated sectors", attr.Raw.Value))
			case attr.ID == 197 && attr.Raw.Value > 0:
				problems = append(problems, fmt.Sprintf("%d sectors waiting to be reallocated", attr.Raw.Value))
			}
		}
	}
	d.Problem = strings.Join(problems, ", ")
	return d, true
}

// storageHealth gathers RAID and SMART state; nil when the host reports neither.
func storageHealth(mdstatPath, smartDir string) *protocol.StorageHealth {
	h := &protocol.StorageHealth{}
	if f, err := os.Open(mdstatPath); err == nil {
		h.Arrays = parseMdstat(f)
		_ = f.Close()
	}
	files, _ := filepath.Glob(filepath.Join(smartDir, "*.json"))
	sort.Strings(files)
	var newest time.Time
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(path), ".json")
		d, ok := parseSmart(raw, name)
		if !ok {
			continue // smartctl could not assess the drive: no verdict either way
		}
		h.Disks = append(h.Disks, d)
		if st, err := os.Stat(path); err == nil && st.ModTime().After(newest) {
			newest = st.ModTime()
		}
	}
	if !newest.IsZero() {
		t := newest.UTC()
		h.SMARTCheckedAt = &t
	}
	if len(h.Arrays) == 0 && len(h.Disks) == 0 {
		return nil
	}
	return h
}
