package integration

import (
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"testing"
	"time"
)

func TestBusinessPMSNightAuditSnapshotFenceSingleCloseAndImmutableReport(t *testing.T) {
	c := newCommercialHTTP(t)
	reviewer := c.user()
	c.secure(reviewer)
	c.join(reviewer, c.owner, []string{"approvals:decide", "night_audit:approve"})
	c.approver = reviewer
	loc, e := time.LoadLocation(c.property.Timezone)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now().UTC()
	policy := businesshttp.PMSHospitalityPolicyCommand{PropertyID: c.property.ID, CutoffLocal: now.Add(time.Minute).In(loc).Format("15:04"), Reason: "Configure the next local property cutoff under independent operational approval"}
	op := policy
	policy.ApprovalID = c.approval("COMMERCIAL_PMS_BUSINESS_DAY_POLICY", "night_audit:approve", "", nil, "", map[string]any{"command": op})
	c.must(c.owner, "POST", "/hospitality-policies", policy, 201)
	command := businesshttp.PMSAuditCommand{PropertyID: c.property.ID, Reason: "Validate actual reservations, rooms, financial exceptions and posting sources"}
	type auditResult struct {
		ID             ids.ID                        `json:"id"`
		State          string                        `json:"state"`
		SnapshotDigest string                        `json:"snapshot_digest"`
		Snapshot       businesshttp.PMSAuditSnapshot `json:"snapshot"`
	}
	audit := commercialData[auditResult](t, c.must(c.owner, "POST", "/night-audit/validate", command, 201))
	if audit.State != "READY" {
		t.Fatalf("empty actual property not ready %+v", audit)
	}
	close := businesshttp.PMSDayCloseCommand{PropertyID: c.property.ID, BusinessDayID: audit.Snapshot.Day.ID, Version: audit.Snapshot.Day.Version, AuditID: audit.ID, SnapshotDigest: audit.SnapshotDigest, Reason: "Close only the actual validated property day after its configured civil cutoff"}
	c.must(c.owner, "POST", "/night-audit/close", close, 409)
	// A real operational change with unchanged exception counts still invalidates
	// the previous snapshot. The clock is a controlled domain test dependency.
	pmsReady(c)
	c.domain.Auth.Service.Now = func() time.Time { return now.Add(2 * time.Minute) }
	c.must(c.owner, "POST", "/night-audit/close", close, 409)
	audit = commercialData[auditResult](t, c.must(c.owner, "POST", "/night-audit/validate", command, 201))
	close.AuditID = audit.ID
	close.SnapshotDigest = audit.SnapshotDigest
	key := ids.New().String()
	code, raw := c.call(c.owner, "POST", "/night-audit/close", close, map[string]string{"Idempotency-Key": key})
	if code != 200 {
		t.Fatalf("close %d %s", code, raw)
	}
	result := commercialData[struct {
		ID   ids.ID                      `json:"id"`
		Next businesshttp.PMSBusinessDay `json:"next_business_day"`
	}](t, raw)
	first, _ := time.Parse(time.DateOnly, audit.Snapshot.Day.Day)
	if result.Next.Day != first.AddDate(0, 0, 1).Format(time.DateOnly) {
		t.Fatal("business-day rollover skipped or repeated a date")
	}
	code, raw = c.call(c.owner, "POST", "/night-audit/close", close, map[string]string{"Idempotency-Key": key})
	if code != 200 {
		t.Fatalf("close replay %d %s", code, raw)
	}
	c.must(c.owner, "POST", "/night-audit/close", close, 409)
	if _, e = c.db.Pool.Exec(t.Context(), `DELETE FROM business_day_close_reports WHERE close_id=$1`, result.ID); e == nil {
		t.Fatal("closing report could be erased")
	}
}
