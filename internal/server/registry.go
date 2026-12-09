package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/distribution/reference"
)

// registryClient asks container registries what a tag names now (ADR 0029): one HEAD of the
// manifest, anonymous, through the standard token flow, which counts against no pull limit. It runs
// on the control plane with the outbound guard, as the host comes from a person's image name and the
// token address from the registry's answer.
type registryClient struct {
	http *http.Client

	mu     sync.Mutex
	tokens map[string]registryToken // by realm, service and scope
}

type registryToken struct {
	value   string
	expires time.Time
}

func newRegistryClient(h *http.Client) *registryClient {
	return &registryClient{http: h, tokens: map[string]registryToken{}}
}

const manifestAccept = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, " +
	"application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"

// registryRepo is where a reference's manifests and blobs are.
type registryRepo struct {
	host, path, tag string
}

func parseRegistryRef(ref string) (registryRepo, error) {
	named, err := reference.ParseNormalizedNamed(imageName(ref))
	if err != nil {
		return registryRepo{}, err
	}
	named = reference.TagNameOnly(named)
	r := registryRepo{host: reference.Domain(named), path: reference.Path(named)}
	if t, ok := named.(reference.Tagged); ok {
		r.tag = t.Tag()
	}
	if r.host == "docker.io" {
		r.host = "registry-1.docker.io"
	}
	return r, nil
}

// Digest is the digest the tag of ref names now.
func (c *registryClient) Digest(ctx context.Context, ref string) (string, error) {
	repo, err := parseRegistryRef(ref)
	if err != nil {
		return "", err
	}
	resp, err := c.do(ctx, http.MethodHead, repo, "/manifests/"+repo.tag, manifestAccept)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if d := resp.Header.Get("Docker-Content-Digest"); strings.HasPrefix(d, "sha256:") {
		return d, nil
	}
	// A registry that does not say the digest on HEAD: the manifest's own hash is its digest.
	resp, err = c.do(ctx, http.MethodGet, repo, "/manifests/"+repo.tag, manifestAccept)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// versionEnv are the variables official images say their release in.
var versionEnv = []string{"PG_VERSION", "MYSQL_VERSION", "MARIADB_VERSION", "VALKEY_VERSION", "REDIS_VERSION", "MONGO_VERSION"}

// debianVersionRe reads at most major.minor.patch: "9.7.4.1-1.el9" is MySQL 9.7.4, as the server says.
var debianVersionRe = regexp.MustCompile(`^(?:\d+:)?(\d+(?:\.\d+){0,2})`)

// Version is the release an image of ref at digest says it is, from its configuration: an
// official image's version variable, else the OCI version label; "" when it says none.
func (c *registryClient) Version(ctx context.Context, ref, digest string) (string, error) {
	repo, err := parseRegistryRef(ref)
	if err != nil {
		return "", err
	}
	var m struct {
		Manifests []struct {
			Digest   string `json:"digest"`
			Platform struct {
				OS           string `json:"os"`
				Architecture string `json:"architecture"`
			} `json:"platform"`
		} `json:"manifests"`
		Config struct {
			Digest string `json:"digest"`
		} `json:"config"`
	}
	if err := c.getJSON(ctx, repo, "/manifests/"+digest, manifestAccept, &m); err != nil {
		return "", err
	}
	if len(m.Manifests) > 0 { // an index: one image per platform, all of one release
		pick := ""
		for _, arch := range []string{"amd64", "arm64"} {
			for _, x := range m.Manifests {
				if x.Platform.OS == "linux" && x.Platform.Architecture == arch {
					pick = x.Digest
					break
				}
			}
			if pick != "" {
				break
			}
		}
		if pick == "" {
			return "", nil
		}
		if err := c.getJSON(ctx, repo, "/manifests/"+pick, manifestAccept, &m); err != nil {
			return "", err
		}
	}
	if m.Config.Digest == "" {
		return "", nil
	}
	var cfg struct {
		Config struct {
			Env    []string          `json:"Env"`
			Labels map[string]string `json:"Labels"`
		} `json:"config"`
	}
	if err := c.getJSON(ctx, repo, "/blobs/"+m.Config.Digest, "*/*", &cfg); err != nil {
		return "", err
	}
	for _, key := range versionEnv {
		for _, kv := range cfg.Config.Env {
			if v, ok := strings.CutPrefix(kv, key+"="); ok {
				// "18.1-1.pgdg13+1" and "1:11.8.5+maria~ubu2404" are 18.1 and 11.8.5.
				if m := debianVersionRe.FindStringSubmatch(v); m != nil {
					return m[1], nil
				}
				return v, nil
			}
		}
	}
	return cfg.Config.Labels["org.opencontainers.image.version"], nil
}

func (c *registryClient) getJSON(ctx context.Context, repo registryRepo, path, accept string, v any) error {
	resp, err := c.do(ctx, http.MethodGet, repo, path, accept)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(v)
}

// do sends a request to the registry, with a token when the registry asks for one.
func (c *registryClient) do(ctx context.Context, method string, repo registryRepo, path, accept string) (*http.Response, error) {
	u := "https://" + repo.host + "/v2/" + repo.path + path
	key := ""
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", accept)
		if key != "" {
			c.mu.Lock()
			if t, ok := c.tokens[key]; ok {
				req.Header.Set("Authorization", "Bearer "+t.value)
			}
			c.mu.Unlock()
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			challenge := resp.Header.Get("WWW-Authenticate")
			resp.Body.Close()
			if key, err = c.token(ctx, challenge, repo); err != nil {
				return nil, err
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("%s answered %s for %s:%s", repo.host, resp.Status, repo.path, repo.tag)
		}
		return resp, nil
	}
	return nil, errors.New("the registry refused the token it gave")
}

var challengeRe = regexp.MustCompile(`(\w+)="([^"]*)"`)

// token gets an anonymous pull token for the challenge of a 401, and returns its cache key.
func (c *registryClient) token(ctx context.Context, challenge string, repo registryRepo) (string, error) {
	scheme, params, _ := strings.Cut(challenge, " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return "", fmt.Errorf("%s needs credentials, which Servera does not send", repo.host)
	}
	p := map[string]string{}
	for _, m := range challengeRe.FindAllStringSubmatch(params, -1) {
		p[m[1]] = m[2]
	}
	realm, err := url.Parse(p["realm"])
	if err != nil || realm.Scheme != "https" {
		return "", fmt.Errorf("%s gave no usable token address", repo.host)
	}
	scope := p["scope"]
	if scope == "" {
		scope = "repository:" + repo.path + ":pull"
	}
	key := realm.String() + "|" + p["service"] + "|" + scope
	c.mu.Lock()
	t, ok := c.tokens[key]
	c.mu.Unlock()
	if ok && time.Now().Before(t.expires) {
		return key, nil
	}
	q := realm.Query()
	if p["service"] != "" {
		q.Set("service", p["service"])
	}
	q.Set("scope", scope)
	realm.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, realm.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s gave no anonymous token (%s): the image may be private", repo.host, resp.Status)
	}
	var tok struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tok); err != nil {
		return "", err
	}
	value := tok.Token
	if value == "" {
		value = tok.AccessToken
	}
	if tok.ExpiresIn <= 0 {
		tok.ExpiresIn = 60
	}
	c.mu.Lock()
	c.tokens[key] = registryToken{value: value, expires: time.Now().Add(time.Duration(tok.ExpiresIn-10) * time.Second)}
	c.mu.Unlock()
	return key, nil
}
