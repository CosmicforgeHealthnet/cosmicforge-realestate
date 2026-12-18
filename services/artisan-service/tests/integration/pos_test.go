package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"testing"
	"time"
)

func exercisePOS(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, item domainkit.CommerceLine) {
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
			t.Fatalf("want %d got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	session, device := ids.New(), ids.New()
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner)
	actor := k.Account("cashier@example.test")
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", actor)
	exec(`INSERT INTO provider_staff(id,workspace_id,invited_by,invitee_email,permissions,warehouse_id,account_id,state,notification_recipient,accepted_at)
 SELECT $1,workspace_id,$2,'cashier@example.test',ARRAY['VENDOR_CASHIER'],id,$3,'ACTIVE',$4,now() FROM vendor_warehouses WHERE id=$5`, ids.New(), owner, actor, ids.New(), warehouse)
	const base = "/vendor/pos/"
	manager := func(path string, b any) domaintest.Response {
		return k.ActorSession(owner, session, "POST", base+path, ids.New().String(), b)
	}
	cash := func(path string, b any) domaintest.Response {
		return k.Actor(actor, "POST", base+path, ids.New().String(), b)
	}
	get := func(w ids.ID, path string) domaintest.Response { return k.Actor(w, "GET", base+path, "", nil) }
	register := expect(manager("registers", map[string]any{"warehouse_id": warehouse, "label": "Main"}), 201)["id"].(string)
	start := map[string]any{"register_id": register, "device_id": device, "opening_minor": 500}
	expect(k.Actor(other, "POST", base+"shifts", ids.New().String(), start), 404)
	shift := expect(cash("shifts", start), 201)["id"].(string)
	expect(cash("shifts", start), 409)
	stock := get(actor, "registers/"+register+"/stock?sku=BAG")
	expect(stock, 200)
	if len(stock.Items()) != 3 {
		t.Fatal(string(stock.Raw))
	}
	if len(get(other, "registers/"+register+"/stock?sku=BAG").Items()) != 0 {
		t.Fatal("cross-company inventory")
	}
	var lot ids.ID
	if e := k.RT.Pool.QueryRow(ctx, "SELECT id FROM vendor_stock_lots WHERE sku_id=$1 AND batch='b'", item.Variant).Scan(&lot); e != nil {
		t.Fatal(e)
	}
	line := map[string]any{"lot_id": lot, "product_id": item.Product, "product_version": 1, "variant_id": item.Variant, "quantity": "1", "unit": "BAG", "subtotal_minor": 100}
	cart := map[string]any{"local_id": ids.New(), "device_id": device, "shift_id": shift, "currency": "NGN", "mode": "OFFLINE_CASH", "occurred_at": time.Now().UTC(), "lines": []any{line}, "amount_minor": 100}
	expect(cash("sales", cart), 400)
	recorded := expect(cash("sync", cart), 201)
	sale := recorded["id"].(string)
	if recorded["number"] != float64(1) || expect(cash("sync", cart), 200)["id"] != sale {
		t.Fatal("local receipt replay")
	}
	cart["occurred_at"] = time.Now().UTC()
	expect(cash("sync", cart), 409)
	expect(get(other, "receipts/"+sale), 404)
	expect(get(actor, "receipts/"+sale), 200)
	// One remaining unit is held for an online buyer.
	exec("INSERT INTO vendor_stock_reservations(id,lot_id,qty,created_by,expires_at,state) VALUES($1,$2,1,$3,now()+interval '1 hour','HELD')", ids.New(), lot, owner)
	exec("INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id) SELECT $1,$2,id,'HOLD',qty,$3 FROM vendor_stock_reservations WHERE lot_id=$2", ids.New(), lot, owner)
	cart["local_id"] = ids.New()
	conflict := expect(cash("sync", cart), 202)["id"].(string)
	cart["mode"] = "CASH"
	cart["local_id"] = ids.New()
	expect(cash("sales", cart), 409)
	closePath := "shifts/" + shift + "/close"
	count := map[string]any{"counted_minor": 480}
	expect(cash(closePath, count), 409)
	adjustment := map[string]any{"amount_minor": 100, "reason": "Inspected and refunded cash"}
	expect(manager("sales/"+conflict+"/dismiss", adjustment), 200)
	expect(cash("sales/"+sale+"/void", adjustment), 403)
	expect(manager("sales/"+sale+"/return", adjustment), 200)
	expect(manager("sales/"+sale+"/void", adjustment), 409)
	check := expect(k.Actor(owner, "GET", "/vendor/inventory/"+lot.String()+"/reconciliation", "", nil), 200)
	if check["balanced"] != true {
		t.Fatal(check)
	}
	if len(get(owner, "shifts/"+shift+"/receipts").Items()) != 2 {
		t.Fatal("missing register entries")
	}
	closing := expect(cash(closePath, count), 200)
	if closing["variance_minor"] != float64(-20) || closing["state"] != "VARIANCE" {
		t.Fatal(closing)
	}
	expect(cash("sales", cart), 409)
	count["reason"] = "Verified short count"
	review := "shifts/" + shift + "/approve-variance"
	expect(cash(review, count), 404)
	expect(manager(review, count), 200)
	expect(manager(review, count), 409)
	next := expect(cash("shifts", start), 201)["id"].(string)
	cart["shift_id"] = next
	cart["local_id"] = ids.New()
	cart["occurred_at"] = time.Now().UTC()
	cart["discount_minor"] = 10
	cart["amount_minor"] = 90
	cart["included_tax_minor"] = 5
	cart["tax_basis"] = "Approved store terms"
	expect(cash("sales", cart), 403)
	expect(manager("approve-cart", cart), 201)
	cart["included_tax_minor"] = 4
	expect(cash("sales", cart), 403)
	cart["included_tax_minor"] = 5
	billed := expect(cash("sales", cart), 201)
	if billed["included_tax_minor"] != float64(5) || billed["amount_minor"] != float64(90) {
		t.Fatal(billed)
	}
	closing = expect(cash("shifts/"+next+"/close", map[string]int{"counted_minor": 590}), 200)
	if closing["state"] != "CLOSED" {
		t.Fatal(closing)
	}
	third := expect(cash("shifts", start), 201)["id"].(string)
	previous := "sales/" + billed["id"].(string)
	adjustment["amount_minor"] = 90
	expect(manager(previous+"/void", adjustment), 409)
	expect(manager(previous+"/return", adjustment), 200)
	var member ids.ID
	if e := k.RT.Pool.QueryRow(ctx, "SELECT id FROM provider_staff WHERE account_id=$1", actor).Scan(&member); e != nil {
		t.Fatal(e)
	}
	expect(manager("registers/"+register+"/supervisors", map[string]any{"membership_id": member, "enabled": true}), 200)
	exec("UPDATE provider_staff SET state='REVOKED',ended_at=now() WHERE account_id=$1", actor)
	expect(get(actor, "receipts/"+sale), 404)
	expect(cash("sales", cart), 404)
	closing = expect(manager("shifts/"+third+"/close", map[string]int{"counted_minor": 410}), 200)
	if closing["state"] != "CLOSED" {
		t.Fatal(closing)
	}
}
