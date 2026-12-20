package e2e

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// POJ-19. The assignment is accepted and still in term when PM accepts the
// command. Only the exact source assignment's deadline is accelerated in the
// disposable Owner database. No event, receipt, status or grant is fabricated.
func (p *platformEnv) expireAcceptedCommand(t *testing.T, listing managedListing) {
	t.Helper()
	ctx := t.Context()
	email := "expiry-" + ids.New().String()[24:] + "@pm.e2e"
	token, manager := p.domainAccount(platform.DomainPropertyManager, email)
	m := p.acceptOwnerAssignment(t, managedListing{tok: listing.tok, mgrTok: token, mgrEmail: email, propertyID: listing.propertyID, listingID: listing.listingID},
		manager, []string{"property.view", "maintenance.request"}, 0)
	source := string(processService(platform.IndividualOwnerService))
	api, worker := source+" api", source+" worker"
	pmWorker := string(platform.PropertyManagerService) + " worker"
	// Freeze both projections. Restart the API alone so the source must
	// enforce the term even while both services still say ACTIVE.
	p.killProcess(pmWorker)
	p.killProcess(worker)
	p.killProcess(api)
	const route = "/api/v1/property-manager/delegated-commands"
	key := ids.New().String()
	body := map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID, "action": "MAINTENANCE_CREATE",
		"payload": map[string]any{"title": "Expiry boundary repair", "description": "Pending when the manager term ends", "category": "PLUMBING", "priority": "LOW"}}
	post := func() response { return p.asUser(token, "POST", route, body, key) }
	pending := dataMap(t, post(), 201)
	if pending["state"] != "UNKNOWN_PENDING_READBACK" || pending["reason_code"] != "SOURCE_UNAVAILABLE" ||
		pending["manager_account_id"] != manager.String() || pending["source_assignment_id"] != m.assignmentID ||
		pending["property_id"] != m.propertyID.String() || pending["mandate_id"] != m.mandateID {
		t.Fatalf("PM did not preserve the accepted mandate during the outage: %v", pending)
	}
	command := pending["id"].(string)
	if p.ownerCount("SELECT count(*) FROM delegated_command_receipts WHERE command_id=$1", command) != 0 {
		t.Fatal("command already reached source")
	}
	changed, err := p.ownerDB.Pool.Exec(ctx, `UPDATE manager_assignments SET ends_at=statement_timestamp()
   WHERE id=$1 AND property_id=$2 AND manager_ref_id=$3 AND manager_domain='property-manager'
   AND status='ACTIVE' AND starts_at<statement_timestamp() AND ends_at>statement_timestamp()`,
		m.assignmentID, m.propertyID, manager)
	if err != nil || changed.RowsAffected() != 1 {
		t.Fatalf("expected one live assignment at acceptance: %v (%d)", err, changed.RowsAffected())
	}
	stale := func() {
		t.Helper()
		var projected bool
		err := p.pmDB.Pool.QueryRow(ctx, `SELECT owner_status='ACTIVE' AND ends_at>now() AND response='ACCEPT'
    FROM owner_mandates WHERE id=$1 AND owner_assignment_id=$2 AND property_id=$3 AND manager_account_id=$4`,
			m.mandateID, m.assignmentID, m.propertyID, manager).Scan(&projected)
		if err != nil || !projected || p.ownerCount(`SELECT count(*) FROM manager_assignments WHERE id=$1 AND status='ACTIVE' AND ends_at<=now()`, m.assignmentID) != 1 {
			t.Fatalf("expected stale active PM and expired source term: %v", err)
		}
	}
	stale()
	p.restartProcess(api, p.workerAddr(api))
	// The readback asks the recovered source to apply the original command
	// when it has no receipt. Neither service's background sweep participates.
	testkit.Eventually(t, 45*time.Second, func() bool {
		r := p.asUser(token, "GET", route+"/"+command, nil, "")
		if r.status != 200 {
			return false
		}
		got := dataMap(t, r, 200)
		if got["state"] == "UNKNOWN_PENDING_READBACK" {
			return false
		}
		if got["id"] != command || got["state"] != "DENIED" || got["reason_code"] != "PERMISSION_DENIED" {
			t.Fatalf("expiry decision: %v", got)
		}
		return true
	}, "manager did not read back the source denial")
	stale()
	replay := dataMap(t, post(), 200)
	if replay["id"] != command || replay["state"] != "DENIED" || replay["digest"] != pending["digest"] {
		t.Fatalf("replayed command lost its denial: %v", replay)
	}
	if p.ownerCount(`SELECT count(*) FROM delegated_command_receipts WHERE command_id=$1 AND assignment_id=$2 AND
    property_id=$3 AND manager_ref_id=$4 AND digest=$5 AND state='DENIED' AND reason_code='PERMISSION_DENIED'
    AND message LIKE '%out of term%'`, command, m.assignmentID, m.propertyID, manager, pending["digest"]) != 1 {
		t.Fatal("missing exact out-of-term refusal at source")
	}
	if p.ownerCount("SELECT count(*) FROM maintenance_requests WHERE property_id=$1", m.propertyID) != 1 {
		t.Fatal("an expired manager changed maintenance work on the original property")
	}
	p.restartProcess(worker, p.workerAddr(worker))
	p.restartProcess(pmWorker, p.workerAddr(pmWorker))
	t.Logf("POJ-19: %s refused the accepted command after expiry while PM still projected ACTIVE. Replay retained the single source refusal.", source)
}
