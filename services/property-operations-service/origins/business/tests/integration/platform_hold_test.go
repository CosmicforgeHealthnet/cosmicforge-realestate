package integration

import (
	"fmt"
	"testing"

	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func (a *annexD) decide(caller platform.Service, d serviceauth.Delegation, path, decision, reference string, status int) []byte {
	a.t.Helper()
	token, err := a.supplySigner(caller).TokenFor(string(platform.BusinessOperationsService), d)
	if err != nil {
		a.t.Fatal(err)
	}
	got, raw := a.rootCall("/internal/v1/business-supply/platform/organisations/"+path+"/decisions", businesshttp.PlatformDecision{Decision: decision, Reason: "Reports of listings that do not exist", Reference: reference}, map[string]string{"Authorization": "Bearer " + token})
	if got != status {
		a.t.Fatalf("%s got %d want %d %s", decision, got, status, raw)
	}
	return raw
}

func (a *annexD) company() (state, hold string, version int64) {
	a.t.Helper()
	if err := a.db.Pool.QueryRow(a.t.Context(), "SELECT state,platform_hold,version FROM organisations WHERE id=$1", a.owner.registered.OrganisationID).Scan(&state, &hold, &version); err != nil {
		a.t.Fatal(err)
	}
	return
}

// Only a named administrator holds a company; the company cannot lift it.
func TestPlatformHoldOfACompany(t *testing.T) {
	a := newAnnexD(t)
	org, admin := a.owner.registered.OrganisationID.String(), serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	a.decide(platform.AdminService, serviceauth.Delegation{}, org, "SUSPEND", "case-1", 403)
	a.decide(platform.ArtisanService, admin, org, "SUSPEND", "case-1", 403)
	a.decide(platform.AdminService, admin, org, "CLOSE", "case-1", 400)
	a.decide(platform.AdminService, admin, ids.New().String(), "SUSPEND", "case-1", 404)
	a.decide(platform.AdminService, admin, org, "RELEASE", "case-1", 409)
	if state, hold, _ := a.company(); state != "ACTIVE" || hold != "" {
		t.Fatal("a refused decision changed the company", state, hold)
	}

	a.decide(platform.AdminService, admin, org, "SUSPEND", "case-1", 200)
	state, hold, version := a.company()
	if state != "SUSPENDED" || hold != "SUSPENDED" {
		t.Fatal(state, hold)
	}
	// The same decision again changes nothing; its reference cannot carry another.
	a.decide(platform.AdminService, admin, org, "SUSPEND", "case-1", 200)
	if _, _, again := a.company(); again != version {
		t.Fatal("a repeated decision changed the company")
	}
	a.decide(platform.AdminService, admin, org, "RESTRICT", "case-1", 409)

	for _, target := range []string{"ACTIVE", "RESTRICTED"} {
		a.must(a.owner, "POST", lifecyclePath, map[string]any{"version": version, "state": target, "reason": "We want to trade again"}, 403)
	}
	if _, err := a.db.Pool.Exec(t.Context(), "UPDATE organisations SET state='ACTIVE' WHERE id=$1", org); err == nil {
		t.Fatal("the database let a held company trade")
	}
	if _, err := a.db.Pool.Exec(t.Context(), "DELETE FROM platform_decisions"); err == nil {
		t.Fatal("the history of decisions can be erased")
	}

	a.decide(platform.AdminService, admin, org, "RELEASE", "case-2", 200)
	if state, hold, _ = a.company(); state != "ACTIVE" || hold != "" {
		t.Fatal("not released", state, hold)
	}

	// Released with an ended verification, the company must prove itself first.
	a.decide(platform.AdminService, admin, org, "RESTRICT", "case-3", 200)
	if _, err := a.db.Pool.Exec(t.Context(), "UPDATE verification_links SET expires_at=now()-interval '1 day' WHERE organisation_id=$1 AND purpose='KYB'", org); err != nil {
		t.Fatal(err)
	}
	a.decide(platform.AdminService, admin, org, "RELEASE", "case-4", 200)
	if state, hold, _ = a.company(); state != "RESTRICTED" || hold != "" {
		t.Fatal("trades without verification", state, hold)
	}
	var decisions, trail, other int
	if err := a.db.Pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM platform_decisions WHERE decided_by=$1),(SELECT count(*) FROM audit_events WHERE action='PLATFORM_DECISION'),(SELECT count(*) FROM organisations WHERE id<>$2 AND platform_hold<>'')`, admin.ActorID, org).Scan(&decisions, &trail, &other); err != nil || decisions != 4 || trail != 4 || other != 0 {
		t.Fatal(decisions, trail, other, err)
	}
}

// A held listing leaves every channel and cannot be published again.
func TestPlatformHoldOfAListing(t *testing.T) {
	a := newAnnexD(t)
	c := a.commercialHarness
	_, client := newCommercialSupplyConsumer(t)
	l, publish := c.reviewedListing(c.connectMarketplace(client))
	hold := func(on bool) {
		t.Helper()
		// Without a new version, so that only the hold can refuse the command.
		if _, err := a.db.Pool.Exec(t.Context(), fmt.Sprintf("SET LOCAL session_replication_role=replica; UPDATE listings SET platform_hold=%t WHERE id='%s'", on, l.ID)); err != nil {
			t.Fatal(err)
		}
	}
	hold(true)
	c.must(c.owner, "POST", "/listings/"+l.ID.String()+"/publish", publish, 403)
	hold(false)
	c.must(c.owner, "POST", "/listings/"+l.ID.String()+"/publish", publish, 202)
	org, admin := a.owner.registered.OrganisationID.String(), serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	path := org + "/listings/" + l.ID.String()
	a.decide(platform.AdminService, serviceauth.Delegation{}, path, "PAUSE", "report-1", 403)
	a.decide(platform.AdminService, admin, ids.New().String()+"/listings/"+l.ID.String(), "PAUSE", "report-1", 404)
	a.decide(platform.AdminService, admin, path, "WITHDRAW", "report-1", 200)
	check := func(state, desired string, held bool) {
		t.Helper()
		var gotState, gotDesired string
		var gotHeld bool
		if err := a.db.Pool.QueryRow(t.Context(), "SELECT l.state,l.platform_hold,p.desired_state FROM listings l JOIN listing_publication p ON p.listing_id=l.id WHERE l.id=$1", l.ID).Scan(&gotState, &gotHeld, &gotDesired); err != nil || gotState != state || gotDesired != desired || gotHeld != held {
			t.Fatal(gotState, gotDesired, gotHeld, err)
		}
	}
	check("WITHDRAWN", "WITHDRAWN", true)
	if _, err := a.db.Pool.Exec(t.Context(), "UPDATE listings SET state='PUBLISHED',version=version+1 WHERE id=$1", l.ID); err == nil {
		t.Fatal("the database let a held listing be published")
	}
	a.decide(platform.AdminService, admin, path, "RELEASE", "report-2", 200)
	check("WITHDRAWN", "WITHDRAWN", false)
	a.decide(platform.AdminService, admin, path, "RELEASE", "report-3", 409)
}
