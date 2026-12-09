package server

import "testing"

func TestBuiltImage(t *testing.T) {
	for image, want := range map[string]bool{
		"servera/01a25b90-0770-7a79-b12d-ef2c494ba697:01a25b90-10d2-7309-b717-0330d6a1c556": true,
		"servera/postgres:18-dev": false, // a local image of the dev stack
		"servera/server:dev":      false,
		"postgres:18":             false,
		"ghcr.io/tayfunerbilen/servera-postgres:18@sha256:" + "aa":                                    false,
		"docker.io/servera/01a25b90-0770-7a79-b12d-ef2c494ba697:01a25b90-10d2-7309-b717-0330d6a1c556": false,
		"servera/01a25b90-0770-7a79-b12d-ef2c494ba697:01a25b90-10d2-7309-b717-0330d6a1c556@sha256:aa": false,
	} {
		if got := builtImage(image); got != want {
			t.Errorf("builtImage(%q) = %v, want %v", image, got, want)
		}
	}
}
