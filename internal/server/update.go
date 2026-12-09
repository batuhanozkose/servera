package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/semver"
)

// The update notice (ADR 0021): the control plane asks GitHub for the newest release every 6 hours
// (final releases; release candidates too for an installation that runs one) and the dashboard shows it. Only a plain GET is made; SERVERA_UPDATE_CHECK=off turns it off.

const (
	updateInterval  = 6 * time.Hour
	maxReleaseNotes = 20000 // bytes of Markdown kept for the dashboard
)

// Release is a published Servera release.
type Release struct {
	Version     string    `json:"version"`
	URL         string    `json:"url"`
	PublishedAt time.Time `json:"publishedAt"`
	Notes       string    `json:"notes"`
	Prerelease  bool      `json:"prerelease"`
	// ImagesURL is the release's images.txt: its server and agent images by digest, for the
	// Upgrade button (ADR 0022).
	ImagesURL string `json:"-"`
}

// VersionInfo is what GET /system/version returns.
type VersionInfo struct {
	Current         string     `json:"current"`
	Latest          *Release   `json:"latest,omitempty"`
	UpdateAvailable bool       `json:"updateAvailable"`
	CheckEnabled    bool       `json:"checkEnabled"`
	CheckedAt       *time.Time `json:"checkedAt,omitempty"`
	CheckError      string     `json:"checkError,omitempty"`
	// Command upgrades the control-plane server to Latest.
	Command string `json:"command,omitempty"`
}

type updateState struct {
	mu        sync.Mutex
	latest    *Release
	checkedAt time.Time
	err       string
}

// releaseVersionRe is a release's version: v1.2.3, or a pre-release such as v0.1.0-rc.3. A build
// from source is named by its commit, which can be all digits ("1504509"), and semver alone would
// take that for version 1504509.
var releaseVersionRe = regexp.MustCompile(`^v?\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)

// releaseCheckable is false for development builds, which have no release to compare with.
func releaseCheckable(v string) bool {
	return releaseVersionRe.MatchString(v) && semver.IsValid(canonicalVersion(v))
}

func canonicalVersion(v string) string {
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	return v
}

// newer reports whether release a is newer than b.
func newer(a, b string) bool {
	return semver.Compare(canonicalVersion(a), canonicalVersion(b)) > 0
}

// releasesListURL is the list of releases behind a feed URL: GitHub's /releases/latest leaves
// pre-releases out, so while only release candidates exist it answers 404.
func releasesListURL(feed string) string {
	if base, ok := strings.CutSuffix(feed, "/releases/latest"); ok {
		return base + "/releases?per_page=30"
	}
	return feed
}

// fetchReleases reads the release feed: every published, non-draft release with a release version.
func (s *Server) fetchReleases(ctx context.Context) ([]Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesListURL(s.cfg.ReleasesURL), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Servera/"+s.cfg.Version)
	resp, err := s.gitHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the release feed answered %s", resp.Status)
	}
	type ghRelease struct {
		TagName     string    `json:"tag_name"`
		HTMLURL     string    `json:"html_url"`
		Body        string    `json:"body"`
		PublishedAt time.Time `json:"published_at"`
		Draft       bool      `json:"draft"`
		Prerelease  bool      `json:"prerelease"`
		Assets      []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	raw, err := io.ReadAll(http.MaxBytesReader(nil, resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("release lookup: %w", err)
	}
	var list []ghRelease
	if err := json.Unmarshal(raw, &list); err != nil {
		// A feed that answers one release (a custom SERVERA_RELEASES_URL).
		var one ghRelease
		if err := json.Unmarshal(raw, &one); err != nil {
			return nil, fmt.Errorf("release lookup: %w", err)
		}
		list = []ghRelease{one}
	}
	out := []Release{}
	for _, r := range list {
		if r.Draft || !releaseCheckable(r.TagName) {
			continue
		}
		notes := r.Body
		if len(notes) > maxReleaseNotes {
			notes = notes[:maxReleaseNotes] + "\n\n…"
		}
		rel := Release{Version: r.TagName, URL: r.HTMLURL, PublishedAt: r.PublishedAt, Notes: notes, Prerelease: r.Prerelease}
		for _, a := range r.Assets {
			// Over HTTPS, as the feed itself; a plain-HTTP feed (a test's) may link plain HTTP.
			if a.Name == "images.txt" && (strings.HasPrefix(a.URL, "https://") || (strings.HasPrefix(s.cfg.ReleasesURL, "http://") && strings.HasPrefix(a.URL, "http://"))) {
				rel.ImagesURL = a.URL
			}
		}
		out = append(out, rel)
	}
	return out, nil
}

// fetchLatestRelease is the newest release this installation can move to: final releases, and
// pre-releases too when it runs one (a release candidate is offered the next candidate). nil when
// none is published yet.
func (s *Server) fetchLatestRelease(ctx context.Context) (*Release, error) {
	rels, err := s.fetchReleases(ctx)
	if err != nil {
		return nil, err
	}
	pre := semver.Prerelease(canonicalVersion(s.cfg.Version)) != ""
	var best *Release
	for i := range rels {
		r := &rels[i]
		if r.Prerelease && !pre {
			continue
		}
		if best == nil || newer(r.Version, best.Version) {
			best = r
		}
	}
	return best, nil
}

func (s *Server) checkForUpdate(ctx context.Context) {
	rel, err := s.fetchLatestRelease(ctx)
	s.updates.mu.Lock()
	defer s.updates.mu.Unlock()
	s.updates.checkedAt = time.Now()
	if err != nil {
		s.updates.err = err.Error()
		s.log.Debug("update check failed", "err", err)
		return
	}
	s.updates.err = ""
	s.updates.latest = rel
	if rel != nil && newer(rel.Version, s.cfg.Version) {
		s.log.Info("a newer Servera release is available", "current", s.cfg.Version, "latest", rel.Version)
	}
}

func (s *Server) runUpdateChecks(ctx context.Context) {
	if !s.cfg.UpdateCheck || !releaseCheckable(s.cfg.Version) {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(time.Minute): // let the installation settle first
	}
	t := time.NewTicker(updateInterval)
	defer t.Stop()
	for {
		s.checkForUpdate(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) versionInfo() VersionInfo {
	info := VersionInfo{Current: s.cfg.Version, CheckEnabled: s.cfg.UpdateCheck && releaseCheckable(s.cfg.Version)}
	s.updates.mu.Lock()
	defer s.updates.mu.Unlock()
	if !s.updates.checkedAt.IsZero() {
		at := s.updates.checkedAt
		info.CheckedAt = &at
	}
	info.CheckError = s.updates.err
	if l := s.updates.latest; l != nil {
		info.Latest = l
		info.UpdateAvailable = newer(l.Version, s.cfg.Version)
		if info.UpdateAvailable {
			info.Command = "sudo /opt/servera/upgrade.sh --version " + l.Version
		}
	}
	return info
}

// getVersion answers GET /system/version. Instance admins see the newest release and the
// command; everyone else sees only the running version.
func (s *Server) getVersion(w http.ResponseWriter, r *http.Request) {
	info := s.versionInfo()
	if !s.isInstanceAdmin(r) {
		info = VersionInfo{Current: info.Current}
	}
	writeJSON(w, http.StatusOK, info)
}

// postVersionCheck answers POST /system/version/check: look now instead of waiting.
func (s *Server) postVersionCheck(w http.ResponseWriter, r *http.Request) {
	if !s.isInstanceAdmin(r) {
		s.fail(w, errForbidden)
		return
	}
	if !s.cfg.UpdateCheck || !releaseCheckable(s.cfg.Version) {
		writeError(w, http.StatusConflict, "update checks are off for this installation")
		return
	}
	s.checkForUpdate(r.Context())
	writeJSON(w, http.StatusOK, s.versionInfo())
}
