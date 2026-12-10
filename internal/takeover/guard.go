package takeover

import (
	"time"
)

// The changes the protocol makes to a database's register (ADR 0033, docs/formal/Takeover.tla).

// Init writes the register's first value, when automatic takeover is turned on: mode must say
// what the database does at that moment (Alone if it does not wait for its standby).
func Init(primary string, mode Mode) Change {
	return func(cur State, has bool) (State, bool) {
		if has {
			return cur, false
		}
		return State{Epoch: 1, Primary: primary, Mode: mode}, true
	}
}

// Read changes nothing: it returns the latest value.
func Read() Change {
	return func(cur State, _ bool) (State, bool) { return cur, false }
}

// AskAlone lets the primary self commit without its standby, unless its standby may be promoted
// already (it was taken over) or it may already.
func AskAlone(self string) Change {
	return func(cur State, has bool) (State, bool) {
		if !has || cur.Primary != self || cur.Mode != Sync {
			return cur, false
		}
		cur.Mode = Alone
		return cur, true
	}
}

// RecordSync records that the primary self waits for its standby again, and that the standby has
// everything it acknowledged alone: from now on the standby may be promoted.
func RecordSync(self string) Change {
	return func(cur State, has bool) (State, bool) {
		if !has || cur.Primary != self || cur.Mode != Alone {
			return cur, false
		}
		cur.Mode = Sync
		return cur, true
	}
}

// TakeOver makes to the primary in from's place, only while from waits for its standby: a
// primary that may commit alone is never replaced. The new primary commits alone until it has a
// standby again.
func TakeOver(from, to string) Change {
	return func(cur State, has bool) (State, bool) {
		if !has || cur.Primary != from || cur.Mode != Sync || from == to {
			return cur, false
		}
		return State{Epoch: cur.Epoch + 1, Primary: to, Mode: Alone}, true
	}
}

// Standby is what the primary knows of its standby (pg_stat_replication).
type Standby struct {
	Streaming bool
	Flushed   uint64 // the standby's flush position (flush_lsn)
}

// Observation is what the guard reads from the database at the start of a step.
type Observation struct {
	// WaitsForStandby: synchronous_standby_names is set.
	WaitsForStandby bool
	Standby         Standby
}

// Postgres is the guard's view of the primary's database. Every method may fail (the database is
// not running, or not answering): the guard then changes nothing.
type Postgres interface {
	Observe() (Observation, error)
	// StopWaiting makes commits stop waiting for the standby.
	StopWaiting() error
	// WaitAgain makes commits wait for the standby, and returns the mark: a WAL position before
	// which every commit acknowledged without the standby lies, and after which every commit waits
	// for it. It returns only once the setting is in force for every commit.
	WaitAgain() (mark uint64, err error)
	// Mark is WaitAgain's mark for a database that waits already (the agent restarted between
	// turning waiting on and recording Sync): it too returns only once waiting is in force.
	Mark() (uint64, error)
	// Stop stops the database, so that its clients reconnect to the primary (fencing).
	Stop()
}

// GuardConfig sets the guard's timing. None of it decides safety (ADR 0033): only when things
// happen.
type GuardConfig struct {
	AloneAfter time.Duration // the standby not streaming this long: ask to commit alone
	SyncAfter  time.Duration // the standby streaming this long: wait for it again
	FenceAfter time.Duration // no majority reached this long: stop the database
	ReadEvery  time.Duration // read the register at least this often
}

// DefaultGuardConfig is ADR 0033's timing: the lease is 15 seconds, fencing comes before it. A
// standby is seen not streaming only once the primary's wal_sender_timeout (10 s) noticed it, so
// AloneAfter adds little: commits wait about as long as with ADR 0032's sync guard.
var DefaultGuardConfig = GuardConfig{AloneAfter: 2 * time.Second, SyncAfter: 10 * time.Second, FenceAfter: 10 * time.Second, ReadEvery: 2 * time.Second}

// Guard runs on the primary's node and keeps the database's waiting for its standby in step with
// the register, one operation at a time:
//
//   - it stops waiting for the standby only after the register says Alone (AskAlone);
//   - waiting again, it records Sync only once the standby has flushed everything up to the WAL
//     position at the moment it started waiting (RecordSync);
//   - it stops the database when the register names another primary, or when it has reached no
//     majority for FenceAfter.
//
// Its fields other than the configuration are lost when the agent restarts; it then goes on from
// what the register and the database say.
type Guard struct {
	Self string
	Key  string
	PG   Postgres
	Cfg  GuardConfig

	started      bool
	lastMajority time.Time
	lastRead     time.Time
	badSince     time.Time
	goodSince    time.Time
	waiting      bool   // waiting for the standby again, to record Sync
	mark         uint64 // the WAL position when it started waiting
	state        State  // the register, as last read
	known        bool
	fenced       bool
	pending      string // the operation under way

	// Flawed variants, for the simulation tests to prove they catch them (as the TLA+ model's
	// flawed configurations do): never set outside tests.
	flawAloneOnItsOwn bool // stop waiting for the standby without asking (ADR 0032's sync guard)
	flawNoCatchUp     bool // record Sync without waiting for the standby to catch up
}

// Fenced says whether the guard stopped the database.
func (g *Guard) Fenced() bool { return g.fenced }

// State is the register as the guard last read it.
func (g *Guard) State() (State, bool) { return g.state, g.known }

// Next returns the operation to run now, if any, with its name; the driver runs it on the register
// and calls Done or Failed. Only one runs at a time.
func (g *Guard) Next(now time.Time) (Change, string) {
	if g.fenced {
		return nil, ""
	}
	if !g.started {
		g.started, g.lastMajority, g.lastRead = true, now, time.Time{}
	}
	// Checked while an operation hangs too: a primary cut off from the majority stops in time.
	if now.Sub(g.lastMajority) >= g.Cfg.FenceAfter {
		g.fence()
		return nil, ""
	}
	if g.pending != "" {
		return nil, ""
	}
	obs, err := g.PG.Observe()
	if err != nil {
		// The database cannot be seen: change nothing, keep reading the register.
		if now.Sub(g.lastRead) >= g.Cfg.ReadEvery {
			return g.run(Read(), "read")
		}
		return nil, ""
	}
	sb := obs.Standby
	if sb.Streaming {
		g.badSince = time.Time{}
		if g.goodSince.IsZero() {
			g.goodSince = now
		}
	} else {
		g.goodSince = time.Time{}
		if g.badSince.IsZero() {
			g.badSince = now
		}
	}
	mine := g.known && g.state.Primary == g.Self
	if g.flawAloneOnItsOwn {
		switch {
		case obs.WaitsForStandby && !sb.Streaming && now.Sub(g.badSince) >= g.Cfg.AloneAfter:
			_ = g.PG.StopWaiting()
		case !obs.WaitsForStandby && sb.Streaming && now.Sub(g.goodSince) >= g.Cfg.SyncAfter:
			_, _ = g.PG.WaitAgain()
		}
		if now.Sub(g.lastRead) >= g.Cfg.ReadEvery {
			return g.run(Read(), "read")
		}
		return nil, ""
	}
	if g.flawNoCatchUp && g.waiting {
		g.mark = 0
	}
	switch {
	case obs.WaitsForStandby && g.waiting && sb.Flushed >= g.mark && mine && g.state.Mode == Alone:
		return g.run(RecordSync(g.Self), "record-sync")
	case obs.WaitsForStandby && !sb.Streaming && now.Sub(g.badSince) >= g.Cfg.AloneAfter:
		// The standby is gone, also while it was catching up: commits must not wait for it.
		return g.run(AskAlone(g.Self), "ask-alone")
	case obs.WaitsForStandby && !g.waiting && mine && g.state.Mode == Alone:
		// Allowed to commit alone, yet waiting (the agent restarted between the two, or the
		// standby came back first): record Sync once the standby has everything so far.
		if mark, err := g.PG.Mark(); err == nil {
			g.waiting, g.mark = true, mark
		}
	case !obs.WaitsForStandby && mine && g.state.Mode == Sync:
		// Committing alone while the register says the standby may be promoted: only possible if
		// the register was turned on wrongly. Make the register true at once.
		return g.run(AskAlone(g.Self), "ask-alone")
	case !obs.WaitsForStandby && sb.Streaming && now.Sub(g.goodSince) >= g.Cfg.SyncAfter:
		// Wait for the standby first, then note where the WAL is: everything acknowledged alone
		// is before the mark.
		if mark, err := g.PG.WaitAgain(); err == nil {
			g.waiting, g.mark = true, mark
		}
	}
	if now.Sub(g.lastRead) >= g.Cfg.ReadEvery {
		return g.run(Read(), "read")
	}
	return nil, ""
}

func (g *Guard) run(c Change, name string) (Change, string) {
	g.pending = name
	return c, name
}

// Done takes the outcome of the operation Next returned.
func (g *Guard) Done(now time.Time, res Result) {
	op := g.pending
	g.pending = ""
	g.lastMajority, g.lastRead = now, now
	g.state, g.known = res.Value, res.Has
	if !res.Has {
		return
	}
	if res.Value.Primary != g.Self {
		g.fence()
		return
	}
	switch op {
	case "ask-alone":
		if res.Value.Mode == Alone {
			// If this fails, the database still waits; the next step asks again.
			_ = g.PG.StopWaiting()
			g.waiting = false
		}
	case "record-sync":
		if res.Value.Mode == Sync {
			g.waiting = false
		}
	}
}

// Failed says the operation did not finish (no majority answered in time): its outcome is
// unknown, and the next read tells.
func (g *Guard) Failed(time.Time) { g.pending = "" }

func (g *Guard) fence() {
	if !g.fenced {
		g.fenced = true
		g.PG.Stop()
	}
}

// LeaseExpired says whether a takeover is worth trying: a majority of the voters (ages, one per
// voter that answered) last heard the primary at least lease ago. It never decides whether a
// takeover is safe: TakeOver does.
func LeaseExpired(ages []time.Duration, voters int, lease time.Duration) bool {
	n := 0
	for _, a := range ages {
		if a >= lease {
			n++
		}
	}
	return n >= voters/2+1
}
