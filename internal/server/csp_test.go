package server

import (
	"strings"
	"testing"
)

// The GitHub App manifest flow posts a form to github.com; the policy has to allow that one
// destination and no other.
func TestContentSecurityPolicyFormAction(t *testing.T) {
	var formAction string
	for _, d := range strings.Split(contentSecurityPolicy, ";") {
		if d = strings.TrimSpace(d); strings.HasPrefix(d, "form-action ") {
			formAction = d
		}
	}
	if formAction != "form-action 'self' https://github.com" {
		t.Fatalf("form-action = %q", formAction)
	}
}
