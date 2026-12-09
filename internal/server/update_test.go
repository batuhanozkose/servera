package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewerRelease(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v0.2.0", "v0.1.0", true},
		{"v0.1.0", "v0.1.0-rc.3", true}, // the final release is newer than its candidates
		{"v0.1.0-rc.3", "v0.1.0", false},
		{"v0.10.0", "v0.9.1", true}, // numeric, not lexical
		{"0.2.0", "v0.1.0", true},   // a missing "v" is the same version
		{"v0.1.0", "v0.1.0", false},
	}
	for _, c := range cases {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%s, %s) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
	for v, want := range map[string]bool{"v0.1.0": true, "0.4.2-rc.1": true, "dev": false, "": false, "a1b2c3d": false, "1504509": false, "v1": false} {
		if releaseCheckable(v) != want {
			t.Errorf("releaseCheckable(%q) != %v", v, want)
		}
	}
}

func TestUpdateCheck(t *testing.T) {
	var agent string
	body := `{"tag_name":"v0.3.0","html_url":"https://github.com/x/servera/releases/tag/v0.3.0","body":"## Upgrade notes\nNone.","published_at":"2027-01-10T10:00:00Z"}`
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent = r.Header.Get("User-Agent")
		_, _ = io.WriteString(w, body)
	}))
	defer gh.Close()

	s := &Server{cfg: Config{Version: "v0.2.1", UpdateCheck: true, ReleasesURL: gh.URL}, gitHTTP: gh.Client(), log: slog.New(slog.DiscardHandler)}
	s.checkForUpdate(context.Background())
	info := s.versionInfo()
	if !info.UpdateAvailable || info.Latest == nil || info.Latest.Version != "v0.3.0" || info.Command != "sudo /opt/servera/upgrade.sh --version v0.3.0" {
		t.Fatalf("update not reported: %+v", info)
	}
	if agent != "Servera/v0.2.1" {
		t.Errorf("User-Agent = %q", agent)
	}

	s.cfg.Version = "v0.3.0"
	if info := s.versionInfo(); info.UpdateAvailable || info.Command != "" {
		t.Errorf("up to date, yet: %+v", info)
	}

	// GitHub's list: a final installation is offered final releases only, a release candidate the
	// next candidate too. A feed with nothing for it is no error.
	body = `[{"tag_name":"v0.4.0-rc.2","prerelease":true},{"tag_name":"v0.4.0-rc.1","prerelease":true},{"tag_name":"v0.5.0","draft":true},{"tag_name":"v0.3.0"}]`
	s.checkForUpdate(context.Background())
	if info := s.versionInfo(); info.CheckError != "" || info.UpdateAvailable || info.Latest == nil || info.Latest.Version != "v0.3.0" {
		t.Errorf("final installation: %+v", info)
	}
	s.cfg.Version = "v0.4.0-rc.1"
	s.checkForUpdate(context.Background())
	if info := s.versionInfo(); !info.UpdateAvailable || info.Latest.Version != "v0.4.0-rc.2" {
		t.Errorf("release candidate: %+v", info)
	}
	body = `[{"tag_name":"v0.1.0-rc.3","prerelease":true}]`
	s.cfg.Version = "v0.0.9"
	s.checkForUpdate(context.Background())
	if info := s.versionInfo(); info.CheckError != "" || info.Latest != nil {
		t.Errorf("only candidates published, a final installation: %+v", info)
	}
	if got := releasesListURL("https://api.github.com/repos/a/b/releases/latest"); got != "https://api.github.com/repos/a/b/releases?per_page=30" {
		t.Errorf("list URL: %s", got)
	}

	if (&Server{cfg: Config{Version: "dev", UpdateCheck: true}}).versionInfo().CheckEnabled {
		t.Error("development builds have nothing to compare with")
	}
}

func TestReleaseImages(t *testing.T) {
	d := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	list := "server ghcr.io/acme/servera-server@sha256:" + d + "\nagent ghcr.io/acme/servera-agent@sha256:" + d + "\n" +
		"agent evil.example.com/x@sha256:" + d + "\nserver ghcr.io/acme/servera-agent@sha256:" + d + "\nagent ghcr.io/acme/servera-agent:latest\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases":
			_, _ = io.WriteString(w, `[{"tag_name":"v0.3.0","assets":[{"name":"images.txt","browser_download_url":"https://example.com/images.txt"}]},{"tag_name":"v0.2.0"}]`)
		default:
			_, _ = io.WriteString(w, list)
		}
	}))
	defer srv.Close()
	s := &Server{cfg: Config{Version: "v0.2.0", ReleasesURL: srv.URL + "/releases"}, gitHTTP: srv.Client(), log: slog.New(slog.DiscardHandler)}
	rels, err := s.fetchReleases(context.Background())
	if err != nil || len(rels) != 2 || rels[0].ImagesURL != "https://example.com/images.txt" || rels[1].ImagesURL != "" {
		t.Fatalf("releases: %+v %v", rels, err)
	}
	server, agent, err := s.releaseImages(context.Background(), &Release{Version: "v0.3.0", ImagesURL: srv.URL + "/images.txt"})
	if err != nil || server != "ghcr.io/acme/servera-server@sha256:"+d || agent != "ghcr.io/acme/servera-agent@sha256:"+d {
		t.Errorf("images: %q %q %v", server, agent, err)
	}
	if _, _, err := s.releaseImages(context.Background(), &Release{Version: "v0.2.0"}); err == nil {
		t.Error("a release without images.txt must not be upgraded to from the dashboard")
	}
}
