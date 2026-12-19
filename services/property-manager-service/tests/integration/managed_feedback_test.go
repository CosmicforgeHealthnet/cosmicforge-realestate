package integration

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity/identitytest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type feedbackDirectory struct {
	managedDirectory
	command, booking, feedback ids.ID
	digest                     string
	fail                       atomic.Bool
}

func (d *feedbackDirectory) Do(ctx context.Context, r httpx.Request, out any) error {
	if !strings.HasSuffix(r.Path, "/manager-feedback") {
		return d.managedDirectory.Do(ctx, r, out)
	}
	if r.Path != domainkit.SupplyPrefix+"/"+d.command.String()+"/manager-feedback" {
		d.t.Error("unbound source command")
	}
	receipt := domainkit.SupplyFeedbackReceipt{Command: d.command, Request: d.id, Booking: d.booking, Digest: d.digest, Version: 6, Report: strings.Repeat("b", 64), Items: []domainkit.SupplyFeedbackItem{}}
	if r.Method == "POST" {
		input := r.Body.(domainkit.SupplyFeedbackCommand)
		if input.Command != d.command || input.Request != d.id || input.Input.Kind != "COMPLAINT" || input.Input.Report != receipt.Report || len(input.EmailHash) != 64 || r.IdempotencyKey == "" {
			d.t.Error("wrong feedback authority")
		}
		receipt.Items = append(receipt.Items, domainkit.SupplyFeedbackItem{ID: d.feedback, Kind: "COMPLAINT", Reason: "QUALITY", State: "PENDING", Created: time.Now().UTC()})
	}
	if d.fail.Load() {
		receipt.Request = ids.New()
	}
	data, _ := json.Marshal(map[string]any{"data": receipt})
	return json.Unmarshal(data, out)
}

func TestManagerServiceFeedback(t *testing.T) {
	mail := &identitytest.Capture{}
	d := &feedbackDirectory{managedDirectory: managedDirectory{t, ids.New(), new(atomic.Bool)}, booking: ids.New(), feedback: ids.New()}
	k := build(t, app.Deps{Artisans: d, Identity: identity.Deps{Mailer: mail}}, mail, nil)
	mgr := k.Account("manager@pm.test")
	k.stepUp(mgr, "manager@pm.test")
	src := newSourceDouble()
	src.answer["SUPPLY_SERVICE"] = committed(map[string]any{"state": "APPROVED"})
	k.Owner.Reply = src.reply
	assignment, property := ids.New(), ids.New()
	payload := assignmentPayload(assignment, property, mgr, "ACTIVE", 1, time.Now().UTC().Add(60*24*time.Hour))
	payload["capabilities"] = []string{"maintenance.request", "property.view", "maintenance.approve"}
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, payload)); err != nil {
		t.Fatal(err)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)
	terms := map[string]any{"listing_id": ids.New(), "listing_version": 1, "property_type": "RESIDENTIAL", "region": "NG-LA", "scope": "Repair garden wall", "source_version": 1, "amount_minor": 100, "currency": "NGN", "deadline": time.Now().UTC().Add(time.Hour)}
	approval := k.Actor(mgr, "POST", "/approval-requests", "ap-service", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "action": "SUPPLY_SERVICE", "payload": terms, "amount_minor": 100, "currency": "NGN", "summary": "Request garden repair"})
	if approval.Status != 201 {
		t.Fatalf("approval %d %s", approval.Status, approval.Raw)
	}
	path := "/mandates/" + mandate
	for field, changed := range map[string]any{"scope": "Repair garden wall and gate", "amount_minor": 101, "listing_version": 2} {
		old := terms[field]
		terms[field] = changed
		mismatch := k.Actor(mgr, "POST", path+"/service-bookings", "changed-"+field, map[string]any{"mandate_source": "OWNER", "approval_request_id": approval.Data()["id"], "payload": terms})
		if mismatch.Status != 409 || !strings.Contains(string(mismatch.Raw), "APPROVAL_DIGEST_MISMATCH") {
			t.Fatalf("amended %s %d %s", field, mismatch.Status, mismatch.Raw)
		}
		terms[field] = old
	}
	r := k.Actor(mgr, "POST", path+"/service-bookings", "approved-service", map[string]any{"mandate_source": "OWNER", "approval_request_id": approval.Data()["id"], "payload": terms})
	if r.Status != 201 || r.Data()["state"] != "COMMITTED" {
		t.Fatalf("dispatch %d %s", r.Status, r.Raw)
	}
	d.command = ids.MustParse(r.Data()["id"].(string))
	d.digest = r.Data()["digest"].(string)
	path += "/supply-commands/" + d.command.String() + "/feedback"
	input := domainkit.SupplyFeedbackInput{Kind: "COMPLAINT", Reason: "QUALITY", Detail: "Inspect the garden repair", Version: 6, Report: strings.Repeat("b", 64)}
	if r = k.Actor(mgr, "GET", path, "", nil); r.Status != 200 {
		t.Fatalf("scope %d %s", r.Status, r.Raw)
	}
	if r = k.Actor(mgr, "POST", path, "submit-complaint", input); r.Status != 202 {
		t.Fatalf("feedback %d %s", r.Status, r.Raw)
	}
	d.fail.Store(true)
	if r = k.Actor(mgr, "GET", path, "", nil); r.Status != 409 {
		t.Fatalf("mismatch %d %s", r.Status, r.Raw)
	}
	if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE owner_mandates SET owner_status='REVOKED',version=version+1 WHERE id=$1`, mandate); err != nil {
		t.Fatal(err)
	}
	if r = k.Actor(mgr, "GET", path, "", nil); r.Status != 403 {
		t.Fatalf("revoked %d %s", r.Status, r.Raw)
	}
	if r = k.Actor(mgr, "POST", path, "submit-complaint", input); r.Status != 403 {
		t.Fatalf("replayed after authority loss %d %s", r.Status, r.Raw)
	}
}
