package server

import (
	"context"
	"testing"
)

func TestCheckOutboundURL(t *testing.T) {
	s := &Server{}
	ctx := context.Background()
	for _, bad := range []string{"http://127.0.0.1:8080/api", "http://169.254.169.254/latest/meta-data", "http://10.0.0.5/hook", "http://[fd00::1]/"} {
		if s.checkOutboundURL(ctx, bad) == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	s.cfg.AllowPrivateDestinations = true
	if err := s.checkOutboundURL(ctx, "http://10.0.0.5/hook"); err != nil {
		t.Errorf("private receiver refused although allowed: %v", err)
	}
}

func TestCommitSHA(t *testing.T) {
	for in, want := range map[string]bool{
		"0123456789abcdef0123456789abcdef01234567": true,
		"0000000000000000000000000000000000000000": true,
		"HEAD":                       false,
		"--upload-pack=touch /tmp/x": false,
		"0123456789ABCDEF0123456789ABCDEF01234567": false,
	} {
		if got := commitSHARe.MatchString(in); got != want {
			t.Errorf("commitSHARe(%q) = %v, want %v", in, got, want)
		}
	}
}
