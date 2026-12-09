package server

import (
	"strings"
	"testing"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

func TestMySQLImageProblem(t *testing.T) {
	p := func(flavor, version, dataFlavor, dataVersion string) protocol.MySQLProbeResult {
		return protocol.MySQLProbeResult{Flavor: flavor, Version: version, DataFlavor: dataFlavor, DataVersion: dataVersion}
	}
	for _, c := range []struct {
		name    string
		probe   protocol.MySQLProbeResult
		want    string // a part of the error, "" for none
		upgrade bool
	}{
		{"a new volume", p("mysql", "9.7.4", "", ""), "", false},
		{"the same release", p("mysql", "9.7.4", "mysql", "9.7.2"), "", false},
		{"a patch release back", p("mysql", "8.4.11", "mysql", "8.4.13"), "", false},
		{"the next LTS", p("mysql", "9.7.4", "mysql", "8.4.13"), "", true},
		{"two LTS releases at once", p("mysql", "9.7.4", "mysql", "8.0.40"), "Upgrade to 8.4 first", false},
		{"an innovation release to its LTS", p("mysql", "9.7.4", "mysql", "9.3.0"), "", true},
		{"back to an older release", p("mysql", "8.4.13", "mysql", "9.7.4"), "cannot go back", false},
		{"MySQL data, MariaDB image", p("mariadb", "12.3.4", "mysql", "8.4.13"), "neither can open", false},
		{"MariaDB data, MySQL image", p("mysql", "9.7.4", "mariadb", "11.8.10"), "neither can open", false},
		{"MariaDB up several releases", p("mariadb", "12.3.4", "mariadb", "10.11.20"), "", true},
		{"MariaDB back", p("mariadb", "11.8.10", "mariadb", "12.3.4"), "cannot go back", false},
		{"MySQL without a recorded version", p("mysql", "9.7.4", "mysql", ""), "", false},
	} {
		err := mysqlImageProblem("example:1", c.probe)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: unexpected %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: got %v, want …%s…", c.name, err, c.want)
		}
		if c.want == "" && mysqlUpgrade(c.probe) != c.upgrade {
			t.Errorf("%s: upgrade = %v", c.name, !c.upgrade)
		}
	}
}

func TestMySQLVersionOf(t *testing.T) {
	for raw, want := range map[string]string{"8.4.13": "8.4.13", "12.3.4-MariaDB-ubu2404": "12.3.4", "9.7.4-commercial": "9.7.4"} {
		if got := mysqlVersionOf(raw); got != want {
			t.Errorf("%q: %q", raw, got)
		}
	}
	if mysqlUpgradeLimit("8.4") != "9.7" || mysqlUpgradeLimit("8.0") != "8.4" || mysqlUpgradeLimit("9.7") != "" || mysqlUpgradeLimit("9.3") != "9.7" {
		t.Fatal("LTS steps")
	}
}
