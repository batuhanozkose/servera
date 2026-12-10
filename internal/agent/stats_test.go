package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/moby/client"
)

func TestPruneCPUSamples(t *testing.T) {
	cpuMu.Lock()
	orig := cpuSamples
	cpuSamples = map[string]cpuSample{
		"alive-1": {total: 100, system: 1000},
		"dead-1":  {total: 200, system: 2000},
		"dead-2":  {total: 300, system: 3000},
	}
	cpuMu.Unlock()
	t.Cleanup(func() {
		cpuMu.Lock()
		cpuSamples = orig
		cpuMu.Unlock()
	})

	pruneCPUSamples(map[string]bool{"alive-1": true})

	cpuMu.Lock()
	defer cpuMu.Unlock()
	if len(cpuSamples) != 1 {
		t.Fatalf("expected 1 sample after prune, got %d: %+v", len(cpuSamples), cpuSamples)
	}
	if _, ok := cpuSamples["alive-1"]; !ok {
		t.Fatalf("alive-1 was pruned")
	}
}

func TestRuntimeStatusParallelAndOneShot(t *testing.T) {
	const numContainers = 32
	const perCallDelay = 10 * time.Millisecond

	var oneShotSeen atomic.Int32
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			items := make([]map[string]any, numContainers)
			for i := 0; i < numContainers; i++ {
				items[i] = map[string]any{
					"Id":    fmt.Sprintf("cid-%02d", i),
					"Names": []string{fmt.Sprintf("/srv-app-%02d", i)},
					"State": "running",
					"Labels": map[string]string{
						LabelManaged:    "true",
						LabelKind:       "workload",
						LabelDeployment: "dep-1",
					},
				}
			}
			_ = json.NewEncoder(w).Encode(items)
		case strings.HasSuffix(r.URL.Path, "/stats"):
			if v := r.URL.Query().Get("one-shot"); v == "1" || v == "true" {
				oneShotSeen.Add(1)
			}
			cur := inFlight.Add(1)
			for {
				prev := maxInFlight.Load()
				if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(perCallDelay)
			inFlight.Add(-1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cpu_stats": map[string]any{
					"cpu_usage":        map[string]any{"total_usage": 1000},
					"system_cpu_usage": 10000,
					"online_cpus":      2,
				},
				"memory_stats": map[string]any{
					"usage": 64 << 20,
					"stats": map[string]any{"inactive_file": 4 << 20},
				},
				"networks": map[string]any{
					"eth0": map[string]any{"rx_bytes": 1234, "tx_bytes": 5678},
				},
			})
		case strings.HasSuffix(r.URL.Path, "/json"):
			time.Sleep(perCallDelay)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id":           "cid",
				"RestartCount": 0,
				"State":        map[string]any{"Running": true, "StartedAt": time.Now().UTC().Format(time.RFC3339Nano)},
				"NetworkSettings": map[string]any{
					"Networks": map[string]any{
						"servera-env-test": map[string]any{"IPAddress": "10.200.0.5"},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cli, err := client.New(client.WithHost(srv.URL), client.WithHTTPClient(srv.Client()))
	if err != nil {
		t.Fatalf("docker client: %v", err)
	}
	defer cli.Close()

	rt := NewRuntime(cli, nil, nil)
	start := time.Now()
	ws, err := rt.Status(context.Background())
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(ws) != numContainers {
		t.Fatalf("got %d workloads, want %d", len(ws), numContainers)
	}
	if got := oneShotSeen.Load(); got != numContainers {
		t.Fatalf("expected one-shot=1 on all %d stats calls, got %d", numContainers, got)
	}
	if maxInFlight.Load() < 2 {
		t.Fatalf("expected parallel stats collection, max in-flight was %d", maxInFlight.Load())
	}
	for _, w := range ws {
		if w.IP != "10.200.0.5" || w.MemoryBytes != 60<<20 || w.NetRxBytes != 1234 || w.NetTxBytes != 5678 {
			t.Fatalf("unexpected workload status: %+v", w)
		}
	}
	t.Logf("Status(%d containers, %v/call) completed in %v (max concurrent stats=%d; sequential baseline >= %v)",
		numContainers, perCallDelay, elapsed, maxInFlight.Load(), time.Duration(numContainers)*2*perCallDelay)
}
