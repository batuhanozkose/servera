package server

import (
	"testing"

	"github.com/google/uuid"
)

// A provider's email domains hold for the accounts that were linked before they were set.
func TestDomainsHoldForLinkedAccounts(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	f := newDeletionFixture(t, store, StatusRemoved)
	srv := &Server{store: store}
	p := SignInProvider{ID: uuid.New(), Kind: "oidc", Name: "Acme", Issuer: "https://idp.test", ClientID: "c", JoinRole: "member", AllowedDomains: []string{}}
	if err := store.SaveSignInProvider(ctx, p, "s"); err != nil {
		t.Fatal(err)
	}
	if err := store.LinkIdentity(ctx, p.ID, "u1", f.owner.ID, "owner@example.com"); err != nil {
		t.Fatal(err)
	}
	id := ssoIdentity{subject: "u1", email: "owner@example.com", verified: true}
	if u, msg := srv.ssoAccount(ctx, p, ssoIdentity{subject: "u1"}, uuid.Nil); u == nil {
		t.Fatal(msg)
	}
	p.AllowedDomains = []string{"example.com"}
	if u, msg := srv.ssoAccount(ctx, p, id, uuid.Nil); u == nil {
		t.Fatal(msg)
	}
	p.AllowedDomains = []string{"acme.test"}
	if u, _ := srv.ssoAccount(ctx, p, id, uuid.Nil); u != nil {
		t.Error("an account linked before signs in from a domain that may not")
	}
}
