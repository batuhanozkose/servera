package server

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/tayfunerbilen/servera/internal/secretbox"
)

func TestEnvCacheLRUAndIsolation(t *testing.T) {
	c := newEnvCache(2)
	id1, id2, id3 := uuid.New(), uuid.New(), uuid.New()

	c.set(id1, map[string]string{"A": "1"})
	c.set(id2, map[string]string{"B": "2"})

	// Touch id1 so id2 becomes LRU, then insert id3 → id2 must be evicted.
	got1, ok := c.get(id1)
	if !ok || got1["A"] != "1" {
		t.Fatalf("expected id1 hit, got %v %v", got1, ok)
	}
	// Mutating the returned map must not affect the cached copy.
	got1["PORT"] = "9999"

	c.set(id3, map[string]string{"C": "3"})
	if _, ok := c.get(id2); ok {
		t.Fatalf("expected id2 to be evicted by LRU")
	}
	got1Again, ok := c.get(id1)
	if !ok || got1Again["PORT"] != "" {
		t.Fatalf("cached map was mutated by caller: %v", got1Again)
	}

	// Explicit invalidation (used by SetDeploymentEnv).
	c.delete(id1)
	if _, ok := c.get(id1); ok {
		t.Fatalf("expected id1 to be deleted")
	}

	// Nil cache is a safe no-op.
	var nilCache *envCache
	if _, ok := nilCache.get(id3); ok {
		t.Fatalf("nil cache must miss")
	}
	nilCache.set(id3, map[string]string{"X": "1"})
	nilCache.delete(id3)
}

func BenchmarkDeploymentEnvDecryptVsCache(b *testing.B) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	box, err := secretbox.New(key)
	if err != nil {
		b.Fatal(err)
	}
	env := make(map[string]string, 20)
	for i := 0; i < 20; i++ {
		env[fmt.Sprintf("APP_VAR_%02d", i)] = fmt.Sprintf("value-for-secret-variable-%02d", i)
	}
	id := uuid.New()
	raw, _ := json.Marshal(env)
	enc := box.Seal(raw, id[:])

	b.Run("DecryptAndUnmarshal", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			pt, err := box.Open(enc, id[:])
			if err != nil {
				b.Fatal(err)
			}
			var out map[string]string
			if err := json.Unmarshal(pt, &out); err != nil {
				b.Fatal(err)
			}
		}
	})

	cache := newEnvCache(deploymentEnvCacheMax)
	cache.set(id, env)
	b.Run("EnvCacheHit", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, ok := cache.get(id); !ok {
				b.Fatal("cache miss")
			}
		}
	})
}
