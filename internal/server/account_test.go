package server

import (
	"strings"
	"testing"
	"time"
)

// RFC 6238's SHA-1 vectors, read as six digits.
func TestTOTPVectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	for sec, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if got := totpAt(secret, sec/30); got != want {
			t.Errorf("t=%d: got %s, want %s", sec, got, want)
		}
	}
}

func TestTOTPMatch(t *testing.T) {
	secret := []byte("12345678901234567890")
	now := time.Unix(1111111109, 0)
	step := now.Unix() / 30
	if got := totpMatch(secret, "081804", now, 0); got != step {
		t.Fatalf("current code: step %d, want %d", got, step)
	}
	if got := totpMatch(secret, " 081 804 ", now, 0); got != step {
		t.Fatal("spaces in a code are not read")
	}
	if got := totpMatch(secret, totpAt(secret, step-1), now, 0); got != step-1 {
		t.Fatal("the previous step (clock drift) is refused")
	}
	if got := totpMatch(secret, totpAt(secret, step+2), now, 0); got != 0 {
		t.Fatal("a code two steps ahead is accepted")
	}
	if got := totpMatch(secret, "081804", now, step); got != 0 {
		t.Fatal("a code is accepted twice")
	}
	if got := totpMatch(secret, "12345", now, 0); got != 0 {
		t.Fatal("a short code is accepted")
	}
}

func TestRecoveryCodes(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		c := newRecoveryCode()
		if len(c) != 11 || c[5] != '-' || len(normalizeRecoveryCode(c)) != 10 {
			t.Fatalf("code %q", c)
		}
		if seen[c] {
			t.Fatalf("code %q twice", c)
		}
		seen[c] = true
	}
	if string(recoveryHash("ABCDE-FGHJK")) != string(recoveryHash(" abcdefghjk ")) {
		t.Fatal("a code typed without its dash or in capitals does not match")
	}
}

func TestQRSVG(t *testing.T) {
	svg, err := qrSVG("otpauth://totp/Servera:ada%40example.com?secret=GEZDGNBVGY3TQOJQ&issuer=Servera")
	if err != nil || !strings.HasPrefix(svg, "<svg") || !strings.Contains(svg, "M") {
		t.Fatalf("%v %.80s", err, svg)
	}
}

func TestChallenges(t *testing.T) {
	var c challenges
	tok := c.issue([16]byte{1})
	for i := 0; i < challengeAttempts; i++ {
		if _, ok := c.attempt(tok); !ok {
			t.Fatalf("attempt %d refused", i+1)
		}
	}
	if _, ok := c.attempt(tok); ok {
		t.Fatal("a sixth attempt is allowed")
	}
	tok = c.issue([16]byte{2})
	c.done(tok)
	if _, ok := c.attempt(tok); ok {
		t.Fatal("a finished challenge is accepted")
	}
}
