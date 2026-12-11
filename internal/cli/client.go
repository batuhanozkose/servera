// Package cli implements the servera command-line tool and its MCP server. Both talk to
// the public API with an API token, exactly like the dashboard.
package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ---- configuration ------------------------------------------------------------------------

// Link binds a directory to a project environment (and optionally a service).
type Link struct {
	ProjectID       string `json:"projectId"`
	ProjectName     string `json:"projectName"`
	EnvironmentID   string `json:"environmentId"`
	EnvironmentName string `json:"environmentName"`
	ServiceID       string `json:"serviceId,omitempty"`
	ServiceName     string `json:"serviceName,omitempty"`
}

type Config struct {
	URL   string          `json:"url"`
	Token string          `json:"token"`
	Links map[string]Link `json:"links,omitempty"` // absolute directory → link
}

func configPath() string {
	if p := os.Getenv("SERVERA_CONFIG"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(dir, "servera", "config.json")
}

// LoadConfig reads the config file; SERVERA_URL and SERVERA_TOKEN override it (CI).
func LoadConfig() (*Config, error) {
	c := &Config{Links: map[string]Link{}}
	raw, err := os.ReadFile(configPath())
	if err == nil {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, fmt.Errorf("read %s: %w", configPath(), err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if c.Links == nil {
		c.Links = map[string]Link{}
	}
	if v := os.Getenv("SERVERA_URL"); v != "" {
		c.URL = v
	}
	if v := os.Getenv("SERVERA_TOKEN"); v != "" {
		c.Token = v
	}
	c.URL = strings.TrimSuffix(c.URL, "/")
	return c, nil
}

// Save writes the config with owner-only permissions (it holds the API token).
func (c *Config) Save() error {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	raw, _ := json.MarshalIndent(c, "", "  ")
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// LinkFor returns the link of dir or its nearest linked parent.
func (c *Config) LinkFor(dir string) (Link, string, bool) {
	dir, _ = filepath.Abs(dir)
	for {
		if l, ok := c.Links[dir]; ok {
			return l, dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return Link{}, "", false
		}
		dir = parent
	}
}

// ---- API client ---------------------------------------------------------------------------

type Client struct {
	URL   string
	Token string
	HTTP  *http.Client
}

type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return e.Message }

func NewClient(c *Config) (*Client, error) {
	if c.URL == "" || c.Token == "" {
		return nil, errors.New("not logged in: run `servera login`")
	}
	return &Client{URL: c.URL, Token: c.Token, HTTP: &http.Client{Timeout: 0}}, nil
}

func (c *Client) req(ctx context.Context, method, path string, body io.Reader, contentType string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.URL+"/api/v1"+path, body)
	if err != nil {
		return nil, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("User-Agent", "servera-cli")
	return c.HTTP.Do(req)
}

// Do sends a JSON request and decodes a JSON response into out (if not nil).
func (c *Client) Do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	ct := ""
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body, ct = bytes.NewReader(raw), "application/json"
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	resp, err := c.req(ctx, method, path, body, ct)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		if resp.StatusCode == http.StatusUnauthorized {
			e.Error += " (run `servera login`)"
		}
		return &APIError{Status: resp.StatusCode, Message: e.Error}
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// Stream reads server-sent events from path and calls fn for each event until the stream
// ends, fn returns false, or ctx is done.
func (c *Client) Stream(ctx context.Context, path string, fn func(event string, data []byte) bool) error {
	resp, err := c.req(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		return &APIError{Status: resp.StatusCode, Message: firstNonEmpty(e.Error, resp.Status)}
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 16<<20)
	event, data := "", []byte(nil)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if event != "" && !fn(event, data) {
				return nil
			}
			event, data = "", nil
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = append(data, strings.TrimPrefix(line, "data: ")...)
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	return sc.Err()
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func q(params ...string) string {
	v := url.Values{}
	for i := 0; i+1 < len(params); i += 2 {
		if params[i+1] != "" {
			v.Set(params[i], params[i+1])
		}
	}
	if len(v) == 0 {
		return ""
	}
	return "?" + v.Encode()
}

// ---- API types (subset of the server's JSON) ------------------------------------------------

type Project struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Services    int    `json:"services"`
}

type Environment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Preview is the pull request a preview environment runs (ADR 0041).
	Preview *struct {
		Repo   string `json:"repo"`
		Number int    `json:"number"`
		Title  string `json:"title"`
		URL    string `json:"url"`
	} `json:"preview,omitempty"`
}

type Service struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Kind     string `json:"kind"`
	Template string `json:"template"`
}

type Deployment struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	StatusDetail string `json:"statusDetail"`
	Trigger      string `json:"trigger"`
	NodeID       string `json:"nodeId"`
	Image        string `json:"image"`
	CreatedAt    string `json:"createdAt"`
	Source       struct {
		Repo    string `json:"repo"`
		Branch  string `json:"branch"`
		Commit  string `json:"commit"`
		Message string `json:"message"`
		Image   string `json:"image"`
		Upload  string `json:"upload"`
	} `json:"source"`
}

type Domain struct {
	Hostname string `json:"hostname"`
	Kind     string `json:"kind"`
}

type CanvasService struct {
	Service    Service     `json:"service"`
	Deployment *Deployment `json:"deployment"`
	Domains    []Domain    `json:"domains"`
	CPU        float64     `json:"cpuPercent"`
	MemoryMB   float64     `json:"memoryMB"`
	Replicas   []struct {
		Name     string `json:"name"`
		State    string `json:"state"`
		Restarts int    `json:"restarts"`
	} `json:"replicas"`
}

type LogLine struct {
	TS     time.Time `json:"ts"`
	Stream string    `json:"stream"`
	Line   string    `json:"line"`
	Source string    `json:"source,omitempty"`
}

func (c *Client) Projects(ctx context.Context) ([]Project, error) {
	var out []Project
	return out, c.Do(ctx, http.MethodGet, "/projects", nil, &out)
}

func (c *Client) Environments(ctx context.Context, projectID string) ([]Environment, error) {
	var out struct {
		Environments []Environment `json:"environments"`
	}
	return out.Environments, c.Do(ctx, http.MethodGet, "/projects/"+projectID, nil, &out)
}

func (c *Client) Canvas(ctx context.Context, projectID, envID string) ([]CanvasService, error) {
	var out struct {
		Services []CanvasService `json:"services"`
	}
	return out.Services, c.Do(ctx, http.MethodGet, "/projects/"+projectID+"/canvas"+q("environment", envID), nil, &out)
}

// ResolveProject finds a project by id or name (case-insensitive).
func (c *Client) ResolveProject(ctx context.Context, ref string) (Project, error) {
	ps, err := c.Projects(ctx)
	if err != nil {
		return Project{}, err
	}
	for _, p := range ps {
		if p.ID == ref || strings.EqualFold(p.Name, ref) {
			return p, nil
		}
	}
	return Project{}, fmt.Errorf("project %q not found", ref)
}

// ResolveEnvironment finds an environment by id or name; empty ref means production (or the first).
func (c *Client) ResolveEnvironment(ctx context.Context, projectID, ref string) (Environment, error) {
	envs, err := c.Environments(ctx, projectID)
	if err != nil {
		return Environment{}, err
	}
	if len(envs) == 0 {
		return Environment{}, errors.New("the project has no environments")
	}
	if ref == "" {
		for _, e := range envs {
			if e.Name == "production" {
				return e, nil
			}
		}
		return envs[0], nil
	}
	for _, e := range envs {
		if e.ID == ref || strings.EqualFold(e.Name, ref) {
			return e, nil
		}
	}
	return Environment{}, fmt.Errorf("environment %q not found", ref)
}

// ResolveService finds a service by id, name or slug in a project environment.
func (c *Client) ResolveService(ctx context.Context, projectID, envID, ref string) (CanvasService, error) {
	svcs, err := c.Canvas(ctx, projectID, envID)
	if err != nil {
		return CanvasService{}, err
	}
	for _, s := range svcs {
		if s.Service.ID == ref || strings.EqualFold(s.Service.Name, ref) || strings.EqualFold(s.Service.Slug, ref) {
			return s, nil
		}
	}
	names := make([]string, 0, len(svcs))
	for _, s := range svcs {
		names = append(names, s.Service.Name)
	}
	return CanvasService{}, fmt.Errorf("service %q not found (services: %s)", ref, strings.Join(names, ", "))
}
