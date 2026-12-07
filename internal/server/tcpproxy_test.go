package server

import "testing"

func TestTCPProxyRange(t *testing.T) {
	cases := map[string][2]int{
		"":                {20000, 29999},
		"30000-30100":     {30000, 30100},
		" 40000 - 40010 ": {40000, 40010},
		"80-90":           {20000, 29999}, // privileged ports are refused
		"500-x":           {20000, 29999},
		"30010-30000":     {20000, 29999},
	}
	for in, want := range cases {
		s := &Server{cfg: Config{TCPProxyPorts: in}}
		lo, hi := s.tcpProxyRange()
		if lo != want[0] || hi != want[1] {
			t.Errorf("%q: got %d-%d, want %d-%d", in, lo, hi, want[0], want[1])
		}
	}
}

func TestPublicURLVariable(t *testing.T) {
	cases := map[string]string{"postgres": "DATABASE_PUBLIC_URL", "valkey": "REDIS_PUBLIC_URL", "mysql": "MYSQL_PUBLIC_URL", "mongo": "MONGO_PUBLIC_URL", "": ""}
	for tmpl, key := range cases {
		k, v := publicURLVariable(tmpl, "db")
		if k != key {
			t.Errorf("%s: key %q, want %q", tmpl, k, key)
		}
		if key != "" && (v == "" || !contains(v, "${{db.SERVERA_TCP_PROXY_DOMAIN}}:${{db.SERVERA_TCP_PROXY_PORT}}")) {
			t.Errorf("%s: value %q does not use the proxy address", tmpl, v)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
