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
	for v, want := range map[string]bool{"v0.1.0": true, "0.4.2-rc.1": true, "dev": false, "": false, "a1b2c3d": false} {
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

	body = `{"tag_name":"v0.4.0-rc.1","prerelease":true}`
	s.checkForUpdate(context.Background())
	if info := s.versionInfo(); info.CheckError == "" || info.Latest.Version != "v0.3.0" {
		t.Errorf("a pre-release must not replace the known release: %+v", info)
	}

	if (&Server{cfg: Config{Version: "dev", UpdateCheck: true}}).versionInfo().CheckEnabled {
		t.Error("development builds have nothing to compare with")
	}
}
