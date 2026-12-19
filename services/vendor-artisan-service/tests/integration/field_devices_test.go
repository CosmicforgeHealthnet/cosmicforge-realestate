package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func exerciseLostDevice(t *testing.T, k *domaintest.Kit, owner, worker, assistant, managerSession ids.ID, field string) {
	t.Helper()
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("device expected %d got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	post := func(actor ids.ID, op string, in any) domaintest.Response {
		return k.Actor(actor, "POST", field+"/offline-"+op, ids.New().String(), in)
	}
	device := ids.New()
	grantInput := map[string]any{"device_id": device, "version": 3}
	grantKey, noteKey := ids.New().String(), ids.New().String()
	grant := expect(k.Actor(worker, "POST", field+"/offline-grants", grantKey, grantInput), 201)["id"].(string)
	view := map[string]any{"device_id": device, "grant_id": grant}
	expect(post(assistant, "context", view), 409)
	expect(post(worker, "context", map[string]any{"device_id": ids.New(), "grant_id": grant}), 409)
	response := post(worker, "context", view)
	snapshot := expect(response, 200)
	if snapshot["encryption_required"] != true || snapshot["starts_at"] == nil || snapshot["service_name"] == nil || snapshot["expires_at"] == nil || len(snapshot["allowed_operations"].([]any)) != 6 {
		t.Fatal("missing offline protections", snapshot)
	}
	for _, s := range []string{"buyer", "code", "media_id", "access_instructions", "amount_minor", worker.String(), device.String()} {
		if strings.Contains(string(response.Raw), s) {
			t.Fatal("offline context leaked", s)
		}
	}
	listing := func(actor ids.ID) []any {
		status := k.Actor(actor, "GET", field+"/field-status", "", nil)
		if strings.Contains(string(status.Raw), device.String()) {
			t.Fatal("installation identifier disclosed")
		}
		return expect(status, 200)["offline_grants"].([]any)
	}
	if visible := listing(owner); len(visible) != 1 || visible[0].(map[string]any)["id"] != grant || len(listing(assistant)) != 0 {
		t.Fatal("incorrect grant visibility", visible)
	}
	note := map[string]any{"device_id": device, "grant_id": grant, "version": 3, "operation_id": ids.New(), "kind": "CHECKLIST", "detail": "Checked site perimeter", "observed_at": time.Now().UTC()}
	expect(k.Actor(worker, "POST", field+"/offline-sync", noteKey, note), 201)
	arrival := expect(post(worker, "sync", map[string]any{"device_id": device, "grant_id": grant, "version": 3, "operation_id": ids.New(), "kind": "CHECK_IN", "observed_at": time.Now().UTC()}), 202)
	if arrival["status"] != "PENDING" {
		t.Fatal(arrival)
	}
	revoke := map[string]any{"grant_id": grant, "reason": "LOST"}
	expect(post(assistant, "revoke", revoke), 404)
	expect(post(owner, "revoke", revoke), 403)
	expect(k.Actor(owner, "POST", "/artisan/jobs/"+ids.New().String()+"/offline-revoke", ids.New().String(), revoke), 404)
	for range 2 {
		if r := expect(k.ActorSession(owner, managerSession, "POST", field+"/offline-revoke", ids.New().String(), revoke), 200); r["state"] != "REVOKED" || len(listing(owner)) != 0 {
			t.Fatal("installation was not revoked", r)
		}
	}
	expect(post(worker, "context", view), 409)
	if e := k.App.Sweep(t.Context()); e != nil {
		t.Fatal(e)
	}
	var status string
	if e := k.RT.Pool.QueryRow(t.Context(), "SELECT status FROM artisan_field_records WHERE id=$1", arrival["id"]).Scan(&status); e != nil || status != "DISMISSED" {
		t.Fatal("lost installation observation survived", status, e)
	}
	fresh := ids.New()
	if _, e := k.RT.Pool.Exec(t.Context(), `INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at)
 VALUES($1,$2,now(),now(),now()+interval '1 hour',now())`, fresh, worker); e != nil {
		t.Fatal(e)
	}
	for _, request := range []struct {
		op, key string
		body    any
	}{{"grants", grantKey, grantInput}, {"sync", noteKey, note}} {
		for _, key := range []string{request.key, ids.New().String()} {
			rejected := k.ActorSession(worker, fresh, "POST", field+"/offline-"+request.op, key, request.body)
			expect(rejected, 409)
			if !strings.Contains(string(rejected.Raw), "DEVICE_REVOKED") {
				t.Fatal(string(rejected.Raw))
			}
		}
	}
	var notices, scoped int
	if e := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER(WHERE n.recipient_id=$2 AND n.template_key='artisan.provider_attendance' AND n.workspace_id=s.workspace_id)
 FROM provider_activity_notices n JOIN outbox_events o USING(event_id)
 JOIN artisan_field_records r ON r.id=o.aggregate_id JOIN artisan_field_grants g ON g.id=r.grant_id
 JOIN artisan_service_slots t ON t.id=g.slot_id JOIN artisan_services s ON s.id=t.service_id
 WHERE o.event_type='artisan.field.changed.v1' AND o.payload->>'action'='DISMISSED' AND o.aggregate_id=$1`, arrival["id"], owner).Scan(&notices, &scoped); e != nil || notices != 1 || scoped != 1 {
		t.Fatalf("attendance notice %d/%d: %v", scoped, notices, e)
	}
	// The device block is scoped to the worker in this workspace.
	replacement := map[string]any{"device_id": ids.New(), "version": 3}
	second := expect(k.ActorSession(worker, fresh, "POST", field+"/offline-grants", ids.New().String(), replacement), 201)
	expect(post(worker, "revoke", map[string]any{"grant_id": second["id"], "reason": "RETIRED"}), 200)
	expect(post(worker, "grants", replacement), 409)
}
