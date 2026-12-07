package server

import (
	"testing"

	"github.com/google/uuid"
)

func TestTokenScope(t *testing.T) {
	var none *TokenScope
	if none.restricted() || !none.allowsProject(uuid.New()) || none.capRole("owner") != "owner" {
		t.Fatal("a nil scope must not restrict")
	}
	if (&TokenScope{}).restricted() {
		t.Fatal("an empty scope must not restrict")
	}
	p1, p2 := uuid.New(), uuid.New()
	sc := &TokenScope{Role: "member", Projects: []uuid.UUID{p1}}
	if !sc.restricted() || !sc.allowsProject(p1) || sc.allowsProject(p2) {
		t.Fatal("project scope wrong")
	}
	for user, want := range map[string]string{"owner": "member", "admin": "member", "member": "member", "viewer": "viewer"} {
		if got := sc.capRole(user); got != want {
			t.Errorf("cap(%s) = %s, want %s", user, got, want)
		}
	}
	if !can(sc.capRole("owner"), "member") || can(sc.capRole("owner"), "admin") {
		t.Fatal("a member-capped token must not act as admin")
	}
}
