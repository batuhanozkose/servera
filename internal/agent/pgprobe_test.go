package agent

import "testing"

func TestParsePGProbe(t *testing.T) {
	res := parsePGProbe(`major=
version=postgres (PostgreSQL) 17.6
libc=musl
pgdata=/var/lib/postgresql/data
preload=citus, pg_stat_statements
ext=vector
ext=hstore
cluster=/var/lib/postgresql/data|16
cluster=/var/lib/postgresql/18/rebuild-abc|18
`)
	if res.Major != "17" || !res.Musl || res.Bash || res.PGData != "/var/lib/postgresql/data" {
		t.Fatalf("got %+v", res)
	}
	if len(res.Preload) != 2 || res.Preload[0] != "citus" {
		t.Fatalf("preload %v", res.Preload)
	}
	if len(res.Extensions) != 2 || res.Extensions[0] != "hstore" {
		t.Fatalf("extensions %v", res.Extensions)
	}
	if len(res.Clusters) != 2 || res.Clusters[0].Dir != "/var/lib/postgresql/18/rebuild-abc" || res.Clusters[1].Major != "16" {
		t.Fatalf("clusters %+v", res.Clusters)
	}
	if got := parsePGProbe("major=18\nbash=1\n"); got.Major != "18" || !got.Bash {
		t.Fatalf("PG_MAJOR alone: %+v", got)
	}
}

func TestParseRedisProbe(t *testing.T) {
	res := parseRedisProbe(`server=valkey-server
version=Valkey server v=9.2.1 sha=00000000:1 malloc=jemalloc-5.3.0 bits=64 build=dbde791601fbb32d
bundle=1
module=/usr/lib/valkey/libsearch.so
module=/usr/lib/valkey/libjson.so
rdb=appendonlydir/appendonly.aof.2.base.rdb
magic=VALKEY081
rdberr=
`)
	if res.Server != "valkey-server" || res.Version != "9.2.1" || !res.Bundle || len(res.Modules) != 2 || res.Modules[0] != "/usr/lib/valkey/libjson.so" {
		t.Fatalf("got %+v", res)
	}
	if res.RDBOK || res.RDBError == "" || res.RDBMagic != "VALKEY081" {
		t.Fatalf("an empty error still fails the check: %+v", res)
	}
}
