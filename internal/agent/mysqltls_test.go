package agent

import (
	"crypto/tls"
	"encoding/binary"
	"net"
	"strings"
	"testing"
)

// Without a certificate there is no TLS of the edge's to offer; Require TLS holds all the same.
func TestProxyMySQLRequiresTLSWithoutACertificate(t *testing.T) {
	addr := startProxy(t, ProxyOptions{Protocol: "mysql", TLSDir: t.TempDir(), TLSHost: "localhost", RequireTLS: true}, mysqlBackend(t, true))
	p, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	_, _, _, _ = mysqlPacket(p)
	_, _ = p.Write(mysqlRequest(1, []byte("plain login")))
	buf := make([]byte, 200)
	n, _ := p.Read(buf)
	if !strings.Contains(string(buf[:n]), "requires TLS") {
		t.Errorf("plaintext reached the database: %q", buf[:n])
	}
	// A client that asks for TLS has it from the database until the certificate is there.
	c, _ := net.Dial("tcp", addr)
	defer c.Close()
	_, _, _, _ = mysqlPacket(c)
	ssl := make([]byte, 32)
	binary.LittleEndian.PutUint32(ssl, 0x0200|mysqlClientSSL)
	_, _ = c.Write(mysqlRequest(1, ssl))
	tc := tls.Client(c, &tls.Config{InsecureSkipVerify: true})
	if err := tc.Handshake(); err != nil {
		t.Fatal(err)
	}
	_, _ = tc.Write(mysqlRequest(2, []byte("login")))
	if n, _ = tc.Read(buf); string(buf[:n]) != "echo:login" {
		t.Errorf("%q", buf[:n])
	}
}
