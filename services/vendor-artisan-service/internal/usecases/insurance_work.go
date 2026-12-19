package usecases

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// InsurerWork is supplied only through the authenticated insurer adapter.
// The completed work must consume this claim's exact prior authorization.
type InsurerWork struct {
	Authorization  string
	Reference      string
	Remedy         string
	CompletedAt    time.Time
	EvidenceDigest string
}

// ClaimFollowUp is passed to the adapter separately from the immutable
// submission. It cannot change the referral or introduce new beneficiaries.
type ClaimFollowUp struct {
	State, DecisionRef, DisputedWork string
}

func (s *svc) claimNotice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var out json.RawMessage
	err = s.rt.Pool.QueryRow(r.Context(), `SELECT jsonb_strip_nulls(jsonb_build_object(
 'id',c.id,'version',c.version,'state',c.state,'event_id',h.event_id,
 'buyer_ref',CASE WHEN f.author_role='BUYER' THEN f.author_ref END))
 FROM provider_insurance_claims c JOIN provider_feedback f ON f.id=c.incident_id
 JOIN provider_claim_history h ON h.claim_id=c.id AND h.version=c.version
 WHERE c.id=$1 AND h.event_id IS NOT NULL`, id).Scan(&out)
	if errors.Is(err, pgx.ErrNoRows) {
		err = feedbackMissing()
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, out)
}

func (s *svc) recordInsurerWork(ctx context.Context, q Referral, v int64, d InsurerDecision) error {
	w := d.Work
	if w == nil || q.FollowUp == nil || w.Authorization != q.FollowUp.DecisionRef || w.Remedy != q.FollowUp.State ||
		(w.Remedy != "REPAIR" && w.Remedy != "REPLACEMENT") || d.DecisionRef == w.Authorization ||
		!jobText(d.DecisionRef) || len(d.DecisionRef) > 160 || !jobText(d.Detail) || !jobText(w.Reference) || len(w.Reference) > 160 ||
		d.SettlementRef != "" || d.Award != nil || len(w.EvidenceDigest) != 64 || w.CompletedAt.After(time.Now()) || w.CompletedAt.IsZero() {
		return insuranceClaimChanged()
	}
	if _, err := hex.DecodeString(w.EvidenceDigest); err != nil {
		return insuranceClaimChanged()
	}
	w.EvidenceDigest = strings.ToLower(w.EvidenceDigest)
	raw, err := json.Marshal(struct {
		Claim   ids.ID
		Version int64
		Digest  string
		Work    InsurerWork
	}{q.Claim, v, q.Digest, *w})
	if err != nil {
		return err
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, `UPDATE provider_insurance_claims c SET version=version+1,state='AWAITING_CONFIRMATION',next_check=NULL,decision_ref=$4
 WHERE c.id=$1 AND c.version=$2 AND c.referral_digest=$3 AND c.state=$5 AND c.decision_ref=$6
 AND EXISTS(SELECT FROM provider_insurer_receipts x JOIN provider_claim_history h USING(claim_id,version)
 WHERE x.claim_id=c.id AND x.version=c.version AND x.referral_digest=c.referral_digest AND x.decision_ref=$6 AND h.created_at<=$7)
 AND NOT EXISTS(SELECT FROM provider_claim_work WHERE work_ref=$8 OR evidence_digest=$9)`, q.Claim, v, q.Digest, d.DecisionRef, w.Remedy, w.Authorization, w.CompletedAt, w.Reference, w.EvidenceDigest)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return insuranceClaimChanged()
		}
		if _, e = s.insuranceClaimChange(ctx, tx, domainkit.ClaimReceipt{ID: q.Claim, Version: v + 1, State: "AWAITING_CONFIRMATION"}, "AWAITING_CONFIRMATION", d.Detail, nil, nil); e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO provider_insurer_receipts(claim_id,version,referral_digest,decision_ref) VALUES($1,$2,$3,$4)`, q.Claim, v+1, q.Digest, d.DecisionRef); e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO provider_claim_work(claim_id,version,authorization_version,remedy,work_ref,completed_at,evidence_digest,confirmation_digest)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, q.Claim, v+1, v, w.Remedy, w.Reference, w.CompletedAt, w.EvidenceDigest, security.SHA256Hex(raw))
		return e
	})
}

// claimWorkResponse only acknowledges the delivery of the observed work.
// The insurance record has no authority to release money or alter warranties.
func (s *svc) claimWorkResponse(buyer bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var in domainkit.ClaimWorkResponse
		s.rt.Command(w, r, "insurance.work_response", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			actor := domainkit.ActorID(ctx)
			role := "PROVIDER"
			if buyer {
				if !signedBuyer(ctx, actor) {
					return domainkit.Change{}, feedbackMissing()
				}
				role = "BUYER"
			}
			if in.Version < 1 || len(in.Digest) != 64 || (in.Action != "CONFIRM" && in.Action != "DISPUTE") {
				return domainkit.Change{}, apperrors.InvalidRequest("Choose whether the recorded work was supplied and include its version and confirmation digest.")
			}
			state, detail := "FULFILLED", "Claimant confirmed delivery of the reported work. Warranty and service obligations remain unchanged."
			if in.Action == "DISPUTE" {
				state, detail = "DISPUTED", "Claimant disputed the reported work. Insurer review required."
			}
			var current int64
			var digest string
			err := tx.QueryRow(ctx, `SELECT c.version,coalesce(w.confirmation_digest,'') `+claimFrom+
				` LEFT JOIN provider_claim_work w ON w.claim_id=c.id AND w.version=c.version AND c.state='AWAITING_CONFIRMATION' WHERE `+claimant+
				` FOR UPDATE OF c`, id, actor, role).Scan(&current, &digest)
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, feedbackMissing()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			if current != in.Version || in.Digest != digest {
				return domainkit.Change{}, insuranceClaimChanged()
			}
			_, err = tx.Exec(ctx, `UPDATE provider_insurance_claims SET state=$2,version=version+1,next_check=CASE WHEN $2='DISPUTED' THEN now() END WHERE id=$1`, id, state)
			if err != nil {
				return domainkit.Change{}, err
			}
			return s.insuranceClaimChange(ctx, tx, domainkit.ClaimReceipt{ID: id, Version: current + 1, State: state}, state, detail, nil, &actor)
		})
	}
}
