package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/distribution"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestGuestReadsTheirStayAndAsksTheHotel follows a Marketplace guest through
// a stay: they see their booking and their bill, ask for towels and for more
// nights, and learn the hotel's answers. Nothing they ask changes the booking,
// and nobody else sees any of it.
func TestGuestReadsTheirStayAndAsksTheHotel(t *testing.T) {
	c := newCommercialHTTPForArrival(t, 0)
	_, client := newCommercialSupplyConsumer(t)
	conn := c.connectMarketplace(client)
	v, stay := pmsCollectedStay(c)
	org, ada, eve := c.owner.registered.OrganisationID, ids.New(), ids.New()
	receipt := ids.New()
	for _, x := range []struct {
		sql  string
		args []any
	}{
		// The booking came through this connection for this customer.
		{`INSERT INTO channel_event_receipts(id,organisation_id,property_id,connection_id,provider_event_id,external_object_id,external_version,payload_hash,normalized,state,processed_at) VALUES($1,$2,$3,$4,'event-1','booking-1','1',repeat('a',64),'{}','ACCEPTED',now())`, []any{receipt, org, c.property.ID, conn.ID}},
		{`INSERT INTO reservation_source_refs(id,organisation_id,property_id,connection_id,reservation_id,source_service,provider,external_reservation_id,external_version,payload_hash,receipt_id,acceptance_reference,created_by_service) VALUES($1,$2,$3,$4,$5,'marketplace-service','COSMICFORGE_MARKETPLACE','booking-1','1',repeat('a',64),$6,'test','marketplace-service')`, []any{ids.New(), org, c.property.ID, conn.ID, v.Reservation.ID, receipt}},
		{`INSERT INTO reservation_guests(id,organisation_id,property_id,reservation_id,source_kind,source_reference,created_by_service) VALUES($1,$2,$3,$4,'MARKETPLACE',$5,'marketplace-service')`, []any{ids.New(), org, c.property.ID, v.Reservation.ID, "marketplace-customer:" + ada.String()}},
	} {
		if _, err := c.db.Pool.Exec(t.Context(), x.sql, x.args...); err != nil {
			t.Fatal(err)
		}
	}
	signer := c.supplySigner(platform.MarketplaceService)
	call := func(person ids.ID, method, path, key string, body any, want int) []byte {
		t.Helper()
		token, err := signer.TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{OrganizationID: org, ActorID: person, ActorDomain: platform.DomainMarketplace})
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(body)
		r, _ := http.NewRequest(method, c.server.URL+"/internal/v1/business-supply/reservations/"+v.Reservation.ID.String()+path, bytes.NewReader(raw))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s %s expected %d got %d: %s", method, path, want, resp.StatusCode, out)
		}
		return out
	}
	view := func(person ids.ID) businesshttp.GuestView {
		t.Helper()
		return commercialData[businesshttp.GuestView](t, call(person, "GET", "/guest-view?connection_id="+conn.ID.String(), "", nil, 200))
	}
	ask := func(person ids.ID, key, kind string, details map[string]any, want int) businesshttp.StayDeskRequest {
		t.Helper()
		raw := call(person, "POST", "/guest-requests", key, businesshttp.StayDeskRequestInput{ConnectionID: conn.ID, Kind: kind, Statement: "Please, for room one", Details: details}, want)
		if want != 201 {
			return businesshttp.StayDeskRequest{}
		}
		return commercialData[businesshttp.StayDeskRequest](t, raw)
	}

	// The bill grows on the hotel's side and the guest reads it.
	c.must(c.owner, "POST", "/folios/"+stay.Folio.ID.String()+"/items", businesshttp.PMSFolioPosting{Version: stay.Folio.Version, Kind: "LAUNDRY", SourceReference: "laundry-ticket-0001", Quantity: 2, AmountMinor: 3500, Currency: "NGN", PolicyReference: "house-price-list-v1", Reason: "internal note about the guest"}, 201)
	seen := view(ada)
	if len(seen.Rooms) != 1 || len(seen.Stays) != 1 || seen.Stays[0].Room == "" || seen.Stays[0].Folio == nil || !slices.Contains(seen.MayAsk, "EXTEND_STAY") || slices.Contains(seen.MayAsk, "CHANGE_DATES") {
		t.Fatalf("the guest reads an incomplete stay: %+v", seen)
	}
	folio, laundry := seen.Stays[0].Folio, false
	for _, x := range folio.Charges {
		laundry = laundry || x.Kind == "LAUNDRY" && x.AmountMinor == 3500 && x.Quantity == 2
	}
	if !laundry || folio.BalanceMinor == nil || folio.TotalMinor < 3500 {
		t.Fatalf("bill %+v", folio)
	}
	if raw := call(ada, "GET", "/guest-view?connection_id="+conn.ID.String(), "", nil, 200); bytes.Contains(raw, []byte("internal note")) || bytes.Contains(raw, []byte("laundry-ticket")) {
		t.Fatal("a staff note reached the guest")
	}
	call(eve, "GET", "/guest-view?connection_id="+conn.ID.String(), "", nil, 404)
	ask(eve, "eve-asks-0001", "HOUSEKEEPING", nil, 404)

	// Towels: staff accept, and the house gets one task.
	towels := ask(ada, "ada-towels-01", "HOUSEKEEPING", nil, 201)
	if again := ask(ada, "ada-towels-01", "HOUSEKEEPING", nil, 201); again.ID != towels.ID {
		t.Fatal("the same request was filed twice")
	}
	call(ada, "POST", "/guest-requests", "ada-towels-01", businesshttp.StayDeskRequestInput{ConnectionID: conn.ID, Kind: "SPA", Statement: "Something else"}, 409)
	// Staff see an emergency before the towels.
	alarm := ask(ada, "ada-alarm-001", "EMERGENCY", nil, 201)
	waiting := commercialData[struct {
		Items []businesshttp.StayDeskRequest `json:"items"`
	}](t, c.must(c.owner, "GET", "/stay-desk/requests?property_id="+c.property.ID.String(), nil, 200)).Items
	if len(waiting) != 2 || waiting[0].ID != alarm.ID {
		t.Fatalf("waiting %+v", waiting)
	}
	answer := func(x businesshttp.StayDeskRequest, state, words string, want int) businesshttp.StayDeskRequest {
		t.Helper()
		raw := c.must(c.owner, "POST", "/stay-desk/requests/"+x.ID.String()+"/answer", businesshttp.StayDeskAnswer{Version: x.Version, State: state, Answer: words}, want)
		if want != 200 {
			return x
		}
		return commercialData[businesshttp.StayDeskRequest](t, raw)
	}
	outsider := c.user()
	c.must(outsider, "POST", "/stay-desk/requests/"+towels.ID.String()+"/answer", businesshttp.StayDeskAnswer{Version: 1, State: "ACKNOWLEDGED"}, 404)
	taken := answer(towels, "ACKNOWLEDGED", "", 200)
	if taken.GuestRequestID == nil {
		t.Fatal("no task for the house")
	}
	answer(towels, "DONE", "Late answer", 409)
	taken = answer(taken, "DONE", "Two towels are in your room", 200)
	var tasks int
	if err := c.db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM guest_requests WHERE stay_id=$1 AND kind='HOUSEKEEPING'`, seen.Stays[0].ID).Scan(&tasks); err != nil || tasks != 1 {
		t.Fatalf("%d tasks, %v", tasks, err)
	}

	// More nights: the hotel cannot say "done" while the books say otherwise,
	// and a refusal keeps the dates and what was paid.
	ask(ada, "ada-extend-000", "EXTEND_STAY", map[string]any{"date_to": seen.Stays[0].DateTo}, 400)
	ask(ada, "ada-extend-000", "EXTEND_STAY", nil, 400)
	longer := ask(ada, "ada-extend-001", "EXTEND_STAY", map[string]any{"date_to": "2099-01-01"}, 201)
	ask(ada, "ada-extend-002", "EXTEND_STAY", map[string]any{"date_to": "2099-01-02"}, 409)
	answer(longer, "DONE", "You may stay", 409)
	answer(longer, "DECLINED", "The room is taken from that day", 200)
	after := view(ada)
	if after.DateTo != seen.DateTo || after.AmountMinor != seen.AmountMinor || after.Stays[0].DateTo != seen.Stays[0].DateTo || after.Version != seen.Version || len(after.Requests) != 3 {
		t.Fatalf("a refused extension changed the booking: %+v", after)
	}
	// The guest takes the last request back; a second time changes nothing.
	for range 2 {
		call(ada, "POST", "/guest-requests/"+alarm.ID.String()+"/withdraw", "", map[string]any{"connection_id": conn.ID, "version": alarm.Version}, 200)
	}
	call(ada, "POST", "/guest-requests/"+longer.ID.String()+"/withdraw", "", map[string]any{"connection_id": conn.ID, "version": 2}, 409)
	var told int
	if err := c.db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM outbox_events WHERE event_type='stay.request.updated.v1' AND payload::text NOT LIKE '%room one%'`).Scan(&told); err != nil || told != 7 {
		t.Fatalf("%d events, %v", told, err)
	}
}

// TestMarketplaceLearnsWhereAStayIs sends the place, the photos and who
// offers the stay with the published listing.
func TestMarketplaceLearnsWhereAStayIs(t *testing.T) {
	bad := businesshttp.ListingPlace{PropertyType: "CASTLE", City: "Lagos", StateRegion: "Lagos", CountryCode: "NG"}
	c := newCommercialHTTP(t)
	consumer, client := newCommercialSupplyConsumer(t)
	conn := c.connectMarketplace(client)
	content := businesshttp.CommercialContent{Title: "Verified apartment nightly stay", Description: "A complete property description for the approved disposable commercial publication journey.", Language: "en-NG", Amenities: []string{"WIFI"}, HouseRules: []string{"No smoking"}, CheckInLocal: "15:00", CheckOutLocal: "11:00", MediaLinkIDs: []ids.ID{ids.New()}, Place: &bad}
	c.must(c.owner, "POST", "/listings", businesshttp.CommercialListingCommand{PropertyID: c.property.ID, ProductID: c.product.ID, PropertyVersion: c.property.Version, Content: content, Reason: "Create versioned canonical property content"}, 400)
	c.publishPlace(conn, businesshttp.ListingPlace{PropertyType: "SERVICED_APARTMENT", City: "Lagos", StateRegion: "Lagos", CountryCode: "NG"})
	if err := c.domain.ProcessChannelSync(t.Context(), 10); err != nil {
		t.Fatal(err)
	}
	consumer.mu.Lock()
	defer consumer.mu.Unlock()
	for _, raw := range consumer.payloads {
		var sent struct {
			Content struct {
				Place businesshttp.ListingPlace `json:"place"`
			} `json:"content"`
			By struct {
				Name     string `json:"organisation_name"`
				Timezone string `json:"timezone"`
				Verified bool   `json:"authority_verified"`
			} `json:"offered_by"`
			Media []ids.ID `json:"media"`
		}
		if err := json.Unmarshal(raw, &sent); err != nil {
			t.Fatal(err)
		}
		if sent.Content.Place.City != "Lagos" || sent.By.Name == "" || !sent.By.Verified || len(sent.Media) != 1 {
			t.Fatalf("sent %s", raw)
		}
	}
	if len(consumer.payloads) == 0 {
		t.Fatal("nothing was sent")
	}
}

// publishPlace is publishListing for content that names its place.
func (c *commercialHarness) publishPlace(conn businesshttp.CommercialChannelConnection, place businesshttp.ListingPlace) {
	c.t.Helper()
	mediaID := ids.New()
	c.domain.Media = &inventoryMediaFake{metadata: media.Metadata{ID: mediaID, OwnerDomain: string(platform.DomainBusinessOperations), OwnerType: "PROPERTY", OwnerID: c.property.ID, Status: "READY", Classification: "PUBLIC", Class: "IMAGE", MimeType: "image/jpeg"}}
	linked := commercialData[struct {
		ID ids.ID `json:"media_link_id"`
	}](c.t, c.must(c.owner, "POST", "/inventory-nodes/"+c.property.ID.String()+"/media", map[string]any{"media_id": mediaID, "purpose": "PHOTO", "version": c.property.Version, "reason": "Reference a public approved property photo"}, 200))
	content := businesshttp.CommercialContent{Title: "Verified apartment nightly stay", Description: "A complete property description for the approved disposable commercial publication journey.", Language: "en-NG", Amenities: []string{"WIFI"}, HouseRules: []string{"No smoking"}, CheckInLocal: "15:00", CheckOutLocal: "11:00", MediaLinkIDs: []ids.ID{linked.ID}, Place: &place}
	draft := commercialData[struct {
		Listing businesshttp.CommercialListing        `json:"listing"`
		Version businesshttp.CommercialListingVersion `json:"current_version"`
	}](c.t, c.must(c.owner, "POST", "/listings", businesshttp.CommercialListingCommand{PropertyID: c.property.ID, ProductID: c.product.ID, PropertyVersion: c.property.Version, Content: content, Reason: "Create versioned canonical property content"}, 201))
	review := commercialData[businesshttp.CommercialListing](c.t, c.must(c.owner, "POST", "/listings/"+draft.Listing.ID.String()+"/submit", businesshttp.CommercialStateChange{Version: draft.Listing.Version, Reason: "Submit complete content for independent publication review"}, 200))
	command := businesshttp.CommercialPublishCommand{Version: review.Version, ListingVersionID: draft.Version.ID, PropertyVersion: c.property.Version, ProductVersion: c.product.Version, PoolVersion: c.pool.Version, RatePlanVersion: c.rate.Version, ConnectionID: conn.ID, DateFrom: c.dates.DateFrom, DateTo: c.dates.DateTo, Reason: "Publish verified canonical supply to the certified test consumer"}
	amount := int64(20000)
	command.ApprovalID = c.approval("VERIFIED_PROPERTY_PUBLICATION", "publication:approve", distribution.Marketplace, &amount, "NGN", map[string]any{"listing_id": review.ID, "command": command})
	c.must(c.owner, "POST", "/listings/"+review.ID.String()+"/publish", command, 202)
}
