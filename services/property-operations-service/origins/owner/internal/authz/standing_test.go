package authz

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// An owner who is not there never passes a rule that asks for the owner in
// person, however recent a second factor claims to be.
func TestStandingAgreementIsNotTheOwnerInPerson(t *testing.T) {
	prop := ids.New()
	e := engine(fakeResolver{facts: map[ids.ID]PropertyFacts{prop: {Exists: true, AuthorityVerified: true, Relationships: []Relationship{{Role: RoleOwner, ReferenceID: ids.New()}}}}})
	s := owner(domain.StatusActive, tp(now))
	s.Account.SessionID, s.Account.MFAEnabled, s.Account.StepUpMethod, s.Account.Standing = ids.Nil, true, "TOTP", true
	for action, want := range map[Action]string{"property.publish_listing": "", ActAccountRead: "", "property.change_payout": "OWNER_SESSION_REQUIRED", ActPayoutWrite: "OWNER_SESSION_REQUIRED", ActPayoutRead: "OWNER_SESSION_REQUIRED", ActProfileWrite: "OWNER_SESSION_REQUIRED"} {
		d := engineOf(e, action).Authorize(t.Context(), s, action, Resource{PropertyID: prop})
		if d.Allowed != (want == "") || d.Code != want {
			t.Errorf("%s: %+v, want %q", action, d, want)
		}
	}
	s.Account.SessionID = ids.New()
	if d := e.Authorize(t.Context(), s, "property.publish_listing", Resource{PropertyID: prop}); d.Allowed {
		t.Error("a session cannot claim a standing agreement")
	}
	s.Account.SessionID, s.Account.Standing = ids.Nil, false
	if d := e.Authorize(t.Context(), s, "property.publish_listing", Resource{PropertyID: prop}); d.Code != "AUTHENTICATION_REQUIRED" {
		t.Error("nobody signed in", d)
	}
}

// engineOf takes the full catalogue for actions that the small one lacks.
func engineOf(small *Engine, a Action) *Engine {
	if _, ok := small.rules[a]; ok {
		return small
	}
	return New(Config{Rules: AllRules(), Resolver: small.resolver, Now: small.now})
}
