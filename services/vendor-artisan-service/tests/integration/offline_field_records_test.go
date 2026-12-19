package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// The visit has passed online check-in. Offline notes can capture observations
// without advancing the visit, satisfying a safety gate or approving time.
func exerciseOfflineFieldRecords(t *testing.T, k *domaintest.Kit, owner ids.ID, visit string, upload func(string) ids.ID) {
	t.Helper()
	post := func(operation string, input map[string]any, status int) map[string]any {
		t.Helper()
		response := k.Actor(owner, "POST", "/artisan/jobs/"+visit+"/offline-"+operation, ids.New().String(), input)
		if response.Status != status {
			t.Fatalf("offline %s expected %d, received %d: %s", operation, status, response.Status, response.Raw)
		}
		return response.Data()
	}
	device := ids.New()
	grant := post("grants", map[string]any{"device_id": device, "version": 5}, 201)["id"]
	evidence := upload("SERVICE_BEFORE")
	for _, item := range []struct{ kind, detail string }{
		{"CHECKLIST", "PPE checked, waiting for permit confirmation"},
		{"TIME", "Site preparation took 20 minutes"},
		{"EVIDENCE", "Before work condition"},
	} {
		var observed time.Time
		if e := k.RT.Pool.QueryRow(t.Context(), "SELECT clock_timestamp()").Scan(&observed); e != nil {
			t.Fatal(e)
		}
		input := map[string]any{"grant_id": grant, "device_id": device, "version": 5, "operation_id": ids.New(), "kind": item.kind, "detail": item.detail, "observed_at": observed}
		if item.kind == "EVIDENCE" {
			post("sync", input, 400)
			foreign := upload("SERVICE_BEFORE")
			actor := k.Account("foreign-field-evidence@example.test")
			if _, err := k.RT.Pool.Exec(t.Context(), "UPDATE vendor_product_uploads SET field_actor=$2 WHERE media_id=$1", foreign, actor); err != nil {
				t.Fatal(err)
			}
			input["media_id"] = foreign
			post("sync", input, 404)
			input["media_id"] = evidence
		} else {
			input["media_id"] = evidence
			post("sync", input, 400)
			delete(input, "media_id")
		}
		initial := post("sync", input, 201)
		repeat := post("sync", input, 200)
		if initial["status"] != "RECORDED" || initial["id"] == nil || initial["id"] != repeat["id"] || initial["received_at"] == nil || initial["received_at"] != repeat["received_at"] {
			t.Fatalf("unstable offline %s replay", item.kind)
		}
		input["detail"] = "Changed observation"
		post("sync", input, 409)
	}
	var ok bool
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*)=3 AND count(DISTINCT r.kind)=3
 AND count(*) FILTER(WHERE r.media_id=$2 AND r.kind='EVIDENCE')=1
 AND bool_and(r.observed_at<=r.created_at AND r.status='RECORDED' AND b.version=5 AND b.visit_state='CHECKED_IN')
 AND NOT EXISTS(SELECT FROM artisan_safety_checks WHERE booking_id=$3)
 AND NOT EXISTS(SELECT FROM artisan_visit_evidence WHERE media_id=$2)
 FROM artisan_field_records r JOIN artisan_field_grants g ON g.id=r.grant_id JOIN artisan_service_bookings b ON b.id=g.booking_id
 WHERE r.grant_id=$1 AND g.booking_id=$3`, grant, evidence, visit).Scan(&ok); err != nil || !ok {
		t.Fatalf("offline record count, proof or approval scope changed: %v", err)
	}
}
