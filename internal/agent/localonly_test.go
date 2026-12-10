package agent

import "testing"

func TestLocalOnly(t *testing.T) {
	for ref, want := range map[string]bool{
		"servera/postgres:18-8d589ff": true,
		"servera/0190d6f0-0000-7000-8000-000000000001:0190d6f0-0000-7000-8000-000000000002": true,
		"servera/agent:dev":                       true,
		"docker.io/servera/postgres:18":           true,
		"postgres:18":                             false,
		"ghcr.io/tayfunerbilen/servera-agent:v1":  false,
		"ghcr.io/servera/postgres:18":             false,
		"registry.example.com/servera/postgres:1": false,
		"serverax/postgres:18":                    false,
	} {
		if got := localOnly(ref); got != want {
			t.Errorf("%s: got %v, want %v", ref, got, want)
		}
	}
}

func TestNodeEnvRange(t *testing.T) {
	// The server allocates a node's environment subnets as 10.(128+index).k.0/24.
	if got := nodeEnvRange(2); got != "10.130.0.0/16" {
		t.Fatalf("got %s", got)
	}
}
