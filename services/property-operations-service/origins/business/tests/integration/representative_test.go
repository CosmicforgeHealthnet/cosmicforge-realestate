package integration

import (
	"context"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type successorVerifier struct {
	*businessVerificationFake
	org ids.ID
}

func (v successorVerifier) Create(ctx context.Context, typ string, subject verification.Subject, ref, key string) (verification.Case, error) {
	c, e := v.businessVerificationFake.Create(ctx, typ, subject, ref, key)
	if e == nil {
		c.RequestedByService = string(platform.BusinessOperationsService)
		c.OrganizationID = v.org
		c.CallerRef = ref
		v.cases[c.VerificationID] = c
	}
	return c, e
}

func TestBusinessRepresentativeHandover(t *testing.T) {
	c, _ := newS15(t)
	ctx := t.Context()
	org := c.owner.registered.OrganisationID
	next := c.user()
	c.secure(next)
	member := c.join(next, c.owner, []string{"organisation:read"})
	account := next.registered.AccountID
	var version int64
	var kyb ids.ID
	if e := c.db.Pool.QueryRow(ctx, `SELECT o.version,v.case_id FROM organisations o JOIN verification_links v ON v.organisation_id=o.id
 WHERE o.id=$1 AND v.purpose='KYB'`, org).Scan(&version, &kyb); e != nil {
		t.Fatal(e)
	}
	expiry := time.Now().UTC().Add(time.Hour)
	decided := time.Now().UTC().Add(-time.Minute)
	provider := successorVerifier{&businessVerificationFake{cases: map[ids.ID]verification.Case{}, keys: map[string]ids.ID{}}, org}
	company := verification.Case{VerificationID: kyb, Type: "BUSINESS", Subject: verification.Subject{Type: "BUSINESS", Domain: "business-operations", ID: org},
		Status: "VERIFIED", OrganizationID: org, RequestedByService: "business-operations-service", ExpiresAt: &expiry}
	provider.cases[kyb] = company
	c.domain.Verification = provider
	const apply = "/organisation/representative"
	const issue = "/organisation/representative-verification"
	media := map[string]any{"media_id": ids.New()}
	c.must(c.owner, "POST", issue, media, 403)
	c.must(next, "POST", issue, map[string]any{"media_id": ids.New(), "account_id": ids.New()}, 400)
	headers := map[string]string{"Idempotency-Key": ids.New().String()}
	var id ids.ID
	for i := 0; i < 2; i++ {
		code, raw := c.call(next, "POST", issue, media, headers)
		if code != 200 {
			t.Fatalf("submit %d %s", code, raw)
		}
		got := commercialData[struct {
			ID ids.ID `json:"verification_id"`
		}](t, raw)
		if got.ID.IsZero() || i == 1 && got.ID != id {
			t.Fatal("identity replay diverged")
		}
		id = got.ID
	}
	proof := provider.cases[id]
	if provider.creates != 1 || proof.Subject.ID != account || proof.Subject.Type != "USER" || proof.Type != "IDENTITY" || proof.CallerRef != "representative:"+org.String()+":"+kyb.String() {
		t.Fatal("incorrect successor request")
	}
	body := map[string]any{"account_id": account, "verification_id": id, "version": version, "reason": "Appoint the verified successor"}
	c.must(c.owner, "POST", apply, body, 403)
	approval := c.companyApproval("REPRESENTATIVE_CHANGE", "approvals:decide", nil, "", body)
	body["approval_id"] = approval
	c.must(c.owner, "POST", apply, body, 403)
	proof.Status = "VERIFIED"
	proof.DecidedAt = &decided
	proof.ExpiresAt = &expiry
	expired := decided
	for _, tamper := range []func(*verification.Case){
		func(v *verification.Case) { v.CallerRef = "generic-identity" },
		func(v *verification.Case) { v.OrganizationID = ids.New() },
		func(v *verification.Case) { v.Subject.ID = ids.New() },
		func(v *verification.Case) { v.Subject.Domain = "individual-owner" },
		func(v *verification.Case) { v.RequestedByService = "marketplace-service" },
		func(v *verification.Case) { v.ExpiresAt = &expired },
		func(v *verification.Case) { v.VerificationID = ids.New() },
	} {
		bad := proof
		tamper(&bad)
		provider.cases[id] = bad
		c.must(c.owner, "POST", apply, body, 403)
	}
	provider.cases[id] = proof
	provider.set(kyb, "EXPIRED", &expired)
	c.must(c.owner, "POST", apply, body, 403)
	provider.cases[kyb] = company
	provider.down = true
	c.must(c.owner, "POST", apply, body, 503)
	provider.down = false
	body["reason"] = "Modified operation after approval"
	c.must(c.owner, "POST", apply, body, 403)
	body["reason"] = "Appoint the verified successor"
	c.must(c.approver, "POST", apply, body, 403)
	if _, e := c.db.Pool.Exec(ctx, `UPDATE staff_memberships SET effective_at=now()+interval '1 day' WHERE id=$1`, member); e != nil {
		t.Fatal(e)
	}
	c.must(c.owner, "POST", apply, body, 403)
	if _, e := c.db.Pool.Exec(ctx, `UPDATE staff_memberships SET effective_at=now() WHERE id=$1`, member); e != nil {
		t.Fatal(e)
	}
	assert := func(rep ids.ID, v int64, consumed bool, n int) {
		t.Helper()
		var ok bool
		if e := c.db.Pool.QueryRow(ctx, `SELECT o.representative_account_id=$3 AND o.version=$4 AND (a.consumed_at IS NOT NULL)=$5
    AND (SELECT count(*) FROM audit_events WHERE organisation_id=o.id AND action='REPRESENTATIVE_CHANGED')=$6
    AND (SELECT count(*) FROM staff_scope_grants WHERE membership_id=$7)=1
    FROM organisations o JOIN approval_requests a ON o.id=a.organisation_id WHERE o.id=$1 AND a.id=$2`,
			org, approval, rep, v, consumed, n, member).Scan(&ok); e != nil || !ok {
			t.Fatalf("handover integrity: %v %v", ok, e)
		}
	}
	assert(c.owner.registered.AccountID, version, false, 0)
	c.must(c.owner, "POST", apply, body, 200)
	assert(account, version+1, true, 1)
	c.must(c.owner, "POST", apply, body, 403)
	assert(account, version+1, true, 1)
}
