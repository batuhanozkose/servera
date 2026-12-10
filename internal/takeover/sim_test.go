package takeover

import (
	"container/heap"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A deterministic simulation of ADR 0033 (the tests below): two data nodes and a witness, each
// with an agent that is a voter; a simulated Postgres on the data nodes, with streaming
// replication and synchronous commits; clients writing numbered rows; the control plane on the
// witness, trying takeovers when the lease runs out (and sometimes at any moment). Virtual time,
// one random seed per run. Faults: partitions in one or both directions, paused nodes, messages
// lost, duplicated or late, agents restarted mid-operation, the control plane crashing between two
// steps of a takeover.
//
// After every event it checks the two properties of docs/formal: every acknowledged write is on
// the node the register names as the primary, and the register's chosen values never fork. At the
// end, with the faults gone, a write must be acknowledged again (no state the protocol cannot leave).

const simKey = "db"

var dataNodes = []string{"a", "b"}
var voterNodes = []string{"a", "b", "w"}

type simCfg struct {
	duration       time.Duration
	flawAlone      bool // the guard stops waiting for the standby on its own
	flawNoCatchUp  bool // the guard records Sync before the standby caught up
	flawStale      bool // agents carry out the control plane's commands without the gate
	noFaults       bool
	eagerTakeovers bool // the control plane also tries takeovers while the lease holds
}

type event struct {
	at  time.Time
	seq int
	fn  func()
}

type eventQueue []*event

func (q eventQueue) Len() int { return len(q) }
func (q eventQueue) Less(i, j int) bool {
	if !q[i].at.Equal(q[j].at) {
		return q[i].at.Before(q[j].at)
	}
	return q[i].seq < q[j].seq
}
func (q eventQueue) Swap(i, j int)       { q[i], q[j] = q[j], q[i] }
func (q *eventQueue) Push(x any)         { *q = append(*q, x.(*event)) }
func (q *eventQueue) Pop() any           { old := *q; e := old[len(old)-1]; *q = old[:len(old)-1]; return e }
func (q eventQueue) peekTime() time.Time { return q[0].at }

type pendingWrite struct {
	w   int
	pos int
}

// spg is a simulated Postgres on a data node.
type spg struct {
	s         *sim
	node      string
	role      string // primary, standby, stopped
	wal       []int
	has       map[int]bool
	waits     bool
	upstream  string
	flushed   uint64 // the standby's flush position, as this primary knows it
	lastFlush time.Time
	pending   []pendingWrite
}

func (p *spg) Observe() (Observation, error) {
	if p.role != "primary" {
		return Observation{}, fmt.Errorf("%s is not a primary", p.node)
	}
	return Observation{WaitsForStandby: p.waits, Standby: Standby{Streaming: p.s.now.Sub(p.lastFlush) < time.Second, Flushed: p.flushed}}, nil
}
func (p *spg) StopWaiting() error {
	p.waits = false
	p.s.tracef("%s stops waiting for its standby", p.node)
	p.ackUpTo(len(p.wal)) // waiting commits complete at once
	return nil
}
func (p *spg) WaitAgain() (uint64, error) {
	p.waits = true
	p.s.tracef("%s waits for its standby again (mark %d)", p.node, len(p.wal))
	return uint64(len(p.wal)), nil
}
func (p *spg) Mark() (uint64, error) { return uint64(len(p.wal)), nil }
func (p *spg) Stop() {
	p.s.tracef("%s stops its database", p.node)
	p.role, p.pending = "stopped", nil
}

func (p *spg) append(w int) {
	p.wal = append(p.wal, w)
	p.has[w] = true
}

func (p *spg) setWAL(wal []int) {
	p.wal = slices.Clone(wal)
	p.has = map[int]bool{}
	for _, w := range p.wal {
		p.has[w] = true
	}
}

// ackUpTo acknowledges the pending writes at or before pos.
func (p *spg) ackUpTo(pos int) {
	keep := p.pending[:0]
	for _, pw := range p.pending {
		if pw.pos <= pos {
			p.s.ack(p.node, pw.w)
		} else {
			keep = append(keep, pw)
		}
	}
	p.pending = keep
}

type snode struct {
	name  string
	acc   *Acceptor
	store *MemStore
	heard time.Time // the last heartbeat from the database's primary (volatile)
	// data nodes
	pg     *spg
	guard  *Guard
	gprop  *Proposer
	gop    uint64 // the guard's operation, to time it out
	gstart time.Time
	// the agent's side of the control plane's commands
	gate   *Gate
	xprop  *Proposer
	xstart time.Time
}

type cpState struct {
	prop      *Proposer
	op        string
	opID      uint64
	opStart   time.Time
	retries   int
	promoteTo string
	promoteAt uint64 // the epoch of the takeover to finish
	state     State
	known     bool
	ages      map[string]time.Duration
	agesAt    map[string]time.Time
	down      bool
}

type sim struct {
	t        *testing.T
	cfg      simCfg
	rng      *rand.Rand
	now      time.Time
	start    time.Time
	seq      int
	q        eventQueue
	nodes    map[string]*snode
	cut      map[[2]string]bool // messages from [0] to [1] are lost
	paused   map[string]time.Time
	cp       *cpState
	nextW    int
	acked    map[int]string
	chosen   map[uint64]State
	latest   State
	trace    []string
	failed   string
	takeover int
	// incarnation numbers proposers, so that a restart gives a new name
	incarnation int
}

func (s *sim) tracef(format string, args ...any) {
	s.trace = append(s.trace, fmt.Sprintf("%8.3fs ", s.now.Sub(s.start).Seconds())+fmt.Sprintf(format, args...))
	if len(s.trace) > 400 && os.Getenv("TAKEOVER_TRACE") == "" {
		s.trace = s.trace[len(s.trace)-300:]
	}
}

func (s *sim) at(d time.Duration, fn func()) {
	s.seq++
	heap.Push(&s.q, &event{at: s.now.Add(d), seq: s.seq, fn: fn})
}

func (s *sim) jitter(min, max time.Duration) time.Duration {
	return min + time.Duration(s.rng.Int63n(int64(max-min)+1))
}

func (s *sim) isPaused(n string) bool { return s.now.Before(s.paused[n]) }

// send delivers fn on node to, after a network delay, unless the link drops it. A message to a
// paused node waits until it runs again.
func (s *sim) send(from, to string, fn func()) {
	if s.cut[[2]string{from, to}] {
		return
	}
	if !s.cfg.noFaults && s.rng.Float64() < 0.02 {
		return // lost
	}
	copies := 1
	if !s.cfg.noFaults && s.rng.Float64() < 0.02 {
		copies = 2 // duplicated
	}
	for i := 0; i < copies; i++ {
		d := s.jitter(time.Millisecond, 20*time.Millisecond)
		if !s.cfg.noFaults && s.rng.Float64() < 0.03 {
			d = s.jitter(200*time.Millisecond, 1500*time.Millisecond) // late
		}
		s.at(d, func() { s.deliver(to, fn) })
	}
}

func (s *sim) deliver(to string, fn func()) {
	if s.isPaused(to) {
		s.at(s.paused[to].Sub(s.now)+time.Millisecond, func() { s.deliver(to, fn) })
		return
	}
	fn()
}

func newSim(t *testing.T, seed int64, cfg simCfg) *sim {
	s := &sim{t: t, cfg: cfg, rng: rand.New(rand.NewSource(seed)), cut: map[[2]string]bool{}, paused: map[string]time.Time{},
		nodes: map[string]*snode{}, acked: map[int]string{}, chosen: map[uint64]State{}}
	s.now = time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	s.start = s.now
	for _, n := range voterNodes {
		st := NewMemStore()
		s.nodes[n] = &snode{name: n, store: st, acc: &Acceptor{Name: n, Store: st}}
	}
	for _, n := range dataNodes {
		p := &spg{s: s, node: n, role: "standby", upstream: "a", has: map[int]bool{}}
		s.nodes[n].pg = p
		s.nodes[n].gate = NewGate(1, nil) // kept across agent restarts: it is on disk
		s.nodes[n].xprop = &Proposer{Name: n + "-exec", Voters: voterNodes}
	}
	s.nodes["a"].pg.role, s.nodes["a"].pg.upstream, s.nodes["a"].pg.waits = "primary", "a", true
	// Automatic takeover was turned on while the standby followed in sync.
	for _, n := range voterNodes {
		_ = s.nodes[n].store.Save(simKey, AcceptorState{Promised: Ballot{N: 1, Node: "init"}, Accepted: Ballot{N: 1, Node: "init"},
			Value: State{Epoch: 1, Primary: "a", Mode: Sync, Version: 1}, HasValue: true})
	}
	s.chosen[1] = State{Epoch: 1, Primary: "a", Mode: Sync, Version: 1}
	s.latest = s.chosen[1]
	s.newGuard("a")
	s.cp = &cpState{prop: &Proposer{Name: "cp", Voters: voterNodes}, ages: map[string]time.Duration{}, agesAt: map[string]time.Time{}}
	return s
}

func (s *sim) newGuard(n string) {
	nd := s.nodes[n]
	if nd.gprop != nil {
		nd.gprop.Abandon()
	}
	s.incarnation++
	nd.gprop = &Proposer{Name: fmt.Sprintf("%s#%d", n, s.incarnation), Voters: voterNodes} // a restarted agent never reuses a ballot
	cfg := GuardConfig{AloneAfter: 2 * time.Second, SyncAfter: 2 * time.Second, FenceAfter: 3 * time.Second, ReadEvery: 500 * time.Millisecond}
	nd.guard = &Guard{Self: n, Key: simKey, PG: nd.pg, Cfg: cfg, flawAloneOnItsOwn: s.cfg.flawAlone, flawNoCatchUp: s.cfg.flawNoCatchUp}
}

func (s *sim) ack(node string, w int) {
	s.acked[w] = node
	s.tracef("%s acknowledges write %d", node, w)
}

// ---- the register over the simulated network ----

// startOp runs a change from proposer p on node from, and calls done with its result.
func (s *sim) sendAll(from string, msgs []Msg, onReply func(Msg)) {
	for _, m := range msgs {
		to := m.To
		s.send(from, to, func() {
			reply, ok := s.nodes[to].acc.Handle(m)
			if !ok {
				return
			}
			s.send(to, from, func() { onReply(reply) })
		})
	}
}

// ---- the data nodes ----

func (s *sim) guardTick(n string) {
	nd := s.nodes[n]
	defer s.at(s.jitter(150*time.Millisecond, 250*time.Millisecond), func() { s.deliver(n, func() { s.guardTick(n) }) })
	if nd.pg.role != "primary" || nd.guard == nil {
		return
	}
	// Heartbeats to every voter (the lease).
	for _, v := range voterNodes {
		s.send(n, v, func() { s.nodes[v].heard = s.now })
	}
	// An operation that takes too long is retried, then given up.
	if nd.gprop.Busy() && s.now.Sub(nd.gstart) > 800*time.Millisecond {
		if s.now.Sub(nd.gstart) > 3*time.Second {
			nd.gprop.Abandon()
			nd.guard.Failed(s.now)
		} else {
			s.sendAll(n, nd.gprop.Retry(), func(m Msg) { s.guardReply(n, m) })
		}
	}
	c, name := nd.guard.Next(s.now)
	if c == nil || nd.guard.Fenced() {
		return
	}
	s.tracef("%s guard: %s", n, name)
	nd.gstart = s.now
	s.sendAll(n, nd.gprop.Start(simKey, c), func(m Msg) { s.guardReply(n, m) })
}

func (s *sim) guardReply(n string, m Msg) {
	nd := s.nodes[n]
	prop := nd.gprop
	out, res := prop.Handle(m)
	if len(out) > 0 {
		s.sendAll(n, out, func(m Msg) { s.guardReply(n, m) })
	}
	if prop.Refused() {
		s.at(s.jitter(5*time.Millisecond, 60*time.Millisecond), func() {
			if nd.gprop == prop && prop.Refused() {
				s.sendAll(n, prop.Retry(), func(m Msg) { s.guardReply(n, m) })
			}
		})
	}
	if res != nil {
		s.checkResult(*res)
		s.tracef("%s guard result: %v applied=%v", n, res.Value, res.Applied)
		if res.Has {
			_ = nd.gate.Observe(res.Value.Epoch)
		}
		nd.guard.Done(s.now, *res)
	}
}

// replicate streams the primary's WAL to the standby that follows it.
func (s *sim) replicate(n string) {
	defer s.at(50*time.Millisecond, func() { s.deliver(n, func() { s.replicate(n) }) })
	p := s.nodes[n].pg
	if p.role != "primary" {
		return
	}
	for _, o := range dataNodes {
		if o == n {
			continue
		}
		start := int(p.flushed)
		if start > len(p.wal) {
			start = len(p.wal)
		}
		entries := slices.Clone(p.wal[start:])
		s.send(n, o, func() {
			sb := s.nodes[o].pg
			if sb.role != "standby" || sb.upstream != n {
				return
			}
			if len(sb.wal) >= start {
				for i := len(sb.wal) - start; i < len(entries); i++ {
					sb.append(entries[i])
				}
			}
			pos := len(sb.wal)
			s.send(o, n, func() {
				pr := s.nodes[n].pg
				if pr.role != "primary" {
					return
				}
				if uint64(pos) > pr.flushed {
					pr.flushed = uint64(pos)
				}
				pr.lastFlush = s.now
				if pr.waits {
					pr.ackUpTo(int(pr.flushed))
				}
			})
		})
	}
}

// client writes a row on a primary it can reach.
func (s *sim) client() {
	defer s.at(s.jitter(20*time.Millisecond, 80*time.Millisecond), s.client)
	var prim []string
	for _, n := range dataNodes {
		if s.nodes[n].pg.role == "primary" && !s.isPaused(n) {
			prim = append(prim, n)
		}
	}
	if len(prim) == 0 {
		return
	}
	n := prim[s.rng.Intn(len(prim))]
	p := s.nodes[n].pg
	s.nextW++
	p.append(s.nextW)
	if !p.waits {
		s.ack(n, s.nextW)
		return
	}
	p.pending = append(p.pending, pendingWrite{w: s.nextW, pos: len(p.wal)})
	if int(p.flushed) >= len(p.wal) {
		p.ackUpTo(int(p.flushed))
	}
}

// ---- the control plane, on the witness ----

func (s *sim) other(n string) string {
	if n == "a" {
		return "b"
	}
	return "a"
}

func (s *sim) cpTick() {
	defer s.at(s.jitter(300*time.Millisecond, 500*time.Millisecond), func() { s.deliver("w", s.cpTick) })
	cp := s.cp
	if cp.down {
		return
	}
	if cp.prop.Busy() {
		switch {
		case s.now.Sub(cp.opStart) > 3*time.Second:
			cp.prop.Abandon()
			cp.op = ""
		case s.now.Sub(cp.opStart) > 800*time.Millisecond || cp.prop.Refused():
			s.sendAll("w", cp.prop.Retry(), s.cpReply)
		}
		return
	}
	// Ask every voter how long since it heard the primary.
	for _, v := range voterNodes {
		s.send("w", v, func() {
			age := s.now.Sub(s.nodes[v].heard)
			s.send(v, "w", func() { cp.ages[v], cp.agesAt[v] = age, s.now })
		})
	}
	if cp.promoteTo != "" {
		target := cp.promoteTo
		s.command(target, Command{Kind: "promote", Epoch: cp.promoteAt, Primary: target}, func() { s.promote(target) })
	}
	if cp.known {
		cur := cp.state
		// The register's primary is not running: start it (an agent's desired state).
		if p := s.nodes[cur.Primary].pg; p.role == "stopped" && cp.promoteTo == "" {
			s.command(cur.Primary, Command{Kind: "start", Epoch: cur.Epoch, Primary: cur.Primary}, func() { s.restartPrimary(cur.Primary) })
		}
		// A node that is not the primary and does not follow it: a new standby, copied from it.
		o := s.other(cur.Primary)
		if op := s.nodes[o].pg; (op.role != "standby" || op.upstream != cur.Primary) && s.nodes[cur.Primary].pg.role == "primary" && s.rng.Float64() < 0.2 {
			s.command(o, Command{Kind: "rebuild", Epoch: cur.Epoch, Primary: cur.Primary}, func() { s.rebuild(o, cur.Primary) })
		}
		var ages []time.Duration
		for _, v := range voterNodes {
			if s.now.Sub(cp.agesAt[v]) < time.Second {
				ages = append(ages, cp.ages[v])
			}
		}
		eager := s.cfg.eagerTakeovers && s.rng.Float64() < 0.03
		if (LeaseExpired(ages, len(voterNodes), 4*time.Second) || eager) && s.nodes[o].pg.role == "standby" && s.nodes[o].pg.upstream == cur.Primary {
			s.startCP("takeover", TakeOver(cur.Primary, o))
			return
		}
	}
	s.startCP("read", Read())
}

func (s *sim) startCP(op string, c Change) {
	cp := s.cp
	cp.op, cp.opStart = op, s.now
	s.tracef("cp: %s", op)
	s.sendAll("w", cp.prop.Start(simKey, c), s.cpReply)
}

func (s *sim) cpReply(m Msg) {
	cp := s.cp
	if cp.down {
		return
	}
	out, res := cp.prop.Handle(m)
	if len(out) > 0 {
		s.sendAll("w", out, s.cpReply)
	}
	if res == nil {
		return
	}
	s.checkResult(*res)
	s.tracef("cp result (%s): %v applied=%v", cp.op, res.Value, res.Applied)
	cp.state, cp.known = res.Value, res.Has
	if res.Has && s.nodes[res.Value.Primary].pg.role != "primary" {
		cp.promoteTo, cp.promoteAt = res.Value.Primary, res.Value.Epoch // finish a takeover, also one begun before a crash
	}
	if cp.op == "takeover" && res.Applied {
		s.takeover++
	}
	cp.op = ""
}

// command sends a command to n's agent. The agent reads the register through the majority, which
// must still say what the command assumes; some time later (anything can happen in between) it
// acts, through its gate.
func (s *sim) command(n string, c Command, act func()) {
	s.send("w", n, func() {
		nd := s.nodes[n]
		if s.cfg.flawStale {
			s.at(s.jitter(0, 2*time.Second), func() { s.deliver(n, act) })
			return
		}
		if nd.xprop.Busy() {
			if s.now.Sub(nd.xstart) < 3*time.Second {
				return // the control plane sends it again
			}
			nd.xprop.Abandon()
		}
		nd.xstart = s.now
		var onReply func(Msg)
		onReply = func(m Msg) {
			out, res := nd.xprop.Handle(m)
			if len(out) > 0 {
				s.sendAll(n, out, onReply)
			}
			if nd.xprop.Refused() {
				// Outbid: try again shortly with a higher ballot (random, so two proposers do
				// not keep outbidding each other).
				s.at(s.jitter(5*time.Millisecond, 60*time.Millisecond), func() {
					if nd.xprop.Refused() {
						s.sendAll(n, nd.xprop.Retry(), onReply)
					}
				})
			}
			if res == nil || !res.Has {
				return
			}
			s.checkResult(*res)
			if err := nd.gate.Verify(c, res.Value); err != nil {
				s.tracef("%s refuses %s (epoch %d): the register says %v", n, c.Kind, c.Epoch, res.Value)
				return
			}
			s.at(s.jitter(0, 2*time.Second), func() {
				s.deliver(n, func() {
					if err := nd.gate.Admit(c, func() error { act(); return nil }); err != nil {
						s.tracef("%s refuses %s (epoch %d): it knows epoch %d", n, c.Kind, c.Epoch, nd.gate.Epoch())
					}
				})
			})
		}
		s.sendAll(n, nd.xprop.Start(simKey, Read()), onReply)
	})
}

// promote makes the standby on n the primary (pg_promote).
func (s *sim) promote(n string) {
	p := s.nodes[n].pg
	if p.role == "primary" {
		if s.cp.promoteTo == n {
			s.send(n, "w", func() {
				if s.cp.promoteTo == n {
					s.cp.promoteTo = ""
				}
			})
		}
		return
	}
	if p.role == "stopped" {
		// Promoted before, then stopped (fenced while cut off): its data is a primary's, and it
		// starts as one.
		s.restartPrimary(n)
		return
	}
	s.tracef("%s is promoted with %d writes", n, len(p.wal))
	p.role, p.upstream, p.waits, p.flushed, p.pending = "primary", n, false, 0, nil
	s.newGuard(n)
}

// restartPrimary starts the register's primary again after it stopped (fenced while cut off).
func (s *sim) restartPrimary(n string) {
	p := s.nodes[n].pg
	if p.role != "stopped" {
		return
	}
	s.tracef("%s database started again", n)
	p.role, p.upstream, p.flushed = "primary", n, 0
	s.newGuard(n)
}

// rebuild makes n a new standby of primary, with a fresh copy of its data.
func (s *sim) rebuild(n, primary string) {
	pr := s.nodes[primary].pg
	if pr.role != "primary" || s.cut[[2]string{primary, n}] || s.isPaused(primary) {
		return
	}
	p := s.nodes[n].pg
	s.tracef("%s rebuilt as the standby of %s (%d writes)", n, primary, len(pr.wal))
	p.role, p.upstream, p.waits, p.pending, p.flushed = "standby", primary, false, nil, 0
	p.setWAL(pr.wal)
	if s.nodes[n].gprop != nil {
		s.nodes[n].gprop.Abandon()
	}
	s.nodes[n].guard = nil
}

// ---- faults ----

func (s *sim) chaos() {
	defer s.at(s.jitter(500*time.Millisecond, 3*time.Second), s.chaos)
	if s.now.Sub(s.start) > s.cfg.duration {
		return
	}
	all := voterNodes
	switch k := s.rng.Intn(10); {
	case k < 3: // one link, one way or both
		a, b := all[s.rng.Intn(3)], all[s.rng.Intn(3)]
		if a == b {
			return
		}
		both := s.rng.Intn(2) == 0
		d := s.jitter(500*time.Millisecond, 10*time.Second)
		s.tracef("chaos: cut %s→%s (both ways: %v) for %v", a, b, both, d)
		s.cut[[2]string{a, b}] = true
		if both {
			s.cut[[2]string{b, a}] = true
		}
		s.at(d, func() { delete(s.cut, [2]string{a, b}); delete(s.cut, [2]string{b, a}) })
	case k < 5: // a node cut off from everything
		n := all[s.rng.Intn(3)]
		d := s.jitter(time.Second, 12*time.Second)
		s.tracef("chaos: isolate %s for %v", n, d)
		for _, o := range all {
			if o != n {
				s.cut[[2]string{n, o}], s.cut[[2]string{o, n}] = true, true
			}
		}
		s.at(d, func() {
			for _, o := range all {
				delete(s.cut, [2]string{n, o})
				delete(s.cut, [2]string{o, n})
			}
		})
	case k < 7: // a node paused (power cut that comes back, a VM stalled)
		n := all[s.rng.Intn(3)]
		d := s.jitter(500*time.Millisecond, 10*time.Second)
		s.tracef("chaos: pause %s for %v", n, d)
		if until := s.now.Add(d); until.After(s.paused[n]) {
			s.paused[n] = until
		}
	case k < 9: // an agent restarts mid-operation
		n := dataNodes[s.rng.Intn(2)]
		if s.nodes[n].pg.role == "primary" {
			s.tracef("chaos: agent on %s restarts", n)
			s.newGuard(n)
		}
	default: // the control plane crashes, possibly between deciding and promoting
		d := s.jitter(time.Second, 8*time.Second)
		s.tracef("chaos: control plane down for %v", d)
		s.cp.prop.Abandon()
		s.incarnation++
		s.cp = &cpState{prop: &Proposer{Name: fmt.Sprintf("cp#%d", s.incarnation), Voters: voterNodes}, ages: map[string]time.Duration{}, agesAt: map[string]time.Time{}, down: true}
		cp := s.cp
		s.at(d, func() { cp.down = false })
	}
}

// ---- the properties ----

func (s *sim) fail(format string, args ...any) {
	if s.failed == "" {
		s.failed = fmt.Sprintf(format, args...)
	}
}

// checkResult: a result is a chosen value.
func (s *sim) checkResult(r Result) {
	if !r.Has {
		return
	}
	if c, ok := s.chosen[r.Value.Version]; ok && c != r.Value {
		s.fail("a proposer was told %v, but %v was chosen for that version", r.Value, c)
	}
}

// check runs after every event.
func (s *sim) check() {
	// The register: a value accepted by a majority at one ballot is chosen; two chosen values
	// of one version must be the same, and the newest chosen value is the register's value.
	count := map[Ballot]int{}
	val := map[Ballot]State{}
	for _, n := range voterNodes {
		st, _ := s.nodes[n].store.Load(simKey)
		if st.HasValue {
			if v, ok := val[st.Accepted]; ok && v != st.Value {
				s.fail("two values were accepted at ballot %v: %v and %v", st.Accepted, v, st.Value)
			}
			count[st.Accepted]++
			val[st.Accepted] = st.Value
		}
	}
	for b, c := range count {
		if c < len(voterNodes)/2+1 {
			continue
		}
		v := val[b]
		if old, ok := s.chosen[v.Version]; ok && old != v {
			s.fail("the register forked: %v and %v were both chosen", old, v)
		}
		s.chosen[v.Version] = v
		if v.Version > s.latest.Version {
			s.latest = v
		}
	}
	// No acknowledged write is lost: each is on the register's primary.
	p := s.nodes[s.latest.Primary].pg
	for w, by := range s.acked {
		if !p.has[w] {
			s.fail("write %d, acknowledged by %s, is not on %s, the primary (%v)", w, by, s.latest.Primary, s.latest)
			return
		}
	}
}

func (s *sim) run() {
	for _, n := range dataNodes {
		s.at(time.Duration(s.rng.Intn(200))*time.Millisecond, func() { s.deliver(n, func() { s.guardTick(n) }) })
		s.at(time.Duration(s.rng.Intn(50))*time.Millisecond, func() { s.deliver(n, func() { s.replicate(n) }) })
	}
	s.at(100*time.Millisecond, func() { s.deliver("w", s.cpTick) })
	s.at(time.Second, s.client)
	if !s.cfg.noFaults {
		s.at(2*time.Second, s.chaos)
	}
	end := s.start.Add(s.cfg.duration)
	for s.q.Len() > 0 && s.q.peekTime().Before(end) && s.failed == "" {
		e := heap.Pop(&s.q).(*event)
		s.now = e.at
		e.fn()
		s.check()
	}
	if s.failed != "" {
		return
	}
	// The faults end: within a minute some primary must acknowledge new writes again.
	s.cut, s.paused, s.cfg.noFaults = map[[2]string]bool{}, map[string]time.Time{}, true
	before := len(s.acked)
	settle := s.now.Add(60 * time.Second)
	for s.q.Len() > 0 && s.q.peekTime().Before(settle) && s.failed == "" {
		e := heap.Pop(&s.q).(*event)
		s.now = e.at
		e.fn()
		s.check()
	}
	if s.failed == "" && len(s.acked) == before {
		s.fail("no write was acknowledged in the minute after the faults ended (register %v; a %s, b %s)",
			s.latest, s.nodes["a"].pg.role, s.nodes["b"].pg.role)
	}
}

func seeds(t *testing.T, def int) int {
	if v := os.Getenv("TAKEOVER_SEEDS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if testing.Short() || raceOn {
		return max(def/20, 3)
	}
	return def
}

// runSeeds runs the simulation for many seeds and returns the first failure, with its seed.
func runSeeds(t *testing.T, n int, cfg simCfg) (int64, *sim) {
	base := int64(1)
	if v := os.Getenv("TAKEOVER_SEED"); v != "" {
		b, _ := strconv.ParseInt(v, 10, 64)
		base, n = b, 1
	}
	takeovers := 0
	for i := 0; i < n; i++ {
		seed := base + int64(i)
		s := newSim(t, seed, cfg)
		s.run()
		takeovers += s.takeover
		if s.failed != "" {
			return seed, s
		}
	}
	t.Logf("%d runs, %d takeovers, no failure", n, takeovers)
	return 0, nil
}

func TestSimulatedTakeovers(t *testing.T) {
	seed, s := runSeeds(t, seeds(t, 100), simCfg{duration: 90 * time.Second, eagerTakeovers: true})
	if s != nil {
		from := max(0, len(s.trace)-60)
		if os.Getenv("TAKEOVER_TRACE") != "" {
			from = 0
		}
		t.Fatalf("seed %d: %s\nevents:\n%s", seed, s.failed, strings.Join(s.trace[from:], "\n"))
	}
}

// The simulation catches the flawed designs the TLA+ model catches: it is not passing because it
// checks nothing.
func TestSimulationCatchesAPrimaryGoingAloneOnItsOwn(t *testing.T) {
	if raceOn || testing.Short() {
		t.Skip("runs without the race detector (CI: the takeover simulation step)")
	}
	seed, s := runSeeds(t, 200, simCfg{duration: 90 * time.Second, flawAlone: true, eagerTakeovers: true})
	if s == nil {
		t.Fatal("a primary that stops waiting for its standby on its own lost no write in 200 runs")
	}
	if !strings.Contains(s.failed, "is not on") {
		t.Fatalf("seed %d failed otherwise: %s", seed, s.failed)
	}
	t.Logf("caught at seed %d: %s", seed, s.failed)
}

func TestSimulationCatchesSyncBeforeCatchUp(t *testing.T) {
	if raceOn || testing.Short() {
		t.Skip("runs without the race detector (CI: the takeover simulation step)")
	}
	seed, s := runSeeds(t, 200, simCfg{duration: 90 * time.Second, flawNoCatchUp: true, eagerTakeovers: true})
	if s == nil {
		t.Fatal("recording sync before the standby caught up lost no write in 200 runs")
	}
	if !strings.Contains(s.failed, "is not on") {
		t.Fatalf("seed %d failed otherwise: %s", seed, s.failed)
	}
	t.Logf("caught at seed %d: %s", seed, s.failed)
}

func TestSimulationCatchesStaleCommands(t *testing.T) {
	if raceOn || testing.Short() {
		t.Skip("runs without the race detector (CI: the takeover simulation step)")
	}
	seed, s := runSeeds(t, 300, simCfg{duration: 90 * time.Second, flawStale: true, eagerTakeovers: true})
	if s == nil {
		t.Fatal("agents that carry out commands without the gate lost no write in 300 runs")
	}
	t.Logf("caught at seed %d: %s", seed, s.failed)
}

// Without faults, a takeover never happens and every write is acknowledged.
func TestSimulationWithoutFaults(t *testing.T) {
	s := newSim(t, 1, simCfg{duration: 60 * time.Second, noFaults: true})
	s.run()
	if s.failed != "" {
		t.Fatal(s.failed)
	}
	if s.takeover != 0 {
		t.Fatalf("%d takeovers without a fault", s.takeover)
	}
	if len(s.acked) < 500 {
		t.Fatalf("only %d writes acknowledged", len(s.acked))
	}
}
