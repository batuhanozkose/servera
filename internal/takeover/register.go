// Package takeover is the automatic takeover of a Postgres database by its standby (ADR 0033): a
// register kept by a majority of the installation's agents with CASPaxos, the primary's guard that
// keeps the database's waiting for its standby in step with it, and the takeover decision.
//
// Everything here is a state machine driven by messages and ticks, with no goroutines, network or
// clock of its own: the agent drives it over the mesh, and the simulation tests drive it through
// thousands of random schedules of partitions, delays, pauses and restarts (docs/formal holds the
// TLA+ models of the same protocols).
package takeover

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
)

// Mode says whether the primary may commit without its standby.
type Mode string

const (
	// Sync: commits wait for the standby, and the standby may be promoted.
	Sync Mode = "sync"
	// Alone: the primary may commit without its standby, and the standby may not be promoted.
	Alone Mode = "alone"
)

// State is the register's value for one database.
type State struct {
	Epoch   uint64 `json:"epoch"`   // takeovers so far
	Primary string `json:"primary"` // the node whose database is the primary
	Mode    Mode   `json:"mode"`
	// Version counts the changes applied; a read writes the value back unchanged.
	Version uint64 `json:"version"`
}

func (s State) String() string {
	return fmt.Sprintf("v%d epoch %d primary %s %s", s.Version, s.Epoch, s.Primary, s.Mode)
}

// Ballot orders proposals: a counter, then the proposer's name to make it unique.
type Ballot struct {
	N    uint64 `json:"n"`
	Node string `json:"node"`
}

// Less orders ballots.
func (b Ballot) Less(o Ballot) bool {
	if b.N != o.N {
		return b.N < o.N
	}
	return b.Node < o.Node
}

// Kind is a message's kind.
type Kind string

const (
	KindPrepare  Kind = "prepare"
	KindPromise  Kind = "promise"
	KindAccept   Kind = "accept"
	KindAccepted Kind = "accepted"
	KindNack     Kind = "nack"
)

// Msg is a message between a proposer and an acceptor.
type Msg struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Kind   Kind   `json:"kind"`
	Key    string `json:"key"`
	Op     uint64 `json:"op"` // the proposer's operation, to match replies
	Ballot Ballot `json:"ballot"`
	// A promise carries what the acceptor accepted last; an accept carries the value.
	AcceptedBallot Ballot `json:"acceptedBallot"`
	Value          State  `json:"value"`
	HasValue       bool   `json:"hasValue"`
}

// AcceptorState is what an acceptor keeps for one key. It must be on disk before the acceptor
// answers: an acceptor that forgot a promise after a restart could let two values be chosen.
type AcceptorState struct {
	Promised Ballot `json:"promised"`
	Accepted Ballot `json:"accepted"`
	Value    State  `json:"value"`
	HasValue bool   `json:"hasValue"`
}

// Store keeps acceptor state durably.
type Store interface {
	Load(key string) (AcceptorState, error)
	Save(key string, st AcceptorState) error
}

// MemStore is a Store in memory (tests: it survives a simulated restart of its node).
type MemStore struct {
	mu sync.Mutex
	m  map[string]AcceptorState
}

func NewMemStore() *MemStore { return &MemStore{m: map[string]AcceptorState{}} }

func (s *MemStore) Load(key string) (AcceptorState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[key], nil
}

func (s *MemStore) Save(key string, st AcceptorState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key] = st
	return nil
}

// Acceptor is one voter's part of the register.
type Acceptor struct {
	Name  string
	Store Store
	mu    sync.Mutex
}

// Handle answers a prepare or an accept. It returns false when it cannot answer (its store
// failed): the proposer then counts it as not answering.
func (a *Acceptor) Handle(m Msg) (Msg, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st, err := a.Store.Load(m.Key)
	if err != nil {
		return Msg{}, false
	}
	reply := Msg{From: a.Name, To: m.From, Key: m.Key, Op: m.Op, Ballot: m.Ballot}
	switch m.Kind {
	case KindPrepare:
		// A repeated prepare of the same ballot is promised again: ballots are unique, so it
		// is the same proposer asking again.
		if m.Ballot.Less(st.Promised) {
			reply.Kind, reply.AcceptedBallot = KindNack, st.Promised
			return reply, true
		}
		st.Promised = m.Ballot
		if err := a.Store.Save(m.Key, st); err != nil {
			return Msg{}, false
		}
		reply.Kind, reply.AcceptedBallot, reply.Value, reply.HasValue = KindPromise, st.Accepted, st.Value, st.HasValue
		return reply, true
	case KindAccept:
		if m.Ballot.Less(st.Promised) {
			reply.Kind, reply.AcceptedBallot = KindNack, st.Promised
			return reply, true
		}
		st.Promised, st.Accepted, st.Value, st.HasValue = m.Ballot, m.Ballot, m.Value, true
		if err := a.Store.Save(m.Key, st); err != nil {
			return Msg{}, false
		}
		reply.Kind = KindAccepted
		return reply, true
	}
	return Msg{}, false
}

// Change computes the register's next value from its current one (has is false while it was
// never written). It returns the value and whether it changes anything; a change that does not
// apply writes the current value back unchanged, so that what it read is the latest value
// (a linearizable read).
type Change func(cur State, has bool) (next State, apply bool)

// Result is the outcome of a change.
type Result struct {
	Key     string
	Value   State // the register's value after the operation
	Has     bool
	Applied bool // the change applied (false: it did not, and Value is what it found)
}

// Proposer runs one change at a time on a register, as a state machine: Start sends the
// prepares, Handle takes the replies, Retry starts again with a higher ballot after a timeout or
// a refusal. The driver delivers messages and calls Retry when an operation takes too long.
//
// Name must be unique among all proposers there ever were, including earlier runs of the same
// process (Incarnation): a ballot must never be used twice, or two values could be accepted at one
// ballot.
type Proposer struct {
	Name   string
	Voters []string

	counter uint64
	nextOp  uint64
	op      *operation
}

type operation struct {
	id       uint64
	key      string
	change   Change
	ballot   Ballot
	phase    Kind // KindPrepare or KindAccept
	promises map[string]Msg
	accepts  map[string]bool
	next     State
	has      bool
	applied  bool
	refused  bool
}

// Majority is how many voters make a majority.
func (p *Proposer) Majority() int { return len(p.Voters)/2 + 1 }

// Busy says whether an operation is under way.
func (p *Proposer) Busy() bool { return p.op != nil }

// Refused says whether the operation was refused by a voter that promised a higher ballot: the
// driver should Retry it (after a short random wait, so two proposers do not keep outbidding each
// other).
func (p *Proposer) Refused() bool { return p.op != nil && p.op.refused }

// Start begins a change and returns the prepares to send.
func (p *Proposer) Start(key string, change Change) []Msg {
	p.nextOp++
	p.op = &operation{id: p.nextOp, key: key, change: change}
	return p.prepare()
}

// Abandon gives the operation up: its outcome is unknown (it may still apply).
func (p *Proposer) Abandon() { p.op = nil }

// Retry starts the operation again with a higher ballot.
func (p *Proposer) Retry() []Msg {
	if p.op == nil {
		return nil
	}
	return p.prepare()
}

func (p *Proposer) prepare() []Msg {
	p.counter++
	o := p.op
	p.nextOp++
	o.id = p.nextOp // replies to the previous attempt are ignored
	o.ballot = Ballot{N: p.counter, Node: p.Name}
	o.phase, o.refused = KindPrepare, false
	o.promises, o.accepts = map[string]Msg{}, map[string]bool{}
	out := make([]Msg, 0, len(p.Voters))
	for _, v := range p.Voters {
		out = append(out, Msg{From: p.Name, To: v, Kind: KindPrepare, Key: o.key, Op: o.id, Ballot: o.ballot})
	}
	return out
}

// Handle takes a reply. It returns the messages to send next, and the result once the change
// is decided.
func (p *Proposer) Handle(m Msg) ([]Msg, *Result) {
	o := p.op
	if o == nil || m.Op != o.id || m.Key != o.key || m.Ballot != o.ballot {
		return nil, nil // late, duplicated or for an earlier attempt
	}
	switch m.Kind {
	case KindNack:
		if o.ballot.Less(m.AcceptedBallot) && p.counter < m.AcceptedBallot.N {
			p.counter = m.AcceptedBallot.N
		}
		o.refused = true
		return nil, nil
	case KindPromise:
		if o.phase != KindPrepare {
			return nil, nil
		}
		o.promises[m.From] = m
		if len(o.promises) < p.Majority() {
			return nil, nil
		}
		// The newest value among a majority: whatever was chosen before is among them.
		var cur State
		var curBallot Ballot
		has := false
		for _, pr := range o.promises {
			if pr.HasValue && (!has || curBallot.Less(pr.AcceptedBallot)) {
				cur, curBallot, has = pr.Value, pr.AcceptedBallot, true
			}
		}
		next, apply := o.change(cur, has)
		if apply {
			next.Version = cur.Version + 1
		} else {
			next = cur
		}
		o.next, o.has, o.applied = next, has || apply, apply
		if !has && !apply {
			// Nothing to write back: the register was never written, and this does not write it.
			p.op = nil
			return nil, &Result{Key: o.key}
		}
		o.phase = KindAccept
		out := make([]Msg, 0, len(p.Voters))
		for _, v := range p.Voters {
			out = append(out, Msg{From: p.Name, To: v, Kind: KindAccept, Key: o.key, Op: o.id, Ballot: o.ballot, Value: next, HasValue: true})
		}
		return out, nil
	case KindAccepted:
		if o.phase != KindAccept {
			return nil, nil
		}
		o.accepts[m.From] = true
		if len(o.accepts) < p.Majority() {
			return nil, nil
		}
		p.op = nil
		return nil, &Result{Key: o.key, Value: o.next, Has: o.has, Applied: o.applied}
	}
	return nil, nil
}

// Incarnation is a proposer name unique to this run of the process: name and random bits.
func Incarnation(name string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return name + "#" + hex.EncodeToString(b)
}
