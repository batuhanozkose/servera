package server

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/tayfunerbilen/servera/internal/protocol"
)

func TestEnvIDsOfNetworks(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	got := envIDsOfNetworks([]string{networkName(a), "servera-mesh", networkName(b), "servera-env-nonsense"})
	if len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatalf("got %v, want [%v %v]", got, a, b)
	}
	if got := envIDsOfNetworks(nil); got == nil || len(got) != 0 {
		t.Fatalf("no networks must mean none present (non-nil), got %#v", got)
	}
}

// A node that has not listed its networks must not read as one without any: that would free
// every deleted environment's subnet while its network may still be there.
func TestEnvNetworksUnknownStaysNil(t *testing.T) {
	for raw, wantNil := range map[string]bool{`{"revision":1}`: true, `{"envNetworks":null}`: true, `{"envNetworks":[]}`: false} {
		var st protocol.NodeStatus
		if err := json.Unmarshal([]byte(raw), &st); err != nil {
			t.Fatal(err)
		}
		if (st.EnvNetworks == nil) != wantNil {
			t.Errorf("%s: nil=%v, want %v", raw, st.EnvNetworks == nil, wantNil)
		}
	}
	out, _ := json.Marshal(protocol.NodeStatus{EnvNetworks: []string{}})
	var back protocol.NodeStatus
	_ = json.Unmarshal(out, &back)
	if back.EnvNetworks == nil {
		t.Error("an empty list must survive the wire as empty, not unknown")
	}
}
