package takeover

import (
	"errors"
	"sync"
)

// ErrStale refuses a command older than what the agent already knows.
var ErrStale = errors.New("a newer takeover has happened since this command was sent")

// Command is what the control plane asks a database's agent to do, with the register as it was
// when it asked: the epoch and the primary the command assumes.
type Command struct {
	Kind    string `json:"kind"`    // promote, start, rebuild
	Epoch   uint64 `json:"epoch"`   // the register's epoch
	Primary string `json:"primary"` // the register's primary at that epoch
}

// Gate fences the control plane's commands on one node (ADR 0033): a command can arrive late, twice
// or after the next takeover, and a stale promote, start or rebuild could make a second primary or
// overwrite the primary's data. The agent first reads the register through the majority, which
// must still say what the command assumes (Verify); then, in one step with the act, the gate
// refuses a command older than the highest epoch this node has acted on or read, and keeps the
// command's epoch (Admit). The epoch is on disk before the act.
type Gate struct {
	mu      sync.Mutex
	epoch   uint64
	persist func(uint64) error
}

// NewGate starts from the epoch kept on disk; persist keeps a new one there.
func NewGate(epoch uint64, persist func(uint64) error) *Gate {
	return &Gate{epoch: epoch, persist: persist}
}

// Epoch is the highest epoch the node knows.
func (g *Gate) Epoch() uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.epoch
}

// Observe raises the known epoch from a read of the register.
func (g *Gate) Observe(epoch uint64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.raise(epoch)
}

func (g *Gate) raise(epoch uint64) error {
	if epoch <= g.epoch {
		return nil
	}
	if g.persist != nil {
		if err := g.persist(epoch); err != nil {
			return err
		}
	}
	g.epoch = epoch
	return nil
}

// Verify says whether a read of the register (cur) still supports the command, and raises the
// known epoch from it.
func (g *Gate) Verify(c Command, cur State) error {
	if err := g.Observe(cur.Epoch); err != nil {
		return err
	}
	if cur.Epoch != c.Epoch || cur.Primary != c.Primary {
		return ErrStale
	}
	return nil
}

// Admit runs act for the command unless the node knows a newer epoch, keeping the command's epoch
// first. Nothing else is admitted while act runs.
func (g *Gate) Admit(c Command, act func() error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if c.Epoch < g.epoch {
		return ErrStale
	}
	if err := g.raise(c.Epoch); err != nil {
		return err
	}
	return act()
}
