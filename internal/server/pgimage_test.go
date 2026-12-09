package server

import (
	"strings"
	"testing"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

func TestPGImageProblem(t *testing.T) {
	cluster := func(dir, major string) []protocol.PGCluster { return []protocol.PGCluster{{Dir: dir, Major: major}} }
	glibc := &pgDataFacts{DataDir: "/d", Extensions: []string{"vector"}}
	cases := []struct {
		name  string
		probe protocol.PGProbeResult
		facts *pgDataFacts
		want  string // a part of the error, "" for none
	}{
		{"a new volume", protocol.PGProbeResult{Major: "18", PGData: "/var/lib/postgresql/18/docker"}, nil, ""},
		{"the same major", protocol.PGProbeResult{Major: "18", PGData: "/var/lib/postgresql/18/docker", Clusters: cluster("/var/lib/postgresql/18/docker", "18")}, nil, ""},
		{"a newer major", protocol.PGProbeResult{Major: "18", PGData: "/var/lib/postgresql/data/", Clusters: cluster("/var/lib/postgresql/data", "17")}, nil, "cannot open another major's files"},
		{"an older major", protocol.PGProbeResult{Major: "16", PGData: "/var/lib/postgresql/data", Clusters: cluster("/var/lib/postgresql/data", "17")}, nil, "cannot move back"},
		{"an empty directory beside the data", protocol.PGProbeResult{Major: "18", PGData: "/var/lib/postgresql/18/docker", Clusters: cluster("/var/lib/postgresql/data", "18")}, nil, "would start an empty database"},
		{"no PGDATA", protocol.PGProbeResult{Major: "18"}, nil, "does not set PGDATA"},
		{"musl to glibc with a libc locale", protocol.PGProbeResult{Major: "18", PGData: "/d", Clusters: cluster("/d", "18")}, &pgDataFacts{DataDir: "/d", Musl: true, LibcLocale: "en_US.utf8"}, "sorts it differently"},
		{"a rebuild's switch to another cluster", protocol.PGProbeResult{Major: "18", PGData: "/r", Clusters: append(cluster("/d", "18"), cluster("/r", "18")...)}, &pgDataFacts{DataDir: "/d", Musl: true, LibcLocale: "en_US.utf8"}, ""},
		{"musl to glibc sorting by code point", protocol.PGProbeResult{Major: "18", PGData: "/d", Clusters: cluster("/d", "18")}, &pgDataFacts{DataDir: "/d", Musl: true}, ""},
		{"a missing extension", protocol.PGProbeResult{Major: "18", PGData: "/d", Clusters: cluster("/d", "18"), Extensions: []string{"hstore"}}, glibc, "uses vector"},
		{"every extension there", protocol.PGProbeResult{Major: "18", PGData: "/d", Clusters: cluster("/d", "18"), Extensions: []string{"hstore", "vector"}}, glibc, ""},
		{"extensions not listed by the image", protocol.PGProbeResult{Major: "18", PGData: "/d", Clusters: cluster("/d", "18")}, glibc, ""},
	}
	for _, c := range cases {
		err := pgImageProblem("example/pg:18", c.probe, c.facts)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: unexpected %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: got %v, want …%s…", c.name, err, c.want)
		}
	}
}

func TestOlderMinor(t *testing.T) {
	for _, c := range []struct {
		img, db string
		older   bool
	}{
		{"postgres (PostgreSQL) 17.10 (Debian 17.10-1.pgdg13+1)", "17.12", true},
		{"postgres (PostgreSQL) 17.12 (Debian 17.12-1.pgdg13+1)", "17.12", false},
		{"postgres (PostgreSQL) 18.1", "17.12", false}, // another major is the major check's
		{"", "17.12", false},
	} {
		if got, _ := olderMinor(c.img, c.db); got != c.older {
			t.Errorf("olderMinor(%q, %q) = %v", c.img, c.db, got)
		}
	}
}
