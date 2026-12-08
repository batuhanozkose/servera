package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// Copying database data during a Railway import. Railway databases are private unless they
// have a TCP proxy. With the user's consent (copyData), the importer adds one through Railway's
// API, streams the database into Servera over TLS, and removes the proxy again, whatever
// happens. The token lives in memory for the duration of the copy only.

// startImportDataCopy starts the copy of every imported Postgres, MongoDB and Redis service and returns
// their names.
func (s *Server) startImportDataCopy(token string, plan *ImportPlan, res *ImportResult) []string {
	svcs, err := s.store.ListServices(context.Background(), res.Project.ID)
	if err != nil {
		return nil
	}
	byName := map[string]Service{}
	for _, sv := range svcs {
		byName[sv.Name] = sv
	}
	var names []string
	for ei, ep := range plan.Environments {
		if ei >= len(res.Environments) {
			break
		}
		env := res.Environments[ei]
		for _, sp := range ep.Services {
			engine := engineOf(sp.Template)
			sv, ok := byName[sp.Name]
			if !ok || sp.Kind != "database" || (engine != "postgres" && engine != "mongo" && engine != "redis") {
				continue
			}
			if len(plan.Environments) > 1 {
				names = append(names, sv.Name+" ("+env.Name+")")
			} else {
				names = append(names, sv.Name)
			}
			go func(rwEnvID string, sp ImportServicePlan, sv Service, envID uuid.UUID, engine string) {
				ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
				defer cancel()
				c := &railwayClient{token: token, http: &http.Client{Timeout: 60 * time.Second}}
				if err := s.copyFromRailway(ctx, c, rwEnvID, sp.RailwayID, sv, envID, engine); err != nil {
					s.importLog(ctx, sv, envID, "✖ Copying data from Railway failed: %v", err)
					s.log.Warn("import: data copy failed", "service", sv.Name, "err", err)
				}
			}(ep.RailwayID, sp, sv, env.ID, engine)
		}
	}
	return names
}

func (s *Server) copyFromRailway(ctx context.Context, c *railwayClient, rwEnvID, rwServiceID string, sv Service, envID uuid.UUID, engine string) error {
	port := map[string]int{"postgres": 5432, "mongo": 27017, "redis": 6379}[engine]
	s.importLog(ctx, sv, envID, "Waiting for %s to run before copying its data from Railway", sv.Name)
	dep, err := s.waitActive(ctx, sv.ID, envID, 15*time.Minute)
	if err != nil {
		return err
	}

	// A proxy that already exists stays; one Servera opens is closed again.
	host, proxyPort, existed, err := c.tcpProxy(ctx, rwEnvID, rwServiceID, port)
	if err != nil {
		return err
	}
	if !existed {
		s.importLog(ctx, sv, envID, "Opening a temporary TCP proxy on Railway")
		if err := c.setTCPProxy(ctx, rwEnvID, rwServiceID, port, true); err != nil {
			return fmt.Errorf("open a TCP proxy on Railway: %w", err)
		}
		defer func() {
			// Removed even when the copy failed or the context ended.
			cctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if err := c.setTCPProxy(cctx, rwEnvID, rwServiceID, port, false); err != nil {
				s.importLog(cctx, sv, envID, "✖ Could not remove the temporary TCP proxy on Railway: %v. Remove it in Railway → %s → Settings → Networking.", err, sv.Name)
				return
			}
			s.importLog(cctx, sv, envID, "Removed the temporary TCP proxy on Railway")
		}()
		if host, proxyPort, err = c.waitTCPProxy(ctx, rwEnvID, rwServiceID, port); err != nil {
			return err
		}
	}

	denv, err := s.store.DeploymentEnv(ctx, dep.ID)
	if err != nil {
		return err
	}
	source := sourceURL(engine, denv, host, proxyPort)
	if source == "" {
		return errors.New("the database's user and password variables are missing")
	}
	if engine == "redis" {
		// Railway's Redis proxy speaks plain TCP, as its own REDIS_PUBLIC_URL does.
		s.importLog(ctx, sv, envID, "Copying data from Railway (by replication, through the proxy)")
	} else {
		s.importLog(ctx, sv, envID, "Copying data from Railway (encrypted connection)")
	}
	start := time.Now()
	if err := s.copyDatabase(ctx, sv, envID, source); err != nil {
		return err
	}
	s.importLog(ctx, sv, envID, "✔ Data copied from Railway in %s", time.Since(start).Round(time.Second))
	if names := s.redeployReferencing(ctx, sv, envID, "data-import"); len(names) > 0 {
		s.importLog(ctx, sv, envID, "Restarting the services that use it: %v", names)
	}
	return nil
}

// sourceURL is the connection URL of the Railway database through its proxy. The importer
// gives the Servera database Railway's user, password and database name, so the target's
// environment has them.
func sourceURL(engine string, env map[string]string, host string, port int) string {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	switch engine {
	case "postgres":
		user, pass, db := env["POSTGRES_USER"], env["POSTGRES_PASSWORD"], env["POSTGRES_DB"]
		if user == "" || pass == "" {
			return ""
		}
		if db == "" {
			db = "postgres"
		}
		return (&url.URL{Scheme: "postgresql", User: url.UserPassword(user, pass), Host: addr, Path: "/" + db, RawQuery: "sslmode=require"}).String()
	case "redis":
		pass := env["REDIS_PASSWORD"]
		if pass == "" {
			return ""
		}
		user := env["REDISUSER"]
		if user == "" {
			user = "default"
		}
		return (&url.URL{Scheme: "redis", User: url.UserPassword(user, pass), Host: addr}).String()
	case "mongo":
		user, pass := env["MONGO_INITDB_ROOT_USERNAME"], env["MONGO_INITDB_ROOT_PASSWORD"]
		if user == "" || pass == "" {
			return ""
		}
		return (&url.URL{Scheme: "mongodb", User: url.UserPassword(user, pass), Host: addr, Path: "/", RawQuery: "authSource=admin"}).String()
	}
	return ""
}

// waitActive waits until the service has an active deployment on a node.
func (s *Server) waitActive(ctx context.Context, serviceID, envID uuid.UUID, limit time.Duration) (Deployment, error) {
	deadline := time.Now().Add(limit)
	for {
		if dep, err := s.store.ActiveDeployment(ctx, serviceID, envID); err == nil && dep.NodeID != nil {
			return dep, nil
		}
		if time.Now().After(deadline) {
			return Deployment{}, errors.New("the database did not start in time")
		}
		select {
		case <-ctx.Done():
			return Deployment{}, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

// copyDatabase replaces a database's contents with a dump of sourceURL, after a safety backup.
func (s *Server) copyDatabase(ctx context.Context, sv Service, envID uuid.UUID, sourceURL string) error {
	engine := engineOf(sv.Template)
	dep, err := s.store.ActiveDeployment(ctx, sv.ID, envID)
	if err != nil || dep.NodeID == nil {
		return errors.New("the database is not running")
	}
	if _, err := s.runBackup(ctx, sv.ID, envID, "pre-restore"); err != nil {
		return fmt.Errorf("safety backup failed, nothing was copied: %w", err)
	}
	denv, err := s.store.DeploymentEnv(ctx, dep.ID)
	if err != nil {
		return err
	}
	return s.hub.RequestOK(ctx, *dep.NodeID, protocol.RequestImportDB, protocol.ImportDBRequest{
		Engine: engine, Container: workloadName(sv.Slug, dep.ID, 0), Env: denv, SourceURL: sourceURL,
	}, nil, nil)
}

// importLog writes a progress line into the service's latest deployment log.
func (s *Server) importLog(ctx context.Context, sv Service, envID uuid.UUID, format string, args ...any) {
	deps, err := s.store.ListDeployments(ctx, sv.ID, envID, 1)
	if err != nil || len(deps) == 0 {
		return
	}
	_ = s.store.AppendLogs(context.Background(), deps[0].ID, "deploy", []LogLine{{TS: time.Now(), Stream: "deploy", Line: fmt.Sprintf(format, args...)}})
}

// ---- Railway TCP proxies ---------------------------------------------------------------------

// tcpProxy returns the service's TCP proxy to port, if there is one.
func (c *railwayClient) tcpProxy(ctx context.Context, envID, serviceID string, port int) (string, int, bool, error) {
	var out struct {
		TCPProxies []struct {
			ApplicationPort int     `json:"applicationPort"`
			Domain          string  `json:"domain"`
			ProxyPort       int     `json:"proxyPort"`
			DeletedAt       *string `json:"deletedAt"`
		} `json:"tcpProxies"`
	}
	if err := c.query(ctx, `query($e:String!,$s:String!){ tcpProxies(environmentId:$e, serviceId:$s){ applicationPort domain proxyPort deletedAt } }`,
		map[string]any{"e": envID, "s": serviceID}, &out); err != nil {
		return "", 0, false, err
	}
	for _, p := range out.TCPProxies {
		if p.ApplicationPort == port && p.DeletedAt == nil && p.Domain != "" && p.ProxyPort > 0 {
			return p.Domain, p.ProxyPort, true, nil
		}
	}
	return "", 0, false, nil
}

// setTCPProxy adds or removes the service's TCP proxy to port, without redeploying anything.
func (c *railwayClient) setTCPProxy(ctx context.Context, envID, serviceID string, port int, on bool) error {
	var value any // null removes the proxy
	msg := "Servera: remove the temporary TCP proxy used to copy data"
	if on {
		value = map[string]any{}
		msg = "Servera: temporary TCP proxy to copy data (removed when done)"
	}
	patch := map[string]any{"services": map[string]any{serviceID: map[string]any{
		"networking": map[string]any{"tcpProxies": map[string]any{strconv.Itoa(port): value}},
	}}}
	var out map[string]any
	return c.query(ctx, `mutation($e:String!,$p:EnvironmentConfig!,$m:String){ environmentPatchCommit(environmentId:$e, patch:$p, commitMessage:$m, skipDeploys:true) }`,
		map[string]any{"e": envID, "p": patch, "m": msg}, &out)
}

// waitTCPProxy waits until the new proxy has an address and accepts connections.
func (c *railwayClient) waitTCPProxy(ctx context.Context, envID, serviceID string, port int) (string, int, error) {
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		host, p, ok, err := c.tcpProxy(ctx, envID, serviceID, port)
		if err != nil {
			return "", 0, err
		}
		if ok {
			if conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(p)), 5*time.Second); err == nil {
				conn.Close()
				return host, p, nil
			}
		}
		select {
		case <-ctx.Done():
			return "", 0, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
	return "", 0, errors.New("the TCP proxy on Railway did not become reachable within 5 minutes")
}
