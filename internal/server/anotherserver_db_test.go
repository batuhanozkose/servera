package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/wire"
)

// watchBeside watches a deployment on its way whose own server says one thing of it, and a joined server that
// has no part in it another.
func watchBeside(t *testing.T, own, foreign string) (Deployment, Deployment) {
	f := newVisitFixture(t)
	f.agent(t, "1", nil, nil, same)
	_, url, _ := strings.Cut(f.url, " ")
	f.s.hub.mu.Lock()
	st := f.s.hub.status[f.node.ID]
	for i := range st.Workloads {
		if st.Workloads[i].DeploymentID == f.new.ID.String() {
			st.Workloads[i].State = own
		}
	}
	f.s.hub.mu.Unlock()
	secret, hash := newToken("srvn_")
	c, err := f.s.store.CreateNode(t.Context(), "taken", hash, true)
	if err != nil {
		t.Fatal(err)
	}
	ws, _, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + secret}}})
	if err != nil {
		t.Fatal(err)
	}
	conn := wire.New(ws)
	t.Cleanup(func() { _ = conn.Close("over") })
	go func() {
		for {
			if _, err := conn.Recv(t.Context()); err != nil {
				return
			}
		}
	}()
	_ = conn.Send(t.Context(), protocol.TypeHello, "", protocol.Hello{ProtocolVersion: protocol.Version, AgentVersion: "v-test"})
	_ = conn.Send(t.Context(), protocol.TypeNodeStatus, "", protocol.NodeStatus{Workloads: []protocol.WorkloadStatus{
		{Name: "x", DeploymentID: f.new.ID.String(), State: foreign, Detail: "said by another server"}}})
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if _, ok := f.s.hub.NodeStatus(c.ID); ok {
			break
		}
	}
	time.Sleep(200 * time.Millisecond)
	if len(f.s.hub.reported(c.ID)) != 0 {
		t.Fatal("heard for it")
	}
	return f.watch(t)
}

// The state of a deployment on its way is decided by the servers it is placed on, however another names it.
func TestAnotherServerDecidesNothing(t *testing.T) {
	if was, is := watchBeside(t, protocol.StateHealthy, protocol.StateFailed); was.Status != StatusRemoved || is.Status != StatusActive {
		t.Errorf("said to have failed: before %s, new %s (%s)", was.Status, is.Status, is.StatusDetail)
	}
	if was, is := watchBeside(t, protocol.StateFailed, protocol.StateHealthy); was.Status != StatusActive || is.Status != StatusFailed {
		t.Errorf("said to be healthy: before %s, new %s (%s)", was.Status, is.Status, is.StatusDetail)
	}
}
