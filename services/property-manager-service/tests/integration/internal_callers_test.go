package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestInternalRoutesNarrowTheirCallers covers S26-01 for PM's internal API:
// the service-wide allow-list admits every service that calls any internal
// route, so a route whose effect belongs to fewer callers enforces them.
// Suspending a manager account is Business/Admin only; a Business mandate
// projection is Admin, or Business for its own organisation only; staff
// authorizations are not for Marketplace.
func TestInternalRoutesNarrowTheirCallers(t *testing.T) {
	k, _ := firmKit(t)
	mgr := k.Account("callers@pm.test")
	marketplace := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	owner := serviceauth.Delegation{ActorDomain: platform.DomainIndividualOwner, ActorID: ids.New()}
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	suspend := map[string]any{"status": "SUSPENDED", "reason": "Fraud investigation (TEST)"}

	for name, d := range map[platform.Service]serviceauth.Delegation{platform.MarketplaceService: marketplace, platform.IndividualOwnerService: owner} {
		if r := k.ServiceAs(name, d, "POST", "/accounts/"+mgr.String()+"/status", "st-"+string(name), suspend); r.Status != 403 {
			t.Fatalf("%s suspended a manager account: %d %s", name, r.Status, r.Raw)
		}
	}
	if s := k.scalar(`SELECT status FROM domain_accounts WHERE id=$1`, mgr); s != "ACTIVE" {
		t.Fatalf("the account was changed: %v", s)
	}
	if r := k.ServiceAs(platform.AdminService, admin, "POST", "/accounts/"+mgr.String()+"/status", "st-admin", suspend); r.Status != 200 {
		t.Fatalf("admin suspends: %d %s", r.Status, r.Raw)
	}

	// A Business mandate projection: its own organisation, or Admin.
	org, assignment, property := ids.New(), ids.New(), ids.New()
	ends := time.Now().UTC().Add(30 * 24 * time.Hour)
	deliver(t, k.Kit, domainkit.BusinessEvent{OrganisationID: org, TargetID: assignment, PropertyID: &property, Operation: "TRANSITIONED", State: "ACTIVE", Version: 2,
		Snapshot: domainkit.BusinessDetail{Domain: "manager_assignment", Kind: "PROPERTY_MANAGER", Title: "Managed letting", CounterpartyReference: k.RT.PartnerReference(k.Account("bizmgr@pm.test")), EndsAt: &ends}})
	read := func(svc platform.Service, d serviceauth.Delegation) int {
		return k.ServiceAs(svc, d, "GET", "/mandates/by-assignment/"+assignment.String(), "", nil).Status
	}
	if s := read(platform.BusinessOperationsService, serviceauth.Delegation{OrganizationID: org}); s != 200 {
		t.Fatalf("the owning organisation reads its mandate: %d", s)
	}
	if s := read(platform.BusinessOperationsService, serviceauth.Delegation{OrganizationID: ids.New()}); s != 404 {
		t.Fatalf("another organisation reads the mandate: %d", s)
	}
	if s := read(platform.MarketplaceService, marketplace); s != 403 {
		t.Fatalf("marketplace reads a business mandate: %d", s)
	}
	if s := read(platform.IndividualOwnerService, owner); s != 403 {
		t.Fatalf("the owner service reads a business mandate: %d", s)
	}
	if s := read(platform.AdminService, admin); s != 200 {
		t.Fatalf("admin reads the mandate: %d", s)
	}

	// Staff authorizations are not for Marketplace.
	q := "/manager-staff-authorizations/" + mgr.String() + "?firm_id=" + ids.New().String() + "&capability=inspection.perform"
	if r := k.ServiceAs(platform.MarketplaceService, marketplace, "GET", q, "", nil); r.Status != 403 {
		t.Fatalf("marketplace reads staff authorizations: %d %s", r.Status, r.Raw)
	}
	if r := k.ServiceAs(platform.IndividualOwnerService, owner, "GET", q, "", nil); r.Status == 403 {
		t.Fatalf("the owner service may ask: %d %s", r.Status, r.Raw)
	}
}
