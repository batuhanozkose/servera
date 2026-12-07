package server

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/tayfunerbilen/servera/internal/model"
)

// Auto-deploy watches the branches of repository-backed services and deploys new commits.
//
// It polls with Git's smart HTTP protocol (the same request `git ls-remote` makes), so it
// works for any HTTPS Git host and for installations without a public URL for webhooks.
// Webhooks (GitHub App) will be added on top for instant deploys; polling stays as the
// safety net that catches missed events.

const autoDeployInterval = 30 * time.Second

type watchedInstance struct {
	ServiceID     uuid.UUID
	EnvironmentID uuid.UUID
	Config        model.ServiceConfig
}

func (s *Server) runAutoDeploy(ctx context.Context) {
	client := &http.Client{Timeout: 20 * time.Second}
	t := time.NewTicker(autoDeployInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		insts, err := s.autoDeployInstances(ctx)
		if err != nil {
			s.log.Error("auto-deploy", "err", err)
			continue
		}
		for _, in := range insts {
			s.checkForNewCommit(ctx, client, in)
		}
	}
}

func (s *Server) autoDeployInstances(ctx context.Context) ([]watchedInstance, error) {
	rows, err := s.store.db.Query(ctx, `SELECT si.service_id, si.environment_id, si.config FROM service_instances si
		JOIN services s ON s.id=si.service_id AND s.deleted_at IS NULL
		JOIN environments e ON e.id=si.environment_id AND e.deleted_at IS NULL
		WHERE si.config->'source'->>'type'='repo' AND (si.config->'source'->>'autoDeploy')::boolean`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (watchedInstance, error) {
		var w watchedInstance
		var raw []byte
		if err := r.Scan(&w.ServiceID, &w.EnvironmentID, &raw); err != nil {
			return w, err
		}
		return w, jsonUnmarshal(raw, &w.Config)
	})
}

func (s *Server) checkForNewCommit(ctx context.Context, client *http.Client, in watchedInstance) {
	// Only compare against a service that has deployed from this source before; the first
	// deploy is always explicit.
	deps, err := s.store.ListDeployments(ctx, in.ServiceID, in.EnvironmentID, 1)
	if err != nil || len(deps) == 0 {
		return
	}
	last := deps[0]
	switch last.Status {
	case "queued", "building", "deploying":
		return // a deployment is already in progress
	}
	if last.Source.Commit == "" {
		return
	}
	url, err := model.NormalizeRepoURL(in.Config.Source.Repo)
	if err != nil {
		return
	}
	head, err := remoteHead(ctx, client, url, in.Config.Source.Branch, s.tokenForRepo(ctx, in.Config.Source.Repo))
	if err != nil {
		s.log.Debug("auto-deploy: cannot read remote", "repo", in.Config.Source.Repo, "err", err)
		return
	}
	if head == "" || head == last.Source.Commit {
		return
	}
	// A failed or cancelled deployment of this exact commit is not retried automatically.
	if failed, _ := s.commitAlreadyAttempted(ctx, in.ServiceID, in.EnvironmentID, head); failed {
		return
	}
	d := Deployment{ServiceID: in.ServiceID, EnvironmentID: in.EnvironmentID, Trigger: "push",
		Config: in.Config, Source: DeploymentSource{Repo: in.Config.Source.Repo, Branch: in.Config.Source.Branch, Commit: head}}
	if err := s.store.CreateDeployment(ctx, &d); err != nil {
		s.log.Error("auto-deploy: create deployment", "err", err)
		return
	}
	s.log.Info("auto-deploy: new commit", "service", in.ServiceID, "commit", head[:min(7, len(head))])
	s.store.Audit(ctx, nil, nil, "system", "deployment.push", "deployment", &d.ID, map[string]string{"commit": head})
	s.deployer.kick()
}

func (s *Server) commitAlreadyAttempted(ctx context.Context, serviceID, envID uuid.UUID, commit string) (bool, error) {
	var n int
	err := s.store.db.QueryRow(ctx, `SELECT count(*) FROM deployments WHERE service_id=$1 AND environment_id=$2
		AND source->>'commit'=$3 AND trigger='push'`, serviceID, envID, commit).Scan(&n)
	return n > 0, err
}

// remoteHead returns the commit a branch points to (the default branch when branch is
// empty), using one smart-HTTP ref advertisement request.
func remoteHead(ctx context.Context, client *http.Client, repoURL, branch, token string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(repoURL, "/")+"/info/refs?service=git-upload-pack", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "git/2.47.0 (servera)")
	if token != "" && strings.HasPrefix(repoURL, "https://github.com/") {
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token)))
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ref advertisement returned %s", resp.Status)
	}
	refs, symHead, err := parseRefAdvertisement(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return "", err
	}
	if branch == "" {
		if symHead != "" {
			return refs[symHead], nil
		}
		return refs["HEAD"], nil
	}
	if sha, ok := refs["refs/heads/"+branch]; ok {
		return sha, nil
	}
	if sha, ok := refs["refs/tags/"+branch+"^{}"]; ok {
		return sha, nil
	}
	return refs["refs/tags/"+branch], nil
}

// parseRefAdvertisement parses Git's pkt-line ref advertisement (protocol v0/v1).
// It returns ref → sha and the target of the HEAD symref, if advertised.
func parseRefAdvertisement(r io.Reader) (map[string]string, string, error) {
	br := bufio.NewReader(r)
	refs := map[string]string{}
	symHead := ""
	for {
		var lenHex [4]byte
		if _, err := io.ReadFull(br, lenHex[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return refs, symHead, nil
			}
			return nil, "", err
		}
		n, err := strconv.ParseUint(string(lenHex[:]), 16, 16)
		if err != nil {
			return nil, "", fmt.Errorf("invalid pkt-line length %q", lenHex)
		}
		if n == 0 {
			continue // flush packet
		}
		if n < 4 {
			return nil, "", errors.New("invalid pkt-line")
		}
		line := make([]byte, n-4)
		if _, err := io.ReadFull(br, line); err != nil {
			return nil, "", err
		}
		text := strings.TrimRight(string(line), "\n")
		if strings.HasPrefix(text, "# service=") {
			continue
		}
		caps := ""
		if i := strings.IndexByte(text, 0); i >= 0 {
			text, caps = text[:i], text[i+1:]
		}
		sha, ref, ok := strings.Cut(text, " ")
		if !ok || len(sha) != 40 {
			continue
		}
		refs[ref] = sha
		for _, c := range strings.Fields(caps) {
			if strings.HasPrefix(c, "symref=HEAD:") {
				symHead = strings.TrimPrefix(c, "symref=HEAD:")
			}
		}
	}
}

func jsonUnmarshal(raw []byte, v any) error { return json.Unmarshal(raw, v) }
