package catalog

import (
	"testing"
	"time"
)

func TestSupportOf(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }
	cases := []struct {
		engine, version, today, cycle, state string
	}{
		{"mysql", "8.4.13", "2026-12-09", "8.4", "supported"},
		{"mysql", "8.4.13", "2032-01-15", "8.4", "ending"},
		{"mysql", "8.4.13", "2032-05-01", "8.4", "ended"},
		{"postgres", "18.1", "2026-12-09", "18", "supported"},
		{"valkey", "9.0.3", "2026-12-09", "9.0", "supported"},
		{"mariadb", "11.4.9", "2026-12-09", "11.4", "supported"},
	}
	for _, c := range cases {
		s, ok := SupportOf(c.engine, c.version, day(c.today))
		if !ok || s.Cycle != c.cycle || s.State != c.state {
			t.Errorf("%s %s on %s: %+v (ok %v), want cycle %s %s", c.engine, c.version, c.today, s, ok, c.cycle, c.state)
		}
	}
	if _, ok := SupportOf("mysql", "3.23", time.Now()); ok {
		t.Error("an unknown version must not be found")
	}
}

func TestNewer(t *testing.T) {
	for _, c := range [][2]string{{"9.10", "9.7"}, {"19", "18"}, {"12.3", "11.8"}, {"9.7.5", "9.7"}} {
		if !Newer(c[0], c[1]) || Newer(c[1], c[0]) {
			t.Errorf("%s should be newer than %s", c[0], c[1])
		}
	}
}
