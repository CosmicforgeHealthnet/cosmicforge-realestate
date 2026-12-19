package integration

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func exerciseManagedFeedback(t *testing.T, k *domaintest.Kit, actor serviceauth.Delegation, path string, visit map[string]any) {
	t.Helper()
	url := path + "/feedback"
	v := domainkit.SupplyFeedbackCommand{Command: ids.MustParse(visit["command_id"].(string)), Request: ids.MustParse(visit["request_id"].(string)), Digest: visit["source_digest"].(string), EmailHash: strings.Repeat("a", 64)}
	v.Input = domainkit.SupplyFeedbackInput{Kind: "REVIEW", Report: visit["report_digest"].(string), Version: 11, Independent: true, Detail: "Work inspected after correction", Scores: map[string]int{"quality": 4, "workmanship": 3, "response": 5}}
	post := func(who serviceauth.Delegation, key string, want int) map[string]any {
		t.Helper()
		r := k.ServiceAs(platform.BusinessOperationsService, who, "POST", url, key, v)
		if r.Status != want {
			t.Fatalf("feedback submission got %d want %d %s", r.Status, want, r.Raw)
		}
		if want != 202 {
			return nil
		}
		return r.Data()["items"].([]any)[0].(map[string]any)
	}
	read := func(who serviceauth.Delegation, want int) []any {
		t.Helper()
		r := k.ServiceAs(platform.BusinessOperationsService, who, "GET", url, "", nil)
		if r.Status != 200 || len(r.Items()) != want {
			t.Fatalf("feedback read %d %s", r.Status, r.Raw)
		}
		return r.Items()
	}
	wrong := actor
	wrong.OrganizationID = ids.New()
	post(wrong, ids.New().String(), 404)
	v.Input.Version--
	post(actor, ids.New().String(), 409)
	v.Input.Version++
	v.Input.Independent = false
	post(actor, ids.New().String(), 400)
	v.Input.Independent = true
	read(actor, 0)
	key := ids.New().String()
	event := post(actor, key, 202)
	if event["kind"] != "REVIEW" || event["state"] != "PENDING" || post(actor, key, 202)["id"] != event["id"] {
		t.Fatal("review replay changed")
	}
	post(actor, ids.New().String(), 409)
	v.Input.Kind, v.Input.Scores, v.Input.Reason, v.Input.Independent = "COMPLAINT", nil, "WORKMANSHIP", false
	report := post(actor, ids.New().String(), 202)
	if report["reason"] != "WORKMANSHIP" {
		t.Fatal("wrong complaint")
	}
	var count int
	if err := k.RT.Pool.QueryRow(t.Context(), "SELECT cardinality(evidence) FROM provider_feedback WHERE id=$1 AND provenance->>'report_digest'=$2", report["id"], v.Input.Report).Scan(&count); err != nil || count != 1 {
		t.Fatal("complaint not bound to accepted evidence", err, count)
	}
	claimant := actor
	claimant.ActorID = ids.New()
	read(claimant, 0)
	read(actor, 2)
	collision := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: actor.ActorID}
	r := k.ServiceAs(platform.MarketplaceService, collision, "GET", "/vendor-artisan/complaints", "", nil)
	if r.Status != 200 || len(r.Items()) != 0 {
		t.Fatal("cross-domain read", r.Status)
	}
	id := ids.MustParse(report["id"].(string))
	v.Input.Kind, v.Input.Parent, v.Input.Reason = "APPEAL", &id, ""
	post(actor, ids.New().String(), 404)
	caseID := ids.New()
	if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE provider_feedback_cases SET admin_case=$2,decision='CLEARED',decided_at=now(),proposed_by=$3,decided_by=$4 WHERE feedback_id=$1`, id, caseID, ids.New(), ids.New()); err != nil {
		t.Fatal(err)
	}
	if item := read(actor, 2)[0].(map[string]any); item["state"] != "CLEARED" || item["admin_case_id"] != caseID.String() {
		t.Fatal("source lost case decision")
	}
	post(claimant, ids.New().String(), 404)
	post(actor, ids.New().String(), 202)
	post(actor, ids.New().String(), 404)
	read(actor, 3)
}
