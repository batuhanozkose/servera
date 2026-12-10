package agent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

type cpuSample struct{ total, system uint64 }

var (
	cpuMu      sync.Mutex
	cpuSamples = map[string]cpuSample{}
)

// usageStats is what one container uses right now.
type usageStats struct {
	cpu    float64 // percent, 100 = one full core
	mem    uint64  // bytes, without the reclaimable page cache
	rx, tx uint64  // bytes received and sent since the container started
}

// usage returns CPU percent (100 = one full core) since the previous call for the same
// container, memory in use excluding the page cache (what the kernel can reclaim), and the
// container's network counters.
func (r *Runtime) usage(ctx context.Context, id string) usageStats {
	res, err := r.docker.ContainerStats(ctx, id, client.ContainerStatsOptions{Stream: false, IncludePreviousSample: false})
	if err != nil {
		return usageStats{}
	}
	defer res.Body.Close()
	var s container.StatsResponse
	if err := json.NewDecoder(res.Body).Decode(&s); err != nil {
		return usageStats{}
	}
	var u usageStats
	for _, n := range s.Networks {
		u.rx += n.RxBytes
		u.tx += n.TxBytes
	}
	mem := s.MemoryStats.Usage
	if inactive, ok := s.MemoryStats.Stats["inactive_file"]; ok && inactive < mem {
		mem -= inactive // cgroup v2
	}

	u.mem = mem

	cpuMu.Lock()
	defer cpuMu.Unlock()
	prev, ok := cpuSamples[id]
	cur := cpuSample{total: s.CPUStats.CPUUsage.TotalUsage, system: s.CPUStats.SystemUsage}
	cpuSamples[id] = cur
	if !ok || cur.system <= prev.system || cur.total < prev.total {
		return u
	}
	cpus := float64(s.CPUStats.OnlineCPUs)
	if cpus == 0 {
		cpus = 1
	}
	u.cpu = float64(cur.total-prev.total) / float64(cur.system-prev.system) * cpus * 100
	return u
}

// pruneCPUSamples removes cached samples for containers that are no longer present.
func pruneCPUSamples(alive map[string]bool) {
	cpuMu.Lock()
	defer cpuMu.Unlock()
	for id := range cpuSamples {
		if !alive[id] {
			delete(cpuSamples, id)
		}
	}
}

// Volume sizes are measured every few minutes (walking a volume's files is not free) and
// reported with every status.
var (
	volumeMu    sync.Mutex
	volumeSizes = map[string]int64{}
)

func (r *Runtime) measureVolumes(ctx context.Context) {
	du, err := r.docker.DiskUsage(ctx, client.DiskUsageOptions{Volumes: true, Verbose: true})
	if err != nil {
		return
	}
	sizes := map[string]int64{}
	for _, v := range du.Volumes.Items {
		if strings.HasPrefix(v.Name, "servera-vol-") && v.UsageData != nil && v.UsageData.Size >= 0 {
			sizes[v.Name] = v.UsageData.Size
		}
	}
	volumeMu.Lock()
	volumeSizes = sizes
	volumeMu.Unlock()
}

// VolumeSizes returns the last measured size of each Servera volume on this node.
func (r *Runtime) VolumeSizes() map[string]int64 {
	volumeMu.Lock()
	defer volumeMu.Unlock()
	out := make(map[string]int64, len(volumeSizes))
	for k, v := range volumeSizes {
		out[k] = v
	}
	return out
}

// RunVolumeMeter measures volume sizes now and every five minutes until ctx ends.
func (r *Runtime) RunVolumeMeter(ctx context.Context) {
	for {
		r.measureVolumes(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Minute):
		}
	}
}
