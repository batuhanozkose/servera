package netguard

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestBlocked(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1": true, "10.128.0.5": true, "172.17.0.1": true, "192.168.1.1": true,
		"169.254.169.254": true, "100.100.100.200": true, "0.0.0.0": true, "::1": true,
		"fd00::1": true, "fe80::1": true, "::ffff:127.0.0.1": true, "64:ff9b::a00:1": true,
		"224.0.0.1": true, "8.8.8.8": false, "1.1.1.1": false, "2606:4700:4700::1111": false,
	} {
		if got := Blocked(netip.MustParseAddr(addr)); got != want {
			t.Errorf("Blocked(%s) = %v, want %v", addr, got, want)
		}
	}
}

func TestClientRefusesLocalAndRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/target", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	_, err := Client(5*time.Second, false, true).Get(srv.URL + "/secret-token")
	if !errors.Is(err, ErrBlocked) {
		t.Fatalf("loopback request not blocked: %v", err)
	}
	if msg := Redact(err); strings.Contains(msg, "secret-token") {
		t.Errorf("redacted error still has the path: %s", msg)
	}

	resp, err := Client(5*time.Second, true, false).Get(srv.URL + "/redirect")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Errorf("redirect followed: %d", resp.StatusCode)
	}
}

func TestCheckURL(t *testing.T) {
	ctx := context.Background()
	for raw, ok := range map[string]bool{
		"https://hooks.example.com/x":         true,
		"http://127.0.0.1:8080/hook":          false,
		"http://169.254.169.254/latest":       false,
		"http://[::1]/":                       false,
		"https://user:pw@hooks.example.com/x": false,
		"ftp://example.com/":                  false,
		"http://localhost/":                   false,
	} {
		if err := CheckURL(ctx, raw, false); (err == nil) != ok {
			t.Errorf("CheckURL(%q) = %v, want ok=%v", raw, err, ok)
		}
	}
	if err := CheckURL(ctx, "http://127.0.0.1/hook", true); err != nil {
		t.Errorf("allowPrivate: %v", err)
	}
}
