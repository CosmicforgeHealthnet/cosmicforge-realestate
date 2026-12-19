package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestStockConditionLedger(t *testing.T) {
	exerciseCommerce(t, func(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, item domainkit.CommerceLine) {
		ctx := t.Context()
		session, worker := ids.New(), k.Account("damage.counter@example.test")
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", worker)
		exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner)
		exec(`INSERT INTO provider_staff(id,workspace_id,invited_by,invitee_email,permissions,warehouse_id,account_id,state,notification_recipient,accepted_at)
 SELECT $1,workspace_id,$2,'damage.counter@example.test',ARRAY['VENDOR_WAREHOUSE'],id,$3,'ACTIVE',$4,now() FROM vendor_warehouses WHERE id=$5`, ids.New(), owner, worker, ids.New(), warehouse)
		var workspace ids.ID
		if err := k.RT.Pool.QueryRow(ctx, "SELECT workspace_id FROM vendor_warehouses WHERE id=$1", warehouse).Scan(&workspace); err != nil {
			t.Fatal(err)
		}
		const root = "/vendor/inventory"
		post := func(actor ids.ID, path string, body any) domaintest.Response {
			return k.Actor(actor, "POST", root+path, ids.New().String(), body)
		}
		check := func(r domaintest.Response, want int) map[string]any {
			t.Helper()
			if r.Status != want {
				t.Fatalf("expected %d, received %d %s", want, r.Status, r.Raw)
			}
			if want >= 400 {
				return nil
			}
			return r.Data()
		}
		lot := check(post(owner, "/receive", map[string]any{"sku_id": item.Variant, "warehouse_id": warehouse, "batch": "Damaged packages", "qty": "6", "unit": "BAG", "owner_ref": "VENDOR"}), 201)["lot_id"].(string)
		in := map[string]any{"lot_id": lot, "version": 1, "qty": "2", "unit": "BAG", "condition": "DAMAGED", "reason": "Packing split on arrival"}
		check(post(other, "/conditions", in), 409)
		damage := check(post(worker, "/conditions", in), 201)["id"].(string)
		check(post(worker, "/conditions", in), 409)
		in["condition"], in["version"], in["qty"] = "QUARANTINE", 2, "5"
		check(post(owner, "/conditions", in), 409)
		in["qty"] = "3"
		check(post(owner, "/conditions", in), 201)
		check(k.Actor(owner, "POST", "/vendor/reservations/"+damage+"/release", ids.New().String(), nil), 404)
		reserve := map[string]any{"lot_id": lot, "qty": "2", "unit": "BAG", "expires_at": time.Now().UTC().Add(time.Hour)}
		check(post(owner, "/reserve", reserve), 409)
		verify := func(available, damaged string) {
			t.Helper()
			r := check(k.Actor(owner, "GET", root+"/"+lot+"/reconciliation", "", nil), 200)
			if r["balanced"] != true || r["on_hand"] != "6.000000" || r["damaged"] != damaged || r["quarantine"] != "3.000000" {
				t.Fatal(r)
			}
			for _, raw := range k.Actor(owner, "GET", root+"?workspace_id="+workspace.String(), "", nil).Items() {
				line := raw.(map[string]any)
				if line["lot_id"] == lot {
					if line["available"] != available || line["damaged"] != damaged || line["quarantine"] != "3.000000" {
						t.Fatal(line)
					}
					return
				}
			}
			t.Fatal("missing lot")
		}
		verify("1.000000", "2.000000")
		if _, e := k.RT.Pool.Exec(ctx, "UPDATE vendor_stock_reservations SET state='RELEASED' WHERE id=$1", damage); e == nil {
			t.Fatal("bypassed release inspection")
		}
		path := "/conditions/" + damage + "/clear"
		findings := map[string]any{"version": 3, "findings": "Outer wrapper replaced and all seals inspected"}
		check(post(owner, path, findings), 403)
		clear := func(key string) domaintest.Response {
			return k.ActorSession(owner, session, "POST", root+path, key, findings)
		}
		key := ids.New().String()
		receipt := check(clear(key), 200)
		if check(clear(key), 200)["inspection_id"] != receipt["inspection_id"] {
			t.Fatal("inspection replay changed")
		}
		check(clear(ids.New().String()), 409)
		verify("3.000000", "0")
		check(post(owner, "/reserve", reserve), 201)
		if len(k.Actor(owner, "GET", root+"/conditions", "", nil).Items()) != 2 || len(k.Actor(other, "GET", root+"/conditions", "", nil).Items()) != 0 {
			t.Fatal("condition isolation")
		}
		if _, err := k.RT.Pool.Exec(ctx, "DELETE FROM vendor_condition_clearances WHERE reservation_id=$1", damage); err == nil {
			t.Fatal("inspection deleted")
		}
		exec("UPDATE vendor_stock_lots SET expires_at=now()-interval '1 minute' WHERE id=$1", lot)
		rule := map[string]any{"warehouse_id": warehouse, "sku_id": item.Variant, "unit": "BAG", "threshold": "1000", "target": "1001", "expected_version": 0}
		check(post(owner, "/replenishment", rule), 200)
		sweeper := usecases.New(k.RT)
		sweep := func() {
			t.Helper()
			if e := sweeper.Sweep(ctx); e != nil {
				t.Fatal(e)
			}
		}
		sweep()
		sweep()
		alerts := func(actor ids.ID) []any {
			t.Helper()
			r := k.Actor(actor, "GET", root+"/alerts", "", nil)
			check(r, 200)
			return r.Items()
		}
		found := map[string]int{}
		for _, raw := range alerts(owner) {
			v := raw.(map[string]any)
			if v["sku_id"] == item.Variant.String() {
				found[v["kind"].(string)]++
			}
		}
		if found["EXPIRED"] != 1 || found["REORDER"] != 1 || len(alerts(other)) != 0 {
			t.Fatal("incorrect stock alerts", found)
		}
		rule["expected_version"], rule["threshold"], rule["target"] = 1, "0", "0"
		check(post(owner, "/replenishment", rule), 200)
		if len(alerts(owner)) != 1 {
			t.Fatal("disabled rule still visible")
		}
		sweep()
		var n int
		if e := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type='artisan.inventory.changed.v1'`).Scan(&n); e != nil || n != 2 {
			t.Fatalf("alert delivery count %d %v", n, e)
		}
	})
}
