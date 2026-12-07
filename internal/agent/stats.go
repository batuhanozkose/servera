package agent

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

type cpuSample struct{ total, system uint64 }

var (
	cpuMu      sync.Mutex
	cpuSamples = map[string]cpuSample{}
)

// usage returns CPU percent (100 = one full core) since the previous call for the same
// container, and memory in use excluding the page cache (what the kernel can reclaim).
func (r *Runtime) usage(ctx context.Context, id string) (float64, uint64) {
	res, err := r.docker.ContainerStats(ctx, id, client.ContainerStatsOptions{Stream: false})
	if err != nil {
		return 0, 0
	}
	defer res.Body.Close()
	var s container.StatsResponse
	if err := json.NewDecoder(res.Body).Decode(&s); err != nil {
		return 0, 0
	}
	mem := s.MemoryStats.Usage
	if inactive, ok := s.MemoryStats.Stats["inactive_file"]; ok && inactive < mem {
		mem -= inactive // cgroup v2
	}

	cpuMu.Lock()
	defer cpuMu.Unlock()
	prev, ok := cpuSamples[id]
	cur := cpuSample{total: s.CPUStats.CPUUsage.TotalUsage, system: s.CPUStats.SystemUsage}
	cpuSamples[id] = cur
	if !ok || cur.system <= prev.system || cur.total < prev.total {
		return 0, mem
	}
	cpus := float64(s.CPUStats.OnlineCPUs)
	if cpus == 0 {
		cpus = 1
	}
	pct := float64(cur.total-prev.total) / float64(cur.system-prev.system) * cpus * 100
	return pct, mem
}
