package agent

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"sync"
)

// hostUsage reads host CPU, memory and load from /proc. A container sees the host's
// /proc/stat, /proc/meminfo and /proc/loadavg unless something like lxcfs is in place.
type hostUsage struct {
	mu              sync.Mutex
	lastIdle, total uint64
}

// sample returns used memory, CPU utilisation since the previous call (0-100 over all
// CPUs) and the 1-minute load average. Values it cannot read are zero.
func (h *hostUsage) sample() (memUsed uint64, cpu float64, load1 float64) {
	if f, err := os.Open("/proc/meminfo"); err == nil {
		var total, avail uint64
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 2 {
				continue
			}
			v, _ := strconv.ParseUint(fields[1], 10, 64)
			switch fields[0] {
			case "MemTotal:":
				total = v * 1024
			case "MemAvailable:":
				avail = v * 1024
			}
		}
		f.Close()
		if total > avail {
			memUsed = total - avail
		}
	}
	if raw, err := os.ReadFile("/proc/stat"); err == nil {
		line := strings.SplitN(string(raw), "\n", 2)[0]
		fields := strings.Fields(line)
		if len(fields) > 5 && fields[0] == "cpu" {
			var total, idle uint64
			for i, f := range fields[1:] {
				v, _ := strconv.ParseUint(f, 10, 64)
				total += v
				if i == 3 || i == 4 { // idle, iowait
					idle += v
				}
			}
			h.mu.Lock()
			if h.total > 0 && total > h.total {
				dt, di := total-h.total, idle-h.lastIdle
				cpu = 100 * float64(dt-di) / float64(dt)
			}
			h.total, h.lastIdle = total, idle
			h.mu.Unlock()
		}
	}
	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		if f := strings.Fields(string(raw)); len(f) > 0 {
			load1, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	return memUsed, cpu, load1
}
