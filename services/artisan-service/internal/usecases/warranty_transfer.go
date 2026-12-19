package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) inviteWarrantyHolder(w http.ResponseWriter, r *http.Request) {
	var in domainkit.BuyerWarrantyInvitation
	s.rt.Command(w, r, "product_warranty.invite", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !signedBuyer(ctx, in.Buyer) || in.Recipient.ValidateV7() != nil || in.Buyer == in.Recipient || in.Warranty.ValidateV7() != nil {
			return domainkit.Change{}, missingWarranty()
		}
		if e := lockExtension(ctx, tx, in.Warranty); e != nil {
			return domainkit.Change{}, e
		}
		ack := domainkit.WarrantyInvitationAck{WarrantyInvitation: in.WarrantyInvitation, ID: ids.New()}
		e := tx.QueryRow(ctx, `WITH offer AS (
 SELECT v.*,least(v.ends_at,clock_timestamp()+interval '168 hours') expires_at
 FROM vendor_transferable_warranties v
 WHERE v.id=$1 AND v.version=$2 AND v.buyer_ref=$3 AND v.quote=$4 AND v.checkout_ref=$5 AND v.digest=$6
 AND NOT EXISTS(SELECT FROM vendor_current_invitations i WHERE i.warranty_id=v.id))
 INSERT INTO vendor_warranty_invitations(id,warranty_id,version,original,recipient,units,terms_digest,expires_at)
 SELECT $7,id,version,buyer_ref,$8,units,
 encode(sha256(convert_to(jsonb_build_array($7::uuid,id,version,buyer_ref,$8::uuid,issuer,terms,units,
 extract(epoch FROM ends_at),extract(epoch FROM expires_at))::text,'UTF8')),'hex'),expires_at
 FROM offer RETURNING terms_digest,expires_at`, in.Warranty, in.Version, in.Buyer, in.Quote, in.Checkout, in.Digest, ack.ID, in.Recipient).Scan(&ack.Terms, &ack.Expires)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, claimConflict()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Status: 201, Body: ack, Audit: &audit.Event{Action: "product_warranty.invite", TargetType: "product_warranty", TargetID: in.Warranty}}, nil
	})
}

func (s *svc) transferWarranty(w http.ResponseWriter, r *http.Request) {
	var in domainkit.HolderTransfer
	s.rt.Command(w, r, "product_warranty.transfer", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !signedBuyer(ctx, in.Actor) || in.ID.ValidateV7() != nil || in.Warranty.ValidateV7() != nil || len(in.Terms) != 64 {
			return domainkit.Change{}, missingWarranty()
		}
		if e := lockExtension(ctx, tx, in.Warranty); e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_warranty_transfers(invitation_id,decision,actor_ref)
 SELECT id,$4,$5 FROM vendor_current_invitations WHERE id=$1 AND warranty_id=$2 AND terms_digest=$3
 AND (recipient=$5 AND $4::text IN ('ACCEPT','DECLINE') OR original=$5 AND $4='REVOKE') ON CONFLICT DO NOTHING`,
			in.ID, in.Warranty, in.Terms, in.Decision, in.Actor)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, missingWarranty()
		}
		if in.Decision == "ACCEPT" {
			var shipment ids.ID
			var version int64
			e = tx.QueryRow(ctx, `UPDATE vendor_product_warranties SET version=version+1 WHERE id=$1
 AND state='ACTIVE' AND ends_at>clock_timestamp() RETURNING shipment_id,version`, in.Warranty).Scan(&shipment, &version)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, claimConflict()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if e = s.emit(ctx, tx, "artisan.product_warranty.changed.v1", "product_warranty", in.Warranty, map[string]any{"shipment_id": shipment, "state": "ACTIVE", "version": version}); e != nil {
				return domainkit.Change{}, e
			}
		}
		return domainkit.Change{Body: in, Audit: &audit.Event{Action: "product_warranty.transfer", TargetType: "product_warranty", TargetID: in.Warranty, Changes: map[string]any{"decision": in.Decision, "invitation_id": in.ID}}}, nil
	})
}

// The beneficiary can see the exact goods and only their own warranty
// history. Never expose the purchaser, invoice, payment or order details.
func (s *svc) holderWarranty(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	id, e := pathID(r)
	actor := domainkit.ActorID(ctx)
	if e != nil || !signedBuyer(ctx, actor) {
		domainkit.Fail(w, r, missingWarranty())
		return
	}
	var out json.RawMessage
	e = s.rt.Pool.QueryRow(ctx, `SELECT jsonb_strip_nulls(jsonb_build_object(
 'id',w.id,'version',w.version,'issuer',w.issuer,'title',l.snapshot->>'title','terms',w.terms,
 'starts_at',w.starts_at,'ends_at',w.ends_at,'state',CASE WHEN w.ends_at<=clock_timestamp() THEN 'EXPIRED' ELSE w.state END,
 'original_ends_at',coalesce((SELECT min(e.prior_end) FROM vendor_extension_status e WHERE e.warranty_id=w.id AND e.state='ACCEPTED'),w.ends_at),
 'extensions',(SELECT jsonb_agg(x.details ORDER BY x.id) FROM vendor_extension_details x WHERE x.warranty_id=w.id AND x.state='ACCEPTED'),
 'items',(SELECT jsonb_agg(jsonb_build_object('batch',u.batch,'serial',u.serial,'quantity',trim_scale(u.qty)::text) ORDER BY u.reservation_id)
 FROM vendor_warranty_items u WHERE u.warranty_id=w.id),
 'access',CASE WHEN i.recipient=$2 THEN 'INVITED' WHEN b.recipient=$2 THEN 'BENEFICIARY' ELSE 'PURCHASER' END,
 'invitation_id',coalesce(i.id,b.id),'terms_digest',i.terms_digest,'expires_at',i.expires_at,'servicing_name',z.servicing_name,
 'handover',(SELECT jsonb_build_object('handover_id',v.handover_id,'terms_digest',v.terms_digest,'servicing_name',v.servicing_name)
 FROM vendor_warranty_proposals v WHERE v.warranty_id=w.id AND v.buyer_ref=$2 LIMIT 1),
 'claims',(SELECT jsonb_agg(jsonb_build_object('id',c.id,'version',c.version,'state',c.state,'issue',c.issue,'batch',c.batch,
 'submitted_at',c.submitted_at,'diagnosis',c.diagnosis,'remedy',c.remedy,'decision',c.decision,'response_due',c.response_due,
 'escalated_at',c.escalated_at,'serial',(SELECT sl.serial FROM vendor_stock_reservations res JOIN vendor_stock_lots sl ON sl.id=res.lot_id WHERE res.id=c.covered_reservation),
 'visits',(SELECT visits FROM vendor_product_visit_summaries v WHERE v.claim_id=c.id),
 'history',(SELECT jsonb_agg(jsonb_build_object('state',ch.state,'detail',ch.detail,'at',ch.created_at) ORDER BY ch.version) FROM vendor_claim_history ch WHERE ch.claim_id=c.id)
 ) ORDER BY c.id) FROM vendor_warranty_claims c WHERE c.warranty_id=w.id AND coalesce(b.recipient,sh.buyer_ref)=$2
 AND c.beneficiary_transfer IS NOT DISTINCT FROM b.id)))
 FROM vendor_product_warranties w JOIN vendor_shipments sh ON sh.id=w.shipment_id
 JOIN vendor_order_lines l ON l.id=sh.line_id
 LEFT JOIN vendor_warranty_beneficiaries b ON b.warranty_id=w.id
 LEFT JOIN vendor_current_invitations i ON i.warranty_id=w.id
 LEFT JOIN vendor_warranty_servicing z ON z.warranty_id=w.id
 WHERE w.id=$1 AND ($2=coalesce(b.recipient,sh.buyer_ref) OR i.recipient=$2)`, id, actor).Scan(&out)
	if errors.Is(e, pgx.ErrNoRows) {
		e = missingWarranty()
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, http.StatusOK, out)
}
