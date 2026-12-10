package takeover

import (
	"errors"
	"testing"
)

// cluster runs proposers against acceptors over a network that delivers everything at once, in
// order, except to the voters listed as down.
type cluster struct {
	acc  map[string]*Acceptor
	down map[string]bool
}

func newCluster(voters ...string) *cluster {
	c := &cluster{acc: map[string]*Acceptor{}, down: map[string]bool{}}
	for _, v := range voters {
		c.acc[v] = &Acceptor{Name: v, Store: NewMemStore()}
	}
	return c
}

func (c *cluster) run(p *Proposer, ch Change) (*Result, bool) {
	queue := p.Start("db", ch)
	for i := 0; i < 100 && len(queue) > 0; i++ {
		var next []Msg
		for _, m := range queue {
			if c.down[m.To] {
				continue
			}
			reply, ok := c.acc[m.To].Handle(m)
			if !ok {
				continue
			}
			out, res := p.Handle(reply)
			if res != nil {
				return res, true
			}
			next = append(next, out...)
		}
		if len(next) == 0 && p.Refused() {
			next = p.Retry()
		}
		queue = next
	}
	p.Abandon()
	return nil, false
}

func TestRegisterChanges(t *testing.T) {
	c := newCluster("a", "b", "w")
	pa := &Proposer{Name: "a", Voters: []string{"a", "b", "w"}}
	cp := &Proposer{Name: "cp", Voters: []string{"a", "b", "w"}}

	if res, ok := c.run(cp, Read()); !ok || res.Has {
		t.Fatalf("an empty register read as %+v", res)
	}
	if res, _ := c.run(cp, Init("a", Sync)); !res.Applied || res.Value != (State{Epoch: 1, Primary: "a", Mode: Sync, Version: 1}) {
		t.Fatalf("init: %+v", res)
	}
	if res, _ := c.run(cp, Init("b", Sync)); res.Applied || res.Value.Primary != "a" {
		t.Fatalf("a second init changed it: %+v", res)
	}
	// The primary may commit alone; while it may, its standby is not promoted.
	if res, _ := c.run(pa, AskAlone("a")); !res.Applied || res.Value.Mode != Alone {
		t.Fatalf("ask alone: %+v", res)
	}
	if res, _ := c.run(cp, TakeOver("a", "b")); res.Applied || res.Value.Primary != "a" {
		t.Fatalf("taken over while the primary may commit alone: %+v", res)
	}
	if res, _ := c.run(pa, RecordSync("a")); !res.Applied || res.Value.Mode != Sync {
		t.Fatalf("record sync: %+v", res)
	}
	// With one voter down a majority still decides.
	c.down["a"] = true
	res, ok := c.run(cp, TakeOver("a", "b"))
	if !ok || !res.Applied || res.Value != (State{Epoch: 2, Primary: "b", Mode: Alone, Version: 4}) {
		t.Fatalf("takeover: %+v", res)
	}
	// The replaced primary cannot ask to commit alone any more, and reads the takeover.
	c.down["a"], c.down["w"] = false, true
	if res, _ := c.run(pa, AskAlone("a")); res.Applied || res.Value.Primary != "b" {
		t.Fatalf("the old primary was let alone: %+v", res)
	}
	// Without a majority nothing is decided.
	c.down["b"] = true
	if _, ok := c.run(cp, Read()); ok {
		t.Fatal("a read finished with one voter of three")
	}
}

// Two proposers outbidding each other still end with one history.
func TestRegisterContention(t *testing.T) {
	c := newCluster("a", "b", "w")
	p1 := &Proposer{Name: "p1", Voters: []string{"a", "b", "w"}}
	p2 := &Proposer{Name: "p2", Voters: []string{"a", "b", "w"}}
	if res, _ := c.run(p1, Init("a", Sync)); !res.Applied {
		t.Fatal("init")
	}
	// p2 prepares with a higher ballot between p1's prepare and accept.
	out := p1.Start("db", AskAlone("a"))
	for _, m := range out {
		reply, _ := c.acc[m.To].Handle(m)
		out2, _ := p1.Handle(reply)
		if len(out2) > 0 {
			if res, _ := c.run(p2, TakeOver("a", "b")); !res.Applied {
				t.Fatalf("p2's takeover: %+v", res)
			}
			for _, a := range out2 {
				reply, _ := c.acc[a.To].Handle(a)
				if reply.Kind != KindNack {
					t.Fatalf("an accept of an outbid ballot was taken: %+v", reply)
				}
				p1.Handle(reply)
			}
			break
		}
	}
	if !p1.Refused() {
		t.Fatal("p1 was not told it was outbid")
	}
	p1.Abandon()
	if res, _ := c.run(p1, AskAlone("a")); res.Applied || res.Value.Primary != "b" {
		t.Fatalf("the retried change did not see the takeover: %+v", res)
	}
}

func TestGate(t *testing.T) {
	var kept []uint64
	g := NewGate(2, func(e uint64) error { kept = append(kept, e); return nil })
	ran := 0
	act := func() error { ran++; return nil }

	if err := g.Admit(Command{Kind: "promote", Epoch: 1, Primary: "b"}, act); !errors.Is(err, ErrStale) || ran != 0 {
		t.Fatalf("an older command ran: %v", err)
	}
	if err := g.Verify(Command{Kind: "rebuild", Epoch: 2, Primary: "a"}, State{Epoch: 3, Primary: "b"}); !errors.Is(err, ErrStale) {
		t.Fatalf("a command the register no longer supports passed: %v", err)
	}
	if g.Epoch() != 3 || kept[len(kept)-1] != 3 {
		t.Fatalf("the epoch read was not kept: %d %v", g.Epoch(), kept)
	}
	// Checked at epoch 3, then a later takeover is seen: the act is refused.
	c := Command{Kind: "rebuild", Epoch: 3, Primary: "b"}
	if err := g.Verify(c, State{Epoch: 3, Primary: "b"}); err != nil {
		t.Fatal(err)
	}
	_ = g.Observe(4)
	if err := g.Admit(c, act); !errors.Is(err, ErrStale) || ran != 0 {
		t.Fatalf("a command checked before a takeover ran after it: %v", err)
	}
	if err := g.Admit(Command{Kind: "start", Epoch: 4, Primary: "a"}, act); err != nil || ran != 1 {
		t.Fatalf("a current command was refused: %v", err)
	}
	// The epoch is kept before the act; a failure to keep it runs nothing.
	g = NewGate(1, func(uint64) error { return errors.New("disk full") })
	if err := g.Admit(Command{Epoch: 2}, act); err == nil || ran != 1 {
		t.Fatal("acted without keeping the epoch")
	}
}
