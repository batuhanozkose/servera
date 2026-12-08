package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The layout of a Hetzner AX server after installimage (two NVMe disks, RAID 1 for swap, /boot
// and /), with / rebuilding after a disk was replaced and swap missing a disk.
const mdstatSample = `Personalities : [raid1] [linear] [multipath] [raid0] [raid6] [raid5] [raid4] [raid10]
md0 : active raid1 nvme0n1p1[0]
      33520640 blocks super 1.2 [2/1] [U_]

md1 : active raid1 nvme1n1p2[1] nvme0n1p2[0]
      1046528 blocks super 1.2 [2/2] [UU]

md2 : active raid1 nvme1n1p3[2] nvme0n1p3[0]
      465894720 blocks super 1.2 [2/1] [U_]
      [=>...................]  recovery =  8.5% (39657472/465894720) finish=35.1min speed=202144K/sec
      bitmap: 4/4 pages [16KB], 65536KB chunk

md3 : active raid0 sda1[0] sdb1[1]
      976510976 blocks super 1.2 512k chunks

unused devices: <none>
`

func TestParseMdstat(t *testing.T) {
	arrays := parseMdstat(strings.NewReader(mdstatSample))
	if len(arrays) != 4 {
		t.Fatalf("arrays = %+v", arrays)
	}
	md0, md1, md2, md3 := arrays[0], arrays[1], arrays[2], arrays[3]
	if md0.Name != "md0" || md0.Level != "raid1" || !md0.Degraded() || md0.Sync != "" {
		t.Errorf("md0: %+v", md0)
	}
	if md1.Degraded() || md1.Devices != 2 || md1.Active != 2 {
		t.Errorf("md1: %+v", md1)
	}
	if !md2.Degraded() || md2.Sync != "recovery 8.5%" {
		t.Errorf("md2: %+v", md2)
	}
	if md3.Level != "raid0" || md3.Degraded() {
		t.Errorf("md3 (no redundancy, never degraded): %+v", md3)
	}
	if got := parseMdstat(strings.NewReader("Personalities : \nunused devices: <none>\n")); len(got) != 0 {
		t.Errorf("no arrays: %+v", got)
	}
}

func TestParseSmart(t *testing.T) {
	healthyNVMe := `{"device":{"name":"/dev/nvme0","type":"nvme"},"model_name":"SAMSUNG MZVL2512HCJQ-00B00","smart_status":{"passed":true},
		"nvme_smart_health_information_log":{"critical_warning":0,"percentage_used":3,"media_errors":0}}`
	d, ok := parseSmart([]byte(healthyNVMe), "x")
	if !ok || d.Device != "nvme0" || !d.Passed || d.Problem != "" || d.WearPercent == nil || *d.WearPercent != 3 {
		t.Errorf("healthy NVMe: %+v", d)
	}

	worn := `{"device":{"name":"/dev/nvme1"},"smart_status":{"passed":true},
		"nvme_smart_health_information_log":{"critical_warning":4,"percentage_used":93,"media_errors":2}}`
	d, _ = parseSmart([]byte(worn), "x")
	for _, want := range []string{"0x04", "2 media errors", "93%"} {
		if !strings.Contains(d.Problem, want) {
			t.Errorf("worn NVMe problem %q lacks %q", d.Problem, want)
		}
	}

	failingSATA := `{"device":{"name":"/dev/sda"},"smart_status":{"passed":false},
		"ata_smart_attributes":{"table":[{"id":5,"raw":{"value":24}},{"id":197,"raw":{"value":3}},{"id":9,"raw":{"value":40000}}]}}`
	d, _ = parseSmart([]byte(failingSATA), "x")
	if d.Passed || !strings.Contains(d.Problem, "failing") || !strings.Contains(d.Problem, "24 reallocated") || !strings.Contains(d.Problem, "3 sectors waiting") {
		t.Errorf("failing SATA: %+v", d)
	}

	if _, ok := parseSmart([]byte(`{"device":{"name":"/dev/sdc"},"smartctl":{"exit_status":2}}`), "sdc"); ok {
		t.Error("a report without an assessment is not a verdict")
	}
}

func TestStorageHealth(t *testing.T) {
	dir := t.TempDir()
	mdstat := filepath.Join(dir, "mdstat")
	smart := filepath.Join(dir, "smart")
	_ = os.MkdirAll(smart, 0o755)
	if h := storageHealth(mdstat, smart); h != nil {
		t.Errorf("nothing to report on a host without RAID or SMART: %+v", h)
	}
	_ = os.WriteFile(mdstat, []byte(mdstatSample), 0o644)
	_ = os.WriteFile(filepath.Join(smart, "nvme0.json"), []byte(`{"device":{"name":"/dev/nvme0"},"smart_status":{"passed":true}}`), 0o644)
	_ = os.WriteFile(filepath.Join(smart, "broken.json"), []byte(`not json`), 0o644)
	h := storageHealth(mdstat, smart)
	if h == nil || len(h.Arrays) != 4 || len(h.Disks) != 1 || h.SMARTCheckedAt == nil {
		t.Fatalf("storage health: %+v", h)
	}
}
