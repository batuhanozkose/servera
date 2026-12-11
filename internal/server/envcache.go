package server

import (
	"container/list"
	"maps"
	"sync"

	"github.com/google/uuid"
)

const deploymentEnvCacheMax = 2048

// envCache is a bounded LRU cache of decrypted deployment environments, keyed by deployment id.
//
// Caching DeploymentEnv by deployment id is safe because deployments.env_enc is written once by
// the deployer (SetDeploymentEnv) before a deployment can be running, and never after;
// SetDeploymentEnv also evicts the entry as a safety net. Decrypted secrets remain in control-plane
// memory while cached (bounded to deploymentEnvCacheMax entries) as an intentional trade-off to
// avoid repeated DB reads and AES-256-GCM decrypts on every planner push.
type envCache struct {
	mu    sync.Mutex
	max   int
	order *list.List
	nodes map[uuid.UUID]*list.Element
}

type envCacheEntry struct {
	id  uuid.UUID
	env map[string]string
}

func newEnvCache(max int) *envCache {
	if max <= 0 {
		max = deploymentEnvCacheMax
	}
	return &envCache{
		max:   max,
		order: list.New(),
		nodes: make(map[uuid.UUID]*list.Element, min(max, 64)),
	}
}

func (c *envCache) get(id uuid.UUID) (map[string]string, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.nodes[id]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(el)
	return maps.Clone(el.Value.(*envCacheEntry).env), true
}

func (c *envCache) set(id uuid.UUID, env map[string]string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cloned := maps.Clone(env)
	if cloned == nil {
		cloned = map[string]string{}
	}
	if el, ok := c.nodes[id]; ok {
		el.Value.(*envCacheEntry).env = cloned
		c.order.MoveToFront(el)
		return
	}
	el := c.order.PushFront(&envCacheEntry{id: id, env: cloned})
	c.nodes[id] = el
	for c.order.Len() > c.max {
		back := c.order.Back()
		if back == nil {
			break
		}
		c.order.Remove(back)
		delete(c.nodes, back.Value.(*envCacheEntry).id)
	}
}

func (c *envCache) delete(id uuid.UUID) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.nodes[id]; ok {
		c.order.Remove(el)
		delete(c.nodes, id)
	}
}
