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

type extensionInput struct {
	Scope   string  `json:"scope"`
	Days    int     `json:"days"`
	Version int64   `json:"version"`
	Receipt *ids.ID `json:"receipt_id,omitempty"`
}

func lockExtension(ctx context.Context, tx pgx.Tx, id ids.ID) error {
	var current ids.ID
	e := tx.QueryRow(ctx, `SELECT w.id FROM vendor_product_warranties w JOIN vendor_shipments s ON s.id=w.shipment_id
 WHERE w.id=$1 FOR UPDATE OF w,s`, id).Scan(&current)
	if errors.Is(e, pgx.ErrNoRows) {
		return missingWarranty()
	}
	return e
}

// Supplier protection is available only for goods traceable to one
// independently matched receipt from a different registered workspace.
func sourceExtension(ctx context.Context, tx pgx.Tx, id, actor, receipt ids.ID) (ids.ID, ids.ID, error) {
	var lot, supplier ids.ID
	e := tx.QueryRow(ctx, `SELECT l.id,b.seller_id
 FROM vendor_extendible_warranties v JOIN vendor_stock_lots l ON l.id=v.lot_id AND l.owner_ref='VENDOR' AND l.workspace_id=v.seller
 JOIN vendor_product_skus sk ON sk.variant_id=l.sku_id JOIN vendor_products p ON p.id=sk.product_id
 JOIN vendor_goods_receipts g ON g.id=$2 AND g.action='RECEIVE' AND g.accepted>0
 JOIN vendor_purchase_orders po ON po.id=g.order_id AND po.state='MATCHED'
 JOIN vendor_invoice_matches im ON im.order_id=po.id AND im.workspace_id=l.workspace_id
 JOIN vendor_supplier_bids b ON b.id=po.bid_id AND b.seller_id<>l.workspace_id
 JOIN vendor_rfqs f ON f.id=b.rfq_id AND f.workspace_id=l.workspace_id AND f.warehouse_id=l.warehouse_id
 JOIN vendor_rfq_lines rl ON rl.id=b.line_id AND rl.unit=l.unit AND rl.type_id=p.category_type_id
 JOIN provider_workspaces w ON w.id=v.seller AND w.closed_at IS NULL
 WHERE v.id=$1 AND w.created_by=$3 AND NOT EXISTS(SELECT FROM vendor_goods_receipts x WHERE x.order_id=po.id AND x.action='RETURN')
 AND (SELECT count(*)=1 AND sum(m.qty)=g.accepted AND min(m.created_at)>=g.created_at
 FROM vendor_stock_movements m WHERE m.lot_id=l.id AND m.action='RECEIVE' AND m.return_id IS NULL)
 FOR UPDATE OF l,po`, id, receipt, actor).Scan(&lot, &supplier)
	if errors.Is(e, pgx.ErrNoRows) {
		return lot, supplier, claimConflict()
	}
	if e != nil {
		return lot, supplier, e
	}
	_, e = tx.Exec(ctx, "INSERT INTO vendor_return_sources(lot_id,receipt_id,matched_by) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", lot, receipt, actor)
	if e != nil {
		return lot, supplier, e
	}
	var matched bool
	e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM vendor_return_sources WHERE lot_id=$1 AND receipt_id=$2)", lot, receipt).Scan(&matched)
	if e == nil && !matched {
		return lot, supplier, claimConflict()
	}
	return lot, supplier, e
}

func (s *svc) offerExtension(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in extensionInput
	var checks saleChecks
	var seller ids.ID
	pre := func(ctx context.Context) error {
		if e := requireStaffStepUp(ctx, s.rt.Pool); e != nil {
			return e
		}
		if in.Days < 1 || in.Days > 3650 || in.Version < 1 || (in.Scope != "PRODUCT" && in.Scope != "EQUIPMENT" && in.Scope != "SUPPLIER") ||
			(in.Scope == "SUPPLIER") != (in.Receipt != nil) || in.Receipt != nil && in.Receipt.ValidateV7() != nil {
			return claimConflict()
		}
		e := s.rt.Pool.QueryRow(ctx, `SELECT v.seller FROM vendor_extendible_warranties v JOIN provider_workspaces ws ON ws.id=v.seller
 WHERE v.id=$1 AND ws.created_by=$2 AND v.version=$3 AND ($4::text<>'EQUIPMENT' OR v.serialized)`, id, domainkit.ActorID(ctx), in.Version, in.Scope).Scan(&seller)
		if errors.Is(e, pgx.ErrNoRows) {
			return claimConflict()
		}
		if e != nil {
			return e
		}
		checks, e = s.verifyServicing(ctx, []servicingAssignment{{id, seller}})
		return e
	}
	s.rt.CommandWithPre(w, r, "product_warranty.offer_extension", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		if e := lockExtension(ctx, tx, id); e != nil {
			return domainkit.Change{}, e
		}
		if e := s.lockServicing(ctx, tx, checks, []servicingAssignment{{id, seller}}); e != nil {
			return domainkit.Change{}, e
		}
		issuer := seller
		actor := domainkit.ActorID(ctx)
		var source *ids.ID
		if in.Receipt != nil {
			lot, supplier, e := sourceExtension(ctx, tx, id, actor, *in.Receipt)
			if e != nil {
				return domainkit.Change{}, e
			}
			issuer, source = supplier, &lot
		}
		ext := ids.New()
		var digest string
		e := tx.QueryRow(ctx, `WITH proposal AS (
 SELECT v.*,coalesce(nullif(ws.legal_name,''),a.display_name) issuer,
 ends_at + ($6::int*interval '24 hours') new_end,
 least(ends_at,clock_timestamp()+interval '168 hours') expires_at
 FROM vendor_extendible_warranties v JOIN provider_workspaces owner ON owner.id=v.seller AND owner.created_by=$4
 JOIN provider_workspaces ws ON ws.id=$5 AND ws.closed_at IS NULL JOIN domain_accounts a ON a.id=ws.created_by AND a.status='ACTIVE'
 WHERE v.id=$1 AND v.version=$2 AND v.seller=$3 AND ($7::text<>'EQUIPMENT' OR v.serialized)
 AND ($8::uuid IS NULL OR v.lot_id=$8 AND ws.created_by<>$4)
 AND NOT EXISTS(SELECT FROM vendor_warranty_beneficiaries b WHERE b.warranty_id=v.id)
 AND NOT EXISTS(SELECT FROM vendor_current_invitations i WHERE i.warranty_id=v.id)
 AND NOT EXISTS(SELECT FROM vendor_extension_status x WHERE x.warranty_id=v.id AND x.state IN ('OFFERED','SUPPLIER_REVIEW')))
 INSERT INTO vendor_warranty_extensions(id,warranty_id,version,scope,issuer,responsible,offered_by,source_lot,units,terms,prior_end,new_end,expires_at,terms_digest)
 SELECT $9,id,version,$7,issuer,$5,$4,$8,units,terms,ends_at,new_end,expires_at,
 encode(sha256(convert_to(jsonb_build_array($9::uuid,id,version,seller,buyer_ref,$5::uuid,$7::text,$8::uuid,issuer,terms,units,
 extract(epoch FROM ends_at),extract(epoch FROM new_end),extract(epoch FROM expires_at))::text,'UTF8')),'hex')
 FROM proposal WHERE length(issuer)>0 RETURNING terms_digest`, id, in.Version, seller, actor, issuer, in.Days, in.Scope, source, ext).Scan(&digest)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, claimConflict()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		state := "OFFERED"
		if source != nil {
			state = "SUPPLIER_REVIEW"
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": ext, "terms_digest": digest, "state": state}, Audit: &audit.Event{Action: "product_warranty.offer_extension", TargetType: "product_warranty", TargetID: id}}, nil
	})
}

func (s *svc) supplierExtensions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	id, e := pathID(r)
	if e == nil {
		e = requireStaffStepUp(ctx, s.rt.Pool)
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	rows, e := s.rt.Pool.Query(ctx, `SELECT e.details||jsonb_build_object('items',e.units,'terms',e.terms,'receipt_id',g.id)
 FROM vendor_extension_details e JOIN vendor_return_sources rs ON rs.lot_id=e.source_lot
 JOIN vendor_goods_receipts g ON g.id=rs.receipt_id JOIN provider_workspaces w ON w.id=e.responsible
 WHERE g.order_id=$1 AND w.created_by=$2 AND e.scope='SUPPLIER' ORDER BY e.id DESC LIMIT 100`, id, domainkit.ActorID(ctx))
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	list, e := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": list})
}
