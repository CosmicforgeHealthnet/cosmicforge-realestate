package e2e

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// TestPublicationNeedsProvenAuthorityRealProcess takes a published home whose
// owner then changes its address, so that the proof of ownership no longer
// covers it. It leaves the Marketplace, and nobody can bring it back before
// the new address is proven: not the owner, their manager, administration,
// another service or an event that merely says it is published.
func TestPublicationNeedsProvenAuthorityRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	m, adopt := p.managedListingIdentity(t, "gate", "RENT_LONG_TERM", []string{"property.view", "listing.manage", "listing.publish", "listing.pause"}, 0)
	listing, property := "/api/v1/owner/listings/"+m.listingID.String(), "/api/v1/owner/properties/"+m.propertyID.String()
	market := func(status string) {
		t.Helper()
		testkit.Eventually(t, 45*time.Second, func() bool { return p.marketListingStatus(m.listingID) == status }, "Marketplace never showed %s", status)
	}
	public := func() int {
		return p.asUser("", "GET", "/api/v1/marketplace/listings/"+m.listingID.String()+"?source=OWNER", nil, "").status
	}
	status := func() string {
		return dataMap(t, p.asUser(m.tok, "GET", listing, nil, ""), 200)["status"].(string)
	}
	market("PUBLISHED")
	if got := public(); got != 200 {
		t.Fatalf("the proven home is not on sale: %d", got)
	}

	personal := adopt() // the same owner through their one Property Operations identity
	before := dataMap(t, p.asUser(m.tok, "GET", property, nil, ""), 200)
	dataMap(t, p.ifMatch(m.tok, "PATCH", property, int64(before["version"].(float64)), map[string]any{"address": map[string]any{
		"line1": "9 Another Road", "city": "Lagos", "state_region": "Lagos", "country_code": "NG"}}), 200)
	if got := status(); got != "PAUSED" {
		t.Fatalf("the home is still %s after its proof ended", got)
	}
	market("PAUSED")

	unproven := func(who string, r response) {
		t.Helper()
		if r.status != 422 || !strings.Contains(string(r.body), "PROPERTY_AUTHORITY_UNVERIFIED") {
			t.Fatalf("%s: %d %s", who, r.status, r.body)
		}
	}
	unproven("the owner", p.asUser(m.tok, "POST", listing+"/publish", nil, ids.New().String()))
	// The workspace views of the shared identity read; they never publish.
	mustStatus(t, p.asUser(personal.access, "POST", strings.Replace(listing, "/api/v1/owner", "/api/v1/property-operations/personal", 1)+"/publish", nil, ids.New().String()), 403)

	copied := dataMap(t, p.asUser(m.tok, "POST", listing+"/copy", nil, ids.New().String()), 201)
	unproven("a copy", p.asUser(m.tok, "POST", "/api/v1/owner/listings/"+copied["id"].(string)+"/publish", nil, ids.New().String()))

	stranger, _ := p.activeOwner(t)
	mustStatus(t, p.asUser(stranger, "POST", listing+"/publish", nil, ids.New().String()), 404)

	p.managerStepUp(t, m)
	if r := p.pmCommand(t, m, "LISTING_PUBLISH", map[string]any{"listing_id": m.listingID.String()}, ""); r["state"] == "COMMITTED" {
		t.Fatalf("the manager published it: %v", r)
	}

	// Administration can hold and release a listing; it has no way to publish.
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	moderate := func(caller platform.Service, action string) response {
		return p.actor(caller, admin, "POST", "/listings/"+m.listingID.String()+"/moderation", map[string]string{"action": action, "reason_code": "TEST_LISTING_REVIEW"})
	}
	for _, action := range []string{"RELEASE", "PUBLISH", "APPROVE"} {
		if r := moderate(platform.AdminService, action); r.status < 400 || r.status >= 500 {
			t.Fatalf("administration %s: %d %s", action, r.status, r.body)
		}
	}
	// No other service may sign for the owner or for administration.
	for _, caller := range []platform.Service{platform.MarketplaceService, platform.PropertyManagerService} {
		mustStatus(t, moderate(caller, "RELEASE"), 403)
	}

	// An event is a hint. Marketplace asks the owner's records before it
	// shows a home, so even one from the right producer changes nothing.
	nc, err := nats.Connect(p.nats.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	js, err := nc.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	subject := "realestate.listing.published.v1"
	stream, err := js.StreamNameBySubject(subject)
	if err != nil {
		t.Fatal(err)
	}
	last, err := js.GetLastMsg(stream, subject)
	if err != nil {
		t.Fatal(err)
	}
	var envelope map[string]any
	if err := json.Unmarshal(last.Data, &envelope); err != nil {
		t.Fatal(err)
	}
	payload := envelope["payload"].(map[string]any)
	payload["version_no"], payload["occurred_at"] = 99, time.Now().UTC()
	for _, producer := range []any{string(platform.ArtisanService), envelope["producer"]} {
		envelope["event_id"], envelope["producer"] = ids.New().String(), producer
		raw, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := js.Publish(subject, raw); err != nil {
			t.Fatal(err)
		}
	}
	market("PUBLISHED")
	if got := public(); got != 404 {
		t.Fatalf("a forged event put the home on sale: %d", got)
	}
	if got := status(); got != "PAUSED" {
		t.Fatalf("the home is %s", got)
	}
}
