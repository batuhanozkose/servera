package wire

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A cancelled send must not end the connection: the next one still arrives.
func TestCancelledSendKeepsConnection(t *testing.T) {
	got := make(chan string, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		c := New(ws)
		for {
			env, err := c.Recv(context.Background())
			if err != nil {
				return
			}
			got <- env.Type
		}
	}))
	defer srv.Close()

	ws, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	c := New(ws)
	defer c.Close("done")

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Send(cancelled, "dropped", "", nil); err == nil {
		t.Fatal("a send with a cancelled context wrote")
	}

	// Many sends racing for the connection, half of them cancelled while they wait their turn.
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_ = c.Send(ctx, "race", "", strings.Repeat("x", 64<<10))
		}(i)
		if i%2 == 0 {
			cancel()
		} else {
			defer cancel()
		}
	}
	wg.Wait()

	if err := c.Send(context.Background(), "kept", "", nil); err != nil {
		t.Fatalf("the connection ended: %v", err)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case typ := <-got:
			if typ == "dropped" {
				t.Fatal("the cancelled message arrived")
			}
			if typ == "kept" {
				return
			}
		case <-deadline:
			t.Fatal("the last message did not arrive")
		}
	}
}

// A caller waits no longer than its context, even when the write cannot proceed.
func TestSendReturnsWithItsContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		<-r.Context().Done() // never reads: the client's writes back up
		_ = ws.CloseNow()
	}))
	defer srv.Close()
	ws, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	c := New(ws)
	defer func() { _ = ws.CloseNow() }()
	big := strings.Repeat("x", 1<<20)
	start := time.Now()
	for i := 0; i < 64; i++ { // fill the socket buffers
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		_ = c.Send(ctx, "fill", "", big)
		cancel()
		if time.Since(start) > 20*time.Second {
			t.Fatal("sends wait for the write, not for their context")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	t0 := time.Now()
	if err := c.Send(ctx, "late", "", big); err == nil {
		t.Fatal("a send to a connection that takes nothing succeeded")
	}
	if d := time.Since(t0); d > 2*time.Second {
		t.Fatalf("Send waited %v for a 300ms context", d)
	}
}
