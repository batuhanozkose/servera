package server

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/tayfunerbilen/servera/internal/ids"
	"github.com/tayfunerbilen/servera/internal/protocol"
)

// ---- TCP proxies ----------------------------------------------------------------------------
//
// A TCP proxy publishes one port of a service on a public port of the node that runs it
// (Railway's "TCP proxy"). The agent runs a small proxy container on the environment's
// network that listens on the public port and dials the service by its private name, so it
// follows replicas and redeploys without being reconfigured.

type TCPProxy struct {
	ID              uuid.UUID `json:"id"`
	ServiceID       uuid.UUID `json:"serviceId"`
	EnvironmentID   uuid.UUID `json:"environmentId"`
	ApplicationPort int       `json:"applicationPort"`
	PublicPort      int       `json:"publicPort"`
	CreatedAt       time.Time `json:"createdAt"`
	// Domain is filled in by the API: the hostname clients connect to.
	Domain string `json:"domain"`
}

const tcpProxyCols = `id,service_id,environment_id,application_port,public_port,created_at`

func scanTCPProxy(r pgx.Row) (TCPProxy, error) {
	var p TCPProxy
	err := r.Scan(&p.ID, &p.ServiceID, &p.EnvironmentID, &p.ApplicationPort, &p.PublicPort, &p.CreatedAt)
	return p, mapErr(err)
}

func (s *Store) EnvironmentTCPProxies(ctx context.Context, envID uuid.UUID) ([]TCPProxy, error) {
	rows, err := s.db.Query(ctx, `SELECT `+tcpProxyCols+` FROM tcp_proxies WHERE environment_id=$1 ORDER BY created_at`, envID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TCPProxy, error) { return scanTCPProxy(r) })
}

func (s *Store) AllTCPProxies(ctx context.Context) ([]TCPProxy, error) {
	rows, err := s.db.Query(ctx, `SELECT `+tcpProxyCols+` FROM tcp_proxies ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TCPProxy, error) { return scanTCPProxy(r) })
}

func (s *Store) GetTCPProxy(ctx context.Context, id uuid.UUID) (TCPProxy, error) {
	return scanTCPProxy(s.db.QueryRow(ctx, `SELECT `+tcpProxyCols+` FROM tcp_proxies WHERE id=$1`, id))
}

// CreateTCPProxy picks a free public port in [lo, hi] and stores the proxy.
func (s *Store) CreateTCPProxy(ctx context.Context, serviceID, envID uuid.UUID, appPort, lo, hi int) (TCPProxy, error) {
	for attempt := 0; attempt < 50; attempt++ {
		port := lo + rand.IntN(hi-lo+1)
		p, err := scanTCPProxy(s.db.QueryRow(ctx, `INSERT INTO tcp_proxies (id,service_id,environment_id,application_port,public_port)
			VALUES ($1,$2,$3,$4,$5) ON CONFLICT (public_port) DO NOTHING RETURNING `+tcpProxyCols, ids.New(), serviceID, envID, appPort, port))
		if errors.Is(err, ErrNotFound) {
			continue // port taken, try another
		}
		return p, err
	}
	return TCPProxy{}, errors.New("no free public port left in the TCP proxy range")
}

func (s *Store) DeleteTCPProxy(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.Exec(ctx, `DELETE FROM tcp_proxies WHERE id=$1`, id)
	return err
}

// tcpProxyRange parses the configured public port range.
func (s *Server) tcpProxyRange() (int, int) {
	lo, hi := 20000, 29999
	if a, b, ok := strings.Cut(s.cfg.TCPProxyPorts, "-"); ok {
		x, err1 := strconv.Atoi(strings.TrimSpace(a))
		y, err2 := strconv.Atoi(strings.TrimSpace(b))
		if err1 == nil && err2 == nil && x >= 1024 && y <= 65535 && x <= y {
			lo, hi = x, y
		}
	}
	return lo, hi
}

// tcpProxyHost is the hostname clients use for a service's TCP proxies: the configured
// proxy domain on the control-plane node, otherwise the public address of the node that
// runs the service.
func (s *Server) tcpProxyHost(ctx context.Context, serviceID, envID uuid.UUID) string {
	def := s.cfg.TCPProxyDomain
	if def == "" {
		def = "tcp." + s.cfg.BaseDomain
	}
	inst, err := s.store.GetInstance(ctx, serviceID, envID)
	if err != nil || inst.NodeID == nil || s.isControlPlaneNode(ctx, *inst.NodeID) {
		return def
	}
	n, err := s.store.GetNode(ctx, *inst.NodeID)
	if err != nil || n.MeshEndpoint == "" {
		return def
	}
	if host, _, err := net.SplitHostPort(n.MeshEndpoint); err == nil {
		return host
	}
	return def
}

// publicURLVariable is the connection-string variable a database template gets while it
// has a TCP proxy, named as in Railway's templates.
func publicURLVariable(template, slug string) (string, string) {
	ref := func(k string) string { return "${{" + slug + "." + k + "}}" }
	hostPort := ref("SERVERA_TCP_PROXY_DOMAIN") + ":" + ref("SERVERA_TCP_PROXY_PORT")
	switch engineOf(template) {
	case "postgres":
		return "DATABASE_PUBLIC_URL", "postgresql://" + ref("POSTGRES_USER") + ":" + ref("POSTGRES_PASSWORD") + "@" + hostPort + "/" + ref("POSTGRES_DB")
	case "mysql":
		return "MYSQL_PUBLIC_URL", "mysql://root:" + ref("MYSQL_ROOT_PASSWORD") + "@" + hostPort + "/" + ref("MYSQL_DATABASE")
	case "redis":
		return "REDIS_PUBLIC_URL", "redis://default:" + ref("REDIS_PASSWORD") + "@" + hostPort
	case "mongo":
		return "MONGO_PUBLIC_URL", "mongodb://" + ref("MONGO_INITDB_ROOT_USERNAME") + ":" + ref("MONGO_INITDB_ROOT_PASSWORD") + "@" + hostPort
	}
	return "", ""
}

// tcpProxyName is the proxy container's name on the node.
func tcpProxyName(slug string, p TCPProxy) string {
	return fmt.Sprintf("srv-tcp-%s-%d", strings.Trim(slug, "-"), p.PublicPort)
}

// planTCPProxies returns the public proxies for deployments that run on this node. Only
// the node running a service's containers publishes its ports.
func (s *Server) planTCPProxies(ctx context.Context, plan []planDeployment, nodeID uuid.UUID) ([]protocol.Proxy, error) {
	all, err := s.store.AllTCPProxies(ctx)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	byTarget := map[string][]TCPProxy{}
	for _, p := range all {
		k := p.ServiceID.String() + "/" + p.EnvironmentID.String()
		byTarget[k] = append(byTarget[k], p)
	}
	seen := map[string]bool{}
	var out []protocol.Proxy
	for _, d := range plan {
		if *d.NodeID != nodeID || (d.Status != "active" && d.Status != "crashed") {
			continue
		}
		for _, p := range byTarget[d.ServiceID.String()+"/"+d.EnvironmentID.String()] {
			name := tcpProxyName(d.service.Slug, p)
			if seen[name] {
				continue // old and new deployment during a rollout
			}
			seen[name] = true
			out = append(out, protocol.Proxy{
				Name:        name,
				Network:     networkName(d.EnvironmentID),
				Port:        p.PublicPort,
				PublishPort: p.PublicPort,
				Target:      d.service.Slug + ":" + strconv.Itoa(p.ApplicationPort),
			})
		}
	}
	return out, nil
}

// ---- API ------------------------------------------------------------------------------------

func (s *Server) listTCPProxies(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, "viewer", true)
	if err != nil {
		s.fail(w, err)
		return
	}
	all, err := s.store.EnvironmentTCPProxies(r.Context(), env.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	host := s.tcpProxyHost(r.Context(), sv.ID, env.ID)
	out := []TCPProxy{}
	for _, p := range all {
		if p.ServiceID == sv.ID {
			p.Domain = host
			out = append(out, p)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createTCPProxy(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, "member", true)
	if err != nil {
		s.fail(w, err)
		return
	}
	var in struct {
		ApplicationPort int `json:"applicationPort"`
	}
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if in.ApplicationPort == 0 {
		if t, ok := templateByKey(sv.Template); ok {
			in.ApplicationPort = t.Port
		}
	}
	if in.ApplicationPort < 1 || in.ApplicationPort > 65535 {
		writeError(w, http.StatusUnprocessableEntity, "applicationPort must be between 1 and 65535")
		return
	}
	lo, hi := s.tcpProxyRange()
	p, err := s.store.CreateTCPProxy(r.Context(), sv.ID, env.ID, in.ApplicationPort, lo, hi)
	if err != nil {
		if strings.Contains(err.Error(), "tcp_proxies_target_key") {
			writeError(w, http.StatusConflict, "this port already has a TCP proxy")
			return
		}
		s.fail(w, err)
		return
	}
	// Databases get a public connection string, as in Railway's templates.
	if key, val := publicURLVariable(sv.Template, sv.Slug); key != "" {
		existing, _ := s.store.ListVariables(r.Context(), env.ID, &sv.ID, false)
		has := false
		for _, v := range existing {
			has = has || v.Key == key
		}
		if !has {
			if err := s.store.UpsertVariables(r.Context(), sv.ProjectID, env.ID, &sv.ID, map[string]string{key: val}, nil); err != nil {
				s.fail(w, err)
				return
			}
		}
	}
	p.Domain = s.tcpProxyHost(r.Context(), sv.ID, env.ID)
	s.audit(r, &sv.ProjectID, "tcp_proxy.create", "tcp_proxy", &p.ID, map[string]int{"applicationPort": p.ApplicationPort, "publicPort": p.PublicPort})
	s.hub.PushAll(r.Context())
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) deleteTCPProxy(w http.ResponseWriter, r *http.Request) {
	id, err := uuidParam(r, "proxyID")
	if err != nil {
		s.fail(w, err)
		return
	}
	p, err := s.store.GetTCPProxy(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	sv, err := s.store.GetService(r.Context(), p.ServiceID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.authorizeProject(r, sv.ProjectID, "member"); err != nil {
		s.fail(w, err)
		return
	}
	if err := s.store.DeleteTCPProxy(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	// Drop the public connection string we added, unless the user changed it.
	if key, val := publicURLVariable(sv.Template, sv.Slug); key != "" {
		existing, _ := s.store.ListVariables(r.Context(), p.EnvironmentID, &sv.ID, false)
		for _, v := range existing {
			if v.Key == key && v.Value == val {
				_ = s.store.UpsertVariables(r.Context(), sv.ProjectID, p.EnvironmentID, &sv.ID, nil, []string{key})
			}
		}
	}
	s.audit(r, &sv.ProjectID, "tcp_proxy.delete", "tcp_proxy", &p.ID, map[string]int{"publicPort": p.PublicPort})
	s.hub.PushAll(r.Context())
	w.WriteHeader(http.StatusNoContent)
}
