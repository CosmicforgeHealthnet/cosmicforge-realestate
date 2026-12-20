package integration

import (
	"bytes"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/supply"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A Business connection and Owner listing intentionally share a UUID. Public
// discovery cannot turn that coincidence into a shared resource or checkout.
func TestMarketplacePersonalDiscoveryAndSourceIsolation(t *testing.T) {
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, plainMarketplace)
	ctx := t.Context()
	common, personal, price, org := ids.New(), ids.New(), ids.New(), ids.New()
	projection := &supply.Service{Pool: k.RT.Pool, TTL: time.Hour}
	conn := supply.Connection{ID: common, OrganisationID: org, PropertyID: ids.New(), ProviderAccountID: "cf-first-party:" + org.String(), CredentialReference: "vault:marketplace"}
	if _, err := projection.Validate(ctx, org, conn); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{"content": map[string]any{"title": "Business suite"}, "listing_id": ids.New(), "product": map[string]any{"id": ids.New()}, "ari": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	hash, err := supply.PayloadHash(payload)
	if err != nil {
		t.Fatal(err)
	}
	cmd := supply.Command{ContractVersion: supply.ContractVersion, JobID: ids.New(), Connection: conn, Kind: "CONTENT", CanonicalVersion: 1, IdempotencyKey: "business-suite-v1", PayloadHash: hash, Payload: payload}
	for range 2 {
		if _, err := projection.Apply(ctx, org, cmd); err != nil {
			t.Fatal(err)
		}
	}

	when := time.Now().UTC().Add(-time.Hour)
	published := listingEvent(t, "listing.published.v1", common, personal, "PUBLISHED", 1, when)
	deliver := customer.OwnerHandler(k.RT)
	for range 2 {
		if err := k.Deliver(customer.OwnerConsumer, deliver, published); err != nil {
			t.Fatal(err)
		}
	}
	var reply atomic.Value
	reply.Store("published")
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		if c.Method != "GET" || c.Path != domainkit.OwnerPrefix+"/listings/"+common.String() ||
			c.Caller != platform.MarketplaceService || !c.Org.IsZero() || !c.Actor.IsZero() || c.Query != "" {
			t.Error("unexpected personal readback scope")
		}
		pricing := map[string]any{"active": true, "pricing_version_id": price, "base_amount_minor": 730000, "base_period": "NIGHT", "currency": "NGN"}
		snapshot := map[string]any{"listing_id": common, "property_id": personal, "title": "Bright 3-bed flat", "description": "Personal home", "version_no": 1,
			"transaction_type": "SHORT_LET", "pricing": pricing, "latitude": 6.12, "media": []string{"private-artifact"}}
		view := map[string]any{"listing_id": common, "property_id": personal, "status": "PUBLISHED", "published_version_no": 1,
			"authority_verified": true, "bookable": true, "read_at": when, "snapshot": snapshot, "owner_account_id": ids.New()}
		switch reply.Load().(string) {
		case "missing":
			return 404, nil
		case "failure":
			return 500, nil
		case "other-listing":
			view["listing_id"] = ids.New()
		case "other-property":
			view["property_id"] = ids.New()
		case "snapshot-listing":
			snapshot["listing_id"] = ids.New()
		case "snapshot-property":
			snapshot["property_id"] = ids.New()
		case "stale-price":
			pricing["active"] = false
		case "later-version":
			view["published_version_no"] = 2
		case "snapshot-version":
			snapshot["version_no"] = 2
		case "different-title":
			snapshot["title"] = "Unpublished"
		case "unverified":
			view["authority_verified"] = false
		case "withdrawn":
			view["status"] = "WITHDRAWN"
		case "paused":
			view["status"] = "PAUSED"
		case "unavailable":
			view["bookable"] = false
		}
		return 200, view
	}
	detail := "/listings/" + common.String()
	get := func(path string, status int) domaintest.Response {
		t.Helper()
		r := k.Actor(ids.Nil, "GET", path, "", nil)
		if r.Status != status {
			t.Fatalf("GET %s returned %d, want %d", path, r.Status, status)
		}
		return r
	}
	for _, suffix := range []string{"", "?source=BUSINESS"} {
		r := get("/listings"+suffix, 200)
		if len(r.Items()) != 1 || r.Items()[0].(map[string]any)["title"] != "Business suite" || get(detail+suffix, 200).Data()["listing_id"] != common.String() {
			t.Fatal("business publication changed or duplicated")
		}
	}
	if len(k.Owner.Calls()) != 0 {
		t.Fatal("default discovery contacted personal authority")
	}
	guest := k.Account("listing-source@example.test")
	for _, path := range []string{"/quotes", detail + "/views", "/checkouts/" + common.String() + "/cancel"} {
		if r := k.Actor(guest, "POST", path+"?source=OWNER", "personal-unsupported", map[string]any{}); r.Status != 400 {
			t.Fatalf("unexpected status for unsupported personal operation %s: %d", path, r.Status)
		}
	}
	for _, path := range []string{"/listings?source=OWNER&source=BUSINESS", detail + "?source=invalid", detail + "?source=OWNER&date_from=2030-01-01"} {
		get(path, 400)
	}
	if len(k.Owner.Calls()) != 0 || len(k.Business.Calls()) != 0 {
		t.Fatal("unsupported operation contacted an origin")
	}
	if len(get("/listings?source=OWNER&q=business", 200).Items()) != 0 {
		t.Fatal("wrong search scope")
	}
	items := get("/listings?source=OWNER&q=bright", 200).Items()
	if len(items) != 1 || items[0].(map[string]any)["listing_id"] != common.String() {
		t.Fatal("duplicate or missing personal publication")
	}
	full := get(detail+"?source=OWNER", 200)
	if full.Data()["title"] != "Bright 3-bed flat" || full.Data()["source"] != "OWNER" || full.Data()["price_authority"] != string(platform.IndividualOwnerService) ||
		full.Data()["pricing_version_id"] != price.String() || full.Data()["from_nightly_minor"] != 730000.0 {
		t.Fatal("personal pricing or publication changed")
	}
	for _, s := range []string{"private-artifact", "latitude", "owner_account_id", "property_id", "product_id", "snapshot"} {
		if bytes.Contains(full.Raw, []byte(s)) {
			t.Fatalf("unexpected personal field: %s", s)
		}
	}
	for _, invalid := range []string{"missing", "other-listing", "other-property", "snapshot-listing", "snapshot-property", "stale-price",
		"later-version", "snapshot-version", "different-title", "unverified", "withdrawn", "paused", "unavailable"} {
		reply.Store(invalid)
		get(detail+"?source=OWNER", 404)
		if len(get("/listings?source=OWNER", 200).Items()) != 0 {
			t.Fatalf("returned an unsafe %s publication", invalid)
		}
	}
	reply.Store("failure")
	get(detail+"?source=OWNER", 503)
	reply.Store("published")
	if err := k.Deliver(customer.OwnerConsumer, deliver, listingEvent(t, "listing.withdrawn.v1", common, personal, "WITHDRAWN", 1, when.Add(time.Minute))); err != nil {
		t.Fatal(err)
	}
	if err := k.Deliver(customer.OwnerConsumer, deliver, listingEvent(t, "listing.published.v1", common, personal, "PUBLISHED", 1, when.Add(time.Second))); err != nil {
		t.Fatal(err)
	}
	before := len(k.Owner.Calls())
	get(detail+"?source=OWNER", 404)
	if len(get("/listings?source=OWNER", 200).Items()) != 0 || len(k.Owner.Calls()) != before || get(detail, 200).Data()["title"] != "Business suite" {
		t.Fatal("late Owner publication revived a withdrawal or damaged the Business projection")
	}
}
