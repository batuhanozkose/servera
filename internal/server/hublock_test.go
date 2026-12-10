package server

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// WorkloadStatusesBy with a pick that asks the hub again (Routable) must not deadlock while an
// agent connecting waits for the hub's write lock: it froze a control plane on real servers.
func TestWorkloadStatusesByDoesNotDeadlock(t *testing.T) {
	h := &Hub{
		agents:         map[uuid.UUID]*agentConn{},
		status:         map[uuid.UUID]protocol.NodeStatus{},
		lastHeard:      map[uuid.UUID]time.Time{},
		disconnectedAt: map[uuid.UUID]time.Time{},
	}
	node, dep := uuid.New(), uuid.New()
	h.status[node] = protocol.NodeStatus{Workloads: []protocol.WorkloadStatus{{DeploymentID: dep.String()}}}
	h.lastHeard[node] = time.Now()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 20000; i++ {
			h.WorkloadStatusesBy(dep, h.Routable)
		}
	}()
	writers := make(chan struct{})
	go func() {
		defer close(writers)
		for {
			select {
			case <-done:
				return
			default:
			}
			h.mu.Lock() // what an agent connecting does
			h.lastHeard[node] = time.Now()
			h.mu.Unlock()
		}
	}()
	select {
	case <-done:
		<-writers
	case <-time.After(10 * time.Second):
		t.Fatal("deadlock: WorkloadStatusesBy holds the hub's lock while pick takes it again")
	}
}
