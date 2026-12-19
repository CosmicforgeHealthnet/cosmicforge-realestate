package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) issueProductWarranty(ctx context.Context, tx pgx.Tx, shipment ids.ID) error {
	id := ids.New()
	tag, err := tx.Exec(ctx, `INSERT INTO vendor_product_warranties(id,shipment_id,issuer,terms,starts_at,ends_at,state)
 SELECT $1,s.id,ol.snapshot->>'warranty_issuer',ol.snapshot->>'warranty_terms',s.inspected_at,
 s.inspected_at+(ol.snapshot->>'warranty_days')::integer*interval '24 hours','ACTIVE'
 FROM vendor_shipments s JOIN vendor_order_lines ol ON ol.id=s.line_id WHERE s.id=$2 AND s.state='ACCEPTED'
 AND (ol.snapshot->>'warranty_days')::integer>0 AND length(ol.snapshot->>'warranty_issuer')>0 AND length(ol.snapshot->>'warranty_terms')>0`, id, shipment)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return s.emit(ctx, tx, "artisan.product_warranty.changed.v1", "product_warranty", id, map[string]any{"shipment_id": shipment, "state": "ACTIVE", "version": 1})
}

func (s *svc) expireProductWarranties(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH due AS (SELECT id FROM vendor_product_warranties WHERE state='ACTIVE' AND ends_at<=now() ORDER BY ends_at LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE vendor_product_warranties w SET state='EXPIRED',version=version+1 FROM due WHERE w.id=due.id RETURNING w.id,w.shipment_id,w.version`)
		if err != nil {
			return err
		}
		type change struct {
			ID, Shipment ids.ID
			Version      int64
		}
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[change])
		if err != nil {
			return err
		}
		for _, item := range items {
			if err = s.emit(ctx, tx, "artisan.product_warranty.changed.v1", "product_warranty", item.ID, map[string]any{"shipment_id": item.Shipment, "state": "EXPIRED", "version": item.Version}); err != nil {
				return err
			}
		}
		return s.overdueProductClaims(ctx, tx)
	})
}

// Escalate each overdue submission and appeal independently. Emit the
// current state to the existing owner notice path without advancing the
// decision version or disclosing the serial, batch or details.
func (s *svc) overdueProductClaims(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `WITH due AS (SELECT id FROM vendor_warranty_claims
 WHERE warranty_id IS NOT NULL AND state IN ('SUBMITTED','APPEALED') AND response_due<=now()
 AND escalated_at IS NULL ORDER BY response_due,id LIMIT 50 FOR UPDATE SKIP LOCKED),
 marked AS (UPDATE vendor_warranty_claims c SET escalated_at=clock_timestamp()
 FROM due WHERE c.id=due.id RETURNING c.id,c.warranty_id,c.version,c.state,c.escalated_at,c.response_due),
 recorded AS (INSERT INTO vendor_product_claim_escalations(claim_id,version,response_due,escalated_at)
 SELECT id,version,response_due,escalated_at FROM marked RETURNING claim_id)
 SELECT m.id,m.warranty_id,m.version,m.state FROM marked m JOIN recorded a ON a.claim_id=m.id`)
	if err != nil {
		return err
	}
	type reminder struct {
		ID, Warranty ids.ID
		Version      int64
		State        string
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[reminder])
	if err != nil {
		return err
	}
	for _, i := range items {
		if err = s.emit(ctx, tx, "artisan.product_claim.changed.v1", "product_claim", i.ID, map[string]any{"id": i.ID, "warranty_id": i.Warranty, "version": i.Version, "state": i.State, "response_overdue": true}); err != nil {
			return err
		}
	}
	return nil
}

func (s *svc) productWarranties(w http.ResponseWriter, r *http.Request) {
	workspace, err := ids.ParseV7(r.URL.Query().Get("workspace_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
		return
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT jsonb_build_object('id',w.id,'order_id',CASE WHEN z.warranty_id IS NULL THEN o.id END,'shipment_id',CASE WHEN z.warranty_id IS NULL THEN s.id END,
 'servicing_name',z.servicing_name,
 'claims',(SELECT jsonb_agg(jsonb_build_object('id',c.id,'version',c.version,'state',c.state,'issue',c.issue,'batch',c.batch,
 'serial',(SELECT sl.serial FROM vendor_stock_reservations res JOIN vendor_stock_lots sl ON sl.id=res.lot_id WHERE res.id=c.covered_reservation),
 'visits',(SELECT visits FROM vendor_product_visit_summaries v WHERE v.claim_id=c.id),
 'evidence_media_ids',(SELECT jsonb_agg(f.media_id ORDER BY f.version,f.media_id) FROM vendor_product_claim_files f WHERE f.claim_id=c.id),
 'diagnosis',c.diagnosis,'remedy',c.remedy,'decision',c.decision,'response_due',c.response_due,
 'history',(SELECT jsonb_agg(jsonb_build_object('state',ch.state,'detail',ch.detail,'at',ch.created_at) ORDER BY ch.version) FROM vendor_claim_history ch WHERE ch.claim_id=c.id)
 ) ORDER BY c.id) FROM vendor_warranty_claims c WHERE c.warranty_id=w.id AND c.servicing_handover IS NOT DISTINCT FROM z.handover_id),'title',ol.snapshot->>'title',
 'issuer',w.issuer,'terms',w.terms,'version',w.version,
 'original_ends_at',coalesce((SELECT min(e.prior_end) FROM vendor_extension_status e WHERE e.warranty_id=w.id AND e.state='ACCEPTED'),w.ends_at),
 'extensions',(SELECT jsonb_agg(e.details ORDER BY e.id) FROM vendor_extension_details e WHERE e.warranty_id=w.id),
 'starts_at',w.starts_at,'ends_at',w.ends_at,'state',CASE WHEN w.ends_at<=now() THEN 'EXPIRED' ELSE w.state END,
 'items',(SELECT jsonb_agg(jsonb_build_object('batch',i.batch,'serial',i.serial,'quantity',trim_scale(i.qty)::text) ORDER BY i.reservation_id)
 FROM vendor_warranty_items i WHERE i.warranty_id=w.id),
 'open_claims',(SELECT count(*) FROM vendor_warranty_claims c WHERE c.warranty_id=w.id AND c.state<>'ACCEPTED'))
 FROM vendor_product_warranties w JOIN vendor_shipments s ON s.id=w.shipment_id JOIN vendor_order_lines ol ON ol.id=s.line_id
 JOIN vendor_seller_orders o ON o.id=ol.order_id LEFT JOIN vendor_warranty_servicing z ON z.warranty_id=w.id
 JOIN provider_workspace_memberships m ON m.workspace_id=coalesce(z.successor,o.workspace_id)
 WHERE m.workspace_id=$1 AND m.account_id=$2 AND m.membership='OWNER' ORDER BY w.id DESC LIMIT 100`, workspace, domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": list})
}

func claimConflict() error {
	return apperrors.Conflict("CLAIM_CHANGED", "Review the batch, coverage period and current claim status.")
}
func missingWarranty() error {
	return apperrors.NotFound("WARRANTY_NOT_FOUND", "Coverage not found.")
}
func (s *svc) claimChange(ctx context.Context, tx pgx.Tx, warranty, claim ids.ID, version int64, state, detail string) (domainkit.Change, error) {
	_, err := tx.Exec(ctx, `INSERT INTO vendor_claim_history(claim_id,version,actor_ref,state,detail) VALUES($1,$2,$3,$4,$5)`, claim, version, domainkit.ActorID(ctx), state, detail)
	if err != nil {
		return domainkit.Change{}, err
	}
	body := map[string]any{"id": claim, "warranty_id": warranty, "version": version, "state": state}
	var service bool
	if err = tx.QueryRow(ctx, "SELECT workmanship_id IS NOT NULL OR service_warranty_id IS NOT NULL FROM vendor_warranty_claims WHERE id=$1", claim).Scan(&service); err != nil {
		return domainkit.Change{}, err
	}
	event, kind := "artisan.product_claim.changed.v1", "product_claim"
	if service {
		event, kind = "artisan.workmanship_claim.changed.v1", "workmanship_claim"
	}
	if err = s.emit(ctx, tx, event, kind, claim, body); err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Body: body, Audit: &audit.Event{Action: kind + "." + strings.ToLower(state), TargetType: kind, TargetID: claim}}, nil
}

func (s *svc) buyerProductClaim(w http.ResponseWriter, r *http.Request) {
	var in domainkit.BuyerClaim
	s.rt.Command(w, r, "product_claim.buyer", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !signedBuyer(ctx, in.Buyer) {
			return domainkit.Change{}, missingWarranty()
		}
		if e := lockExtension(ctx, tx, in.Warranty); e != nil {
			return domainkit.Change{}, e
		}
		if len(in.Evidence) > 8 || len(in.Evidence) > 0 && in.Action != "submit" && in.Action != "appeal" {
			return domainkit.Change{}, claimConflict()
		}
		var current bool
		err := tx.QueryRow(ctx, `SELECT w.state='ACTIVE' AND clock_timestamp()<w.ends_at FROM vendor_product_warranties w
 JOIN vendor_shipments s ON s.id=w.shipment_id JOIN vendor_seller_orders o ON o.id=s.order_id JOIN vendor_checkout_holds h ON h.id=o.hold_id
 JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 LEFT JOIN vendor_warranty_beneficiaries b ON b.warranty_id=w.id
 WHERE w.id=$1 AND ($6::uuid IS NULL AND b.id IS NULL AND s.buyer_ref=$2 AND q.buyer_ref=$2 AND q.id=$3 AND q.checkout_ref=$4 AND q.digest=$5
 OR b.id=$6 AND b.recipient=$2) FOR UPDATE OF w`, in.Warranty, in.Buyer, in.Quote, in.Checkout, in.Digest, in.Transfer).Scan(&current)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, missingWarranty()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		detail := strings.TrimSpace(in.Detail)
		if len(detail) < 3 || len(detail) > 1000 {
			return domainkit.Change{}, apperrors.InvalidRequest("Supply 3 to 1000 bytes describing the claim or response.")
		}
		if in.Action == "submit" {
			if !current || in.Claim != nil || in.Version != 0 {
				return domainkit.Change{}, claimConflict()
			}
			claim := ids.New()
			tag, e := tx.Exec(ctx, `INSERT INTO vendor_warranty_claims(id,warranty_id,batch,issue,state,covered_reservation,response_due,beneficiary_transfer,servicing_handover)
 SELECT $1,$2,$3,$4,'SUBMITTED',i.reservation_id,clock_timestamp()+interval '24 hours',$6,
 (SELECT handover_id FROM vendor_warranty_servicing WHERE warranty_id=i.warranty_id) FROM vendor_warranty_items i
 WHERE i.warranty_id=$2 AND i.batch=$3 AND i.serial IS NOT DISTINCT FROM nullif($5::text,'')
 ORDER BY i.reservation_id LIMIT 1 ON CONFLICT DO NOTHING`, claim, in.Warranty, in.Batch, detail, in.Serial, in.Transfer)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, claimConflict()
			}
			return s.productClaimFiles(ctx, tx, in.Warranty, claim, 1, "SUBMITTED", detail, in.Evidence)
		}
		// Existing timely claims remain actionable after expiry.
		state := map[string]string{"accept": "ACCEPTED", "appeal": "APPEALED"}[in.Action]
		if state == "" || in.Claim == nil {
			return domainkit.Change{}, claimConflict()
		}
		var active bool
		err = tx.QueryRow(ctx, `SELECT true
 FROM vendor_warranty_claims c WHERE c.id=$1 AND c.version=$2 AND c.warranty_id=$3 AND c.beneficiary_transfer IS NOT DISTINCT FROM $4::uuid FOR UPDATE OF c`, *in.Claim, in.Version, in.Warranty, in.Transfer).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, claimConflict()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM vendor_product_visit_status WHERE claim_id=$1 AND status IN ('OFFERED','BOOKED'))", *in.Claim).Scan(&active); err != nil {
			return domainkit.Change{}, err
		}
		if active {
			if state == "ACCEPTED" {
				return domainkit.Change{}, claimConflict()
			}
			if _, err = tx.Exec(ctx, "UPDATE vendor_warranty_visits SET state='CANCELLED',updated_at=clock_timestamp() WHERE claim_id=$1 AND state IN ('OFFERED','BOOKED') AND ends_at>clock_timestamp()", *in.Claim); err != nil {
				return domainkit.Change{}, err
			}
		}
		tag, e := tx.Exec(ctx, `UPDATE vendor_warranty_claims SET state=$4,version=version+1,
 response_due=CASE WHEN $4='APPEALED' THEN clock_timestamp()+interval '24 hours' END,
 escalated_at=CASE WHEN $4='APPEALED' THEN NULL ELSE escalated_at END
 WHERE warranty_id=$1 AND id=$2 AND version=$3 AND (state='PROPOSED' OR (state='REJECTED' AND $4='APPEALED'))`, in.Warranty, *in.Claim, in.Version, state)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, claimConflict()
		}
		return s.productClaimFiles(ctx, tx, in.Warranty, *in.Claim, in.Version+1, state, detail, in.Evidence)
	})
}

func (s *svc) productClaimFiles(ctx context.Context, tx pgx.Tx, warranty, claim ids.ID, version int64, state, detail string, files []ids.ID) (domainkit.Change, error) {
	c, e := s.claimChange(ctx, tx, warranty, claim, version, state, detail)
	if e != nil {
		return domainkit.Change{}, e
	}
	for _, file := range files {
		if file.ValidateV7() != nil {
			return domainkit.Change{}, claimConflict()
		}
		tag, e := tx.Exec(ctx, "INSERT INTO vendor_product_claim_files(claim_id,version,media_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", claim, version, file)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, claimConflict()
		}
	}
	return c, nil
}

func (s *svc) decideProductClaim(action string) http.HandlerFunc {
	return s.decideClaim(action, false)
}
func (s *svc) decideClaim(action string, workmanship bool) http.HandlerFunc {
	kind := "product_claim"
	if workmanship {
		kind = "workmanship_claim"
	}
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var input struct {
			Version int64  `json:"version"`
			Detail  string `json:"detail"`
			Remedy  string `json:"remedy,omitempty"`
		}
		s.rt.Command(w, r, kind+"."+action, &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			detail := strings.TrimSpace(input.Detail)
			if len(detail) < 3 || len(detail) > 1000 {
				return domainkit.Change{}, apperrors.InvalidRequest("Supply 3 to 1000 bytes describing the inspection or decision.")
			}
			var warranty ids.ID
			var state string
			var version int64
			query := `SELECT w.id,c.state,c.version FROM vendor_warranty_claims c JOIN vendor_product_warranties w ON w.id=c.warranty_id
 JOIN vendor_shipments s ON s.id=w.shipment_id JOIN vendor_seller_orders o ON o.id=s.order_id LEFT JOIN vendor_warranty_servicing z ON z.warranty_id=w.id
 JOIN provider_workspace_memberships m ON m.workspace_id=coalesce(z.successor,o.workspace_id)
 WHERE c.id=$1 AND m.account_id=$2 AND m.membership='OWNER' FOR UPDATE OF c`
			if workmanship {
				query = `SELECT coalesce(c.workmanship_id,c.service_warranty_id),c.state,c.version FROM vendor_warranty_claims c JOIN artisan_warranty_jobs w ON c.workmanship_id=w.workmanship_id OR c.service_warranty_id=w.service_warranty_id JOIN artisan_service_bookings b ON b.id=w.booking_id JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id WHERE c.id=$1 AND m.account_id=$2 AND m.membership='OWNER' FOR UPDATE OF c`
			}
			err := tx.QueryRow(ctx, query, id, domainkit.ActorID(ctx)).Scan(&warranty, &state, &version)
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, missingWarranty()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			if version != input.Version {
				return domainkit.Change{}, claimConflict()
			}
			switch {
			case (state == "SUBMITTED" || state == "APPEALED") && action == "inspect":
				state = "INSPECTED"
			case state == "INSPECTED" && action == "reject":
				state = "REJECTED"
			case state == "INSPECTED" && action == "resolve":
				switch input.Remedy {
				case "REPAIR", "REPLACEMENT", "REWORK", "REVISIT":
				default:
					return domainkit.Change{}, claimConflict()
				}
				state = "PROPOSED"
			default:
				return domainkit.Change{}, claimConflict()
			}
			_, err = tx.Exec(ctx, `UPDATE vendor_warranty_claims SET version=version+1,state=$2,
 diagnosis=CASE WHEN $2='INSPECTED' THEN $3 ELSE diagnosis END, decision=CASE WHEN $2<>'INSPECTED' THEN $3 END,
 remedy=CASE WHEN $2='PROPOSED' THEN $4 END WHERE id=$1`, id, state, detail, input.Remedy)
			if err != nil {
				return domainkit.Change{}, err
			}
			return s.claimChange(ctx, tx, warranty, id, version+1, state, detail)
		})
	}
}
