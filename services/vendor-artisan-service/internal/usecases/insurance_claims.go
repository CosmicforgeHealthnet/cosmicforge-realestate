package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// A licensed integration must supply authenticated readback for the exact
// referral. Provider cannot accept an insurer decision or payout in a body.
type Insurer interface {
	Reconcile(context.Context, Referral) (InsurerDecision, error)
}

// insurerFactory is set only by the build of the isolated process stack.
var insurerFactory func(*domainkit.Runtime) Insurer

type Referral struct {
	Claim, Incident, Policy, Verification ids.ID
	Digest                                string
	Scope                                 json.RawMessage
	FollowUp                              *ClaimFollowUp `json:",omitempty"`
}
type InsurerDecision struct {
	Award                                             *domainkit.ClaimAward
	Work                                              *InsurerWork
	Claim, Policy                                     ids.ID
	Digest, State, DecisionRef, SettlementRef, Detail string
}

func insuranceClaimChanged() error {
	return apperrors.Conflict("CLAIM_CHANGED", "Check claim status, coverage and current version.")
}

func (s *svc) insuranceClaimChange(ctx context.Context, tx pgx.Tx, c domainkit.ClaimReceipt, action, detail string, files []ids.ID, actor *ids.ID) (domainkit.Change, error) {
	if files == nil {
		files = []ids.ID{}
	}
	event, err := s.rt.Event(ctx, "artisan.claim.changed.v1", "insurance_claim", c.ID, map[string]any{"id": c.ID, "state": c.State, "version": c.Version})
	if err != nil {
		return domainkit.Change{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO provider_claim_history(claim_id,version,action,actor_id,detail,evidence,event_id) VALUES($1,$2,$3,$4,$5,$6,$7)`, c.ID, c.Version, action, actor, detail, files, event.EventID)
	if err != nil {
		return domainkit.Change{}, err
	}
	if err = s.rt.Outbox.Add(ctx, tx, event); err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Status: 202, Body: c, Audit: &audit.Event{Action: "insurance." + strings.ToLower(action), TargetType: "insurance_claim", TargetID: c.ID}}, nil
}

// Eligibility at the time of loss and a verified subject are both required.
// Recheck the authority before opening a claim, even inside the local refresh
// window. A policy which naturally expired after a loss can still apply.
func (s *svc) claimCover(ctx context.Context, in domainkit.InsuranceClaim, author string) error {
	var proof coverProof
	var occurred time.Time
	e := s.rt.Pool.QueryRow(ctx, `SELECT `+coverCols+`,i.occurred_at FROM provider_incidents i
 JOIN provider_feedback f ON f.id=i.id CROSS JOIN LATERAL
 (SELECT p.* `+eligibleIncidentCover+` AND p.id=$2) p
 WHERE i.id=$1 AND f.author_ref=$3 AND f.author_role=$4`, in.Incident, in.Policy, domainkit.ActorID(ctx), author).Scan(&proof.ID, &proof.Check, &proof.Subject, &proof.SubjectType, &proof.Ref, &proof.End, &occurred)
	if errors.Is(e, pgx.ErrNoRows) {
		return feedbackMissing()
	}
	if e != nil {
		return e
	}
	state, until, e := s.readCoverAt(ctx, proof, occurred)
	if e != nil {
		return e
	}
	if state != "VERIFIED" && (state != "EXPIRED" || until != nil) {
		return coverRequired()
	}
	return nil
}

func (s *svc) openClaim(buyer bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in domainkit.InsuranceClaim
		author := "PROVIDER"
		if buyer {
			author = "BUYER"
		}
		pre := func(ctx context.Context) error {
			if !jobText(in.Detail) || !slices.Contains([]string{"INSPECTION", "REPAIR", "REPLACEMENT", "INDEMNITY"}, in.Remedy) {
				return apperrors.InvalidRequest("Choose a remedy and describe the loss.")
			}
			if e := s.caseFiles(ctx, buyer, in.Files); e != nil {
				return e
			}
			return s.claimCover(ctx, in, author)
		}
		s.rt.CommandWithPre(w, r, "insurance.claim", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			actor := domainkit.ActorID(ctx)
			c := domainkit.ClaimReceipt{ID: ids.New(), State: "OPEN", Version: 1}
			tag, err := tx.Exec(ctx, `INSERT INTO provider_insurance_claims(id,incident_id,policy_id,requested_remedy)
    SELECT $1,i.id,$3,$4 FROM provider_incidents i JOIN provider_feedback f ON f.id=i.id
    WHERE i.id=$2 AND f.author_ref=$5 AND f.author_role=$6 AND EXISTS(SELECT 1 `+eligibleIncidentCover+` AND p.id=$3 FOR SHARE OF c)
    ON CONFLICT DO NOTHING`, c.ID, in.Incident, in.Policy, in.Remedy, actor, author)
			if err != nil {
				return domainkit.Change{}, err
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, feedbackMissing()
			}
			return s.insuranceClaimChange(ctx, tx, c, "OPEN", in.Detail, in.Files, &actor)
		})
	}
}

const claimFrom = ` FROM provider_insurance_claims c JOIN provider_incidents i ON i.id=c.incident_id
 JOIN provider_feedback f ON f.id=i.id JOIN provider_cover_versions p ON p.id=c.policy_id `
const claimant = ` c.id=$1 AND f.author_ref=$2 AND f.author_role=$3 `
const referralData = ` SELECT c.id,i.id,p.id,p.verification_id,jsonb_build_object('source_kind',f.source_kind,'source_id',f.source_id,
 'reason',f.signal,'incident',f.detail,'occurred_at',i.occurred_at,'incident_evidence',f.evidence,'requested_remedy',c.requested_remedy,
 'policy_reference',p.reference,'claimant_domain',f.author_role,'claimant',f.author_ref,
 'submissions',(SELECT jsonb_agg(jsonb_build_object('version',h.version,'detail',h.detail,'evidence',h.evidence) ORDER BY h.version)
 FROM provider_claim_history h WHERE h.claim_id=c.id AND h.action IN ('OPEN','EVIDENCE'))) ` + claimFrom + ` WHERE c.id=$1 `

func referral(ctx context.Context, db querier, id ids.ID) (Referral, error) {
	var q Referral
	err := db.QueryRow(ctx, referralData, id).Scan(&q.Claim, &q.Incident, &q.Policy, &q.Verification, &q.Scope)
	if err != nil {
		return q, err
	}
	raw, _ := json.Marshal(q)
	q.Digest = security.SHA256Hex(raw)
	return q, nil
}

func (s *svc) claimAction(buyer bool, action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		author := "PROVIDER"
		if buyer {
			author = "BUYER"
		}
		var in domainkit.ClaimEvidence
		pre := func(ctx context.Context) error {
			if action == "EVIDENCE" {
				if !jobText(in.Detail) || len(in.Files) == 0 {
					return apperrors.InvalidRequest("Describe and attach the supporting evidence.")
				}
			} else if len(in.Files) > 0 || in.Detail != "" {
				return apperrors.InvalidRequest("Submit only the current claim version.")
			}
			return s.caseFiles(ctx, buyer, in.Files)
		}
		s.rt.CommandWithPre(w, r, "insurance."+strings.ToLower(action), &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			actor := domainkit.ActorID(ctx)
			c := domainkit.ClaimReceipt{ID: id}
			err := tx.QueryRow(ctx, "SELECT c.version,c.state "+claimFrom+" WHERE "+claimant+" FOR UPDATE OF c", id, actor, author).Scan(&c.Version, &c.State)
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, feedbackMissing()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			if c.Version != in.Version {
				return domainkit.Change{}, insuranceClaimChanged()
			}
			switch action {
			case "OUTCOME":
				if !slices.Contains([]string{"EXTERNAL_ACTIVATION_PENDING", "REFERRED", "INSPECTION", "REPAIR", "REPLACEMENT", "DISPUTED"}, c.State) {
					return domainkit.Change{}, insuranceClaimChanged()
				}
				// Queue an authoritative poll. No claimant-supplied settlement is trusted.
				if s.insurer != nil {
					if _, err = tx.Exec(ctx, "UPDATE provider_insurance_claims SET next_check=now() WHERE id=$1", id); err != nil {
						return domainkit.Change{}, err
					}
				}
				return domainkit.Change{Status: 202, Body: c, Audit: &audit.Event{Action: "insurance.readback_requested", TargetType: "insurance_claim", TargetID: id}}, nil
			case "REFER", "EVIDENCE":
				if c.State != "OPEN" {
					return domainkit.Change{}, insuranceClaimChanged()
				}
			}
			var digest *string
			if action == "REFER" {
				q, e := referral(ctx, tx, id)
				if e != nil {
					return domainkit.Change{}, e
				}
				digest = &q.Digest
				c.State = "EXTERNAL_ACTIVATION_PENDING"
				if s.insurer != nil {
					c.State = "REFERRED"
				}
			}
			c.Version++
			_, err = tx.Exec(ctx, `UPDATE provider_insurance_claims SET version=$2,state=$3,referral_digest=$4,next_check=CASE WHEN $4::text IS NOT NULL THEN now() END WHERE id=$1`, id, c.Version, c.State, digest)
			if err != nil {
				return domainkit.Change{}, err
			}
			return s.insuranceClaimChange(ctx, tx, c, action, in.Detail, in.Files, &actor)
		})
	}
}

func (s *svc) readClaim(buyer bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		author := "PROVIDER"
		if buyer {
			if !signedBuyer(ctx, domainkit.ActorID(ctx)) {
				domainkit.Fail(w, r, feedbackMissing())
				return
			}
			author = "BUYER"
		}
		var out json.RawMessage
		err = s.rt.Pool.QueryRow(ctx, `SELECT jsonb_build_object('id',c.id,'version',c.version,'state',c.state,'incident_id',i.id,'policy_id',p.id,
   'requested_remedy',c.requested_remedy,'decision_ref',c.decision_ref,'settlement_ref',c.settlement_ref,
 'warranty_preserved',true,'work',(SELECT jsonb_build_object('remedy',w.remedy,'work_reference',w.work_ref,'completed_at',w.completed_at,'confirmation_digest',w.confirmation_digest)
 FROM provider_claim_work w WHERE w.claim_id=c.id AND w.version=CASE WHEN c.state='AWAITING_CONFIRMATION' THEN c.version ELSE c.version-1 END AND c.state IN ('AWAITING_CONFIRMATION','FULFILLED','DISPUTED')),
 'payment_receipt',(SELECT jsonb_build_object('receipt_id',s.receipt_id,'settled_at',s.settled_at,'currency',a.currency,'amount_minor',a.amount_minor)
 FROM provider_claim_settlements s JOIN provider_claim_awards a USING(claim_id) WHERE s.claim_id=c.id AND s.version=c.version),'history',
   (SELECT jsonb_agg(jsonb_build_object('version',h.version,'action',h.action,'detail',h.detail,'evidence_media_ids',h.evidence,'created_at',h.created_at,
   'decision_ref',r.decision_ref,'settlement_ref',r.settlement_ref) ORDER BY h.version)
   FROM provider_claim_history h LEFT JOIN provider_insurer_receipts r ON r.claim_id=h.claim_id AND r.version=h.version WHERE h.claim_id=c.id))`+claimFrom+" WHERE "+claimant, id, domainkit.ActorID(ctx), author).Scan(&out)
		if errors.Is(err, pgx.ErrNoRows) {
			err = feedbackMissing()
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, 200, out)
	}
}

func (s *svc) sweepClaims(ctx context.Context) error {
	return errors.Join(s.sweepClaimPayments(ctx), s.sweepInsurerDecisions(ctx))
}
func (s *svc) sweepInsurerDecisions(ctx context.Context) error {
	if s.insurer == nil {
		return nil
	}
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (SELECT id FROM provider_insurance_claims WHERE next_check<=now() AND state IN ('EXTERNAL_ACTIVATION_PENDING','REFERRED','INSPECTION','REPAIR','REPLACEMENT','DISPUTED') ORDER BY next_check,id LIMIT 20 FOR UPDATE SKIP LOCKED)
 UPDATE provider_insurance_claims c SET next_check=now()+interval '5 minutes' FROM due WHERE c.id=due.id RETURNING c.id,c.version,c.referral_digest`)
	if err != nil {
		return err
	}
	type task struct {
		ID      ids.ID
		Version int64
		Digest  string
	}
	batch, err := pgx.CollectRows(rows, pgx.RowToStructByPos[task])
	if err != nil {
		return err
	}
	var failures error
	for _, c := range batch {
		failures = errors.Join(failures, s.reconcileClaim(ctx, c.ID, c.Version, c.Digest))
	}
	return failures
}

func (s *svc) reconcileClaim(ctx context.Context, id ids.ID, version int64, digest string) error {
	q, err := referral(ctx, s.rt.Pool, id)
	if err != nil {
		return err
	}
	if q.Digest != digest {
		return insuranceClaimChanged()
	}
	var follow ClaimFollowUp
	err = s.rt.Pool.QueryRow(ctx, `SELECT c.state,coalesce(c.decision_ref,''),coalesce(w.work_ref,'')
 FROM provider_insurance_claims c LEFT JOIN provider_claim_work w ON w.claim_id=c.id AND w.version=c.version-1
 WHERE c.id=$1 AND c.version=$2`, id, version).Scan(&follow.State, &follow.DecisionRef, &follow.DisputedWork)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if follow.State == "REPAIR" || follow.State == "REPLACEMENT" || follow.State == "DISPUTED" {
		q.FollowUp = &follow
	}
	d, err := s.insurer.Reconcile(ctx, q)
	if err != nil {
		return err
	}
	if d.Claim != id || d.Policy != q.Policy || d.Digest != digest || !matchesAward(q, d) {
		return insuranceClaimChanged()
	}
	if d.State == "AWAITING_CONFIRMATION" {
		return s.recordInsurerWork(ctx, q, version, d)
	}
	if d.Work != nil {
		return insuranceClaimChanged()
	}
	if d.State == "PENDING" {
		return nil
	}
	if follow.State == "REPAIR" || follow.State == "REPLACEMENT" {
		if d.State == follow.State && d.DecisionRef == follow.DecisionRef && d.Award == nil && d.SettlementRef == "" {
			return nil
		}
		return insuranceClaimChanged()
	}
	if follow.State == "DISPUTED" && (follow.DisputedWork == "" || d.DecisionRef == follow.DecisionRef) {
		return insuranceClaimChanged()
	}
	if !slices.Contains([]string{"INSPECTION", "REPAIR", "REPLACEMENT", "DECLINED", "AWAITING_PAYMENT_CONFIRMATION"}, d.State) || !jobText(d.Detail) || !jobText(d.DecisionRef) || len(d.DecisionRef) > 160 || len(d.SettlementRef) > 160 || (d.SettlementRef != "" && !jobText(d.SettlementRef)) || (d.State == "AWAITING_PAYMENT_CONFIRMATION") != (d.SettlementRef != "") {
		return insuranceClaimChanged()
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, `UPDATE provider_insurance_claims SET version=version+1,state=$3,decision_ref=$4,settlement_ref=nullif($5,''),next_check=CASE WHEN $3 IN ('INSPECTION','REPAIR','REPLACEMENT') THEN now()+interval '1 hour' WHEN $7 THEN now() END WHERE id=$1 AND version=$2 AND state<>$3 AND referral_digest=$6 AND state IN ('REFERRED','EXTERNAL_ACTIVATION_PENDING','INSPECTION','DISPUTED')`, id, version, d.State, d.DecisionRef, d.SettlementRef, digest, d.Award != nil)
		if e != nil || tag.RowsAffected() == 0 {
			return e
		}
		_, e = s.insuranceClaimChange(ctx, tx, domainkit.ClaimReceipt{ID: id, Version: version + 1, State: d.State}, d.State, d.Detail, nil, nil)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO provider_insurer_receipts(claim_id,version,referral_digest,decision_ref,settlement_ref)
 VALUES($1,$2,$3,$4,nullif($5,''))`, id, version+1, digest, d.DecisionRef, d.SettlementRef)
		if e == nil && d.Award != nil {
			a := d.Award
			tag, e = tx.Exec(ctx, `INSERT INTO provider_claim_awards(claim_id,version,provider_account_id,award_digest,insurer_ref,amount_minor,currency)
  SELECT $1,$2,$3,$4,$5,$6::bigint,$7 FROM provider_cover_versions p
  WHERE p.id=$8 AND p.verification_id=$9 AND p.terms->>'issuer'=$5 AND p.terms->>'currency'=$7 AND (p.terms->>'limit_minor')::bigint >= $6`, id, version+1, a.Provider, a.Digest(), a.InsurerRef, a.Amount, a.Currency, a.Policy, a.Verification)
			if e == nil && tag.RowsAffected() != 1 {
				return insuranceClaimChanged()
			}
		}
		return e
	})
}
