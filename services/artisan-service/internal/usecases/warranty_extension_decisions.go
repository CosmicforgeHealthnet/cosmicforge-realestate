package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type extensionAuthority struct {
	Warranty, Seller, Issuer, Shipment ids.ID
	Version                            int64
}

func (a extensionAuthority) assignments() []servicingAssignment {
	items := []servicingAssignment{{a.Warranty, a.Seller}}
	if a.Seller != a.Issuer {
		items = append(items, servicingAssignment{a.Warranty, a.Issuer})
	}
	return items
}

func readExtensionAuthority(ctx context.Context, db querier, in domainkit.BuyerExtensionConsent, supplier bool) (extensionAuthority, error) {
	var a extensionAuthority
	query := `SELECT e.warranty_id,v.seller,e.responsible,v.shipment_id,v.version
 FROM vendor_extension_status e JOIN vendor_extendible_warranties v ON v.id=e.warranty_id
 JOIN provider_workspaces w ON w.id=e.responsible JOIN domain_accounts owner ON owner.id=w.created_by
 JOIN provider_workspaces origin ON origin.id=v.seller AND origin.created_by=e.offered_by
 WHERE e.id=$1 AND e.terms_digest=$2 AND e.version=v.version AND e.units=v.units
 AND e.terms=v.terms AND e.prior_end=v.ends_at AND e.issuer=coalesce(nullif(w.legal_name,''),owner.display_name)
 AND (e.scope<>'SUPPLIER' OR (e.source_lot=v.lot_id AND EXISTS(
 SELECT FROM vendor_return_sources rs JOIN vendor_goods_receipts g ON g.id=rs.receipt_id
 JOIN vendor_purchase_orders po ON po.id=g.order_id AND po.state='MATCHED'
 JOIN vendor_supplier_bids b ON b.id=po.bid_id AND b.seller_id=e.responsible
 WHERE rs.lot_id=e.source_lot AND NOT EXISTS(SELECT FROM vendor_goods_receipts r WHERE r.order_id=po.id AND r.action='RETURN'))))`
	args := []any{in.ID, in.Terms, domainkit.ActorID(ctx)}
	if supplier {
		query += " AND e.state='SUPPLIER_REVIEW' AND w.created_by=$3 AND w.closed_at IS NULL"
	} else {
		query += ` AND e.state='OFFERED' AND v.buyer_ref=$3 AND v.quote=$4 AND v.checkout_ref=$5 AND v.digest=$6 AND e.warranty_id=$7
 AND (e.scope<>'SUPPLIER' OR EXISTS(SELECT FROM vendor_warranty_extension_signatures sig WHERE sig.extension_id=e.id AND sig.party='SUPPLIER' AND sig.approved AND sig.actor_ref=w.created_by))`
		args = append(args, in.Quote, in.Checkout, in.Digest, in.Warranty)
	}
	e := db.QueryRow(ctx, query, args...).Scan(&a.Warranty, &a.Seller, &a.Issuer, &a.Shipment, &a.Version)
	if errors.Is(e, pgx.ErrNoRows) {
		return a, missingWarranty()
	}
	return a, e
}

func (s *svc) signExtension(supplier bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in domainkit.BuyerExtensionConsent
		var body any = &in
		party := "BUYER"
		if supplier {
			id, e := pathID(r)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			in.ID = id
			party = "SUPPLIER"
			body = &struct {
				Terms    *string `json:"terms_digest"`
				Decision *string `json:"decision"`
			}{&in.Terms, &in.Decision}
		}
		var auth extensionAuthority
		var checks saleChecks
		pre := func(ctx context.Context) error {
			if !in.Valid() || !supplier && (!signedBuyer(ctx, in.Buyer) || in.Warranty.ValidateV7() != nil) {
				return missingWarranty()
			}
			if supplier {
				if e := requireStaffStepUp(ctx, s.rt.Pool); e != nil {
					return e
				}
			}
			var e error
			auth, e = readExtensionAuthority(ctx, s.rt.Pool, in, supplier)
			if e != nil {
				return e
			}
			if in.Decision == "ACCEPT" {
				checks, e = s.verifyServicing(ctx, auth.assignments())
			}
			return e
		}
		action := "product_warranty.extension_decision"
		if supplier {
			action = "product_warranty.supplier_decision"
		}
		s.rt.CommandWithPre(w, r, action, body, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if supplier {
				if e := requireStaffStepUp(ctx, tx); e != nil {
					return domainkit.Change{}, e
				}
			}
			if e := lockExtension(ctx, tx, auth.Warranty); e != nil {
				return domainkit.Change{}, e
			}
			approved := in.Decision == "ACCEPT"
			if approved {
				if e := s.lockServicing(ctx, tx, checks, auth.assignments()); e != nil {
					return domainkit.Change{}, e
				}
			}
			current, e := readExtensionAuthority(ctx, tx, in, supplier)
			if e != nil {
				return domainkit.Change{}, e
			}
			if auth != current {
				return domainkit.Change{}, claimConflict()
			}
			actor := domainkit.ActorID(ctx)
			tag, e := tx.Exec(ctx, `INSERT INTO vendor_warranty_extension_signatures(extension_id,party,actor_ref,approved)
 SELECT id,$2,$3,$4 FROM vendor_warranty_extensions WHERE id=$1 AND expires_at>clock_timestamp() ON CONFLICT DO NOTHING`, in.ID, party, actor, approved)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, claimConflict()
			}
			if approved && !supplier {
				tag, e = tx.Exec(ctx, `UPDATE vendor_product_warranties w SET ends_at=e.new_end,version=w.version+1
 FROM vendor_warranty_extensions e WHERE w.id=e.warranty_id AND e.id=$1 AND w.version=e.version
 AND w.state='ACTIVE' AND w.ends_at=e.prior_end AND e.expires_at>clock_timestamp()`, in.ID)
				if e != nil {
					return domainkit.Change{}, e
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, claimConflict()
				}
				if e = s.emit(ctx, tx, "artisan.product_warranty.changed.v1", "product_warranty", auth.Warranty, map[string]any{"shipment_id": auth.Shipment, "state": "ACTIVE", "version": auth.Version + 1}); e != nil {
					return domainkit.Change{}, e
				}
			}
			result := map[string]any{"extension_id": in.ID, "decision": in.Decision, "terms_digest": in.Terms}
			if !supplier {
				result["warranty_id"] = auth.Warranty
			}
			return domainkit.Change{Body: result, Audit: &audit.Event{Action: action, TargetType: "warranty_extension", TargetID: in.ID, Changes: map[string]any{"decision": in.Decision, "terms_digest": in.Terms}}}, nil
		})
	}
}
