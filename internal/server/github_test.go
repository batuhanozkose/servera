package server

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"
)

func TestAppJWT(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	tok, err := appJWT(&githubApp{ID: 42, PEM: pemKey})
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWT: %s", tok)
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, sum[:], sig); err != nil {
		t.Fatalf("signature: %v", err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims map[string]any
	_ = json.Unmarshal(raw, &claims)
	if claims["iss"].(float64) != 42 || claims["exp"].(float64)-claims["iat"].(float64) > 600 {
		t.Fatalf("claims: %v", claims)
	}
}

func TestWatchPaths(t *testing.T) {
	patterns := []string{"/apps/api/**", "/packages/**", "/Dockerfile"}
	cases := map[string]bool{
		"apps/api/src/index.ts":  true,
		"packages/db/schema.sql": true,
		"Dockerfile":             true,
		"apps/web/page.tsx":      false,
		"Dockerfile.web":         false,
	}
	for f, want := range cases {
		if got := watchPathsMatch(patterns, "", []string{f}); got != want {
			t.Errorf("%s: got %v want %v", f, got, want)
		}
	}
	if !watchPathsMatch(nil, "", []string{"anything"}) {
		t.Error("no patterns must match everything")
	}
}

func TestRepoOwner(t *testing.T) {
	for in, want := range map[string]string{
		"acme/website":                   "acme/website",
		"https://github.com/railwayapp/railpack.git": "railwayapp/railpack",
		"github.com/owner/repo":                      "owner/repo",
	} {
		o, n, ok := repoOwner(in)
		if !ok || o+"/"+n != want {
			t.Errorf("%s: got %s/%s %v", in, o, n, ok)
		}
	}
	if _, _, ok := repoOwner("https://gitlab.com/a/b.git"); ok {
		t.Error("non-GitHub repositories must not match")
	}
}
