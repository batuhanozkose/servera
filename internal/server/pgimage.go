package server

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/tayfunerbilen/servera/internal/model"
	"github.com/tayfunerbilen/servera/internal/protocol"
)

// A Postgres service can run any image that keeps the official image's contract (ADR 0027):
// Servera's own, the official one, or a custom build (Citus, ParadeDB, PGroonga, a team's own).
// Before such an image replaces the running database, a deployment checks that it can open the
// data: the same major as the data directory, the same libc when the database sorts by a libc
// locale, and every extension the databases use. The check runs before the database is stopped,
// so a refused image leaves it running as it was.

// pgDataFacts is what the running database tells about itself, for the image check.
type pgDataFacts struct {
	DataDir    string   // the running cluster's directory
	Musl       bool     // the running image is built on musl (Alpine)
	LibcLocale string   // the default collation is a libc locale other than C, else ""
	Extensions []string // every extension a database uses, plpgsql aside
}

// pgImageProblem is why an image cannot open a volume's data, or nil. facts is nil when the
// running database could not be asked (stopped, crashing, or a first deployment).
func pgImageProblem(image string, probe protocol.PGProbeResult, facts *pgDataFacts) error {
	rebuild := "The database keeps running on its current image. To move it, rebuild it: Settings → Database → Version → Rebuild…, which copies the data into a new cluster for the image."
	if probe.PGData == "" {
		return fmt.Errorf("%s does not set PGDATA: Servera runs PostgreSQL images that keep the official image's contract (its entrypoint, variables and data directory)", image)
	}
	var at *protocol.PGCluster
	for i, c := range probe.Clusters {
		if path.Clean(c.Dir) == path.Clean(probe.PGData) {
			at = &probe.Clusters[i]
		}
	}
	if at == nil {
		if len(probe.Clusters) == 0 {
			return nil // a new volume: the image initialises it
		}
		var found []string
		for _, c := range probe.Clusters {
			found = append(found, fmt.Sprintf("PostgreSQL %s at %s", c.Major, c.Dir))
		}
		return fmt.Errorf("%s would start an empty database in %s, but the volume holds %s. Set PGDATA to the database's directory, or rebuild the database onto the image. %s",
			image, probe.PGData, strings.Join(found, " and "), rebuild)
	}
	if at.Major != probe.Major {
		if mustAtoi(probe.Major) < mustAtoi(at.Major) {
			return fmt.Errorf("%s runs PostgreSQL %s, but the data in %s is PostgreSQL %s: a database cannot move back to an older major. The database keeps running on its current image",
				image, probe.Major, at.Dir, at.Major)
		}
		return fmt.Errorf("%s runs PostgreSQL %s, but the data in %s is PostgreSQL %s, and PostgreSQL cannot open another major's files. %s",
			image, probe.Major, at.Dir, at.Major, rebuild)
	}
	if facts == nil || path.Clean(facts.DataDir) != path.Clean(at.Dir) {
		return nil // what the running database says is about another cluster (a rebuild's switch)
	}
	if facts.LibcLocale != "" && facts.Musl != probe.Musl {
		from, to := "glibc", "musl (Alpine)"
		if facts.Musl {
			from, to = to, from
		}
		return fmt.Errorf("the database sorts text by the %s locale %s of %s, and %s is built on %s, which sorts it differently: the text indexes would no longer match their data. %s",
			from, facts.LibcLocale, from, image, to, rebuild)
	}
	if len(probe.Extensions) > 0 {
		var missing []string
		for _, e := range facts.Extensions {
			if !slices.Contains(probe.Extensions, e) {
				missing = append(missing, e)
			}
		}
		if len(missing) > 0 {
			return fmt.Errorf("the database uses %s, which %s does not include. Use an image that has them, or drop them first",
				strings.Join(missing, ", "), image)
		}
	}
	return nil
}

// pgFactsScript lists the default collation and every database's extensions.
const pgFactsScript = `export PGPASSWORD="$POSTGRES_PASSWORD"
q() { psql -h 127.0.0.1 -U "$POSTGRES_USER" -X -A -t -v ON_ERROR_STOP=1 "$@"; }
q -d "$POSTGRES_DB" -c "select 'datadir=' || current_setting('data_directory')"
q -d "$POSTGRES_DB" -c "select 'collation=' || datlocprovider::text || '|' || datcollate from pg_database where datname = current_database()"
q -d "$POSTGRES_DB" -c "select datname from pg_database where datallowconn" | while IFS= read -r d; do
  q -d "$d" -c "select 'ext=' || extname from pg_extension where extname <> 'plpgsql'"
done`

// pgDataFactsOf asks the running database; nil when it cannot answer.
func (s *Server) pgDataFactsOf(ctx context.Context, t *dbTarget, runningImage protocol.PGProbeResult) *pgDataFacts {
	res, err := s.dbExec(ctx, t, []string{"sh", "-c", pgFactsScript}, nil, "", 45*time.Second)
	if err != nil || res.ExitCode != 0 {
		return nil
	}
	f := &pgDataFacts{Musl: runningImage.Musl}
	for _, line := range strings.Split(res.Stdout, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		switch {
		case !ok:
		case k == "datadir":
			f.DataDir = v
		case k == "collation":
			provider, collate, _ := strings.Cut(v, "|")
			if provider == "c" && !codePointLocale(collate) {
				f.LibcLocale = collate
			}
		case k == "ext" && v != "" && !slices.Contains(f.Extensions, v):
			f.Extensions = append(f.Extensions, v)
		}
	}
	sort.Strings(f.Extensions)
	return f
}

// codePointLocale reports whether a libc locale sorts by code point on every libc.
func codePointLocale(l string) bool {
	return l == "C" || l == "POSIX" || strings.EqualFold(l, "C.UTF-8") || strings.EqualFold(l, "C.utf8")
}

// pgProbe asks a node what an image is, and with a volume, what the volume holds.
func (s *Server) pgProbe(ctx context.Context, nodeID uuid.UUID, req protocol.PGProbeRequest) (protocol.PGProbeResult, error) {
	var res protocol.PGProbeResult
	err := s.hub.RequestOK(ctx, nodeID, protocol.RequestPGProbe, req, nil, &res)
	return res, err
}

// errProbeUnsupported marks an agent too old to run the image check.
var errProbeUnsupported = errors.New("the node's agent cannot check images yet")

// checkPostgresImage refuses an image that cannot open the database's data (see above).
// The start command is fitted to the image too: the libraries a custom image loads itself are
// kept, and the declared extensions it ships are loaded.
func (d *deployer) checkPostgresImage(ctx context.Context, dep *Deployment, cfg *model.ServiceConfig, sv Service, env map[string]string, nodeID uuid.UUID) error {
	if sv.Kind != "database" || engineOf(sv.Template) != "postgres" {
		return nil
	}
	vols, err := d.srv.store.ServiceVolumes(ctx, dep.ServiceID, dep.EnvironmentID)
	if err != nil || len(vols) == 0 {
		return err
	}
	v := vols[0]
	probe, err := d.srv.pgProbe(ctx, nodeID, protocol.PGProbeRequest{Image: dep.Image, Volume: v.DockerName(), MountPath: v.MountPath, PGData: env["PGDATA"]})
	if err != nil {
		if strings.Contains(err.Error(), "unknown request kind") {
			d.logf(dep.ID, "build", "warning: %v; upgrade the node to have images checked before they replace a database", errProbeUnsupported)
			return nil
		}
		return fmt.Errorf("check the image: %w", err)
	}
	d.logf(dep.ID, "build", "PostgreSQL %s image; data directory %s", probe.Major, probe.PGData)
	if err := pgImageProblem(imageName(dep.Image), probe, nil); err != nil {
		return err
	}
	var exts []string
	if cfg.Database != nil {
		exts = cfg.Database.Extensions
	}
	if cmd := pgStartCommandWith(cfg.Deploy.StartCommand, dep.Image, exts, &probe); cmd != cfg.Deploy.StartCommand {
		cfg.Deploy.StartCommand = cmd
		dep.Config.Deploy.StartCommand = cmd
		if err := d.srv.store.SetDeploymentConfig(ctx, dep.ID, dep.Config); err != nil {
			return err
		}
	}
	var facts *pgDataFacts
	if active, err := d.srv.store.ActiveDeployment(ctx, dep.ServiceID, dep.EnvironmentID); err == nil && active.NodeID != nil &&
		active.Status == "active" && active.Image != "" && active.Image != dep.Image {
		if running, err := d.srv.pgProbe(ctx, *active.NodeID, protocol.PGProbeRequest{Image: active.Image}); err == nil {
			envRow, _ := d.srv.store.GetEnvironment(ctx, dep.EnvironmentID)
			facts = d.srv.pgDataFactsOf(ctx, &dbTarget{sv: sv, env: envRow, dep: active, engine: "postgres"}, running)
		}
		if facts == nil {
			d.logf(dep.ID, "build", "warning: the running database could not be asked for its collation and extensions; only the major was checked")
		}
	}
	return pgImageProblem(imageName(dep.Image), probe, facts)
}
