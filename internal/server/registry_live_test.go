package server

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/tayfunerbilen/servera/internal/netguard"
)

// Against the real registries: SERVERA_REGISTRY_TEST=1 go test -run RegistryLive ./internal/server
func TestRegistryLive(t *testing.T) {
	if os.Getenv("SERVERA_REGISTRY_TEST") == "" {
		t.Skip("set SERVERA_REGISTRY_TEST=1 to ask the real registries")
	}
	c := newRegistryClient(netguard.Client(20*time.Second, false, true))
	ctx := context.Background()
	for _, ref := range []string{"mysql:9.7", "mariadb:12.3", "valkey/valkey-bundle:9-alpine", "postgres:18", "mongo:8", "quay.io/prometheus/node-exporter:latest"} {
		d, err := c.Digest(ctx, ref)
		if err != nil {
			t.Errorf("%s: %v", ref, err)
			continue
		}
		v, err := c.Version(ctx, ref, d)
		t.Logf("%s → %s %q %v", ref, shortDigest(d), v, err)
	}
}
