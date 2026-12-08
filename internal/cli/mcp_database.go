package cli

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Database tools run SQL through psql inside the database container (over the same exec
// channel as `servera connect`), so no port has to be exposed and nothing is installed locally.

// psqlCmd reads SQL from stdin and prints CSV; it stops at the first error.
var psqlCmd = []string{"sh", "-c", `PGPASSWORD="$POSTGRES_PASSWORD" exec psql -h 127.0.0.1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -X -q -v ON_ERROR_STOP=1 --csv`}

func runSQL(ctx context.Context, tg *target, sql string) (string, error) {
	if tg.service.Service.Template != "postgres" {
		return "", fmt.Errorf("%s is not a Postgres database (these tools support Postgres)", tg.service.Service.Name)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	out, errOut, code, err := execCapture(ctx, tg, psqlCmd, []byte(sql))
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", fmt.Errorf("psql exited with %d: %s", code, strings.TrimSpace(errOut))
	}
	return out, nil
}

var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_$]{0,62}$`)

// qualifiedIdent quotes schema.name or name; only plain identifiers are accepted.
func qualifiedIdent(s string) (string, error) {
	parts := strings.Split(s, ".")
	if len(parts) > 2 {
		return "", fmt.Errorf("invalid name %q", s)
	}
	for i, p := range parts {
		if !identRe.MatchString(p) {
			return "", fmt.Errorf("invalid name %q: use letters, digits and underscores", s)
		}
		parts[i] = `"` + p + `"`
	}
	return strings.Join(parts, "."), nil
}

func registerDatabaseTools(s *mcp.Server) {
	dbTarget := func(ctx context.Context, in serviceIn) (*target, error) {
		tg, err := resolve(ctx, in.flags(), true)
		if err != nil {
			return nil, err
		}
		if tg.service.Service.Kind != "database" {
			return nil, fmt.Errorf("%s is not a database", tg.service.Service.Name)
		}
		return tg, nil
	}

	tool(s, "reset-database-password", "Generate a new database password, apply it inside the database, update the variables (and literal copies in other variables), then redeploy the database and the services that use it. Runs in the background: follow it with get-database-password-rotation-progress.", func(ctx context.Context, in serviceIn) (any, error) {
		tg, err := dbTarget(ctx, in)
		if err != nil {
			return nil, err
		}
		var out map[string]any
		return out, tg.client.Do(ctx, http.MethodPost, "/services/"+tg.service.Service.ID+"/database/reset-password"+tg.envQ(), nil, &out)
	}, destructive)

	tool(s, "get-database-password-rotation-progress", "Status of the latest password rotation of a database: steps done, variables updated, services redeployed.", func(ctx context.Context, in serviceIn) (any, error) {
		tg, err := dbTarget(ctx, in)
		if err != nil {
			return nil, err
		}
		var out map[string]any
		return out, tg.client.Do(ctx, http.MethodGet, "/services/"+tg.service.Service.ID+"/database/password-rotation"+tg.envQ(), nil, &out)
	}, readOnly)

	tool(s, "get-database-stats", "Postgres health: size, connections vs limit, cache hit ratio, largest tables, long-running queries.", func(ctx context.Context, in serviceIn) (any, error) {
		tg, err := dbTarget(ctx, in)
		if err != nil {
			return nil, err
		}
		return runSQL(ctx, tg, `
SELECT 'database_size' AS metric, pg_size_pretty(pg_database_size(current_database())) AS value
UNION ALL SELECT 'version', current_setting('server_version')
UNION ALL SELECT 'connections', (SELECT count(*) FROM pg_stat_activity)::text || ' / ' || current_setting('max_connections')
UNION ALL SELECT 'cache_hit_ratio', coalesce(round(100.0 * sum(blks_hit) / nullif(sum(blks_hit) + sum(blks_read), 0), 2)::text || '%', 'n/a') FROM pg_stat_database WHERE datname = current_database()
UNION ALL SELECT 'transactions_committed', xact_commit::text FROM pg_stat_database WHERE datname = current_database()
UNION ALL SELECT 'deadlocks', deadlocks::text FROM pg_stat_database WHERE datname = current_database();
SELECT schemaname || '.' || relname AS table, n_live_tup AS rows, n_dead_tup AS dead_rows,
       pg_size_pretty(pg_total_relation_size(relid)) AS total_size, last_autovacuum
FROM pg_stat_user_tables ORDER BY pg_total_relation_size(relid) DESC LIMIT 15;
SELECT pid, state, now() - query_start AS running_for, left(query, 200) AS query
FROM pg_stat_activity WHERE state <> 'idle' AND pid <> pg_backend_pid() AND now() - query_start > interval '5 seconds'
ORDER BY query_start LIMIT 10;
`)
	}, readOnly)

	tool(s, "list-database-indexes", "Indexes of a Postgres database with size and how often each is used.", func(ctx context.Context, in serviceIn) (any, error) {
		tg, err := dbTarget(ctx, in)
		if err != nil {
			return nil, err
		}
		return runSQL(ctx, tg, `
SELECT s.schemaname || '.' || s.relname AS table, s.indexrelname AS index, s.idx_scan AS scans,
       pg_size_pretty(pg_relation_size(s.indexrelid)) AS size, i.indexdef AS definition
FROM pg_stat_user_indexes s JOIN pg_indexes i ON i.schemaname = s.schemaname AND i.indexname = s.indexrelname
ORDER BY s.schemaname, s.relname, s.indexrelname;
`)
	}, readOnly)

	type createIndexIn struct {
		serviceIn
		Table   string   `json:"table" jsonschema:"Table, optionally schema-qualified (public.users)"`
		Columns []string `json:"columns" jsonschema:"Column names, in index order"`
		Name    string   `json:"name,omitempty" jsonschema:"Index name (default: <table>_<columns>_idx)"`
		Unique  bool     `json:"unique,omitempty"`
		Method  string   `json:"method,omitempty" jsonschema:"btree (default), hash, gin, gist, brin"`
	}
	tool(s, "create-database-index", "Create an index without blocking writes (CREATE INDEX CONCURRENTLY).", func(ctx context.Context, in createIndexIn) (any, error) {
		tg, err := dbTarget(ctx, in.serviceIn)
		if err != nil {
			return nil, err
		}
		table, err := qualifiedIdent(in.Table)
		if err != nil {
			return nil, err
		}
		if len(in.Columns) == 0 {
			return nil, errors.New("columns is required")
		}
		cols := make([]string, len(in.Columns))
		for i, c := range in.Columns {
			if cols[i], err = qualifiedIdent(c); err != nil || strings.Contains(c, ".") {
				return nil, fmt.Errorf("invalid column %q", c)
			}
		}
		name := in.Name
		if name == "" {
			base := in.Table[strings.LastIndex(in.Table, ".")+1:]
			name = base + "_" + strings.Join(in.Columns, "_") + "_idx"
			if len(name) > 63 {
				name = name[:63]
			}
		}
		qname, err := qualifiedIdent(name)
		if err != nil || strings.Contains(name, ".") {
			return nil, fmt.Errorf("invalid index name %q", name)
		}
		method := strings.ToLower(firstNonEmpty(in.Method, "btree"))
		switch method {
		case "btree", "hash", "gin", "gist", "brin":
		default:
			return nil, fmt.Errorf("unsupported index method %q", in.Method)
		}
		unique := ""
		if in.Unique {
			unique = "UNIQUE "
		}
		sql := fmt.Sprintf("CREATE %sINDEX CONCURRENTLY %s ON %s USING %s (%s);\n", unique, qname, table, method, strings.Join(cols, ", "))
		if _, err := runSQL(ctx, tg, sql); err != nil {
			return nil, err
		}
		return "created index " + name + ": " + strings.TrimSpace(sql), nil
	})

	type dropIndexIn struct {
		serviceIn
		Index string `json:"index" jsonschema:"Index name, optionally schema-qualified"`
	}
	tool(s, "drop-database-index", "Drop an index without blocking (DROP INDEX CONCURRENTLY).", func(ctx context.Context, in dropIndexIn) (any, error) {
		tg, err := dbTarget(ctx, in.serviceIn)
		if err != nil {
			return nil, err
		}
		name, err := qualifiedIdent(in.Index)
		if err != nil {
			return nil, err
		}
		if _, err := runSQL(ctx, tg, "DROP INDEX CONCURRENTLY "+name+";\n"); err != nil {
			return nil, err
		}
		return "dropped index " + in.Index, nil
	}, destructive)

	tool(s, "list-database-extensions", "Postgres extensions: installed ones with versions, and those available to install.", func(ctx context.Context, in serviceIn) (any, error) {
		tg, err := dbTarget(ctx, in)
		if err != nil {
			return nil, err
		}
		return runSQL(ctx, tg, `SELECT name, default_version, installed_version, left(comment, 100) AS comment FROM pg_available_extensions ORDER BY installed_version IS NULL, name;`)
	}, readOnly)

	type extIn struct {
		serviceIn
		Extension string `json:"extension" jsonschema:"Extension name, e.g. pg_trgm, uuid-ossp, pgcrypto"`
	}
	extName := regexp.MustCompile(`^[a-z0-9_-]{1,63}$`)
	tool(s, "install-database-extension", "Install a Postgres extension (CREATE EXTENSION IF NOT EXISTS).", func(ctx context.Context, in extIn) (any, error) {
		tg, err := dbTarget(ctx, in.serviceIn)
		if err != nil {
			return nil, err
		}
		if !extName.MatchString(in.Extension) {
			return nil, fmt.Errorf("invalid extension name %q", in.Extension)
		}
		if _, err := runSQL(ctx, tg, `CREATE EXTENSION IF NOT EXISTS "`+in.Extension+`";`+"\n"); err != nil {
			return nil, err
		}
		return "installed " + in.Extension, nil
	})

	tool(s, "update-database-extension", "Update an installed Postgres extension to its newest available version.", func(ctx context.Context, in extIn) (any, error) {
		tg, err := dbTarget(ctx, in.serviceIn)
		if err != nil {
			return nil, err
		}
		if !extName.MatchString(in.Extension) {
			return nil, fmt.Errorf("invalid extension name %q", in.Extension)
		}
		if _, err := runSQL(ctx, tg, `ALTER EXTENSION "`+in.Extension+`" UPDATE;`+"\n"); err != nil {
			return nil, err
		}
		return "updated " + in.Extension, nil
	})

	tool(s, "uninstall-database-extension", "Remove a Postgres extension (fails if objects depend on it; nothing is cascaded).", func(ctx context.Context, in extIn) (any, error) {
		tg, err := dbTarget(ctx, in.serviceIn)
		if err != nil {
			return nil, err
		}
		if !extName.MatchString(in.Extension) {
			return nil, fmt.Errorf("invalid extension name %q", in.Extension)
		}
		if _, err := runSQL(ctx, tg, `DROP EXTENSION IF EXISTS "`+in.Extension+`" RESTRICT;`+"\n"); err != nil {
			return nil, err
		}
		return "removed " + in.Extension, nil
	}, destructive)

	tool(s, "audit-database", "Find common Postgres problems: tables without a primary key, unused or duplicate indexes, foreign keys without an index, bloat, idle transactions, connection pressure.", func(ctx context.Context, in serviceIn) (any, error) {
		tg, err := dbTarget(ctx, in)
		if err != nil {
			return nil, err
		}
		return runSQL(ctx, tg, `
SELECT 'table without primary key' AS finding, n.nspname || '.' || c.relname AS object, '' AS detail
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind = 'r' AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg_toast%'
  AND NOT EXISTS (SELECT 1 FROM pg_constraint k WHERE k.conrelid = c.oid AND k.contype = 'p')
UNION ALL
SELECT 'unused index', schemaname || '.' || indexrelname, 'size ' || pg_size_pretty(pg_relation_size(indexrelid))
FROM pg_stat_user_indexes s JOIN pg_index i USING (indexrelid)
WHERE s.idx_scan = 0 AND NOT i.indisunique AND NOT i.indisprimary AND pg_relation_size(indexrelid) > 1024 * 1024
UNION ALL
SELECT 'foreign key without index', conrelid::regclass::text, conname
FROM pg_constraint c WHERE c.contype = 'f' AND NOT EXISTS (
  SELECT 1 FROM pg_index i WHERE i.indrelid = c.conrelid AND (i.indkey::int2[])[0:array_length(c.conkey, 1) - 1] = c.conkey)
UNION ALL
SELECT 'duplicate index', indrelid::regclass::text, string_agg(indexrelid::regclass::text, ', ')
FROM pg_index GROUP BY indrelid, indkey::text, indclass::text, coalesce(indexprs::text, ''), coalesce(indpred::text, '') HAVING count(*) > 1
UNION ALL
SELECT 'many dead rows (vacuum)', schemaname || '.' || relname, n_dead_tup || ' dead / ' || n_live_tup || ' live'
FROM pg_stat_user_tables WHERE n_dead_tup > 10000 AND n_dead_tup > n_live_tup * 0.2
UNION ALL
SELECT 'idle in transaction', pid::text, 'for ' || (now() - state_change)::text
FROM pg_stat_activity WHERE state = 'idle in transaction' AND now() - state_change > interval '1 minute'
UNION ALL
SELECT 'connection pressure', current_database(), count(*) || ' of ' || current_setting('max_connections')
FROM pg_stat_activity HAVING count(*) > 0.8 * current_setting('max_connections')::int;
`)
	}, readOnly)
}

func registerAccountTools(s *mcp.Server) {
	tool(s, "list-workspaces", "Workspaces the signed-in user belongs to, with their role.", func(ctx context.Context, _ empty) (any, error) {
		cl, err := apiClient()
		if err != nil {
			return nil, err
		}
		me, err := whoami(ctx, cl)
		if err != nil {
			return nil, err
		}
		return me.Workspaces, nil
	}, readOnly)

	type domainStatusIn struct {
		serviceIn
		Domain string `json:"domain" jsonschema:"Hostname to check"`
	}
	tool(s, "domain-status", "Check a domain: whether it is attached, the server's verdict (state, detail and the DNS records to create), what DNS returns from here, and whether HTTPS answers with a valid certificate.", func(ctx context.Context, in domainStatusIn) (any, error) {
		return domainStatusCheck(ctx, in.flags(), in.Domain)
	}, readOnly)
}

// domainStatusCheck reports whether domain is attached to the service, what DNS returns and
// whether HTTPS answers with a valid certificate.
func domainStatusCheck(ctx context.Context, t targetFlags, domain string) (map[string]any, error) {
	out := map[string]any{"domain": domain}
	if tg, err := resolve(ctx, t, true); err == nil {
		var ds []map[string]any
		if err := tg.client.Do(ctx, http.MethodGet, "/services/"+tg.service.Service.ID+"/domains"+tg.envQ(), nil, &ds); err == nil {
			out["attached"] = false
			for _, d := range ds {
				if d["hostname"] == domain {
					out["attached"], out["config"] = true, d
					// The server's own verdict, from public resolvers and its own HTTPS check.
					var fresh map[string]any
					if id, ok := d["id"].(string); ok && tg.client.Do(ctx, http.MethodPost, "/domains/"+id+"/check", nil, &fresh) == nil {
						if c, ok := fresh["dns"].(map[string]any); ok {
							out["state"], out["detail"] = c["state"], c["detail"]
						}
						if r, ok := fresh["records"]; ok {
							out["records"] = r
						}
					}
				}
			}
		}
	}
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if addrs, err := net.DefaultResolver.LookupHost(rctx, domain); err != nil {
		out["dns"] = "lookup failed: " + err.Error()
	} else {
		out["dns"] = addrs
	}
	if cname, err := net.DefaultResolver.LookupCNAME(rctx, domain); err == nil && strings.TrimSuffix(cname, ".") != domain {
		out["cname"] = strings.TrimSuffix(cname, ".")
	}
	if strings.HasSuffix(domain, ".localhost") {
		out["https"] = "skipped: .localhost domains are served over plain HTTP in development"
		return out, nil
	}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 10 * time.Second}, "tcp", net.JoinHostPort(domain, "443"), &tls.Config{ServerName: domain})
	if err != nil {
		out["https"] = "not ready: " + err.Error()
		return out, nil
	}
	defer conn.Close()
	cert := conn.ConnectionState().PeerCertificates[0]
	out["https"] = map[string]any{"valid": true, "issuer": cert.Issuer.CommonName, "expires": cert.NotAfter, "names": cert.DNSNames}
	return out, nil
}
