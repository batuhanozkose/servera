package takeover

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestFileStore(t *testing.T) {
	dir := t.TempDir()
	s, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	key := "svc/env/1/../../etc"
	if st, err := s.Load(key); err != nil || st.HasValue {
		t.Fatalf("empty: %+v %v", st, err)
	}
	want := AcceptorState{Promised: Ballot{N: 3, Node: "a#1"}, Accepted: Ballot{N: 2, Node: "cp#9"}, Value: State{Epoch: 2, Primary: "b", Mode: Alone, Version: 7}, HasValue: true}
	if err := s.Save(key, want); err != nil {
		t.Fatal(err)
	}
	// Another store on the same directory (the agent restarted) reads it back.
	s2, _ := NewFileStore(dir)
	if got, err := s2.Load(key); err != nil || got != want {
		t.Fatalf("after a restart: %+v %v", got, err)
	}
	// The key cannot leave the directory, and no temporary file is left behind.
	files, _ := os.ReadDir(dir)
	if len(files) != 1 || strings.HasPrefix(files[0].Name(), ".tmp") {
		t.Fatalf("files: %v", files)
	}
	if e, _ := s.Epoch(key); e != 1 {
		t.Fatalf("no epoch kept yet: %d", e)
	}
	_ = s.SaveEpoch(key, 4)
	if e, _ := s2.Epoch(key); e != 4 {
		t.Fatalf("epoch: %d", e)
	}
	// A corrupted file is never read as an empty state: the voter refuses to answer instead.
	_ = os.WriteFile(filepath.Join(dir, files[0].Name()), []byte("{garbage"), 0o600)
	if _, err := s.Load(key); err == nil {
		t.Fatal("read a corrupted state")
	}
	a := &Acceptor{Name: "x", Store: s}
	if _, ok := a.Handle(Msg{Kind: KindPrepare, Key: key, Ballot: Ballot{N: 9, Node: "p"}}); ok {
		t.Fatal("an acceptor answered from a corrupted state")
	}
	if err := s.Forget(key); err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatalf("forget left %v", files)
	}
}

type voterNet struct {
	secret []byte
	srv    map[string]*httptest.Server
	acc    map[string]*Acceptor
	hb     map[string]*Heartbeats
}

func newVoterNet(t *testing.T, names ...string) *voterNet {
	n := &voterNet{secret: []byte("installation-secret"), srv: map[string]*httptest.Server{}, acc: map[string]*Acceptor{}, hb: map[string]*Heartbeats{}}
	for _, v := range names {
		n.acc[v] = &Acceptor{Name: v, Store: NewMemStore()}
		n.hb[v] = NewHeartbeats()
		n.srv[v] = httptest.NewServer(&Server{Secret: func() []byte { return n.secret }, Acceptor: n.acc[v], Heartbeats: n.hb[v]})
		t.Cleanup(n.srv[v].Close)
	}
	return n
}

func (n *voterNet) transport(self string) *HTTPTransport {
	return &HTTPTransport{Self: self, Local: n.acc[self], Secret: func() []byte { return n.secret },
		Addresses: func(v string) (string, bool) {
			s, ok := n.srv[v]
			if !ok {
				return "", false
			}
			return strings.TrimPrefix(s.URL, "http://"), true
		}}
}

func TestRegisterOverHTTP(t *testing.T) {
	n := newVoterNet(t, "a", "b", "w")
	voters := []string{"a", "b", "w"}
	cp := &Client{Key: "db/env/1", Name: Incarnation("cp"), Voters: voters, Transport: n.transport("")}
	ga := &Client{Key: "db/env/1", Name: Incarnation("a"), Voters: voters, Transport: n.transport("a")}
	ctx := context.Background()
	if res, err := cp.Do(ctx, Init("a", Alone)); err != nil || !res.Applied {
		t.Fatalf("init: %+v %v", res, err)
	}
	if res, err := ga.Do(ctx, RecordSync("a")); err != nil || res.Value.Mode != Sync {
		t.Fatalf("record sync: %+v %v", res, err)
	}
	// One voter down: a majority still decides.
	n.srv["w"].Close()
	if res, err := cp.Do(ctx, TakeOver("a", "b")); err != nil || !res.Applied || res.Value.Primary != "b" {
		t.Fatalf("takeover: %+v %v", res, err)
	}
	// Two down: nothing is decided, in time.
	n.srv["b"].Close()
	cp.Timeout = 500 * time.Millisecond
	start := time.Now()
	if _, err := cp.Do(ctx, Read()); !errors.Is(err, ErrNoMajority) {
		t.Fatalf("one voter of three decided: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("did not give up in time")
	}
}

func TestSignedRequests(t *testing.T) {
	n := newVoterNet(t, "a")
	url := n.srv["a"].URL + pathHeartbeat
	body := []byte(`{"key":"db/env/1","from":"x"}`)
	post := func(ts, sig string) int {
		req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
		req.Header.Set(headerTime, ts)
		req.Header.Set(headerSignature, sig)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	now := strconv.FormatInt(time.Now().Unix(), 10)
	if c := post(now, sign(n.secret, now, pathHeartbeat, body)); c != http.StatusNoContent {
		t.Fatalf("a signed heartbeat: %d", c)
	}
	if c := post(now, sign([]byte("another secret"), now, pathHeartbeat, body)); c != http.StatusUnauthorized {
		t.Fatalf("another installation's signature: %d", c)
	}
	if c := post(now, ""); c != http.StatusUnauthorized {
		t.Fatalf("unsigned: %d", c)
	}
	old := strconv.FormatInt(time.Now().Add(-2*time.Minute).Unix(), 10)
	if c := post(old, sign(n.secret, old, pathHeartbeat, body)); c != http.StatusUnauthorized {
		t.Fatalf("a replay two minutes later: %d", c)
	}
	// The signature covers the path: a heartbeat's signature does not open the acceptor.
	req, _ := http.NewRequest(http.MethodPost, n.srv["a"].URL+pathAcceptor, bytes.NewReader(body))
	req.Header.Set(headerTime, now)
	req.Header.Set(headerSignature, sign(n.secret, now, pathHeartbeat, body))
	resp, _ := http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a signature for another path: %d", resp.StatusCode)
	}
	if age := n.hb["a"].Age("db/env/1", "x"); age > time.Second {
		t.Fatalf("the heartbeat was not recorded: %v", age)
	}
	// Without a secret yet, everything is refused.
	n.secret = nil
	if c := post(now, sign(nil, now, pathHeartbeat, body)); c != http.StatusUnauthorized {
		t.Fatalf("no secret: %d", c)
	}
}

func TestHeartbeatsBySender(t *testing.T) {
	h := NewHeartbeats()
	h.Heard("k", "a")
	if age := h.Age("k", "b"); age > time.Second {
		t.Fatalf("a never heard sender counts from the start: %v", age)
	}
	time.Sleep(20 * time.Millisecond)
	if h.Age("k", "a") >= h.Age("k", "b") {
		t.Fatal("ages by sender")
	}
	h.Forget("k")
	if h.Age("k", "a") < 15*time.Millisecond {
		t.Fatal("forgot nothing")
	}
}
