package server

import "testing"

func TestValidSetupToken(t *testing.T) {
	s := &Server{}
	if s.validSetupToken("") {
		t.Fatal("setup allowed before a token was decided")
	}
	s.setupToken = "0123456789abcdef0123456789abcdef"
	for tok, want := range map[string]bool{
		"0123456789abcdef0123456789abcdef":    true,
		" 0123456789abcdef0123456789abcdef\n": true,
		"0123456789abcdef0123456789abcdee":    false,
		"":                                    false,
	} {
		if got := s.validSetupToken(tok); got != want {
			t.Errorf("validSetupToken(%q) = %v, want %v", tok, got, want)
		}
	}
}
