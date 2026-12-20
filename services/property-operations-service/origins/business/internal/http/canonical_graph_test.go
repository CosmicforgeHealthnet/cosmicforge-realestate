package businesshttp

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/portfolio"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workforce"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/permissions"
)

func TestGraphNeedsDirectStructureAndResourceAuthority(t *testing.T) {
	org, actor := ids.New(), ids.New()
	now := time.Now().UTC()
	branch := workforce.Scope{Organisation: org, Kind: "BRANCH", ID: ids.New()}
	department := workforce.Scope{Organisation: org, Kind: "DEPARTMENT", ID: ids.New()}
	target := workforce.Target{Scope: workforce.Scope{Organisation: org, Kind: "ASSET", ID: ids.New()}, Ancestors: []workforce.Scope{branch, department}}
	structure := workforce.Grant{Scope: branch, Inherit: true, Capability: "structure:read"}
	asset := workforce.Grant{Scope: department, Inherit: true, Capability: "assets:read", RequireMFA: true}
	m := workforce.Membership{AccountID: actor, OrganisationID: org, Status: "ACTIVE", RoleCapabilities: permissions.NewSet("structure:read", "assets:read"), Grants: []workforce.Grant{structure, asset}}
	direct := m
	direct.Grants = []workforce.Grant{structure}
	current := tenant{Account: actor, Organisation: org, Direct: direct, Membership: m, MFAAt: &now}
	if graphAllowed(current, target, portfolio.Asset, now) {
		t.Fatal("temporary delegation admitted")
	}
	current.Emergency = []ids.ID{ids.New()}
	if graphAllowed(current, target, portfolio.Asset, now) {
		t.Fatal("emergency elevation admitted")
	}
	current.Direct = m
	if !graphAllowed(current, target, portfolio.Asset, now) {
		t.Fatal("matching direct membership rejected")
	}
	if graphAllowed(current, target, portfolio.Room, now) {
		t.Fatal("mismatched type admitted")
	}
	if graphAllowed(current, target, portfolio.Asset, now.Add(6*time.Minute)) {
		t.Fatal("stale MFA admitted")
	}
	current.Membership.Grants = []workforce.Grant{structure, asset, {Scope: target.Scope, Capability: "assets:read", Deny: true}}
	if graphAllowed(current, target, portfolio.Asset, now) {
		t.Fatal("effective scope denial ignored")
	}
	current.Membership = m
	current.Direct.Grants = []workforce.Grant{asset}
	if graphAllowed(current, target, portfolio.Asset, now) {
		t.Fatal("structure capability inherited from elevation")
	}
	current.Direct = m
	target.Ancestors = []workforce.Scope{branch}
	if graphAllowed(current, target, portfolio.Asset, now) {
		t.Fatal("missing department scope admitted")
	}
}
