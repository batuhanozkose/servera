// Package wire carries protocol envelopes over a WebSocket connection.
package wire

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// Conn is a concurrency-safe envelope connection. Writes are serialized; reads must
// happen from a single goroutine.
type Conn struct {
	ws *websocket.Conn
	mu sync.Mutex
}

// MaxMessageBytes bounds a single frame (desired state for a large node, a build log batch).
const MaxMessageBytes = 32 << 20

func New(ws *websocket.Conn) *Conn {
	ws.SetReadLimit(MaxMessageBytes)
	return &Conn{ws: ws}
}

// writeTimeout bounds one write: a connection that cannot take a message in this long is dead.
var writeTimeout = 30 * time.Second

// Send marshals data into an envelope of the given type and writes it.
//
// ctx decides only whether the message is sent: once cancelled, Send returns without writing. It
// never ends the connection. The WebSocket library closes the whole connection when the context of
// a write is done, and callers cancel freely (a request fanned out to several agents is cancelled
// once a majority answers): that closed every agent's connection while it waited its turn to
// write. The write itself is bounded by writeTimeout alone.
func (c *Conn) Send(ctx context.Context, typ, id string, data any) error {
	env := protocol.Envelope{Type: typ, ID: id}
	if data != nil {
		raw, err := json.Marshal(data)
		if err != nil {
			return fmt.Errorf("marshal %s: %w", typ, err)
		}
		env.Data = raw
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	return wsjson.Write(wctx, c.ws, env)
}

// Recv reads the next envelope.
func (c *Conn) Recv(ctx context.Context) (protocol.Envelope, error) {
	var env protocol.Envelope
	err := wsjson.Read(ctx, c.ws, &env)
	return env, err
}

// Close closes the connection with a normal status.
func (c *Conn) Close(reason string) error {
	return c.ws.Close(websocket.StatusNormalClosure, reason)
}

// Ping checks liveness of the peer.
func (c *Conn) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return c.ws.Ping(ctx)
}
