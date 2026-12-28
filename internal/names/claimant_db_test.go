package names

import (
	"net/http"
	"testing"
)

// One server has a whole /64 of IPv6 addresses: claims from anywhere in it count together.
func TestClaimsCountAnIPv6Network(t *testing.T) {
	s, _, _ := newTestService(t)
	if _, err := s.DB.Exec(t.Context(), `INSERT INTO names (name,key_hash,claimed_from,claimed_at,renewed_at) VALUES ('aaaaa','','2a01:4f8:1:2:3::9',$1,$1),('bbbbb','','203.0.113.5',$1,$1)`, s.now()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	for _, from := range []string{"2a01:4f8:1:2::1", "2a01:4f8:1:2:ffff::2"} {
		if code, out := call(t, s, "/v1/claim", from, [2]string{}, nil); code != http.StatusCreated {
			t.Fatalf("%s: %d %v", from, code, out)
		}
	}
	if code, out := call(t, s, "/v1/claim", "2a01:4f8:1:2::77", [2]string{}, nil); code != http.StatusTooManyRequests {
		t.Errorf("a fourth from the same network: %d %v", code, out)
	}
	if code, out := call(t, s, "/v1/claim", "2a01:4f8:1:3::1", [2]string{}, nil); code != http.StatusCreated {
		t.Errorf("another network: %d %v", code, out)
	}
	if code, _ := call(t, s, "/v1/claim", "203.0.113.5", [2]string{}, nil); code != http.StatusCreated {
		t.Errorf("IPv4: %d", code)
	}
}
