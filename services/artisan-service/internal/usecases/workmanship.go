package usecases

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strings"
)

const workmanshipProjection = `(SELECT jsonb_build_object('id',w.id,'issuer',w.issuer,'terms',w.terms,'starts_at',w.starts_at,'ends_at',w.ends_at,
 'state',CASE WHEN w.ends_at<=clock_timestamp() THEN 'EXPIRED' ELSE w.state END,
 'claims',(SELECT jsonb_agg(jsonb_build_object('id',c.id,'state',c.state,'issue',c.issue,'submitted_at',c.submitted_at,
 'history',(SELECT jsonb_agg(jsonb_build_object('state',ch.state,'detail',ch.detail,'at',ch.created_at,'revisit_at',(SELECT r.occurred_at FROM artisan_claim_revisits r WHERE r.claim_id=ch.claim_id AND r.version=ch.version)) ORDER BY ch.version) FROM vendor_claim_history ch WHERE ch.claim_id=c.id),
 'diagnosis',c.diagnosis,'remedy',c.remedy,'decision',c.decision,'version',c.version) ORDER BY c.id) FROM vendor_warranty_claims c WHERE c.workmanship_id=w.id))
 FROM artisan_workmanship_warranties w WHERE w.booking_id=b.id)`

func (s *svc) issueWorkmanship(ctx context.Context, tx pgx.Tx, booking ids.ID) error {
	id := ids.New()
	// A revised estimate must state its own duration. Do not infer one from free text.
	tag, e := tx.Exec(ctx, `INSERT INTO artisan_workmanship_warranties(id,booking_id,issuer,terms,starts_at,ends_at,state)
 SELECT $1,b.id,a.display_name,terms->>'warranty_terms',h.created_at,h.created_at+(terms->>'warranty_days')::int*interval '24 hours','ACTIVE'
 FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id JOIN domain_accounts a ON a.id=t.worker_id
 JOIN artisan_visit_history h ON h.booking_id=b.id AND h.version=b.version
 CROSS JOIN LATERAL (SELECT coalesce(b.snapshot->'quote',b.snapshot->'service') AS terms) x
 WHERE b.id=$2 AND b.visit_state='COMPLETED' AND (terms->>'warranty_days')::int BETWEEN 1 AND 36500 AND length(terms->>'warranty_terms')>0`, id, booking)
	if e != nil || tag.RowsAffected() == 0 {
		return e
	}
	// Only a Provider booking belonging to the accepted Professional package
	// can place terms in a project handover. Never include a private claim.
	_, e = tx.Exec(ctx, `INSERT INTO project_trade_warranties(request_id,booking_id,warranty_id,terms,starts_at,ends_at)
 SELECT p.id,b.id,w.id,w.terms,w.starts_at,w.ends_at FROM artisan_workmanship_warranties w
 JOIN artisan_service_bookings b ON b.id=w.booking_id
 JOIN project_supply_requests p ON p.id=b.buyer_ref AND p.kind='TRADE'
 JOIN artisan_job_requests j ON j.id=p.job_id AND j.buyer_ref=p.id AND j.booking_id=b.id AND j.state='ACCEPTED'
 WHERE w.id=$1 AND w.booking_id=$2`, id, booking)
	if e != nil {
		return e
	}
	return s.emit(ctx, tx, "artisan.workmanship.changed.v1", "workmanship", id, map[string]any{"booking_id": booking, "state": "ACTIVE"})
}
func (s *svc) expireWorkmanship(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `WITH due AS (SELECT id FROM artisan_workmanship_warranties WHERE state='ACTIVE' AND ends_at<=now() ORDER BY ends_at LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE artisan_workmanship_warranties w SET state='EXPIRED' FROM due WHERE w.id=due.id RETURNING w.id,w.booking_id`)
		if e != nil {
			return e
		}
		type expired struct{ ID, Booking ids.ID }
		list, e := pgx.CollectRows(rows, pgx.RowToStructByPos[expired])
		if e != nil {
			return e
		}
		for _, item := range list {
			if e = s.emit(ctx, tx, "artisan.workmanship.changed.v1", "workmanship", item.ID, map[string]any{"booking_id": item.Booking, "state": "EXPIRED"}); e != nil {
				return e
			}
		}
		return nil
	})
}

func (s *svc) workmanshipClaim(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		domainkit.ClaimInput
		Buyer ids.ID `json:"buyer_ref"`
	}
	s.rt.Command(w, r, "workmanship.claim", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !signedBuyer(ctx, input.Buyer) {
			return domainkit.Change{}, missingWarranty()
		}
		var current bool
		e := tx.QueryRow(ctx, `SELECT w.ends_at>clock_timestamp() AND w.state='ACTIVE' FROM artisan_workmanship_warranties w JOIN artisan_service_bookings b ON b.id=w.booking_id
 WHERE w.id=$1 AND w.booking_id=$2 AND b.buyer_ref=$3`+marketplaceBooking+` FOR UPDATE OF w`, input.Warranty, id, input.Buyer).Scan(&current)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, missingWarranty()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		detail := strings.TrimSpace(input.Detail)
		if !jobText(detail) || len(detail) > 1000 || input.Batch != "" {
			return domainkit.Change{}, apperrors.InvalidRequest("Describe the workmanship issue or response in 3 to 1000 bytes.")
		}
		var claim ids.ID
		state := map[string]string{"submit": "SUBMITTED", "accept": "ACCEPTED", "appeal": "APPEALED"}[input.Action]
		if input.Action == "submit" {
			if !current || input.Claim != nil || input.Version != 0 {
				return domainkit.Change{}, claimConflict()
			}
			claim = ids.New()
			tag, e := tx.Exec(ctx, `INSERT INTO vendor_warranty_claims(id,workmanship_id,batch,issue,state) VALUES($1,$2,'WORKMANSHIP',$3,'SUBMITTED') ON CONFLICT DO NOTHING`, claim, input.Warranty, detail)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, claimConflict()
			}
		} else {
			if state == "" || input.Claim == nil {
				return domainkit.Change{}, claimConflict()
			}
			claim = *input.Claim
			tag, e := tx.Exec(ctx, `UPDATE vendor_warranty_claims SET state=$4,version=version+1 WHERE id=$1 AND workmanship_id=$2 AND version=$3 AND (state='PROPOSED' OR (state='REJECTED' AND $4='APPEALED'))`, claim, input.Warranty, input.Version, state)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, claimConflict()
			}
		}
		return s.claimChange(ctx, tx, input.Warranty, claim, input.Version+1, state, detail)
	})
}
