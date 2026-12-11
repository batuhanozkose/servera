package server

import (
	"strings"
	"testing"
)

func TestReferencedService(t *testing.T) {
	got := []string{}
	for _, m := range referencedService.FindAllStringSubmatch("postgres://u:${{postgres.POSTGRES_PASSWORD}}@${{ Ghost Postgres.PGHOST }}/${{shared.DB}} ${{NAME}}", -1) {
		got = append(got, m[1])
	}
	if strings.Join(got, "|") != "postgres|Ghost Postgres|shared" {
		t.Errorf("references: %q", got)
	}
}
