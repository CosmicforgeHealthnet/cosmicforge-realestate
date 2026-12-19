package usecases

import (
	"context"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) serviceClaim(ctx context.Context, tx pgx.Tx, id ids.ID, c coverage, in domainkit.ServiceWarrantyAction) (domainkit.Change, error) {
	actor := domainkit.ActorID(ctx)
	detail := strings.TrimSpace(in.Detail)
	if c.Beneficiary != actor || in.Recipient != nil || !jobText(detail) || len(detail) > 1000 {
		return domainkit.Change{}, claimConflict()
	}
	if in.Action == "submit" {
		if !c.Current || c.State != "ACTIVE" || in.Claim != nil || in.ClaimVersion != 0 || in.Media == nil || in.Media.ValidateV7() != nil {
			return domainkit.Change{}, claimConflict()
		}
		claim := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_warranty_claims(id,service_warranty_id,claimant,evidence_media_id,response_due,batch,issue,state)
 VALUES($1,$2,$3,$4,clock_timestamp()+$5::int*interval '1 hour',$6,$7,'SUBMITTED') ON CONFLICT DO NOTHING`, claim, id, actor, in.Media, c.ResponseHours, c.Batch, detail)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, claimConflict()
		}
		if c.Recipient != nil {
			if _, e = tx.Exec(ctx, `UPDATE artisan_service_warranties SET offered_to=NULL,version=version+1 WHERE id=$1`, id); e != nil {
				return domainkit.Change{}, e
			}
			if _, e = s.logWarranty(ctx, tx, id, "cancel_transfer"); e != nil {
				return domainkit.Change{}, e
			}
		}
		return s.claimChange(ctx, tx, id, claim, 1, "SUBMITTED", detail)
	}
	if in.Claim == nil || in.ClaimVersion < 1 || in.Media != nil {
		return domainkit.Change{}, claimConflict()
	}
	state := map[string]string{"accept_claim": "ACCEPTED", "appeal": "APPEALED"}[in.Action]
	tag, e := tx.Exec(ctx, `UPDATE vendor_warranty_claims SET state=$5,version=version+1,
 response_due=CASE WHEN $5='APPEALED' THEN clock_timestamp()+$6::int*interval '1 hour' ELSE response_due END,
 escalated_at=CASE WHEN $5='APPEALED' THEN NULL ELSE escalated_at END
 WHERE id=$1 AND service_warranty_id=$2 AND claimant=$3 AND version=$4 AND (state='PROPOSED' OR (state='REJECTED' AND $5='APPEALED'))`, *in.Claim, id, actor, in.ClaimVersion, state, c.ResponseHours)
	if e != nil {
		return domainkit.Change{}, e
	}
	if tag.RowsAffected() != 1 {
		return domainkit.Change{}, claimConflict()
	}
	return s.claimChange(ctx, tx, id, *in.Claim, in.ClaimVersion+1, state, detail)
}

// A transfer recipient sees the offered terms, never a previous customer's
// complaint, photos or account ID. The issuer retains the complete history.
func (s *svc) serviceWarranties(buyer bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if buyer && !signedBuyer(r.Context(), domainkit.ActorID(r.Context())) {
			domainkit.Fail(w, r, apperrors.PermissionDenied("A signed Marketplace account is required."))
			return
		}
		s.privatePage(w, r, `SELECT w.id,jsonb_build_object('id',w.id,'version',w.version,'issuer',w.issuer,'scope',w.scope,
 'booking_id',CASE WHEN NOT $3 OR b.buyer_ref=$1 THEN w.booking_id END,'part',w.part,'serial',w.serial,'batch',w.batch,
 'terms',w.terms,'exclusions',w.exclusions,'transferable',w.transferable,'response_hours',w.response_hours,
 'starts_at',w.starts_at,'ends_at',w.ends_at,'offered_until',w.offered_until,'transfer_pending',w.offered_to IS NOT NULL,
 'incoming',coalesce(w.offered_to=$1,false),'state',CASE WHEN w.state<>'DECLINED' AND w.ends_at<=now() THEN 'EXPIRED' ELSE w.state END,
 'claim_eligible',w.beneficiary=$1 AND w.state='ACTIVE' AND w.ends_at>now() AND NOT EXISTS(SELECT FROM vendor_warranty_claims c WHERE c.service_warranty_id=w.id AND c.state<>'ACCEPTED'),
 'claims',coalesce(stats.claims,'[]'::jsonb),'claim_count',stats.n,'recurrent',stats.n>1)
 FROM artisan_service_warranties w JOIN artisan_service_bookings b ON b.id=w.booking_id
 CROSS JOIN LATERAL (SELECT count(*) n,jsonb_agg(jsonb_build_object('id',c.id,'version',c.version,'state',c.state,'issue',c.issue,
 'media_id',c.evidence_media_id,'submitted_at',c.submitted_at,'response_due',c.response_due,'escalated_at',c.escalated_at,
 'diagnosis',c.diagnosis,'remedy',c.remedy,'decision',c.decision,
 'history',(SELECT jsonb_agg(jsonb_build_object('state',h.state,'detail',h.detail,'at',h.created_at,'revisit_at',r.occurred_at,'escalated_at',late.escalated_at) ORDER BY h.version)
 FROM vendor_claim_history h LEFT JOIN artisan_claim_revisits r ON r.claim_id=h.claim_id AND r.version=h.version LEFT JOIN artisan_service_escalations late ON late.claim_id=h.claim_id AND late.version=h.version WHERE h.claim_id=c.id)) ORDER BY c.id) claims
 FROM vendor_warranty_claims c WHERE c.service_warranty_id=w.id AND (NOT $3 OR c.claimant=$1)) stats
 WHERE ($2::uuid IS NULL OR w.id<$2) AND CASE WHEN $3::bool THEN w.beneficiary=$1 OR w.offered_to=$1 AND w.ends_at>now()
 ELSE EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=w.workspace_id AND m.account_id=$1 AND m.membership='OWNER') END
 ORDER BY w.id DESC LIMIT 51`, buyer)
	}
}

func (s *svc) sweepServiceWarranties(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `WITH due AS (SELECT id FROM artisan_service_warranties WHERE state IN ('ACTIVE','PROPOSED') AND ends_at<=now() ORDER BY ends_at LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE artisan_service_warranties w SET state='EXPIRED',offered_to=NULL,offered_until=NULL,version=version+1 FROM due WHERE w.id=due.id RETURNING w.id`)
		if e != nil {
			return e
		}
		list, e := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
		if e != nil {
			return e
		}
		for _, id := range list {
			if _, e = s.logWarranty(ctx, tx, id, "expire"); e != nil {
				return e
			}
		}
		rows, e = tx.Query(ctx, `WITH due AS (SELECT id FROM vendor_warranty_claims WHERE service_warranty_id IS NOT NULL AND response_due<=now()
 AND escalated_at IS NULL AND state IN ('SUBMITTED','APPEALED') ORDER BY response_due LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE vendor_warranty_claims c SET escalated_at=clock_timestamp() FROM due WHERE c.id=due.id
 RETURNING c.id,c.service_warranty_id,c.version`)
		if e != nil {
			return e
		}
		type late struct {
			ID, Warranty ids.ID
			Version      int64
		}
		overdue, e := pgx.CollectRows(rows, pgx.RowToStructByPos[late])
		if e != nil {
			return e
		}
		for _, c := range overdue {
			if _, e = tx.Exec(ctx, `INSERT INTO artisan_service_escalations(claim_id,version,response_due,escalated_at)
 SELECT id,version,response_due,escalated_at FROM vendor_warranty_claims WHERE id=$1`, c.ID); e != nil {
				return e
			}
			if e = s.emit(ctx, tx, "artisan.service_warranty.changed.v1", "service_warranty", c.Warranty, map[string]any{"warranty_id": c.Warranty, "claim_id": c.ID, "action": "escalate", "version": c.Version}); e != nil {
				return e
			}
		}
		return nil
	})
}
