package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

func TestEdgeRender(t *testing.T) {
	e := NewEdge("unix:///run/servera-edge/admin.sock", "ops@example.com", "http://servera-agent:9090/ask")
	cfg := e.render([]protocol.Route{
		{Host: "app.example.com", Upstreams: []string{"srv-app-x-0:8080"}, TLS: "acme"},
		{Host: "web.servera.localhost", Upstreams: []string{"srv-web-y-0:3000"}, TLS: "none"},
		{Host: "empty.example.com", TLS: "acme"}, // no upstreams: must be skipped
	})
	raw, _ := json.Marshal(cfg)
	s := string(raw)
	for _, want := range []string{
		`"listen":"unix//run/servera-edge/admin.sock"`,
		`"on_demand":true`,
		`"endpoint":"http://servera-agent:9090/ask"`,
		`"dial":"srv-app-x-0:8080"`,
		`"dial":"srv-web-y-0:3000"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("rendered config missing %s", want)
		}
	}
	if strings.Contains(s, "empty.example.com") {
		t.Error("route without upstreams must not be rendered")
	}
}
