package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestWarehouseInventoryControls(t *testing.T) { exerciseCommerce(t, exerciseInventoryControls) }

func exerciseInventoryControls(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, item domainkit.CommerceLine) {
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		if want >= 400 {
			return nil
		}
		return r.Data()
	}
	worker := k.Account("counter@example.test")
	session, member := ids.New(), ids.New()
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner)
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", worker)
	exec(`INSERT INTO provider_staff(id,workspace_id,invited_by,invitee_email,permissions,warehouse_id,account_id,state,notification_recipient,accepted_at)
 SELECT $1,workspace_id,$2,'counter@example.test',ARRAY['VENDOR_WAREHOUSE'],id,$3,'ACTIVE',$4,now() FROM vendor_warehouses WHERE id=$5`, member, owner, worker, ids.New(), warehouse)
	var workspace ids.ID
	if e := k.RT.Pool.QueryRow(ctx, "SELECT workspace_id FROM vendor_warehouses WHERE id=$1", warehouse).Scan(&workspace); e != nil {
		t.Fatal(e)
	}
	const root = "/vendor/inventory"
	post := func(actor ids.ID, path string, body any) domaintest.Response {
		return k.Actor(actor, "POST", root+path, ids.New().String(), body)
	}
	get := func(actor ids.ID, path string) domaintest.Response { return k.Actor(actor, "GET", root+path, "", nil) }
	receipt := map[string]any{"sku_id": item.Variant, "warehouse_id": warehouse, "batch": "Serialized", "qty": "2", "unit": "BAG", "owner_ref": "VENDOR", "serial": "CF-777", "unit_cost_minor": 500, "cost_currency": "NGN"}
	expect(post(owner, "/receive", receipt), 400)
	receipt["qty"] = "1"
	serial := expect(post(owner, "/receive", receipt), 201)["lot_id"]
	receipt["serial"], receipt["batch"] = "cf-777", "Duplicated"
	expect(post(owner, "/receive", receipt), 409)
	delete(receipt, "serial")
	receipt["batch"], receipt["qty"] = "Measured", "12"
	received := expect(k.Actor(owner, "POST", "/vendor/receipts", ids.New().String(), receipt), 201)
	lot := received["lot_id"].(string)
	receiptPath := "/vendor/receipts/" + received["movement_id"].(string)
	receipt["unit_cost_minor"] = 750
	expect(post(owner, "/receive", receipt), 422)
	delete(receipt, "unit_cost_minor")
	delete(receipt, "cost_currency")
	for _, ownership := range []string{"PROJECT", "CONSIGNMENT"} {
		receipt["owner_ref"] = ownership
		delete(receipt, "custody_ref")
		expect(post(owner, "/receive", receipt), 400)
		receipt["custody_ref"] = ids.New()
		external := expect(post(owner, "/receive", receipt), 201)["lot_id"]
		expect(post(owner, "/reserve", map[string]any{"lot_id": external, "qty": "1", "unit": "BAG", "expires_at": time.Now().UTC().Add(time.Hour)}), 422)
	}
	same := false
	for _, raw := range get(owner, "?workspace_id="+workspace.String()).Items() {
		row := raw.(map[string]any)
		if row["lot_id"] == lot && row["value_minor"] == "6000" && row["cost_currency"] == "NGN" {
			same = true
		}
	}
	if !same {
		t.Fatal("lot cost not valued")
	}
	if len(get(other, "/counting-lots").Items()) != 0 || len(get(worker, "?workspace_id="+workspace.String()).Items()) != 0 {
		t.Fatal("inventory access leaked")
	}
	lots := get(worker, "/counting-lots")
	expect(lots, 200)
	if len(lots.Items()) != 5 {
		t.Fatal(string(lots.Raw))
	}
	for _, raw := range lots.Items() {
		row := raw.(map[string]any)
		if row["warehouse_id"] != warehouse.String() || row["unit_cost_minor"] != nil || row["on_hand"] != nil {
			t.Fatal(row)
		}
	}
	count := map[string]any{"lot_id": serial, "unit": "BAG", "version": 1, "qty": "2", "reason": "Physical count"}
	expect(post(worker, "/counts", count), 409)
	count["lot_id"], count["qty"] = lot, "-1"
	expect(post(worker, "/counts", count), 400)
	count["qty"] = "7"
	expect(post(other, "/counts", count), 409)
	id := expect(post(worker, "/counts", count), 201)["id"]
	stale := expect(post(worker, "/counts", count), 201)["id"]
	held := expect(post(owner, "/reserve", map[string]any{"lot_id": lot, "unit": "BAG", "qty": "9", "expires_at": time.Now().UTC().Add(time.Hour)}), 201)["id"].(string)
	valuations := "/workspaces/" + workspace.String() + "/inventory-valuations"
	expect(k.Actor(worker, "POST", valuations, ids.New().String(), nil), 404)
	expect(k.Actor(owner, "POST", valuations, ids.New().String(), nil), 403)
	capture := func(key string) map[string]any {
		t.Helper()
		return expect(k.ActorSession(owner, session, "POST", valuations, key, nil), 201)
	}
	key := ids.New().String()
	// The four seeded lots include one customer lot and three uncosted vendor lots.
	first := capture(key)
	snapshot := first["id"].(string)
	if capture(key)["id"] != snapshot || first["totals"].(map[string]any)["NGN"] != "6500" || first["external_lots"] != float64(3) || first["uncosted_lots"] != float64(3) || first["lot_count"] != float64(8) {
		t.Fatal("unexpected valuation", first)
	}
	lines := "/valuations/" + snapshot + "/lines"
	if len(get(worker, lines).Items()) != 0 || len(k.Actor(other, "GET", valuations, "", nil).Items()) != 0 {
		t.Fatal("valuation leaked")
	}
	approval := map[string]any{"count_id": id, "decision": "APPROVE", "reason": "Verified breakage"}
	decide := func() domaintest.Response {
		return k.ActorSession(owner, session, "POST", root+"/adjust", ids.New().String(), approval)
	}
	expect(post(worker, "/adjust", approval), 403)
	expect(post(owner, "/adjust", approval), 403)
	expect(decide(), 409)
	expect(k.Actor(owner, "POST", "/vendor/reservations/"+held+"/release", ids.New().String(), nil), 200)
	expect(decide(), 200)
	expect(decide(), 409)
	approval["count_id"] = stale
	expect(decide(), 409)
	approval["decision"] = "DECLINE"
	expect(decide(), 200)
	second := capture(ids.New().String())
	if second["totals"].(map[string]any)["NGN"] != "4000" || len(k.Actor(owner, "GET", valuations, "", nil).Items()) != 2 {
		t.Fatal("adjustment not reflected", second)
	}
	frozen := false
	for _, entry := range get(owner, lines).Items() {
		line := entry.(map[string]any)
		if line["lot_id"] == lot {
			frozen = line["value_minor"] == "6000" && line["on_hand"] == "12.000000" && line["held"] == "9.000000"
		}
		if line["owner_ref"] != "VENDOR" && line["value_minor"] != nil {
			t.Fatal("third-party stock valued")
		}
	}
	if !frozen {
		t.Fatal("valuation history drift")
	}
	if _, err := k.RT.Pool.Exec(ctx, "UPDATE vendor_valuation_lines SET on_hand=on_hand WHERE snapshot_id=$1", snapshot); err == nil {
		t.Fatal("rewrote frozen stock")
	}
	check := expect(get(owner, "/"+lot+"/reconciliation"), 200)
	if check["balanced"] != true || check["on_hand"] != "7.000000" || check["count_adjustment"] != "-5.000000" {
		t.Fatal(check)
	}
	if len(get(owner, "/counts").Items()) != 2 || len(get(worker, "/counts").Items()) != 0 {
		t.Fatal("count review visibility")
	}
	count["version"] = 2
	approval["count_id"] = expect(post(worker, "/counts", count), 201)["id"]
	exec("UPDATE provider_staff SET state='REVOKED',ended_at=now() WHERE id=$1", member)
	approval["decision"] = "APPROVE"
	expect(decide(), 409)
	if len(get(worker, "/counting-lots").Items()) != 0 {
		t.Fatal("revoked employee can count")
	}
	assertCountedInventory(t, k, owner, workspace, warehouse, item.Variant)
	persisted := expect(k.Actor(owner, "GET", receiptPath, "", nil), 200)
	if persisted["qty"] != "12.000000" || persisted["lot_id"] != lot || persisted["received_by"] != owner.String() {
		t.Fatal("receipt changed after count")
	}
	expect(k.Actor(other, "GET", receiptPath, "", nil), 404)
	operations := "/vendor/warehouses/" + warehouse.String() + "/operations"
	expect(k.Actor(other, "GET", operations, "", nil), 404)
	summary := expect(k.Actor(owner, "GET", operations, "", nil), 200)
	if summary["closure_blocked"] != true || len(summary["stock"].([]any)) != 4 || summary["handling_last_720_hours"].(map[string]any)["mean_pack_seconds"] != nil {
		t.Fatal(summary)
	}
}
