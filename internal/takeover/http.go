package takeover

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// The agents' server-to-server protocol over the voters' network (ADR 0033): HTTP with JSON bodies,
// every request signed with the installation's secret. The network is already reachable only from
// other servers' agents; the signature is the second wall.

const (
	// Port is where an agent serves its voter.
	Port = 7600
	// maxSkew is how far a request's time may be from the receiver's.
	maxSkew         = 60 * time.Second
	headerTime      = "X-Servera-Time"
	headerSignature = "X-Servera-Signature"
	maxBody         = 64 << 10
	pathAcceptor    = "/v1/acceptor"
	pathHeartbeat   = "/v1/heartbeat"
	maxKeyLen       = 200
)

func sign(secret []byte, ts, path string, body []byte) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(ts))
	m.Write([]byte{'\n'})
	m.Write([]byte(path))
	m.Write([]byte{'\n'})
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// Heartbeat says the node From runs the primary of Key.
type Heartbeat struct {
	Key  string `json:"key"`
	From string `json:"from"`
}

// Server answers other agents: its acceptor, and heartbeats for its lease record.
type Server struct {
	Secret     func() []byte // the current secret; nil or empty refuses everything
	Acceptor   *Acceptor
	Heartbeats *Heartbeats
	Now        func() time.Time
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
		return
	}
	if err := s.verify(r, body); err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	switch r.URL.Path {
	case pathAcceptor:
		var m Msg
		if err := json.Unmarshal(body, &m); err != nil || m.Key == "" || len(m.Key) > maxKeyLen {
			http.Error(w, "bad message", http.StatusBadRequest)
			return
		}
		reply, ok := s.Acceptor.Handle(m)
		if !ok {
			http.Error(w, "the voter cannot answer", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reply)
	case pathHeartbeat:
		var hb Heartbeat
		if err := json.Unmarshal(body, &hb); err != nil || hb.Key == "" || len(hb.Key) > maxKeyLen || hb.From == "" {
			http.Error(w, "bad heartbeat", http.StatusBadRequest)
			return
		}
		s.Heartbeats.Heard(hb.Key, hb.From)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) verify(r *http.Request, body []byte) error {
	var secret []byte
	if s.Secret != nil {
		secret = s.Secret()
	}
	if len(secret) == 0 {
		return errors.New("no secret yet")
	}
	ts := r.Header.Get(headerTime)
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return errors.New("no time")
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	if d := now.Sub(time.Unix(sec, 0)); d > maxSkew || d < -maxSkew {
		return errors.New("time too far off")
	}
	want := sign(secret, ts, r.URL.Path, body)
	if !hmac.Equal([]byte(want), []byte(r.Header.Get(headerSignature))) {
		return errors.New("bad signature")
	}
	return nil
}

// HTTPTransport reaches other agents' voters over HTTP, and this node's own acceptor directly.
type HTTPTransport struct {
	Self      string
	Local     *Acceptor
	Addresses func(voter string) (string, bool) // host:port of a voter
	Secret    func() []byte
	Client    *http.Client
	Now       func() time.Time
}

func (t *HTTPTransport) post(ctx context.Context, addr, path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	now := time.Now()
	if t.Now != nil {
		now = t.Now()
	}
	ts := strconv.FormatInt(now.Unix(), 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(headerTime, ts)
	req.Header.Set(headerSignature, sign(t.Secret(), ts, path, body))
	c := t.Client
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("%s: %s %s", addr, resp.Status, bytes.TrimSpace(msg))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out)
}

// Send delivers a message to a voter's acceptor.
func (t *HTTPTransport) Send(ctx context.Context, voter string, m Msg) (Msg, error) {
	if voter == t.Self && t.Local != nil {
		reply, ok := t.Local.Handle(m)
		if !ok {
			return Msg{}, errors.New("the local voter cannot answer")
		}
		return reply, nil
	}
	addr, ok := t.Addresses(voter)
	if !ok {
		return Msg{}, fmt.Errorf("no address for voter %s", voter)
	}
	var reply Msg
	err := t.post(ctx, addr, pathAcceptor, m, &reply)
	return reply, err
}

// Heartbeat tells a voter that this node runs the primary of key.
func (t *HTTPTransport) Heartbeat(ctx context.Context, voter, key string, local *Heartbeats) error {
	if voter == t.Self {
		local.Heard(key, t.Self)
		return nil
	}
	addr, ok := t.Addresses(voter)
	if !ok {
		return fmt.Errorf("no address for voter %s", voter)
	}
	return t.post(ctx, addr, pathHeartbeat, Heartbeat{Key: key, From: t.Self}, nil)
}
