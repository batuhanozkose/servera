package server

import (
	"testing"
	"time"
)

func TestLocalImage(t *testing.T) {
	cases := []struct {
		template, image string
		want            bool
	}{
		// Built from source: every server builds the image, in no registry.
		{"servera/postgres:<major>-<version>", "servera/postgres:18-e53acf6", true},
		{"servera/postgres:<major>-<version>", "servera/postgres:18-e53acf6@sha256:d9be1abd", true},
		{"servera/postgres:<major>-<version>", "postgres:18", false},
		{"servera/postgres:<major>-<version>", "servera/postgres-extra:18", false},
		{"servera/postgres:<major>-<version>", "servera/0190d6f0-0000-7000-8000-000000000001:0190d6f0-0000-7000-8000-000000000002", false},
		// A release: the images are in a registry, pulled and pinned.
		{"ghcr.io/owner/servera-postgres:<major>-<version>", "ghcr.io/owner/servera-postgres:18-v0.5.0", false},
		{"localhost/servera/postgres:<major>-<version>", "localhost/servera/postgres:18-x", false},
		{"registry:5000/postgres:<major>-<version>", "registry:5000/postgres:18-x", false},
		{"", "servera/postgres:18-x", false},
	}
	for _, c := range cases {
		s := &Server{cfg: Config{PostgresImage: c.template}}
		if got := s.localImage(c.image); got != c.want {
			t.Errorf("template %q, image %q: got %v, want %v", c.template, c.image, got, c.want)
		}
	}
}

func TestNewerPostgresBuild(t *testing.T) {
	s := &Server{cfg: Config{PostgresImage: "ghcr.io/o/servera-postgres:<major>-<version>", Version: "v0.1.0-rc.7"}}
	cases := map[string]string{
		"ghcr.io/o/servera-postgres:18-v0.1.0-rc.6@sha256:abc": "ghcr.io/o/servera-postgres:18-v0.1.0-rc.7",
		"ghcr.io/o/servera-postgres:18-v0.1.0-rc.7@sha256:abc": "",
		"ghcr.io/o/servera-postgres:17-v0.1.0-rc.5":            "ghcr.io/o/servera-postgres:17-v0.1.0-rc.7",
		"postgres:18": "",
		"ghcr.io/railwayapp-templates/postgres-ssl:18": "",
		"": "",
	}
	for image, want := range cases {
		if got := s.newerPostgresBuild(image); got != want {
			t.Errorf("%q: got %q, want %q", image, got, want)
		}
	}
	src := &Server{cfg: Config{PostgresImage: "servera/postgres:<major>-<version>", Version: "57a605f"}}
	if got := src.newerPostgresBuild("servera/postgres:18-e93ed16"); got != "servera/postgres:18-57a605f" {
		t.Errorf("built from source: got %q", got)
	}
	in := attentionInput{service: Service{Kind: "database", Template: "postgres"}, image: "ghcr.io/o/servera-postgres:18-v0.1.0-rc.6@sha256:abc", newerBuild: "ghcr.io/o/servera-postgres:18-v0.1.0-rc.7", now: time.Now()}
	if a := databaseImageAttention(in); len(a) == 0 || a[0].Title != "A newer build of PostgreSQL 18 is available" {
		t.Errorf("attention: %+v", a)
	}
}

func TestGitHubLogin(t *testing.T) {
	for email, want := range map[string]string{
		"12345+octocat@users.noreply.github.com": "octocat",
		"octo-cat@users.noreply.github.com":      "octo-cat",
		"someone@example.com":                    "",
		"evil/../x@users.noreply.github.com":     "",
		"":                                       "",
	} {
		if got := githubLogin(email); got != want {
			t.Errorf("%q: got %q, want %q", email, got, want)
		}
	}
}
