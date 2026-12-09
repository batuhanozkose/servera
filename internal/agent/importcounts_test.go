package agent

import (
	"testing"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

func TestParseImportCounts(t *testing.T) {
	out := "noise\ncount\tpublic.users\t3\t3\r\ncount\tshop.orders\t250\t-1\ncount\tbad\tx\t2\nkeys: 4\n"
	got := parseImportCounts(out)
	want := []protocol.ImportCount{{Name: "public.users", Source: 3, Target: 3}, {Name: "shop.orders", Source: 250, Target: -1}, {Name: "bad", Source: -1, Target: 2}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d: %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestImportError(t *testing.T) {
	got := importError("NOTICE:  drop cascades to 2 other objects\nDETAIL:  drop cascades to table customers\ndrop cascades to table orders\npg_dump: error: connection to server failed: FATAL:  password authentication failed for user \"postgres\"\n")
	want := `pg_dump: error: connection to server failed: FATAL:  password authentication failed for user "postgres"`
	if got != want {
		t.Errorf("got %q", got)
	}
}

func TestParseImportWarnings(t *testing.T) {
	got := parseImportWarnings("count\tapp.t\t1\t1\nwarn\tAccounts other than root are not copied: app@%.\r\nwarn\t\nwarnings\n")
	if len(got) != 1 || got[0] != "Accounts other than root are not copied: app@%." {
		t.Errorf("got %q", got)
	}
}

func TestRepoDigest(t *testing.T) {
	d := "sha256:bed06242130285d540e3ab29a3a4128b72a05aeef0753d89320d5c1bd9a3998f"
	other := "sha256:0000000000000000000000000000000000000000000000000000000000000001"
	for _, c := range []struct {
		ref     string
		digests []string
		want    string
	}{
		{"valkey/valkey:8-alpine", []string{"valkey/valkey@" + d}, d},
		{"mysql:9.7", []string{"mysql@" + d}, d},
		{"mysql:9.7", []string{"docker.io/library/mysql@" + d}, d},
		{"mysql:9.7", []string{"mariadb@" + other, "mysql@" + d}, d},
		{"ghcr.io/acme/api:latest", []string{"ghcr.io/acme/api@" + d}, d},
		{"mysql:9.7@" + d, nil, d},
		{"servera/abc:def", nil, ""},
		{"mysql:9.7", []string{"mariadb@" + d}, ""},
	} {
		if got := repoDigest(c.ref, c.digests); got != c.want {
			t.Errorf("%s %v: %q, want %q", c.ref, c.digests, got, c.want)
		}
	}
}

func TestStripANSI(t *testing.T) {
	if got := stripANSI("\x1b[1;36m==>\x1b[0m Pulling x\n\x1b[1;31merror:\x1b[0m bad"); got != "==> Pulling x\nerror: bad" {
		t.Errorf("got %q", got)
	}
}
