package usecases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) warrantyVisit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Action  string     `json:"action"`
		Version int64      `json:"claim_version"`
		Start   *time.Time `json:"starts_at,omitempty"`
		End     *time.Time `json:"ends_at,omitempty"`
		Visit   *ids.ID    `json:"visit_id,omitempty"`
		Proof   *ids.ID    `json:"proof_ref,omitempty"`
	}
	s.rt.Command(w, r, "product_claim.visit", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		var buyer ids.ID
		var out domainkit.WarrantyVisit
		actor := domainkit.ActorID(ctx)
		e := tx.QueryRow(ctx, `SELECT coalesce(b.recipient,sh.buyer_ref),c.remedy,c.version FROM vendor_warranty_claims c
 JOIN vendor_product_warranties w ON w.id=c.warranty_id
 JOIN vendor_shipments sh ON sh.id=w.shipment_id JOIN vendor_seller_orders o ON o.id=sh.order_id
 LEFT JOIN vendor_warranty_servicing z ON z.warranty_id=w.id
 LEFT JOIN vendor_warranty_beneficiaries b ON b.warranty_id=w.id
 JOIN provider_workspaces ws ON ws.id=coalesce(z.successor,o.workspace_id) AND ws.closed_at IS NULL
 WHERE c.id=$1 AND c.version=$2 AND ws.created_by=$3 AND c.state='PROPOSED' AND c.remedy IN ('REVISIT','REPAIR','REWORK')
 AND c.beneficiary_transfer IS NOT DISTINCT FROM b.id AND c.servicing_handover IS NOT DISTINCT FROM z.handover_id
 FOR UPDATE OF c`, id, input.Version, actor).Scan(&buyer, &out.Purpose, &out.Version)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, missingWarranty()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		now := s.rt.Now()
		switch input.Action {
		case "OFFER":
			if input.Visit != nil || input.Proof != nil || input.Start == nil || input.End == nil || input.Start.Before(now.Add(-5*time.Minute)) || !input.End.After(*input.Start) || input.End.Sub(*input.Start) > 8*time.Hour || input.End.After(now.Add(30*24*time.Hour)) {
				return domainkit.Change{}, claimConflict()
			}
			out.ID = ids.New()
			e = tx.QueryRow(ctx, `INSERT INTO vendor_warranty_visits(id,claim_id,claim_version,starts_at,ends_at,state,purpose,proposed_by,buyer_ref)
 SELECT $1,$2,$3,$4,$5,'OFFERED',$6,$7,$8 WHERE $5::timestamptz>clock_timestamp() AND NOT EXISTS(
 SELECT FROM vendor_product_visit_status v WHERE v.claim_id=$2 AND v.claim_version=$3 AND v.status IN ('OFFERED','BOOKED'))
 RETURNING starts_at,ends_at,state`, out.ID, id, out.Version, input.Start, input.End, out.Purpose, actor, buyer).Scan(&out.Start, &out.End, &out.State)
		case "CANCEL", "COMPLETE":
			if input.Visit == nil || input.Visit.ValidateV7() != nil || input.Start != nil || input.End != nil || (input.Action == "COMPLETE") != (input.Proof != nil) || input.Proof != nil && input.Proof.ValidateV7() != nil {
				return domainkit.Change{}, claimConflict()
			}
			out.ID = *input.Visit
			e = tx.QueryRow(ctx, `UPDATE vendor_warranty_visits SET updated_at=clock_timestamp(),proof_ref=$4,
 state=CASE WHEN $4::uuid IS NULL THEN 'CANCELLED' ELSE 'COMPLETED' END
 WHERE id=$1 AND claim_id=$2 AND claim_version=$3 AND ends_at>clock_timestamp()
 AND ($4::uuid IS NULL AND state IN ('OFFERED','BOOKED') OR $4::uuid IS NOT NULL AND state='BOOKED' AND starts_at<=clock_timestamp())
 RETURNING starts_at,ends_at,state`, out.ID, id, out.Version, input.Proof).Scan(&out.Start, &out.End, &out.State)
		default:
			return domainkit.Change{}, claimConflict()
		}
		if errors.Is(e, pgx.ErrNoRows) || database.IsUniqueViolation(e, "vendor_warranty_visits_proof_ref_key") {
			return domainkit.Change{}, claimConflict()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Body: out, Audit: &audit.Event{Action: "product_claim.visit", TargetType: "product_claim", TargetID: id, Changes: map[string]any{"visit_id": out.ID, "state": out.State}}}, nil
	})
}

func (s *svc) chooseWarrantyVisit(w http.ResponseWriter, r *http.Request) {
	var in domainkit.HolderVisitChoice
	s.rt.Command(w, r, "product_claim.visit_decision", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !signedBuyer(ctx, in.Actor) || in.Claim.ValidateV7() != nil || in.Visit.ValidateV7() != nil || in.Warranty.ValidateV7() != nil {
			return domainkit.Change{}, missingWarranty()
		}
		state := map[string]string{"ACCEPT": "BOOKED", "DECLINE": "DECLINED", "CANCEL": "CANCELLED"}[in.Decision]
		if state == "" {
			return domainkit.Change{}, claimConflict()
		}
		var id ids.ID
		e := tx.QueryRow(ctx, `SELECT c.id FROM vendor_warranty_claims c JOIN vendor_warranty_visits v ON v.claim_id=c.id AND v.claim_version=c.version
 WHERE c.id=$1 AND c.warranty_id=$2 AND c.version=$3 AND c.state='PROPOSED' AND v.buyer_ref=$4 AND v.id=$5 FOR UPDATE OF c`, in.Claim, in.Warranty, in.Version, in.Actor, in.Visit).Scan(&id)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, missingWarranty()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, `UPDATE vendor_warranty_visits SET state=$2,updated_at=clock_timestamp() WHERE id=$1 AND ends_at>clock_timestamp()
 AND (state='OFFERED' AND $2::text IN ('BOOKED','DECLINED') OR state='BOOKED' AND $2='CANCELLED')`, in.Visit, state)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, claimConflict()
		}
		return domainkit.Change{Body: in, Audit: &audit.Event{Action: "product_claim.visit_decision", TargetType: "product_claim", TargetID: id, Changes: map[string]any{"visit_id": in.Visit, "state": state}}}, nil
	})
}
