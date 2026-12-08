package server

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// The log line says what a copy verified, and says so plainly when the two sides differ.
func TestCountsSummary(t *testing.T) {
	same := countsSummary("postgres", []protocol.ImportCount{{Name: "public.users", Source: 3, Target: 3}, {Name: "public.orders", Source: 10, Target: 10}})
	if same != "✔ Verified 2 tables, 13 rows: the same as on Railway" {
		t.Errorf("same: %q", same)
	}
	differ := countsSummary("mongo", []protocol.ImportCount{{Name: "shop.orders", Source: 5, Target: 4}})
	if !strings.HasPrefix(differ, "✖ Verified 1 collection, 4 documents: 1 differ from Railway: shop.orders (5 on Railway, 4 here)") {
		t.Errorf("differ: %q", differ)
	}
	unknown := countsSummary("redis", []protocol.ImportCount{{Name: "keys", Source: -1, Target: 7}})
	if unknown != "Verified 1 database, 7 keys: 1 could not be counted on both sides." {
		t.Errorf("unknown: %q", unknown)
	}
	if countsSummary("postgres", nil) != "" {
		t.Error("an older agent's copy (no counts) says nothing")
	}
}

// The move records each environment's services, and which databases can be copied again.
func TestNewMigration(t *testing.T) {
	prod, dev := Environment{ID: uuid.New(), Name: "production"}, Environment{ID: uuid.New(), Name: "development"}
	web, pg, mysql := Service{ID: uuid.New(), Name: "web"}, Service{ID: uuid.New(), Name: "Postgres"}, Service{ID: uuid.New(), Name: "MySQL"}
	plan := &ImportPlan{ProjectName: "Shop", Environments: []*ImportEnvPlan{
		{RailwayID: "rw-prod", Name: "production", Services: []ImportServicePlan{
			{RailwayID: "rw-web", Kind: "app"}, {RailwayID: "rw-pg", Kind: "database", Template: "postgres"}, {RailwayID: "rw-mysql", Kind: "database", Template: "mysql"},
		}},
		{RailwayID: "rw-dev", Name: "development", Services: []ImportServicePlan{{RailwayID: "rw-web", Kind: "app"}}},
	}}
	res := &ImportResult{Project: Project{ID: uuid.New()}, Environments: []Environment{prod, dev},
		services: map[string]Service{"rw-web": web, "rw-pg": pg, "rw-mysql": mysql}}
	m := newMigration("rw-project", plan, res, uuid.New())
	if m.RailwayProjectName != "Shop" || len(m.Environments) != 2 {
		t.Fatalf("migration: %+v", m)
	}
	p := m.Environments[0]
	if p.EnvironmentID != prod.ID || p.RailwayID != "rw-prod" || len(p.Services) != 3 {
		t.Fatalf("production: %+v", p)
	}
	engines := []string{}
	for _, s := range p.Services {
		engines = append(engines, s.Name+":"+s.Engine)
	}
	if got := strings.Join(engines, ","); got != "web:,Postgres:postgres,MySQL:" {
		t.Errorf("engines: %s (MySQL data is not copied yet)", got)
	}
	if d := m.Environments[1]; d.EnvironmentID != dev.ID || len(d.Services) != 1 || d.Services[0].ServiceID != web.ID {
		t.Errorf("development: %+v", d)
	}
}

// Copying again is refused while traffic moves or has moved here.
func TestMigrationSwitching(t *testing.T) {
	for state, want := range map[string]bool{"running": true, "switched": true, "moving-back": true, "failed": false, "moved-back": false} {
		e := MigrationEnv{Cutover: &Cutover{State: state}}
		if e.switching() != want {
			t.Errorf("%s: switching = %v", state, !want)
		}
	}
	if (&MigrationEnv{}).switching() {
		t.Error("no cutover yet")
	}
}
