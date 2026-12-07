// Package server implements the Servera control plane: API, agent hub, deployer and scheduler.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tayfunerbilen/servera/internal/secretbox"
)

// Config configures the control plane.
type Config struct {
	Version string
	Listen  string // e.g. :8080
	// BaseDomain is the suffix for generated service domains (e.g. servera.localhost or apps.example.com).
	BaseDomain string
	// PanelDomain serves the dashboard through the edge proxy (e.g. servera.localhost).
	PanelDomain   string
	PanelUpstream string // how the edge reaches the server, e.g. servera-server:8080
	DisableTLS    bool
	// TLSMode is acme (Let's Encrypt, default), internal (Caddy's own CA, for installs that
	// are not reachable from the internet) or none.
	TLSMode string
	// DevOrigin allows the Vite dev server origin for cookie-authenticated requests.
	DevOrigin string
	// GitHubToken is a static fallback token for private repositories; the GitHub App
	// (Settings → GitHub) is preferred.
	GitHubToken string
	// PublicURL is how browsers and GitHub reach the dashboard, e.g. https://servera.example.com.
	// Defaults to the panel domain.
	PublicURL string
	// BootstrapNode registers a node with this name and token at startup (single-node installs).
	BootstrapNodeName  string
	BootstrapNodeToken string
	// DataDir holds control-plane files such as source uploads.
	DataDir string
	// TCPProxyDomain is the hostname clients use for TCP proxies on the first node
	// (default: tcp.<base domain>, covered by the wildcard DNS record). TCPProxyPorts is the
	// range public ports are taken from, e.g. 20000-29999.
	TCPProxyDomain string
	TCPProxyPorts  string
	// ControlPlaneDBContainer is the container running the control-plane Postgres, backed
	// up daily by the agent on its node.
	ControlPlaneDBContainer string
}

type Server struct {
	cfg          Config
	log          *slog.Logger
	store        *Store
	hub          *Hub
	deployer     *deployer
	github       *ghClient
	cli          *cliLogins
	monitors     *monitorTracker
	platform     *platformMonitor
	web          http.Handler
	loginLimiter *limiter
}

func New(cfg Config, pool *pgxpool.Pool, box *secretbox.Box, web http.Handler, log *slog.Logger) *Server {
	s := &Server{cfg: cfg, log: log, store: NewStore(pool, box), web: web, loginLimiter: newLimiter(10, time.Minute)}
	s.hub = newHub(s)
	s.deployer = newDeployer(s)
	s.github = newGHClient(s)
	s.cli = &cliLogins{byCode: map[string]*cliLogin{}}
	s.monitors = newMonitorTracker()
	s.platform = newPlatformMonitor()
	if s.cfg.DataDir == "" {
		s.cfg.DataDir = "/var/lib/servera-server"
	}
	return s
}

// Run serves the API and runs background loops until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	if err := s.bootstrapNode(ctx); err != nil {
		return err
	}
	go s.deployer.run(ctx)
	go s.runScheduler(ctx)
	go s.runAutoDeploy(ctx)
	go s.runMonitors(ctx)
	go s.runMetricsSampler(ctx)
	go s.runPlatformMonitor(ctx)
	if s.cfg.ControlPlaneDBContainer != "" {
		go s.runControlPlaneBackups(ctx)
	}
	go func() {
		// Periodic full push: repairs drift and expires drain windows.
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.hub.PushAll(ctx)
			}
		}
	}()

	srv := &http.Server{
		Addr:              s.cfg.Listen,
		Handler:           s.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	s.log.Info("control plane listening", "addr", s.cfg.Listen, "base_domain", s.cfg.BaseDomain)
	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// bootstrapNode makes sure the configured local node exists with the configured token.
func (s *Server) bootstrapNode(ctx context.Context) error {
	if s.cfg.BootstrapNodeName == "" || s.cfg.BootstrapNodeToken == "" {
		return nil
	}
	hash := hashToken(s.cfg.BootstrapNodeToken)
	n, err := s.store.NodeByName(ctx, s.cfg.BootstrapNodeName)
	if errors.Is(err, ErrNotFound) {
		_, err = s.store.CreateNode(ctx, s.cfg.BootstrapNodeName, hash)
		return err
	}
	if err != nil {
		return err
	}
	return s.store.SetNodeToken(ctx, n.ID, hash)
}

// limiter is a small fixed-window rate limiter keyed by client address.
type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, hits: map[string][]time.Time{}}
}

func (l *limiter) allow(key string) bool {
	if i := lastColon(key); i > 0 {
		key = key[:i]
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	recent := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			recent = append(recent, t)
		}
	}
	if len(recent) >= l.max {
		l.hits[key] = recent
		return false
	}
	l.hits[key] = append(recent, now)
	return true
}

func lastColon(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == ':' {
			return i
		}
	}
	return -1
}
