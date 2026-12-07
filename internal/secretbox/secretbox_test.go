package secretbox

import "testing"

func TestRoundTrip(t *testing.T) {
	b, err := FromBase64(GenerateKey())
	if err != nil {
		t.Fatal(err)
	}
	ct := b.Seal([]byte("postgres://secret"), []byte("var-1"))
	pt, err := b.Open(ct, []byte("var-1"))
	if err != nil || string(pt) != "postgres://secret" {
		t.Fatalf("round trip failed: %q %v", pt, err)
	}
	if _, err := b.Open(ct, []byte("var-2")); err == nil {
		t.Fatal("expected failure when additional data differs")
	}
	ct[len(ct)-1] ^= 1
	if _, err := b.Open(ct, []byte("var-1")); err == nil {
		t.Fatal("expected failure on tampered ciphertext")
	}
}
