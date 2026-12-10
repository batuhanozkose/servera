package takeover

import (
	"errors"
	"testing"
	"time"
)

type fakePG struct {
	obs      Observation
	obsErr   error
	waitErr  error
	markErr  error
	wal      uint64
	stopped  bool
	stops    int
	waitCall int
}

func (f *fakePG) Observe() (Observation, error) { return f.obs, f.obsErr }
func (f *fakePG) StopWaiting() error            { f.obs.WaitsForStandby = false; f.stops++; return nil }
func (f *fakePG) WaitAgain() (uint64, error) {
	f.waitCall++
	f.obs.WaitsForStandby = true
	if f.waitErr != nil {
		return 0, f.waitErr
	}
	return f.wal, nil
}
func (f *fakePG) Mark() (uint64, error) {
	if f.markErr != nil {
		return 0, f.markErr
	}
	return f.wal, nil
}
func (f *fakePG) Stop() { f.stopped = true }

func newTestGuard(pg *fakePG) (*Guard, time.Time) {
	g := &Guard{Self: "a", Key: "k", PG: pg, Cfg: GuardConfig{AloneAfter: 10 * time.Second, SyncAfter: 10 * time.Second, FenceAfter: 10 * time.Second, ReadEvery: 2 * time.Second}}
	return g, time.Unix(1000, 0)
}

// step runs Next and answers its operation with the register value next would have.
func step(t *testing.T, g *Guard, now time.Time, reg *State) string {
	t.Helper()
	c, name := g.Next(now)
	if c == nil {
		return ""
	}
	v, apply := c(*reg, true)
	if apply {
		v.Version = reg.Version + 1
		*reg = v
	}
	g.Done(now, Result{Value: *reg, Has: true, Applied: apply})
	return name
}

// Waiting again, catching up: the standby goes away. Commits must not wait for it.
func TestGuardGivesUpCatchingUpWhenTheStandbyGoes(t *testing.T) {
	pg := &fakePG{obs: Observation{WaitsForStandby: false, Standby: Standby{Streaming: true, Flushed: 50}}, wal: 100}
	g, now := newTestGuard(pg)
	reg := State{Epoch: 1, Primary: "a", Mode: Alone, Version: 1}
	for i := 0; i < 6; i++ { // reads the register every 2 s; after 10 s of streaming, waits again
		step(t, g, now, &reg)
		now = now.Add(2 * time.Second)
	}
	if !g.waiting || g.mark != 100 || !pg.obs.WaitsForStandby {
		t.Fatalf("did not wait again with mark 100: waiting %v mark %d", g.waiting, g.mark)
	}
	// The standby stops streaming before it reached the mark.
	pg.obs.Standby.Streaming = false
	for i := 0; i < 6; i++ {
		now = now.Add(2 * time.Second)
		step(t, g, now, &reg)
	}
	if pg.obs.WaitsForStandby || g.waiting {
		t.Fatalf("commits still wait for a standby that is gone (waits %v, waiting %v)", pg.obs.WaitsForStandby, g.waiting)
	}
	if reg.Mode != Alone {
		t.Fatalf("register: %v", reg)
	}
}

// The database cannot be read: the guard changes nothing, but keeps reading the register.
func TestGuardWithTheDatabaseDown(t *testing.T) {
	pg := &fakePG{obs: Observation{WaitsForStandby: true}, obsErr: errors.New("not running")}
	g, now := newTestGuard(pg)
	reg := State{Epoch: 1, Primary: "a", Mode: Sync, Version: 1}
	for i := 0; i < 10; i++ {
		now = now.Add(2 * time.Second)
		if name := step(t, g, now, &reg); name != "" && name != "read" {
			t.Fatalf("acted without seeing the database: %s", name)
		}
	}
	if reg.Mode != Sync || pg.stops != 0 || pg.stopped {
		t.Fatalf("changed something: %v", reg)
	}
}

// Turning waiting on fails half-way: the guard never takes a mark it did not get, and records Sync
// only after a mark from a database that waits.
func TestGuardMarkOnlyWhenWaiting(t *testing.T) {
	pg := &fakePG{obs: Observation{Standby: Standby{Streaming: true, Flushed: 0}}, wal: 40, waitErr: errors.New("checkpoint failed")}
	g, now := newTestGuard(pg)
	reg := State{Epoch: 1, Primary: "a", Mode: Alone, Version: 1}
	for i := 0; i < 6; i++ {
		step(t, g, now, &reg)
		now = now.Add(2 * time.Second)
	}
	if pg.waitCall == 0 || g.waiting {
		t.Fatalf("waiting with a mark it did not get (tried %d)", pg.waitCall)
	}
	// The database waits now (the setting took), the mark is read in the next step.
	pg.waitErr, pg.markErr = nil, errors.New("not answering")
	now = now.Add(time.Second)
	step(t, g, now, &reg)
	if g.waiting {
		t.Fatal("waiting without a mark")
	}
	pg.markErr = nil
	now = now.Add(time.Second)
	step(t, g, now, &reg)
	if !g.waiting || g.mark != 40 {
		t.Fatalf("waiting %v mark %d", g.waiting, g.mark)
	}
	now = now.Add(time.Second)
	if step(t, g, now, &reg); reg.Mode == Sync {
		t.Fatal("recorded Sync before the standby reached the mark")
	}
	pg.obs.Standby.Flushed = 40
	now = now.Add(time.Second)
	if name := step(t, g, now, &reg); name != "record-sync" || reg.Mode != Sync {
		t.Fatalf("%s %v", name, reg)
	}
}

func TestGuardFences(t *testing.T) {
	pg := &fakePG{obs: Observation{WaitsForStandby: true, Standby: Standby{Streaming: true}}}
	g, now := newTestGuard(pg)
	reg := State{Epoch: 2, Primary: "b", Mode: Alone, Version: 3}
	step(t, g, now, &reg)
	if !pg.stopped || !g.Fenced() {
		t.Fatal("a primary the register no longer names kept running")
	}

	// No majority answers: an operation hangs, and the guard stops the database in time anyway.
	pg = &fakePG{obs: Observation{WaitsForStandby: true, Standby: Standby{Streaming: true}}}
	g, now = newTestGuard(pg)
	if c, _ := g.Next(now); c == nil {
		t.Fatal("no read")
	}
	now = now.Add(11 * time.Second)
	g.Next(now)
	if !pg.stopped {
		t.Fatal("cut off from the majority, the database kept running")
	}
}
