package server

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/tayfunerbilen/servera/internal/model"
	"github.com/tayfunerbilen/servera/internal/protocol"
)

// Declared PostgreSQL extensions (ADR 0027). A Postgres service lists the extensions it must
// have; those that must be loaded at start get their library on the start command (added when a
// deployment is queued), and after each deployment goes live Servera creates the missing ones.

// pgExtInfo is what Servera knows about an extension: what it is for, and what it needs at start.
type pgExtInfo struct {
	Category string
	// Preload is the library to load at start ("" for none); Settings are start options it needs.
	Preload  string
	Settings []string
}

// pgCatalog groups the extensions Servera's image ships. Others the image (or a custom one) has
// are listed under Other.
var pgCatalog = map[string]pgExtInfo{
	// AI and search
	"vector": {Category: "AI & search"}, "rum": {Category: "AI & search"}, "pg_trgm": {Category: "AI & search"},
	"fuzzystrmatch": {Category: "AI & search"}, "unaccent": {Category: "AI & search"}, "dict_xsyn": {Category: "AI & search"},
	"dict_int": {Category: "AI & search"}, "bloom": {Category: "AI & search"},
	// Geography
	"postgis": {Category: "Geography"}, "postgis_raster": {Category: "Geography"}, "postgis_topology": {Category: "Geography"},
	"postgis_sfcgal": {Category: "Geography"}, "postgis_tiger_geocoder": {Category: "Geography"},
	"address_standardizer": {Category: "Geography"}, "address_standardizer_data_us": {Category: "Geography"},
	"pgrouting": {Category: "Geography"}, "h3": {Category: "Geography"}, "h3_postgis": {Category: "Geography"},
	"earthdistance": {Category: "Geography"}, "cube": {Category: "Geography"},
	// Time series, analytics, graphs
	"timescaledb":     {Category: "Time series & analytics", Preload: "timescaledb", Settings: []string{"timescaledb.telemetry_level=off"}},
	"tdigest":         {Category: "Time series & analytics"},
	"hll":             {Category: "Time series & analytics"},
	"tablefunc":       {Category: "Time series & analytics"},
	"pg_ivm":          {Category: "Time series & analytics"},
	"age":             {Category: "Graph"},
	"pg_cron":         {Category: "Jobs & partitions", Preload: "pg_cron", Settings: []string{`cron.database_name="$POSTGRES_DB"`}},
	"pg_partman":      {Category: "Jobs & partitions"},
	"periods":         {Category: "Jobs & partitions"},
	"temporal_tables": {Category: "Jobs & partitions"},
	// Monitoring and tuning
	"pg_stat_statements": {Category: "Monitoring & tuning", Preload: "pg_stat_statements"},
	"pg_qualstats":       {Category: "Monitoring & tuning", Preload: "pg_qualstats"},
	"pg_stat_kcache":     {Category: "Monitoring & tuning", Preload: "pg_stat_kcache"},
	"pg_wait_sampling":   {Category: "Monitoring & tuning", Preload: "pg_wait_sampling"},
	"pg_buffercache":     {Category: "Monitoring & tuning"}, "pgstattuple": {Category: "Monitoring & tuning"},
	"pg_visibility": {Category: "Monitoring & tuning"}, "pageinspect": {Category: "Monitoring & tuning"},
	"pg_walinspect": {Category: "Monitoring & tuning"}, "pg_freespacemap": {Category: "Monitoring & tuning"},
	"amcheck": {Category: "Monitoring & tuning"}, "hypopg": {Category: "Monitoring & tuning"},
	"pg_hint_plan": {Category: "Monitoring & tuning"}, "pg_prewarm": {Category: "Monitoring & tuning"},
	"pg_repack": {Category: "Monitoring & tuning"}, "pg_surgery": {Category: "Monitoring & tuning"},
	"pgrowlocks": {Category: "Monitoring & tuning"},
	// Security
	"pgaudit":  {Category: "Security", Preload: "pgaudit"},
	"set_user": {Category: "Security", Preload: "set_user"},
	"pgcrypto": {Category: "Security"}, "sslinfo": {Category: "Security"}, "insert_username": {Category: "Security"},
	// Foreign data and network
	"postgres_fdw": {Category: "Foreign data"}, "dblink": {Category: "Foreign data"}, "file_fdw": {Category: "Foreign data"},
	"mysql_fdw": {Category: "Foreign data"}, "tds_fdw": {Category: "Foreign data"}, "ogr_fdw": {Category: "Foreign data"},
	"http": {Category: "Foreign data"},
	// Languages and development
	"plpython3u": {Category: "Languages & development"}, "plperl": {Category: "Languages & development"},
	"plperlu": {Category: "Languages & development"}, "plpgsql_check": {Category: "Languages & development"},
	"pldbgapi": {Category: "Languages & development"}, "pgtap": {Category: "Languages & development"},
	"orafce": {Category: "Languages & development"},
	// Data types
	"hstore": {Category: "Data types"}, "citext": {Category: "Data types"}, "ltree": {Category: "Data types"},
	"isn": {Category: "Data types"}, "seg": {Category: "Data types"}, "uuid-ossp": {Category: "Data types"},
	"pg_uuidv7": {Category: "Data types"}, "intarray": {Category: "Data types"}, "btree_gin": {Category: "Data types"},
	"btree_gist": {Category: "Data types"}, "ip4r": {Category: "Data types"}, "prefix": {Category: "Data types"},
	"unit": {Category: "Data types"}, "semver": {Category: "Data types"}, "lo": {Category: "Data types"},
	"intagg": {Category: "Data types"}, "moddatetime": {Category: "Data types"}, "autoinc": {Category: "Data types"},
	"refint": {Category: "Data types"}, "tcn": {Category: "Data types"}, "tsm_system_rows": {Category: "Data types"},
	"tsm_system_time": {Category: "Data types"},
}

// contribPreload are the start libraries every PostgreSQL build has; others only Servera's image
// is known to ship, so a database on another image never gets a library it cannot load.
var contribPreload = map[string]bool{"pg_stat_statements": true, "auto_explain": true, "pg_prewarm": true}

// serveraPostgres reports whether an image is Servera's PostgreSQL image (ADR 0027).
func serveraPostgres(image string) bool {
	return strings.Contains(image, "servera-postgres:") || strings.Contains(image, "servera/postgres:")
}

var (
	startEntrypoint = "exec docker-entrypoint.sh postgres"
	startManaged    = regexp.MustCompile(`\s+-c\s+(shared_preload_libraries|cron\.database_name|timescaledb\.telemetry_level)=("[^"]*"|\S+)`)
)

// pgStartCommand is a Postgres service's start command with the libraries its declared extensions
// need at start, and pg_stat_statements for Health. A command that does not start PostgreSQL
// through the official entrypoint is the person's own and is left alone.
func pgStartCommand(cmd, image string, extensions []string) string {
	return pgStartCommandWith(cmd, image, extensions, nil)
}

// pgStartCommandWith is pgStartCommand knowing what the image is (a probe), for custom images.
func pgStartCommandWith(cmd, image string, extensions []string, probe *protocol.PGProbeResult) string {
	if !strings.Contains(cmd, startEntrypoint) {
		return cmd
	}
	cmd = startManaged.ReplaceAllString(cmd, "")
	flags := ""
	for _, a := range pgStartArgsWith(image, extensions, probe) {
		flags += " -c " + a
	}
	return strings.Replace(cmd, startEntrypoint, startEntrypoint+flags, 1)
}

// pgStartArgs are the start options the declared extensions need on an image: the libraries to
// load (pg_stat_statements always) and the extensions' own settings.
func pgStartArgs(image string, extensions []string) []string {
	return pgStartArgsWith(image, extensions, nil)
}

// pgStartArgsWith are the start options knowing what the image is: the libraries the image loads
// itself come first (Citus must be first), and a declared extension's library is loaded on a
// custom image that ships the extension.
func pgStartArgsWith(image string, extensions []string, probe *protocol.PGProbeResult) []string {
	var libs []string
	if probe != nil {
		libs = append(libs, probe.Preload...)
	}
	if !slices.Contains(libs, "pg_stat_statements") {
		libs = append(libs, "pg_stat_statements")
	}
	var settings []string
	for _, e := range extensions {
		info := pgCatalog[e]
		ships := serveraPostgres(image) || contribPreload[info.Preload] || (probe != nil && slices.Contains(probe.Extensions, e))
		if info.Preload == "" || !ships {
			continue
		}
		if !slices.Contains(libs, info.Preload) {
			libs = append(libs, info.Preload)
		}
		settings = append(settings, info.Settings...)
	}
	return append([]string{"shared_preload_libraries=" + strings.Join(libs, ",")}, settings...)
}

// pgPreloads are the start libraries a configuration asks for, sorted: when they change, the
// change needs a deploy.
func pgPreloads(cfg model.ServiceConfig) []string {
	var out []string
	if cfg.Database == nil {
		return out
	}
	for _, e := range cfg.Database.Extensions {
		if p := pgCatalog[e].Preload; p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// effectiveConfig is the configuration a Postgres deployment runs with: the person's settings,
// with the start libraries the declared extensions need.
func effectiveConfig(sv Service, cfg model.ServiceConfig) model.ServiceConfig {
	if sv.Kind != "database" || engineOf(sv.Template) != "postgres" {
		return cfg
	}
	var exts []string
	if cfg.Database != nil {
		exts = cfg.Database.Extensions
	}
	cfg.Deploy.StartCommand = pgStartCommand(cfg.Deploy.StartCommand, cfg.Source.Image, exts)
	return cfg
}

// declareExtension adds (or removes) an extension from a service's declared list.
func (s *Server) declareExtension(ctx context.Context, sv Service, envID uuid.UUID, name string, on bool) (model.ServiceConfig, model.ServiceConfig, error) {
	inst, err := s.store.GetInstance(ctx, sv.ID, envID)
	if err != nil {
		return model.ServiceConfig{}, model.ServiceConfig{}, err
	}
	before := inst.Config
	cfg := inst.Config
	db := model.DatabaseConfig{}
	if cfg.Database != nil {
		db.Extensions = append(db.Extensions, cfg.Database.Extensions...)
	}
	has := slices.Contains(db.Extensions, name)
	switch {
	case on && !has:
		db.Extensions = append(db.Extensions, name)
		sort.Strings(db.Extensions)
	case !on && has:
		db.Extensions = slices.DeleteFunc(db.Extensions, func(e string) bool { return e == name })
	default:
		return before, cfg, nil
	}
	cfg.Database = &db
	if len(db.Extensions) == 0 {
		cfg.Database = nil
	}
	return before, cfg, s.store.UpdateInstanceConfig(ctx, sv.ID, envID, cfg)
}

// pgInstallExtension declares an extension and creates it; one that loads at start waits for the
// deploy that loads it, and is created when that deployment goes live.
func (s *Server) pgInstallExtension(ctx context.Context, t *dbTarget, name string) (string, error) {
	running := t.dep.Config
	_, cfg, err := s.declareExtension(ctx, t.sv, t.env.ID, name, true)
	if err != nil {
		return "", err
	}
	if p := pgCatalog[name].Preload; p != "" && !strings.Contains(running.Deploy.StartCommand, p) {
		if !contribPreload[p] && !serveraPostgres(cfg.Source.Image) {
			_, _, _ = s.declareExtension(ctx, t.sv, t.env.ID, name, false)
			return "", validationError{fmt.Errorf("%s must be loaded at start, which this database's image cannot do; Servera's PostgreSQL image can", name)}
		}
		return "pending-deploy", nil
	}
	if _, _, err := s.pgRun(ctx, t, "create extension if not exists "+pgIdent(name)+" cascade;\n", 2*time.Minute); err != nil {
		_, _, _ = s.declareExtension(ctx, t.sv, t.env.ID, name, false)
		return "", err
	}
	return "", nil
}

// pgRemoveExtension drops an extension and takes it off the declared list; a library loaded at
// start leaves with the next deploy.
func (s *Server) pgRemoveExtension(ctx context.Context, t *dbTarget, name string) error {
	if _, _, err := s.pgRun(ctx, t, "drop extension if exists "+pgIdent(name)+";\n", time.Minute); err != nil {
		if strings.Contains(err.Error(), "depend") {
			return conflictError{errors.New(err.Error() + "\nRemove what depends on it first.")}
		}
		return err
	}
	_, _, err := s.declareExtension(ctx, t.sv, t.env.ID, name, false)
	return err
}

// ensureExtensions creates the declared extensions a live Postgres deployment is missing, and says
// so in its log.
func (s *Server) ensureExtensions(dep Deployment) {
	if dep.Config.Database == nil || len(dep.Config.Database.Extensions) == 0 || dep.NodeID == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	sv, err := s.store.GetService(ctx, dep.ServiceID)
	if err != nil || engineOf(sv.Template) != "postgres" || sv.StandbyOf != nil {
		return // a standby is read-only: its extensions come from the primary (ADR 0032)
	}
	env, err := s.store.GetEnvironment(ctx, dep.EnvironmentID)
	if err != nil {
		return
	}
	t := &dbTarget{sv: sv, env: env, dep: dep, engine: "postgres"}
	var b strings.Builder
	b.WriteString("\\set ON_ERROR_STOP off\n\\pset tuples_only on\n\\pset format unaligned\n")
	for _, e := range dep.Config.Database.Extensions {
		// Only the missing ones: an existing extension is the person's to update.
		fmt.Fprintf(&b, "select %s where not exists (select 1 from pg_extension where extname = %s);\n", pgLit("@@create "+e), pgLit(e))
	}
	out, _, err := s.pgRun(ctx, t, b.String(), time.Minute)
	if err != nil {
		s.importLog(ctx, sv, env.ID, "✖ Could not check the declared extensions: %v", err)
		return
	}
	for _, line := range strings.Split(out, "\n") {
		e, ok := strings.CutPrefix(strings.TrimSpace(line), "@@create ")
		if !ok {
			continue
		}
		if _, _, err := s.pgRun(ctx, t, "create extension if not exists "+pgIdent(e)+" cascade;\n", 2*time.Minute); err != nil {
			s.importLog(ctx, sv, env.ID, "✖ Could not create the extension %s: %v", e, err)
			continue
		}
		s.importLog(ctx, sv, env.ID, "✔ Created the extension %s", e)
	}
}
