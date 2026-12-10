package server

import "testing"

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
