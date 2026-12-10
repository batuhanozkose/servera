package takeover

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"time"
)

// Transport carries a message to a voter's acceptor and brings its answer back.
type Transport interface {
	Send(ctx context.Context, voter string, m Msg) (Msg, error)
}

// ErrNoMajority: no majority of the voters answered in time; the change may or may not have
// applied, and the next read tells.
var ErrNoMajority = errors.New("no majority of the voters answered in time")

// Client runs changes on one register over a transport, one at a time. Name must be an
// Incarnation: unique to this run of the process.
type Client struct {
	Key       string
	Name      string
	Voters    []string
	Transport Transport
	// Timeout bounds one change (default 3 s); an attempt without an answer from a majority is
	// tried again with a higher ballot after AttemptTimeout (default 800 ms).
	Timeout        time.Duration
	AttemptTimeout time.Duration

	mu sync.Mutex
	p  *Proposer
}

// Do runs a change and returns the register's value after it.
func (c *Client) Do(ctx context.Context, change Change) (Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.p == nil {
		c.p = &Proposer{Name: c.Name, Voters: c.Voters}
	}
	timeout, attempt := c.Timeout, c.AttemptTimeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	if attempt <= 0 {
		attempt = 800 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	replies := make(chan Msg, 4*len(c.Voters))
	send := func(msgs []Msg) {
		for _, m := range msgs {
			go func(m Msg) {
				r, err := c.Transport.Send(ctx, m.To, m)
				if err != nil {
					return
				}
				select {
				case replies <- r:
				case <-ctx.Done():
				}
			}(m)
		}
	}
	p := c.p
	send(p.Start(c.Key, change))
	next := time.NewTimer(attempt)
	defer next.Stop()
	for {
		select {
		case r := <-replies:
			out, res := p.Handle(r)
			if res != nil {
				return *res, nil
			}
			send(out)
			if p.Refused() {
				// Outbid: again shortly, with a higher ballot, after a random wait so that two
				// proposers do not keep outbidding each other.
				next.Reset(time.Duration(5+rand.IntN(55)) * time.Millisecond)
			}
		case <-next.C:
			send(p.Retry())
			next.Reset(attempt)
		case <-ctx.Done():
			p.Abandon()
			return Result{}, ErrNoMajority
		}
	}
}

// Heartbeats is a voter's record of when it last heard each register's primary, on this process's
// monotonic clock, by register and sending node: after a takeover the old primary may still send
// some, and they must not keep the new one's lease alive.
type Heartbeats struct {
	mu      sync.Mutex
	started time.Time
	heard   map[[2]string]time.Time
}

// NewHeartbeats starts a record.
func NewHeartbeats() *Heartbeats {
	return &Heartbeats{started: time.Now(), heard: map[[2]string]time.Time{}}
}

// Heard records a heartbeat for key from the node from.
func (h *Heartbeats) Heard(key, from string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.heard[[2]string{key, from}] = time.Now()
}

// Age is how long since this voter heard node from as the primary of key. A voter that has not
// heard it since it started counts from its start: a voter that just restarted must not make a
// healthy primary look lost (it could only cause a needless takeover, never an unsafe one).
func (h *Heartbeats) Age(key, from string) time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	at, ok := h.heard[[2]string{key, from}]
	if !ok {
		return time.Since(h.started)
	}
	return time.Since(at)
}

// Forget drops what was heard for key.
func (h *Heartbeats) Forget(key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for k := range h.heard {
		if k[0] == key {
			delete(h.heard, k)
		}
	}
}
