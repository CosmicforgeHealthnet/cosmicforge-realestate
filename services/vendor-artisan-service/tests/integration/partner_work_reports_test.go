package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func assignmentFile(c domaintest.Call) (int, any) {
	id := c.Path[strings.LastIndex(c.Path, "/")+1:]
	return 200, map[string]any{"media_id": id, "owner_domain": "artisan", "owner_type": "USER", "owner_id": c.Actor, "media_class": "IMAGE", "access_classification": "PRIVATE", "status": "READY", "scan_status": "CLEAN"}
}

func businessReportAnswer(k *domaintest.Kit, assignment, workOrder, property, actor ids.ID) func(domaintest.Call) (int, any) {
	return func(c domaintest.Call) (int, any) {
		action, _ := c.Body["action"].(string)
		state := map[string]string{"RECORD_ACCEPTANCE": "ACCEPTED", "RECORD_DECLINE": "DECLINED", "RECORD_ARRIVAL": "ON_SITE", "RECORD_COMPLETION": "COMPLETED"}[action]
		attrs := map[string]any{"reported_by_service": platform.ArtisanService, "reported_by_account": actor}
		if fields, ok := c.Body["attributes"].(map[string]any); ok {
			for key, v := range fields {
				attrs[key] = v
			}
		}
		record := map[string]any{"id": assignment, "parent_id": workOrder, "property_id": property, "state": state, "counterparty_reference": k.RT.PartnerReference(actor), "version": map[string]int{"ACCEPTED": 2, "DECLINED": 2, "ON_SITE": 3, "COMPLETED": 4}[state], "last_action": action, "attributes": attrs, "evidence_refs": c.Body["evidence_refs"], "external_reference": c.Body["external_reference"]}
		if state == "COMPLETED" {
			record["closed_at"] = time.Now().UTC()
		}
		return 200, map[string]any{"domain": "provider_assignment", "record": record}
	}
}

func TestAssignmentReportTimeoutReadback(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	actor, other := k.Account("crew@artisan.test"), k.Account("stranger@artisan.test")
	org, property, workOrder, assignment := ids.New(), ids.New(), ids.New(), ids.New()
	event := domainkit.BusinessEvent{OrganisationID: org, TargetID: assignment, PropertyID: &property, Operation: "CREATED", State: "REQUESTED", Version: 1, Snapshot: domainkit.BusinessDetail{Domain: "provider_assignment", ParentID: &workOrder, Title: "Pressure test", CounterpartyReference: k.RT.PartnerReference(actor)}}
	businessEvent(t, k, "maintenance.assignment.updated.v1", event)
	id := k.Actor(actor, "GET", "/work-requests", "", nil).Items()[0].(map[string]any)["id"].(string)
	path := "/work-requests/" + id
	post := func(op string, body map[string]any, status int) {
		t.Helper()
		if res := k.Actor(actor, "POST", path+"/"+op, ids.New().String(), body); res.Status != status {
			t.Fatalf("%s got %d want %d %s", op, res.Status, status, res.Raw)
		}
	}
	state := func(want string) {
		t.Helper()
		if got := k.Actor(actor, "GET", path, "", nil).Data()["work_request"].(map[string]any)["state"]; got != want {
			t.Fatalf("work state %v, want %s", got, want)
		}
	}
	answer := businessReportAnswer(k, assignment, workOrder, property, actor)
	k.Business.Reply = answer
	post("accept", map[string]any{"version": 1}, 200)
	evidence := map[string]any{"stage": "BEFORE", "media_reference": ids.New()}
	for _, tc := range []struct {
		key    string
		value  any
		status int
	}{
		{"owner_id", other, 422}, {"media_id", ids.New(), 422}, {"scan_status", "PENDING", 409}, {"status", "REJECTED", 409}, {"media_class", "VERIFICATION_DOCUMENT", 422}, {"access_classification", "PUBLIC", 422},
	} {
		k.Media.Reply = func(c domaintest.Call) (int, any) {
			code, f := assignmentFile(c)
			f.(map[string]any)[tc.key] = tc.value
			return code, f
		}
		post("evidence", evidence, tc.status)
	}
	k.Media.Reply = assignmentFile
	post("evidence", evidence, 201)
	post("evidence", evidence, 409)
	post("arrive", map[string]any{}, 200)
	post("evidence", map[string]any{"stage": "DURING", "media_reference": ids.New()}, 201)
	after := ids.New()
	post("evidence", map[string]any{"stage": "AFTER", "media_reference": after}, 201)
	// Business committed, but the reply was lost. Its outbox delivers version
	// 4 before the client retry. The event alone cannot establish evidence.
	k.Business.Reply = func(c domaintest.Call) (int, any) { return 503, nil }
	post("complete", map[string]any{"version": 3, "warranty_days": 30}, 503)
	event.Version, event.State, event.Operation = 4, "COMPLETED", "RECORD_COMPLETION"
	businessEvent(t, k, "maintenance.assignment.updated.v1", event)
	state("ON_SITE")
	post("complete", map[string]any{"version": 3, "warranty_days": 31}, 409)
	closed := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)

	ctx := context.Background()
	for _, tc := range []struct {
		key   string
		value any
	}{
		{"property_id", ids.New()}, {"counterparty_reference", k.RT.PartnerReference(other)}, {"evidence_refs", []ids.ID{ids.New()}}, {"warranty_days", 10}, {"reported_by_account", other}, {"", nil},
	} {
		k.Business.Reply = func(c domaintest.Call) (int, any) {
			if c.Method != "GET" || c.Caller != platform.ArtisanService || c.Org != org || c.Query != "account_id="+actor.String() || c.Path != "/internal/v1/business-supply/partner-records/provider_assignment/"+assignment.String() {
				t.Errorf("unexpected recovery call %+v", c)
				return 403, nil
			}
			c.Body = map[string]any{"action": "RECORD_COMPLETION", "evidence_refs": []ids.ID{after}, "attributes": map[string]any{"warranty_days": 30, "warranty_reference": "artisan-warranty:" + id}}
			code, env := answer(c)
			rec := env.(map[string]any)["record"].(map[string]any)
			rec["closed_at"] = closed
			if tc.key == "warranty_days" || tc.key == "reported_by_account" {
				rec["attributes"].(map[string]any)[tc.key] = tc.value
			} else if tc.key != "" {
				rec[tc.key] = tc.value
			}
			return code, env
		}
		if _, err := k.RT.Pool.Exec(ctx, `UPDATE artisan_partner_work_reports SET check_at=now() WHERE work_request_id=$1 AND operation='COMPLETE'`, id); err != nil {
			t.Fatal(err)
		}
		err := usecases.Sweep(k.RT)(ctx)
		if tc.key == "" {
			if err != nil {
				t.Fatal(err)
			}
			break
		}
		if err == nil {
			t.Fatalf("accepted forged %s", tc.key)
		}
		state("ON_SITE")
		if len(k.Actor(actor, "GET", "/warranties", "", nil).Items()) != 0 {
			t.Fatal("unconfirmed assignment started a warranty")
		}
	}
	state("COMPLETED")
	if err := usecases.Sweep(k.RT)(ctx); err != nil {
		t.Fatal(err)
	}
	warranties := k.Actor(actor, "GET", "/warranties", "", nil).Items()
	if len(warranties) != 1 {
		t.Fatalf("warranty readback %v", warranties)
	}
	starts, err := time.Parse(time.RFC3339, warranties[0].(map[string]any)["starts_at"].(string))
	if err != nil || !starts.Equal(closed) || warranties[0].(map[string]any)["days"] != float64(30) {
		t.Fatalf("warranty readback %v", warranties)
	}
	post("complete", map[string]any{"warranty_days": 30}, 409)
}
