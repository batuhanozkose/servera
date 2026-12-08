package server

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// A dropped connection fails streams at once but keeps finite jobs for the node's return; the
// timer of one drop never fails a job that a reconnect adopted and a later drop orphaned again.
func TestOrphanedRequestsSurviveReconnects(t *testing.T) {
	old := orphanGrace
	orphanGrace = 150 * time.Millisecond
	defer func() { orphanGrace = old }()

	h := newHub(nil)
	node := uuid.New()
	build := &pendingRequest{kind: protocol.RequestBuild, done: make(chan protocol.Result, 1)}
	logs := &pendingRequest{kind: protocol.RequestLogs, done: make(chan protocol.Result, 1)}
	first := &agentConn{nodeID: node, pending: map[string]*pendingRequest{"b": build, "l": logs}}

	h.orphan(node, first)
	select {
	case r := <-logs.done:
		if r.Error == "" {
			t.Fatal("log stream ended without an error")
		}
	default:
		t.Fatal("the log stream was not failed when its connection dropped")
	}
	select {
	case <-build.done:
		t.Fatal("the build failed at once")
	default:
	}

	// The node is back 100 ms later: the build is answered on the new connection.
	time.Sleep(100 * time.Millisecond)
	second := &agentConn{nodeID: node, pending: map[string]*pendingRequest{}}
	h.mu.Lock()
	h.adoptLocked(node, second)
	h.mu.Unlock()
	if second.get("b") != build {
		t.Fatal("the reconnect did not adopt the build")
	}
	// It drops again right away; the first drop's timer fires 50 ms later and must not fail it.
	h.orphan(node, second)
	time.Sleep(80 * time.Millisecond)
	select {
	case <-build.done:
		t.Fatal("an earlier drop's timer failed a request orphaned again")
	default:
	}
	// Its own drop's timer does, once the grace is over.
	time.Sleep(150 * time.Millisecond)
	select {
	case r := <-build.done:
		if r.Error != "agent disconnected" {
			t.Fatalf("result = %+v", r)
		}
	default:
		t.Fatal("the build never failed after the node stayed away")
	}
}

// The old connection is often noticed dead only after the node's new one registered: its jobs go
// to the new connection, not into an orphan list nobody adopts any more.
func TestOrphanAfterNewConnectionHandsJobsOver(t *testing.T) {
	h := newHub(nil)
	node := uuid.New()
	build := &pendingRequest{kind: protocol.RequestBuild, done: make(chan protocol.Result, 1)}
	old := &agentConn{nodeID: node, pending: map[string]*pendingRequest{"b": build}}
	cur := &agentConn{nodeID: node, pending: map[string]*pendingRequest{}}
	h.mu.Lock()
	h.agents[node] = cur
	h.mu.Unlock()
	h.orphan(node, old)
	if cur.get("b") != build {
		t.Fatal("the build was not handed to the node's new connection")
	}
	if len(h.orphans[node]) != 0 {
		t.Fatal("the build was orphaned although the node is connected")
	}
}
