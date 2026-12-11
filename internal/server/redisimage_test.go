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

func TestRedisOfficialImage(t *testing.T) {
	redis8 := protocol.RedisProbeResult{Server: "redis-server", Version: "8.2.3", Entrypoint: true}
	if got := redisStartCommand(valkeyCommand, redis8); got != redisCommand {
		t.Fatalf("Servera's command moves to Redis's server and entrypoint: %s", got)
	}
	if got := redisStartCommand(redisCommand, protocol.RedisProbeResult{Server: "valkey-server", Bundle: true, Entrypoint: true}); got != valkeyCommand {
		t.Fatalf("and back to Valkey's bundle: %s", got)
	}
	loaded := redisModulesLoaded(redisCommand, redis8)
	if strings.Join(loaded, ",") != "bf,json,search,timeseries,vectorset" {
		t.Fatalf("Redis 8 builds its modules in: %v", loaded)
	}
	// JSON data from Valkey's bundle (json) loads on Redis 8 (ReJSON), and back.
	if err := redisImageProblem("redis:8.2-alpine", redis8, loaded, []string{"json", "bf"}); err != nil {
		t.Fatalf("Valkey's modules are in Redis 8: %v", err)
	}
	bundle := []string{"bf", "json", "ldap", "search"}
	if err := redisImageProblem("valkey/valkey-bundle:9-alpine", protocol.RedisProbeResult{Server: "valkey-server"}, bundle, []string{"ReJSON"}); err != nil {
		t.Fatalf("Redis's ReJSON is Valkey's json: %v", err)
	}
	if err := redisImageProblem("valkey/valkey-bundle:9-alpine", protocol.RedisProbeResult{Server: "valkey-server"}, bundle, []string{"timeseries"}); err == nil {
		t.Fatal("time series data cannot move to Valkey")
	}
	redis7 := protocol.RedisProbeResult{Server: "redis-server", Version: "7.4.2", Entrypoint: true}
	if got := redisModulesLoaded(redisCommand, redis7); len(got) != 0 {
		t.Fatalf("Redis 7 loads no modules by itself: %v", got)
	}
	if !versionBefore("7.4.2", "8.2") || versionBefore("8.2.3", "8.2") || versionBefore("8.12.1", "8.2") {
		t.Fatal("versionBefore")
	}
}
