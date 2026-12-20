package integration

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/hospitality"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
	"strings"
	"testing"
	"time"
)

func pmsAccessConfigure(c *commercialHarness, method, provider string, expected int64, expires time.Time) hospitality.AccessConfiguration {
	c.t.Helper()
	in := businesshttp.PMSAccessConfigurationCommand{PropertyID: c.property.ID, RoomID: c.unit.ID, ExpectedVersion: expected, Method: method, Provider: provider, DeviceReference: "actual-room-key-inventory-reference", ExpiresAt: expires, Reason: "Record independently reviewed actual room access and its bounded accepted window"}
	if method == "DISABLED" {
		in.DeviceReference = ""
	} else {
		op := in
		in.ApprovalID = c.approval("COMMERCIAL_PMS_ACCESS_CONFIGURATION", "pms:approve", "", nil, "", map[string]any{"command": op})
	}
	raw := c.must(c.owner, "POST", "/hospitality-access-configurations", in, 201)
	pmsAutomationContract(c.t, "AccessConfiguration", raw)
	return commercialData[hospitality.AccessConfiguration](c.t, raw)
}

func pmsAccessFor(c *commercialHarness, assignment ids.ID, op string) businesshttp.PMSAccessView {
	c.t.Helper()
	var id ids.ID
	if e := c.db.Pool.QueryRow(c.t.Context(), `SELECT id FROM access_grant_references WHERE organisation_id=$1 AND assignment_id=$2 AND operation=$3`, c.owner.registered.OrganisationID, assignment, op).Scan(&id); e != nil {
		c.t.Fatal(e)
	}
	raw := c.must(c.owner, "GET", "/access-grants/"+id.String(), nil, 200)
	pmsAutomationContract(c.t, "PMSAccessView", raw)
	return commercialData[businesshttp.PMSAccessView](c.t, raw)
}

func pmsAccessAck(c *commercialHarness, v businesshttp.PMSAccessView, credential string) businesshttp.PMSAccessAcknowledgement {
	c.t.Helper()
	if v.Command == nil {
		c.t.Fatal("bounded access command absent")
	}
	return businesshttp.PMSAccessAcknowledgement{Version: v.Reference.Version, RequestDigest: v.Command.RequestDigest, CredentialReference: credential, EvidenceReference: "actual-qualified-physical-handover-or-return-reference", Reason: "Record actual physical credential handover or return without submitting a code or asserting provider truth"}
}

func TestBusinessPMSManualAccessHandoverReturnAndImmutableEvidence(t *testing.T) {
	c := newCommercialHTTPForArrival(t, 0)
	v, d := pmsCollectedStay(c, func() { pmsAccessConfigure(c, "MANUAL_KEY", "", 0, c.service.Now().Add(30*time.Minute)) })
	issued := pmsAccessFor(c, d.Assignment.ID, "ISSUE")
	if issued.Command == nil || issued.Command.DeliveryState != "WAITING_MANUAL" || issued.EffectiveState != "UNKNOWN" || issued.DeliveryConfirmed {
		t.Fatalf("pending physical handover invented delivery %+v", issued)
	}
	initialAudit := commercialData[businesshttp.PMSAuditResult](t, c.must(c.owner, "POST", "/night-audit/validate", businesshttp.PMSAuditCommand{PropertyID: c.property.ID, Reason: "Retain the unresolved configured credential outcome in the actual night audit"}, 201))
	if initialAudit.Snapshot.Checks["UNKNOWN_CONFIGURED_ACCESS_OUTCOME"] != 1 {
		t.Fatal("night audit ignored an actual unresolved configured access outcome")
	}
	cmd := pmsAccessAck(c, issued, "key-inventory:actual-issued-item-201")
	path := "/access-grants/" + issued.Reference.ID.String() + "/acknowledge"
	key := ids.New().String()
	code, raw := c.call(c.owner, "POST", path, cmd, map[string]string{"Idempotency-Key": key})
	if code != 200 {
		t.Fatalf("actual handover %d %s", code, raw)
	}
	confirmed := commercialData[businesshttp.PMSAccessView](t, raw)
	pmsAutomationContract(t, "PMSAccessView", raw)
	if !confirmed.DeliveryConfirmed || confirmed.EffectiveState != "RECORDED_ACTIVE" {
		t.Fatalf("physical observation lost %+v", confirmed)
	}
	if code, _ = c.call(c.owner, "POST", path, cmd, map[string]string{"Idempotency-Key": key}); code != 200 {
		t.Fatal("exact handover retry was not idempotent")
	}
	c.must(c.owner, "POST", path, cmd, 409)
	if _, e := c.db.Pool.Exec(t.Context(), `UPDATE hospitality_access_jobs SET request=request||'{"ends_at":"2099-01-01T00:00:00Z"}' WHERE id=$1`, issued.Reference.ID); e == nil {
		t.Fatal("accepted access window could be rewritten")
	}
	if _, e := c.db.Pool.Exec(t.Context(), `UPDATE access_grant_references SET state='FAILED',version=version+1 WHERE id=$1`, issued.Reference.ID); e == nil {
		t.Fatal("access outcome changed without immutable observation/audit")
	}
	if _, e := c.db.Pool.Exec(t.Context(), `DELETE FROM hospitality_access_observations WHERE access_reference_id=$1`, issued.Reference.ID); e == nil {
		t.Fatal("actual access observations could be erased")
	}
	// The initial version1 history must not satisfy a later version's audit
	// obligation, even if an otherwise matching observation is inserted.
	e := database.WithTx(t.Context(), c.db.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `UPDATE access_grant_references SET state='FAILED',version=version+1 WHERE id=$1`, issued.Reference.ID); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, `INSERT INTO hospitality_access_observations(id,organisation_id,property_id,access_reference_id,reference_version,request_digest,state,origin,credential_reference,evidence_reference,reason,created_by) VALUES($1,$2,$3,$4,$5,$6,'FAILED','MANUAL_OBSERVATION',$7,'negative-test-only-no-new-audit','Prove that initial history cannot authorize a later unaudited outcome',$8)`, ids.New(), c.owner.registered.OrganisationID, c.property.ID, issued.Reference.ID, confirmed.Reference.Version+1, issued.Command.RequestDigest, cmd.CredentialReference, c.owner.registered.AccountID)
		return e
	})
	if e == nil || database.SQLState(e) != database.CodeCheckViolation || !strings.Contains(e.Error(), "per-version") {
		t.Fatalf("old initial evidence satisfied a later unaudited version: %v", e)
	}
	e = database.WithTx(t.Context(), c.db.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var oldSnapshot []byte
		if e := tx.QueryRow(ctx, `SELECT change_context FROM hospitality_history WHERE organisation_id=$1 AND entity_type='access_reference' AND entity_id=$2 AND entity_version=$3`, c.owner.registered.OrganisationID, issued.Reference.ID, confirmed.Reference.Version).Scan(&oldSnapshot); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `UPDATE access_grant_references SET version=version+1 WHERE id=$1`, issued.Reference.ID); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `INSERT INTO hospitality_access_observations(id,organisation_id,property_id,access_reference_id,reference_version,request_digest,state,origin,credential_reference,evidence_reference,reason,created_by) VALUES($1,$2,$3,$4,$5,$6,'CONFIRMED','MANUAL_OBSERVATION',$7,$8,$9,$10)`, ids.New(), c.owner.registered.OrganisationID, c.property.ID, issued.Reference.ID, confirmed.Reference.Version+1, issued.Command.RequestDigest, cmd.CredentialReference, cmd.EvidenceReference, cmd.Reason, c.owner.registered.AccountID); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `INSERT INTO hospitality_history(id,organisation_id,property_id,entity_id,entity_type,entity_version,action,change_context,created_by) VALUES($1,$2,$3,$4,'access_reference',$5,'ACCESS_OUTCOME_RECORDED',$6,$7)`, ids.New(), c.owner.registered.OrganisationID, c.property.ID, issued.Reference.ID, confirmed.Reference.Version+1, oldSnapshot, c.owner.registered.AccountID); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, `INSERT INTO commercial_history(id,organisation_id,property_id,entity_type,entity_id,operation,version,actor_id,correlation_id,snapshot) VALUES($1,$2,$3,'access_reference',$4,'ACCESS_OUTCOME_RECORDED',$5,$6,'negative-test-only-reused-prior-audit',$7)`, ids.New(), c.owner.registered.OrganisationID, c.property.ID, issued.Reference.ID, confirmed.Reference.Version+1, c.owner.registered.AccountID, oldSnapshot)
		return e
	})
	if e == nil || database.SQLState(e) != database.CodeCheckViolation || !strings.Contains(e.Error(), "per-version") {
		t.Fatalf("an older security audit could satisfy a later source version: %v", e)
	}
	pmsDeferredDeparture(c, v, d)
	issued = pmsAccessFor(c, d.Assignment.ID, "ISSUE")
	if issued.EffectiveState != "REVOCATION_REQUIRED" {
		t.Fatal("departed guest presented as active access")
	}
	revoke := pmsAccessFor(c, d.Assignment.ID, "REVOKE")
	departureAudit := commercialData[businesshttp.PMSAuditResult](t, c.must(c.owner, "POST", "/night-audit/validate", businesshttp.PMSAuditCommand{PropertyID: c.property.ID, Reason: "Actual physical departure cannot hide pending return of an issued credential"}, 201))
	if departureAudit.Snapshot.Checks["UNRESOLVED_ACCESS_REVOCATION"] != 1 {
		t.Fatal("night audit ignored an actual pending credential return")
	}
	bad := pmsAccessAck(c, revoke, "key-inventory:another-physical-item")
	c.must(c.owner, "POST", "/access-grants/"+revoke.Reference.ID.String()+"/acknowledge", bad, 409)
	ret := pmsAccessAck(c, revoke, cmd.CredentialReference)
	c.must(c.owner, "POST", "/access-grants/"+revoke.Reference.ID.String()+"/acknowledge", ret, 200)
	issued = pmsAccessFor(c, d.Assignment.ID, "ISSUE")
	if issued.EffectiveState != "REVOKED" || !issued.RevocationConfirmed {
		t.Fatalf("actual key return not retained %+v", issued)
	}
	returnedAudit := commercialData[businesshttp.PMSAuditResult](t, c.must(c.owner, "POST", "/night-audit/validate", businesshttp.PMSAuditCommand{PropertyID: c.property.ID, Reason: "Re-read the actual returned credential while retaining unrelated outstanding financial obligations"}, 201))
	if returnedAudit.Snapshot.Checks["UNRESOLVED_ACCESS_REVOCATION"] != 0 || returnedAudit.Snapshot.Checks["UNKNOWN_CONFIGURED_ACCESS_OUTCOME"] != 0 || returnedAudit.Snapshot.SourceDigest == departureAudit.Snapshot.SourceDigest {
		t.Fatal("qualified credential return did not invalidate the old audit source or remove only its own access exception")
	}
	pmsAutomationContract(t, "PMSAccessList", c.must(c.owner, "GET", "/access-grants", nil, 200))
	pmsAutomationContract(t, "PMSAccessConfigurationList", c.must(c.owner, "GET", "/hospitality-access-configurations", nil, 200))
	if _, e := c.db.Pool.Exec(t.Context(), `UPDATE staff_scope_grants SET revoked_at=now() WHERE organisation_id=$1 AND membership_id=(SELECT id FROM staff_memberships WHERE organisation_id=$1 AND account_id=$2) AND capability='room_status:inspect'`, c.owner.registered.OrganisationID, c.owner.registered.AccountID); e != nil {
		t.Fatal(e)
	}
	if code, _ = c.call(c.owner, "POST", path, cmd, map[string]string{"Idempotency-Key": key}); code != 403 {
		t.Fatalf("cached physical handover bypassed current inspection authority %d", code)
	}
}
