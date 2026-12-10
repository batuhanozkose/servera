package agent

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"path/filepath"
	"testing"
	"time"
)

// The relay passes a connection from an allowed address to the agent's socket, and closes one
// from any other address without touching the socket.
func TestVoterRelay(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "voter.sock")
	ul, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ul.Close()
	reached := make(chan struct{}, 4)
	go func() {
		for {
			c, err := ul.Accept()
			if err != nil {
				return
			}
			reached <- struct{}{}
			go func(c net.Conn) { defer c.Close(); _, _ = io.Copy(c, c) }(c) // echo
		}
	}()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	run := func(allow string) string {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() { _ = serveVoterRelay(ctx, ln, sock, netip.MustParsePrefix(allow), log) }()
		return ln.Addr().String()
	}

	c, err := net.Dial("tcp", run("127.0.0.0/8"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = c.Write([]byte("ping\n"))
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	line, err := bufio.NewReader(c).ReadString('\n')
	c.Close()
	if err != nil || line != "ping\n" {
		t.Fatalf("an allowed address was not relayed: %q %v", line, err)
	}
	<-reached

	c, err = net.Dial("tcp", run("10.127.0.0/16"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = c.Write([]byte("ping\n"))
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := bufio.NewReader(c).ReadString('\n'); err == nil {
		t.Fatal("an address outside the mesh was relayed")
	}
	c.Close()
	select {
	case <-reached:
		t.Fatal("the socket was reached from an address outside the mesh")
	case <-time.After(200 * time.Millisecond):
	}
}
