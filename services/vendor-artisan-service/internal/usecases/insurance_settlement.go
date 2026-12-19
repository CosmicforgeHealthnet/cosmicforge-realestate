package usecases

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

// A decision without independently identifiable payment terms stays pending.
// It cannot be matched to a customer's unrelated balance or top-up.
func matchesAward(q Referral, d InsurerDecision) bool {
	a := d.Award
	if a == nil {
		return true
	}
	var scope struct {
		Author ids.ID `json:"claimant"`
		Role   string `json:"claimant_domain"`
	}
	return d.State == "AWAITING_PAYMENT_CONFIRMATION" && a.Digest() != "" &&
		json.Unmarshal(q.Scope, &scope) == nil && a.Claimant == scope.Author && a.ClaimantRole == scope.Role &&
		a.Claim == q.Claim && a.Policy == q.Policy && a.Verification == q.Verification && a.ReferralDigest == q.Digest &&
		a.DecisionRef == d.DecisionRef && a.SettlementRef == d.SettlementRef
}

type claimPayment struct {
	Claim, Provider ids.ID
	Version         int64
	Digest          string
	Incident        time.Time
}

func (s *svc) sweepClaimPayments(ctx context.Context) error {
	if s.payment == nil {
		return nil
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS(
 SELECT c.id FROM provider_insurance_claims c JOIN provider_claim_awards a ON a.claim_id=c.id AND a.version=c.version
 WHERE c.state='AWAITING_PAYMENT_CONFIRMATION' AND c.next_check<=now() ORDER BY c.next_check,c.id LIMIT 20 FOR UPDATE OF c SKIP LOCKED)
 UPDATE provider_insurance_claims c SET next_check=now()+interval '5 minutes'
 FROM due JOIN provider_claim_awards a ON a.claim_id=due.id,provider_incidents i
 WHERE c.id=due.id AND c.incident_id=i.id
 RETURNING c.id,a.provider_account_id,c.version,a.award_digest,i.occurred_at`)
	if e != nil {
		return e
	}
	batch, e := pgx.CollectRows(rows, pgx.RowToStructByPos[claimPayment])
	if e != nil {
		return e
	}
	var problems error
	for _, c := range batch {
		problems = errors.Join(problems, s.verifySettlement(ctx, c))
	}
	return problems
}

func (s *svc) verifySettlement(ctx context.Context, c claimPayment) error {
	ctx = requestcontext.WithRequestID(ctx, ids.New().String())
	path := "/internal/v1/claim-settlements/" + c.Claim.String()
	var ack, read struct {
		Data domainkit.ClaimSettlementReceipt
	}
	req := domainkit.ClaimSettlementCheck{Provider: c.Provider, Digest: c.Digest}
	if e := s.payment.Do(ctx, httpx.Request{Method: "POST", Path: path + "/reconcile", IdempotencyKey: "claim-settlement:" + c.Claim.String(), Body: req}, &ack); e != nil {
		return e
	}
	if e := s.payment.Do(ctx, httpx.Request{Method: "GET", Path: path}, &read); e != nil {
		return e
	}
	d := read.Data
	_, bad := hex.DecodeString(d.Evidence)
	if d != ack.Data || d.State != "SETTLED" || d.Claim != c.Claim || d.Provider != c.Provider || d.ID.ValidateV7() != nil || d.Digest != c.Digest || len(d.Evidence) != 64 || bad != nil || d.SettledAt.Before(c.Incident) || d.SettledAt.After(time.Now()) {
		return insuranceClaimChanged()
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, `UPDATE provider_insurance_claims c SET state='SETTLED',version=version+1,next_check=NULL
 WHERE c.id=$1 AND c.version=$2 AND c.state='AWAITING_PAYMENT_CONFIRMATION' AND EXISTS(
 SELECT FROM provider_claim_awards a JOIN provider_insurer_receipts r ON r.claim_id=a.claim_id AND r.version=a.version
 WHERE a.claim_id=c.id AND a.version=c.version AND a.award_digest=$3 AND a.provider_account_id=$4 AND r.referral_digest=c.referral_digest
 AND r.decision_ref=c.decision_ref AND r.settlement_ref=c.settlement_ref)`, c.Claim, c.Version, c.Digest, c.Provider)
		if e != nil || tag.RowsAffected() == 0 {
			return e
		}
		v := c.Version + 1
		change, e := s.insuranceClaimChange(ctx, tx, domainkit.ClaimReceipt{ID: c.Claim, Version: v, State: "SETTLED"}, "SETTLED", "Payment confirmed the direct insurer settlement.", nil, nil)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO provider_claim_settlements(claim_id,version,receipt_id,evidence_digest,settled_at) VALUES($1,$2,$3,$4,$5)`, c.Claim, v, d.ID, d.Evidence, d.SettledAt)
		if e != nil {
			return e
		}
		return s.rt.Commit(ctx, tx, change)
	})
}
