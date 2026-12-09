package server

import (
	"strings"
	"testing"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

func TestRedisStartCommand(t *testing.T) {
	bundle := protocol.RedisProbeResult{Server: "valkey-server", Bundle: true, Entrypoint: true,
		Modules: []string{"/usr/lib/valkey/libjson.so", "/usr/lib/valkey/libsearch.so", "/usr/lib/valkey/libvalkey_bloom.so", "/usr/lib/valkey/libvalkey_ldap.so"}}
	plain := protocol.RedisProbeResult{Server: "valkey-server", Entrypoint: true}
	old := `exec valkey-server --requirepass "$REDIS_PASSWORD" --appendonly yes --save 60 1000 --dir /data`
	if got := redisStartCommand(old, bundle); got != valkeyCommand {
		t.Fatalf("the old command moves to the bundle's entrypoint: %s", got)
	}
	if got := redisStartCommand(valkeyCommand, plain); !strings.HasPrefix(got, "exec docker-entrypoint.sh valkey-server ") {
		t.Fatalf("without the bundle, the official entrypoint: %s", got)
	}
	if got := redisStartCommand(old, protocol.RedisProbeResult{Server: "valkey-server"}); got != old {
		t.Fatalf("an image without an entrypoint runs the server itself: %s", got)
	}
	own := "valkey-server /etc/valkey.conf"
	if got := redisStartCommand(own, bundle); got != own {
		t.Fatalf("a command of the person's own is left alone: %s", got)
	}
	if got := redisModulesLoaded(valkeyCommand, bundle); strings.Join(got, ",") != "bf,json,ldap,search" {
		t.Fatalf("the bundle loads its modules: %v", got)
	}
	if got := redisModulesLoaded("exec docker-entrypoint.sh valkey-server --loadmodule /opt/rejson.so", plain); strings.Join(got, ",") != "json" {
		t.Fatalf("an explicit --loadmodule counts: %v", got)
	}
}

func TestRedisImageProblem(t *testing.T) {
	ok := protocol.RedisProbeResult{Server: "valkey-server", Version: "9.2.1", RDB: "dump.rdb", RDBMagic: "VALKEY081", RDBOK: true}
	if err := redisImageProblem("valkey/valkey-bundle:9-alpine", ok, []string{"json"}, []string{"json"}); err != nil {
		t.Fatalf("unexpected %v", err)
	}
	newer := protocol.RedisProbeResult{Server: "valkey-server", Version: "8.1.13", RDB: "dump.rdb", RDBMagic: "VALKEY081", RDBError: "Wrong signature trying to load DB from file"}
	if err := redisImageProblem("valkey/valkey:8-alpine", newer, nil, nil); err == nil || !strings.Contains(err.Error(), "Wrong signature") {
		t.Fatalf("data from a newer server: %v", err)
	}
	if err := redisImageProblem("valkey/valkey:9-alpine", ok, nil, []string{"json", "bf"}); err == nil || !strings.Contains(err.Error(), "json, bf module") {
		t.Fatalf("module data without the module: %v", err)
	}
	if err := redisImageProblem("valkey/valkey:9-alpine", protocol.RedisProbeResult{Server: "valkey-server"}, nil, nil); err != nil {
		t.Fatalf("a new volume: %v", err)
	}
}
