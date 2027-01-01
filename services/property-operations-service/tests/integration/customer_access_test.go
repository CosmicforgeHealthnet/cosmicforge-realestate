package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/relations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// A tenant gets a code, a door fails, somebody learns the code, the owner
// cannot lock the tenant out, and an early end closes every way in.
func TestCustomerAccessEndsWithTheTenancy(t *testing.T) {
	b := buildingFixture(t)
	owner, account := b.owner("keeper", "+2348030000331")
	home := b.property(account, "14 Rose Street")
	owner, _ = b.adopt(owner, authority.Owner, home)
	other, _ := b.owner("otherkeeper", "+2348030000332")
	other, _ = b.adopt(other, authority.Owner)
	ada, eve := customerNamed(), customerNamed()
	tenancy, future := b.tenancy(home, ada.ActorID, "ACTIVE"), b.tenancy(home, eve.ActorID, "ENDED")

	base := "/workspaces/" + owner.OrganizationID.String() + "/customer-access"
	now := time.Now().UTC().Truncate(time.Second)
	in := func(record ids.ID, purpose, method, code string, days int) map[string]any {
		return map[string]any{"record_id": record, "kind": "tenancy", "property_id": home, "purpose": purpose, "method": method, "device": "Front door", "code": code, "manual_fallback": "Ask the caretaker at the gate", "starts_at": now.Add(-time.Minute), "ends_at": now.AddDate(0, 0, days)}
	}
	noFallback := in(tenancy, "OCCUPANCY", "CODE", "4711", 30)
	noFallback["manual_fallback"] = ""
	b.must(400, owner, "POST", base, noFallback)
	b.must(409, owner, "POST", base, in(tenancy, "MAINTENANCE", "KEY", "", 3)) // a visit is no longer than a day
	b.must(409, owner, "POST", base, in(future, "OCCUPANCY", "KEY", "", 30))   // that lease ended
	b.must(404, owner, "POST", base, in(ids.New(), "OCCUPANCY", "KEY", "", 30))
	b.must(403, other, "POST", base, in(tenancy, "OCCUPANCY", "KEY", "", 30))
	b.must(404, other, "POST", "/workspaces/"+other.OrganizationID.String()+"/customer-access", in(tenancy, "OCCUPANCY", "KEY", "", 30))
	// The holder names the property as their workspace shows it.
	shown := in(tenancy, "OCCUPANCY", "CODE", "4711", 30)
	var canonical ids.ID
	if err := b.rt.Pool.QueryRow(t.Context(), `SELECT property_id FROM property_operations.property_origins WHERE source_property_id=$1`, home).Scan(&canonical); err != nil || canonical == home {
		t.Fatal("the property has no number of its workspace", err)
	}
	shown["property_id"] = canonical
	given := b.must(201, owner, "POST", base, shown)
	if strings.Contains(given.raw, "4711") || strings.Contains(given.raw, ada.ActorID.String()) {
		t.Fatalf("the holder's answer says too much: %s", given.raw)
	}
	id := given.data["id"].(string)
	var plain int
	if err := b.rt.Pool.QueryRow(t.Context(), `SELECT count(*) FROM property_operations.access_passes WHERE position('4711'::bytea in code_sealed)>0`).Scan(&plain); err != nil || plain != 0 {
		t.Fatal("the code is stored in the clear", err)
	}

	desk := func(want int, path, method string, body any) map[string]any {
		t.Helper()
		return b.signed(want, platform.MarketplaceService, ada, method, "/desk/access"+path, body)
	}
	b.signed(404, platform.MarketplaceService, eve, "POST", "/desk/access/"+id+"/code", map[string]any{})
	if items := desk(200, "", "GET", nil)["items"].([]any); len(items) != 1 || obj(items[0])["id"] != id {
		t.Fatalf("the customer's access %v", items)
	}
	if items := b.signed(200, platform.MarketplaceService, eve, "GET", "/desk/access", nil)["items"].([]any); len(items) != 0 {
		t.Fatalf("somebody else's access %v", items)
	}
	if code := desk(200, "/"+id+"/code", "POST", map[string]any{}); code["code"] != "4711" {
		t.Fatalf("code %v", code)
	}
	step := func(version int, action string) map[string]any {
		return map[string]any{"version": version, "action": action, "note": "Noted at the door"}
	}
	desk(200, "/"+id+"/steps", "POST", step(1, "DEVICE_FAILED"))
	desk(400, "/"+id+"/steps", "POST", step(2, "REVOKE"))
	if v := b.must(200, owner, "POST", base+"/"+id+"/steps", step(2, "MANUAL_ACCESS")); v.data["device_failed_at"] == nil || len(v.data["history"].([]any)) != 4 {
		t.Fatalf("history %s", v.raw)
	}
	// Whoever lives here is never locked out without another way in.
	if v := b.must(409, owner, "POST", base+"/"+id+"/steps", step(3, "REVOKE")); !strings.Contains(v.raw, "REPLACEMENT_REQUIRED") {
		t.Fatal(v.raw)
	}
	key := b.must(201, owner, "POST", base, in(tenancy, "OCCUPANCY", "KEY", "", 30)).data["id"].(string)
	b.must(200, owner, "POST", base+"/"+id+"/steps", step(3, "REVOKE"))
	desk(409, "/"+id+"/code", "POST", map[string]any{})
	third := b.must(201, owner, "POST", base, in(tenancy, "OCCUPANCY", "CODE", "8899", 30)).data["id"].(string)
	if v := desk(200, "/"+third+"/steps", "POST", step(1, "COMPROMISED")); v["state"] != "COMPROMISED" || v["reset_due"] != true {
		t.Fatalf("a known code stays valid: %v", v)
	}
	desk(409, "/"+third+"/code", "POST", map[string]any{})
	b.must(200, owner, "POST", base+"/"+third+"/steps", step(2, "RESET_DONE"))
	last := b.must(201, owner, "POST", base, in(tenancy, "OCCUPANCY", "CODE", "1357", 30)).data["id"].(string)

	// The tenant sees rent that is due soon, and nobody else's.
	b.unlinked(`INSERT INTO po_owner.rent_obligations(id,tenancy_id,property_id,kind,period_start,period_end,due_date,amount_minor,currency,status,created_at,updated_at)
 SELECT $2::uuid,$1::uuid,$3::uuid,'RENT',current_date,current_date+29,current_date+5,150000,'NGN','DUE',now(),now() UNION ALL SELECT $4::uuid,$1,$3,'RENT',current_date+300,current_date+329,current_date+300,150000,'NGN','SCHEDULED',now(),now()`, tenancy, ids.New(), home, ids.New())
	rents := func(who serviceauth.Delegation) (n int) {
		for _, v := range b.signed(200, platform.MarketplaceService, who, "GET", "/desk/records", nil)["items"].([]any) {
			if r := v.(map[string]any); r["kind"] == "rent_obligation" {
				if r["parent_id"] != tenancy.String() || r["state"] != "DUE" || r["amount_minor"].(float64) != 150000 {
					t.Fatalf("rent %v", r)
				}
				n++
			}
		}
		return n
	}
	if rents(ada) != 1 || rents(eve) != 0 {
		t.Fatal("rent is shown to the wrong person")
	}

	// The lease ends early: the code is closed at once, before any sweep.
	b.unlinked(`UPDATE po_owner.tenancies SET status='ENDED' WHERE id=$1`, tenancy)
	desk(409, "/"+last+"/code", "POST", map[string]any{})
	b.must(409, owner, "POST", base, in(tenancy, "OCCUPANCY", "KEY", "", 5))
	tx, err := b.rt.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ended, err := relations.EndPasses(t.Context(), tx, time.Now().Add(10*time.Minute))
	if err == nil {
		err = tx.Commit(t.Context())
	}
	if err != nil || len(ended) != 2 {
		t.Fatalf("ended %v %v", ended, err)
	}
	if v := b.must(200, owner, "GET", base+"/"+key, nil); v.data["state"] != "ENDED" || v.data["reset_due"] != true {
		t.Fatalf("the key is not asked back: %s", v.raw)
	}
	b.must(409, owner, "POST", base+"/"+last+"/steps", step(2, "REVOKE"))
	b.must(200, owner, "POST", base+"/"+last+"/steps", step(2, "RESET_DONE"))
}

// The seller learns whether the condition is met, and nothing else.
func TestHolderSeesOnlyTheFinancingStatus(t *testing.T) {
	b := buildingFixture(t)
	owner, account := b.owner("seller", "+2348030000341")
	home := b.property(account, "16 Rose Street")
	owner, _ = b.adopt(owner, authority.Owner, home)
	ada, eve := customerNamed(), customerNamed()
	tenancy := b.tenancy(home, ada.ActorID, "ACTIVE")
	say := map[string]any{"request_id": ids.New(), "source_domain": "individual-owner", "kind": "tenancy", "record_id": tenancy, "status": "PENDING"}
	b.signed(404, platform.MarketplaceService, eve, "POST", "/desk/financing-status", say)
	b.signed(200, platform.MarketplaceService, ada, "POST", "/desk/financing-status", say)
	say["status"] = "NOT_MET"
	b.signed(200, platform.MarketplaceService, ada, "POST", "/desk/financing-status", say)
	list := b.must(200, owner, "GET", "/workspaces/"+owner.OrganizationID.String()+"/financing-statuses?property_id="+home.String(), nil)
	if items := list.data["items"].([]any); len(items) != 1 || obj(items[0])["status"] != "NOT_MET" || strings.Contains(list.raw, ada.ActorID.String()) {
		t.Fatalf("statuses %s", list.raw)
	}
}
