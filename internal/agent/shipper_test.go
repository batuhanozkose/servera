package agent

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

func TestFormatDockerSince(t *testing.T) {
	cases := []struct {
		in   time.Time
		want string
	}{
		// 500ns must be zero-padded to .000000501, not .501 (which Docker reads as 501ms).
		{time.Unix(1733840000, 500), "1733840000.000000501"},
		{time.Unix(1733840000, 0), "1733840000.000000001"},
		{time.Unix(1733840000, 999_999_999), "1733840001.000000000"},
		{time.Unix(1733840000, 123_456_789), "1733840000.123456790"},
	}
	for _, tc := range cases {
		if got := formatDockerSince(tc.in); got != tc.want {
			t.Errorf("formatDockerSince(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTruncateUTF8(t *testing.T) {
	// Place a 4-byte emoji right across the truncation boundary.
	prefix := strings.Repeat("a", 14)
	s := prefix + "🚀tail" // bytes 14..17 are the 4-byte emoji
	got := truncateUTF8(s, 16)
	if !utf8.ValidString(got) {
		t.Fatalf("truncated string is not valid UTF-8: %q", got)
	}
	if got != prefix+"…" {
		t.Fatalf("got %q, want %q", got, prefix+"…")
	}

	// Multi-byte Turkish characters at shipLineMax boundary.
	long := strings.Repeat("ğ", shipLineMax) // 2 bytes each → 2*shipLineMax bytes
	gotLong := truncateUTF8(long, shipLineMax)
	if !utf8.ValidString(gotLong) {
		t.Fatalf("long truncated string is not valid UTF-8")
	}
	if !strings.HasSuffix(gotLong, "…") {
		t.Fatalf("expected ellipsis suffix")
	}

	// Invalid UTF-8 bytes in a short line are also stripped.
	bad := "hello \xff\xfe world"
	if clean := truncateUTF8(bad, 100); !utf8.ValidString(clean) || clean != "hello  world" {
		t.Fatalf("got %q, want %q", clean, "hello  world")
	}
}

func TestLogShipperTakeReleasesBuffer(t *testing.T) {
	s := &logShipper{following: map[string]bool{}, last: map[string]time.Time{}, wake: make(chan struct{}, 1)}
	for i := 0; i < 100; i++ {
		s.add("c1", protocol.ShippedLog{Line: "hello"})
	}
	got := s.take(100)
	if len(got) != 100 {
		t.Fatalf("got %d lines, want 100", len(got))
	}
	if s.buf != nil || cap(s.buf) != 0 {
		t.Fatalf("expected nil buffer after drain, got len=%d cap=%d", len(s.buf), cap(s.buf))
	}
}
