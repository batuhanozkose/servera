package server

import (
	"slices"
	"strings"
	"testing"

	"github.com/tayfunerbilen/servera/internal/model"
	"github.com/tayfunerbilen/servera/internal/protocol"
)

const tplCmd = `mkdir -p /a && exec docker-entrypoint.sh postgres -c wal_level=replica -c archive_mode=on`

// The start command gets the libraries the declared extensions need, once each, and only those the
// image can load; Servera's own options are replaced, not repeated.
func TestPGStartCommand(t *testing.T) {
	img := "ghcr.io/x/servera-postgres:18-v1.0.0"
	got := pgStartCommand(tplCmd, img, []string{"vector", "pg_cron", "timescaledb", "pg_stat_statements"})
	want := `mkdir -p /a && exec docker-entrypoint.sh postgres -c shared_preload_libraries=pg_stat_statements,pg_cron,timescaledb` +
		` -c cron.database_name="$POSTGRES_DB" -c timescaledb.telemetry_level=off -c wal_level=replica -c archive_mode=on`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// Applied again (a stored command that already has them): the same command.
	if again := pgStartCommand(got, img, []string{"vector", "pg_cron", "timescaledb", "pg_stat_statements"}); again != want {
		t.Errorf("not idempotent: %s", again)
	}
	// Removed from the list: gone from the command.
	if less := pgStartCommand(got, img, nil); strings.Contains(less, "pg_cron") || strings.Contains(less, "timescaledb") ||
		!strings.Contains(less, "shared_preload_libraries=pg_stat_statements ") {
		t.Errorf("after removing: %s", less)
	}
	// Another image (the official Alpine one) never gets a library it does not ship.
	if alpine := pgStartCommand(tplCmd, "postgres:18-alpine", []string{"pg_cron", "pg_stat_statements"}); strings.Contains(alpine, "pg_cron") {
		t.Errorf("alpine: %s", alpine)
	}
	// A command of the person's own is theirs.
	if own := pgStartCommand("postgres -c max_connections=500", img, []string{"pg_cron"}); own != "postgres -c max_connections=500" {
		t.Errorf("own command changed: %s", own)
	}
}

// Only a change in what loads at start needs a deploy.
func TestPGPreloads(t *testing.T) {
	cfg := func(exts ...string) model.ServiceConfig {
		return model.ServiceConfig{Database: &model.DatabaseConfig{Extensions: exts}}
	}
	if got := pgPreloads(cfg("vector", "postgis")); len(got) != 0 {
		t.Errorf("vector and postgis load nothing at start: %v", got)
	}
	if got := strings.Join(pgPreloads(cfg("timescaledb", "vector", "pg_cron")), ","); got != "pg_cron,timescaledb" {
		t.Errorf("got %s", got)
	}
	if len(pgPreloads(model.ServiceConfig{})) != 0 {
		t.Error("nothing declared")
	}
}

// A new Postgres runs Servera's image for its version, in that version's data directory, with a
// collation no OS update moves; an import keeps the source's.
func TestInstantiatePostgres(t *testing.T) {
	s := &Server{cfg: Config{Version: "v1.2.0", PostgresImage: "ghcr.io/x/servera-postgres:<major>-<version>"}}
	tpl, _ := templateByKey("postgres")
	cfg, vars, err := s.instantiate(tpl, "", "postgres", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Source.Image != "ghcr.io/x/servera-postgres:18-v1.2.0" || vars["PGDATA"] != "/var/lib/postgresql/18/docker" ||
		vars["POSTGRES_INITDB_ARGS"] != "--locale-provider=builtin --builtin-locale=C.UTF-8 --encoding=UTF8" {
		t.Errorf("default: %s %v", cfg.Source.Image, vars)
	}
	_, vars16, _ := s.instantiate(tpl, "16", "postgres", "")
	if vars16["PGDATA"] != "/var/lib/postgresql/16/docker" || vars16["POSTGRES_INITDB_ARGS"] != "--locale=C.UTF-8 --encoding=UTF8" {
		t.Errorf("16: %v", vars16)
	}
	_, imported, _ := s.instantiate(tpl, "18", "postgres", "en_US.UTF-8")
	if imported["POSTGRES_INITDB_ARGS"] != "--locale=en_US.UTF-8 --encoding=UTF8" {
		t.Errorf("import: %v", imported)
	}
	if _, _, err := s.instantiate(tpl, "12", "postgres", ""); err == nil {
		t.Error("an unsupported version is refused")
	}
	if strings.Contains(cfg.Deploy.StartCommand, "shared_preload_libraries") {
		t.Error("the libraries are added at deploy, not stored")
	}
}

func TestPGStartArgsCustomImage(t *testing.T) {
	citus := &protocol.PGProbeResult{Preload: []string{"citus"}, Extensions: []string{"citus", "pg_cron"}}
	got := pgStartArgsWith("citusdata/citus:13", []string{"pg_cron", "timescaledb"}, citus)
	if got[0] != "shared_preload_libraries=citus,pg_stat_statements,pg_cron" {
		t.Fatalf("the image's own library first, then the shipped extension's: %v", got)
	}
	if slices.Contains(got, "timescaledb.telemetry_level=off") {
		t.Fatalf("an extension the image does not ship is not loaded: %v", got)
	}
	if again := pgStartArgsWith("citusdata/citus:13", nil, &protocol.PGProbeResult{Preload: []string{"pg_stat_statements", "citus"}}); again[0] != "shared_preload_libraries=pg_stat_statements,citus" {
		t.Fatalf("pg_stat_statements is not repeated: %v", again)
	}
}
