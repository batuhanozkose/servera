package server

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestVariablesChangedSince(t *testing.T) {
	api, web := uuid.New(), uuid.New()
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	vars := []Variable{
		{ServiceID: &api, Key: "DATABASE_URL", Value: "${{Postgres.DATABASE_URL}}", UpdatedAt: at},
		{ServiceID: nil, Key: "SENTRY_DSN", Value: "x", UpdatedAt: at},
		{ServiceID: &web, Key: "API_URL", Value: "http://api", UpdatedAt: at},
	}
	built := variablesFingerprint(vars, api)

	if variablesChangedSince(vars, api, built, at) {
		t.Fatal("unchanged variables reported as changed")
	}
	// Another service's variables do not concern api.
	other := append([]Variable{}, vars...)
	other[2].Value = "http://api:3000"
	if variablesChangedSince(other, api, built, at) {
		t.Fatal("a change to web's variables marked api")
	}
	// Its own edits, shared edits, additions and deletions do.
	edited := append([]Variable{}, vars...)
	edited[0].Value = "postgres://elsewhere"
	shared := append([]Variable{}, vars...)
	shared[1].Value = "y"
	added := append(append([]Variable{}, vars...), Variable{ServiceID: &api, Key: "NEW", Value: "1"})
	deleted := vars[1:]
	for name, vs := range map[string][]Variable{"edited": edited, "shared": shared, "added": added, "deleted": deleted} {
		if !variablesChangedSince(vs, api, built, at) {
			t.Fatalf("%s variables not reported as changed", name)
		}
	}
	// Putting a value back is no change.
	if variablesChangedSince(vars, api, variablesFingerprint(vars, api), at) {
		t.Fatal("restored value reported as changed")
	}
	// Without a fingerprint, timestamps decide.
	if variablesChangedSince(vars, api, "", at) {
		t.Fatal("old deployment: nothing newer, yet changed")
	}
	newer := append([]Variable{}, vars...)
	newer[0].UpdatedAt = at.Add(time.Minute)
	if !variablesChangedSince(newer, api, "", at) {
		t.Fatal("old deployment: newer variable not detected")
	}
}

func TestDiffVariables(t *testing.T) {
	then := map[string]string{"A": "1", "B": "2", "C": "3"}
	now := map[string]string{"A": "1", "B": "two", "D": "4"}
	got := diffVariables(then, now)
	want := []VariableChange{{"B", "edited"}, {"C", "removed"}, {"D", "added"}}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if d := diffVariables(then, then); len(d) != 0 {
		t.Fatalf("no change, got %v", d)
	}
}
