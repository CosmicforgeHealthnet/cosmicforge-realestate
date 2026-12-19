package integration

import (
	"context"
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/commands"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity/identitytest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type managedDirectory struct {
	t     *testing.T
	id    ids.ID
	claim *atomic.Bool
}

func (d managedDirectory) Do(ctx context.Context, req httpx.Request, out any) error {
	var body any
	state := "RESERVED"
	if d.claim.Load() {
		state = "CLAIM_OPEN"
	}
	if req.Method == "POST" {
		b := req.Body.(domainkit.ManagedDispatch)
		if req.Path != "/internal/v1/vendor-artisan/managed-supply" || b.Source != "OWNER" || b.Organisation != nil || req.IdempotencyKey != "managed-supply:"+b.Command.String() {
			d.t.Error("bad supplier request")
		}
		body = domainkit.ManagedResult{ID: d.id, Command: b.Command, State: state, Version: 1}
	} else if strings.HasPrefix(req.Path, "/internal/v1/vendor-artisan/managed-supply/") && len(req.Path) == len("/internal/v1/vendor-artisan/managed-supply/")+36 {
		id, e := ids.ParseV7(req.Path[len(req.Path)-36:])
		if e != nil {
			return e
		}
		body = domainkit.ManagedResult{ID: d.id, Command: id, State: state, Version: 1}
	} else {
		body = map[string]any{"items": []any{map[string]any{"id": d.id}}}
	}
	raw, _ := json.Marshal(map[string]any{"data": body})
	return json.Unmarshal(raw, out)
}

// Model a racing dispatch that already created the reservation but has
// not yet finalized its idempotent reply.
type pendingSupply struct {
	managedDirectory
	mu       sync.Mutex
	attempts int
	key      string
	booked   domainkit.ManagedResult
}

func (d *pendingSupply) Do(ctx context.Context, req httpx.Request, out any) error {
	if req.Method != "POST" || d.claim.Load() {
		return d.managedDirectory.Do(ctx, req, out)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.attempts++
	if d.attempts == 1 {
		var result struct{ Data domainkit.ManagedResult }
		if err := d.managedDirectory.Do(ctx, req, &result); err != nil {
			return err
		}
		d.booked = result.Data
		d.key = req.IdempotencyKey
		return apperrors.Conflict(apperrors.CodeIdempotencyInProgress, "Still processing")
	}
	if d.key != req.IdempotencyKey || req.Body.(domainkit.ManagedDispatch).Command != d.booked.Command {
		d.t.Error("retried with another reservation key")
	}
	raw, _ := json.Marshal(map[string]any{"data": d.booked})
	return json.Unmarshal(raw, out)
}

func TestManagerManagedSupply(t *testing.T) {
	mail := &identitytest.Capture{}
	offer := ids.New()
	var claim atomic.Bool
	directory := &pendingSupply{managedDirectory: managedDirectory{t, offer, &claim}}
	k := build(t, app.Deps{Artisans: directory, Identity: identity.Deps{Mailer: mail}}, mail, nil)
	mgr := k.Account("manager@pm.test")
	k.stepUp(mgr, "manager@pm.test")
	src := newSourceDouble()
	src.answer["SUPPLY_PURCHASE"] = committed(map[string]any{"state": "APPROVED"})
	src.answer["SUPPLY_RETURN"] = committed(map[string]any{"state": "APPROVED"})
	k.Owner.Reply = src.reply
	assignment, property := ids.New(), ids.New()
	payload := assignmentPayload(assignment, property, mgr, "ACTIVE", 1, time.Now().UTC().Add(60*24*time.Hour))
	payload["capabilities"] = []string{"maintenance.request", "property.view", "maintenance.approve"}
	if e := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, payload)); e != nil {
		t.Fatal(e)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)
	q := "?mandate_source=OWNER&mandate_id=" + mandate
	if r := k.Actor(mgr, "GET", "/supply-offers"+q, "", nil); r.Status != 200 || len(r.Items()) != 1 {
		t.Fatalf("offers %d %s", r.Status, r.Raw)
	}
	terms := map[string]any{"listing_id": offer, "listing_version": 1, "variant_id": ids.New(), "unit": "BAG", "quantity": "1", "source_version": 1, "amount_minor": 100, "currency": "NGN", "deadline": time.Now().UTC().Add(5 * time.Minute)}
	approval := k.Actor(mgr, "POST", "/approval-requests", "ap-supply", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "action": "SUPPLY_PURCHASE", "payload": terms, "amount_minor": 100, "currency": "NGN", "summary": "Replacement materials"})
	if approval.Status != 201 {
		t.Fatalf("approval %d %s", approval.Status, approval.Raw)
	}
	request := map[string]any{"mandate_source": "OWNER", "approval_request_id": approval.Data()["id"], "payload": terms}
	path := "/mandates/" + mandate
	terms["quantity"] = "2"
	if r := k.Actor(mgr, "POST", path+"/purchase-requests", "supply-wrong", request); r.Status != 409 {
		t.Fatalf("stale digest %d %s", r.Status, r.Raw)
	}
	terms["quantity"] = "1"
	r := k.Actor(mgr, "POST", path+"/purchase-requests", "supply-good", request)
	if r.Status != 201 || r.Data()["state"] != "COMMITTED" {
		t.Fatalf("purchase %d %s", r.Status, r.Raw)
	}
	orderID := r.Data()["id"].(string)
	detail := path + "/supply-commands/" + orderID
	if r = k.Actor(mgr, "GET", detail, "", nil); r.Status != 200 || r.Data()["dispatch_state"] != "PENDING" || r.Data()["last_code"] != apperrors.CodeIdempotencyInProgress {
		t.Fatalf("in-progress receipt lost %d %s", r.Status, r.Raw)
	}
	worker := commands.New(k.RT, nil).WithSupply(directory)
	if err := worker.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if directory.attempts != 1 {
		t.Fatal("worker ignored retry delay")
	}
	if _, err := k.RT.Pool.Exec(t.Context(), "UPDATE manager_supply_dispatch SET retry_at=now() WHERE command_id=$1", orderID); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- worker.Sweep(t.Context()) }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if directory.attempts != 2 {
		t.Fatalf("expected a single retry across workers, saw %d submissions", directory.attempts)
	}

	if r = k.Actor(mgr, "GET", detail, "", nil); r.Status != 200 || r.Data()["dispatch_state"] != "ACCEPTED" {
		t.Fatalf("dispatch %d %s", r.Status, r.Raw)
	}
	if p := r.Data()["provider"].(map[string]any); p["id"] != directory.booked.ID.String() || p["state"] != "RESERVED" {
		t.Fatal("failed to restore the single original reservation", p)
	}
	if r = k.Actor(mgr, "GET", "/orders"+q, "", nil); r.Status != 200 || len(r.Items()) != 1 {
		t.Fatalf("orders %d %s", r.Status, r.Raw)
	}
	claim.Store(true)
	remedy := map[string]any{"listing_id": offer, "listing_version": 3, "source_version": 1, "original_command_id": orderID, "scope": "Manufacturer warranty defect", "amount_minor": 0, "currency": "NGN", "deadline": time.Now().UTC().Add(5 * time.Minute), "claim_kind": "WARRANTY", "delivery_digest": strings.Repeat("a", 64)}
	approveClaim := k.Actor(mgr, "POST", "/approval-requests", "ap-claim", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "action": "SUPPLY_RETURN", "payload": remedy, "amount_minor": 0, "currency": "NGN", "summary": "Request covered repair"})
	if approveClaim.Status != 201 {
		t.Fatalf("claim approval %d %s", approveClaim.Status, approveClaim.Raw)
	}
	command := map[string]any{"mandate_source": "OWNER", "approval_request_id": approveClaim.Data()["id"], "payload": remedy}
	remedy["claim_kind"] = "RETURN"
	if resp := k.Actor(mgr, "POST", path+"/returns", "wrong-remedy", command); resp.Status != 409 {
		t.Fatalf("claim substitution %d %s", resp.Status, resp.Raw)
	}
	remedy["claim_kind"] = "WARRANTY"
	filed := k.Actor(mgr, "POST", path+"/returns", "claim-approved", command)
	if filed.Status != 201 {
		t.Fatalf("claim dispatch %d %s", filed.Status, filed.Raw)
	}
	if resp := k.Actor(mgr, "GET", "/warranties"+q, "", nil); resp.Status != 200 || len(resp.Items()) != 1 {
		t.Fatalf("warranty read %d %s", resp.Status, resp.Raw)
	}
	claimDetail := path + "/supply-commands/" + filed.Data()["id"].(string)
	if resp := k.Actor(mgr, "GET", claimDetail, "", nil); resp.Status != 200 || resp.Data()["provider"].(map[string]any)["state"] != "CLAIM_OPEN" {
		t.Fatalf("warranty state %d %s", resp.Status, resp.Raw)
	}
	replacementOrder := ids.New()
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		if c.Actor != mgr || !strings.HasSuffix(c.Path, "/managed/properties/"+property.String()+"/supply-handovers") || !strings.Contains(c.Query, "assignment_id="+assignment.String()) {
			t.Error("wrong successor authority")
		}
		return 200, []map[string]any{{"id": replacementOrder, "state": "ACCEPTED"}}
	}
	if r = k.Actor(mgr, "GET", "/supply-handovers"+q+"&assignment_id="+ids.New().String(), "", nil); r.Status != 200 || len(r.Items()) != 1 {
		t.Fatalf("handover %d %s", r.Status, r.Raw)
	}
	if _, e := k.RT.Pool.Exec(t.Context(), `UPDATE owner_mandates SET owner_status='REVOKED',version=version+1 WHERE id=$1`, mandate); e != nil {
		t.Fatal(e)
	}
	if r = k.Actor(mgr, "GET", "/supply-handovers"+q, "", nil); r.Status != 403 {
		t.Fatalf("revoked handover %d %s", r.Status, r.Raw)
	}
	if resp := k.Actor(mgr, "GET", claimDetail, "", nil); resp.Status != 403 {
		t.Fatalf("revoked claim %d %s", resp.Status, resp.Raw)
	}
	if r = k.Actor(mgr, "GET", detail, "", nil); r.Status != 403 {
		t.Fatalf("revoked %d %s", r.Status, r.Raw)
	}
}
