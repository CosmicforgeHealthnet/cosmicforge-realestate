package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/originfixture"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/distribution"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// PS-25, company half: publication needs the proof that the policy asks
// for, and losing it sends a pause to every channel.
func TestPS25CompanyPublicationProof(t *testing.T) {
	c := newCommercialHTTP(t)
	_, client := newCommercialSupplyConsumer(t)
	originfixture.Canonical(t, c.db)
	pro := originfixture.NewProfessionals(t, c.supplySigner(platform.BusinessOperationsService))
	c.domain.Projects = pro.Client
	conn := c.connectMarketplace(client)
	home := passport.Property{Source: platform.DomainBusinessOperations, ID: c.property.ID}
	base := "/properties/" + c.property.ID.String() + "/passport"

	originfixture.Policy(t, c.db.Pool, passport.Policy{Source: string(home.Source), Category: "*", Requirements: []passport.Requirement{{Code: "BUILDING_SAFETY", AnyOf: []string{"INSPECTION_REPORT"}}}}, time.Now())
	id := pro.Offer(home, "INSPECTION_REPORT", time.Now())
	c.must(c.owner, "GET", base+"/offers", nil, 200)
	listing, command := c.reviewedListing(conn)
	publish := "/listings/" + listing.ID.String() + "/publish"
	c.must(c.owner, "POST", publish, command, 409)
	accept := passport.Decision{Version: 1, Action: "ACCEPT", Visibility: "BUYER", Reason: "Inspection covers the whole building"}
	outsider := c.user()
	c.secure(outsider)
	if status, raw := c.call(outsider, "POST", base+"/components/"+id.String()+"/decide", accept, nil); status != 403 && status != 404 {
		t.Fatalf("outsider decided: %d %s", status, raw)
	}
	c.must(c.owner, "POST", base+"/components/"+id.String()+"/decide", accept, 200)
	c.must(c.owner, "POST", publish, command, 202)

	originfixture.Deliver(t, c.db.Pool, pro.Change(id, func(x *passport.Component) { x.Standing = "WITHDRAWN" }))
	if err := c.domain.ProcessListingProof(t.Context(), 50); err != nil {
		t.Fatal(err)
	}
	got := commercialData[struct {
		Listing businesshttp.CommercialListing `json:"listing"`
	}](t, c.must(c.owner, "GET", "/listings/"+listing.ID.String(), nil, 200))
	if got.Listing.State != "PAUSED" {
		t.Fatalf("listing is %s", got.Listing.State)
	}
	count := func(sql string, args ...any) (n int) {
		if err := c.db.Pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count(`SELECT count(*) FROM channel_sync_jobs WHERE kind='PAUSE' AND payload->>'reason'='PROOF_REQUIRED'`) != 1 ||
		count(`SELECT count(*) FROM property_operations.passport_decisions WHERE listing_id=$1`, listing.ID) != 2 {
		t.Fatal("the pause was not queued or not recorded")
	}
	grant := commercialData[passport.Grant](t, c.must(c.owner, "POST", base+"/grants", passport.ShareInput{GranteeDomain: "professional-services", GranteeID: ids.New(), Purpose: "Structural advice", ExpiresAt: time.Now().Add(time.Hour)}, 201))
	c.must(c.owner, "POST", base+"/grants/"+grant.ID.String()+"/revoke", nil, 200)
	c.must(c.owner, "GET", base, nil, 200)
	c.must(c.owner, "GET", base+"/components/"+id.String()+"/report", nil, 200)
}

// reviewedListing prepares a complete listing up to its approved publication.
func (c *commercialHarness) reviewedListing(conn businesshttp.CommercialChannelConnection) (businesshttp.CommercialListing, businesshttp.CommercialPublishCommand) {
	c.t.Helper()
	photo := ids.New()
	c.domain.Media = &inventoryMediaFake{metadata: media.Metadata{ID: photo, OwnerDomain: string(platform.DomainBusinessOperations), OwnerType: "PROPERTY", OwnerID: c.property.ID, Status: "READY", Classification: "PUBLIC", Class: "IMAGE", MimeType: "image/jpeg"}}
	link := commercialData[struct {
		ID ids.ID `json:"media_link_id"`
	}](c.t, c.must(c.owner, "POST", "/inventory-nodes/"+c.property.ID.String()+"/media", map[string]any{"media_id": photo, "purpose": "PHOTO", "version": c.property.Version, "reason": "Public photo of the property"}, 200))
	draft := commercialData[struct {
		Listing businesshttp.CommercialListing        `json:"listing"`
		Version businesshttp.CommercialListingVersion `json:"current_version"`
	}](c.t, c.must(c.owner, "POST", "/listings", businesshttp.CommercialListingCommand{PropertyID: c.property.ID, ProductID: c.product.ID, PropertyVersion: c.property.Version, Reason: "Create the listing content",
		Content: businesshttp.CommercialContent{Title: "Apartment with an inspected building", Description: "A complete description of the property for a publication that needs a professional inspection.", Language: "en-NG", Amenities: []string{"WIFI"}, HouseRules: []string{"No smoking"}, CheckInLocal: "15:00", CheckOutLocal: "11:00", MediaLinkIDs: []ids.ID{link.ID}}}, 201))
	l := commercialData[businesshttp.CommercialListing](c.t, c.must(c.owner, "POST", "/listings/"+draft.Listing.ID.String()+"/submit", businesshttp.CommercialStateChange{Version: draft.Listing.Version, Reason: "Submit for publication review"}, 200))
	in := businesshttp.CommercialPublishCommand{Version: l.Version, ListingVersionID: draft.Version.ID, PropertyVersion: c.property.Version, ProductVersion: c.product.Version, PoolVersion: c.pool.Version, RatePlanVersion: c.rate.Version, ConnectionID: conn.ID, DateFrom: c.dates.DateFrom, DateTo: c.dates.DateTo, Reason: "Publish the inspected apartment"}
	amount := int64(20000)
	in.ApprovalID = c.approval("VERIFIED_PROPERTY_PUBLICATION", "publication:approve", distribution.Marketplace, &amount, "NGN", map[string]any{"listing_id": l.ID, "command": in})
	return l, in
}
