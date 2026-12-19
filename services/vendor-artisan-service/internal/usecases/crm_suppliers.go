package usecases

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) supplierPrice(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Type     ids.ID    `json:"type_id"`
		Unit     string    `json:"unit"`
		Price    int64     `json:"unit_minor"`
		Currency string    `json:"currency"`
		Brand    string    `json:"brand"`
		Grade    string    `json:"grade"`
		Terms    string    `json:"terms"`
		Until    time.Time `json:"valid_until"`
		Expected *int64    `json:"expected_version"`
	}
	s.rt.Command(w, r, "procurement.approve_price", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if input.Expected == nil || *input.Expected < 0 || input.Currency != "NGN" || input.Price < 1 || input.Price > 9000000000000000 || !jobText(input.Terms) || !validOptions([]string{input.Brand}) || !validOptions([]string{input.Grade}) {
			return domainkit.Change{}, procurementInput()
		}
		actor := domainkit.ActorID(ctx)
		var workspace ids.ID
		e := tx.QueryRow(ctx, `SELECT p.workspace_id FROM vendor_supplier_profiles p JOIN provider_workspaces w ON w.id=p.workspace_id
 WHERE p.id=$1 AND w.created_by=$2 AND p.erased_at IS NULL AND (p.retain_until IS NULL OR p.retain_until>clock_timestamp()) FOR UPDATE OF p`, id, actor).Scan(&workspace)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, procurementMissing()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if e = procurementOwner(ctx, tx, workspace); e != nil {
			return domainkit.Change{}, e
		}
		input.Brand = strings.ToUpper(strings.TrimSpace(input.Brand))
		input.Grade = strings.ToUpper(strings.TrimSpace(input.Grade))
		price := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_supplier_prices(id,supplier_id,type_id,unit,brand,grade,version,currency,unit_minor,terms,valid_until,approved_by)
 SELECT $1,$2,n.id,u.code,$5,$6,$7::bigint+1,$8,$9,$10,$11,$12 FROM provider_taxonomy_nodes n JOIN provider_taxonomy_seed_units u ON u.code=$4
 WHERE n.id=$3 AND n.level='PRODUCT_TYPE' AND $11::timestamptz>clock_timestamp() AND $7::bigint=(SELECT coalesce(max(version),0) FROM vendor_supplier_prices
 WHERE supplier_id=$2 AND type_id=n.id AND unit=u.code AND brand=$5 AND grade=$6) ON CONFLICT DO NOTHING`,
			price, id, input.Type, input.Unit, input.Brand, input.Grade, *input.Expected, input.Currency, input.Price, input.Terms, input.Until, actor)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, procurementStale()
		}
		return procurementChange("price_approved", "supplier_price", price, 201, map[string]any{"version": *input.Expected + 1}), nil
	})
}

// Lock the supplier before looking up its latest rate so a replacement cannot
// slip between selection and award. An expired list never falls back to an old price.
func lockSupplierPrice(ctx context.Context, tx pgx.Tx, supplier, line ids.ID, b supplyTerms) error {
	var ok bool
	e := tx.QueryRow(ctx, "SELECT true FROM vendor_supplier_profiles WHERE id=$1 AND erased_at IS NULL AND (retain_until IS NULL OR retain_until>clock_timestamp()) FOR SHARE", supplier).Scan(&ok)
	if e != nil {
		return procurementErr(e)
	}
	var id ids.ID
	var price int64
	e = tx.QueryRow(ctx, `SELECT p.id,p.unit_minor,p.valid_until>clock_timestamp() FROM vendor_supplier_prices p
 JOIN vendor_rfq_lines l ON l.id=$1 AND l.type_id=p.type_id AND l.unit=p.unit WHERE p.supplier_id=$2 AND p.brand=$3 AND p.grade=$4
 ORDER BY p.version DESC LIMIT 1`, line, supplier, strings.ToUpper(strings.TrimSpace(b.Brand)), strings.ToUpper(strings.TrimSpace(b.Grade))).Scan(&id, &price, &ok)
	if errors.Is(e, pgx.ErrNoRows) && b.Price == nil {
		return nil
	}
	if e != nil {
		return procurementErr(e)
	}
	if !ok || b.Price == nil || id != *b.Price || price != b.UnitMinor {
		return procurementStale()
	}
	return nil
}

func (s *svc) supplierPrices(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	s.privatePage(w, r, `SELECT p.id,jsonb_build_object('id',p.id,'type_id',p.type_id,'unit',p.unit,'brand',p.brand,'grade',p.grade,'version',p.version,
 'currency',p.currency,'unit_minor',p.unit_minor,'terms',p.terms,'valid_until',p.valid_until,'current',p.valid_until>clock_timestamp()
 AND NOT EXISTS(SELECT FROM vendor_supplier_prices h WHERE h.supplier_id=p.supplier_id AND h.type_id=p.type_id AND h.unit=p.unit AND h.brand=p.brand AND h.grade=p.grade AND h.version>p.version))
 FROM vendor_supplier_prices p JOIN vendor_supplier_profiles sp ON sp.id=p.supplier_id JOIN provider_workspaces w ON w.id=sp.workspace_id
 WHERE p.supplier_id=$3 AND ($2::uuid IS NULL OR p.id<$2) AND (w.created_by=$1 OR EXISTS(SELECT FROM provider_staff g
 WHERE g.workspace_id=w.id AND g.account_id=$1 AND g.state='ACTIVE' AND 'VENDOR_WAREHOUSE'=ANY(g.permissions)))
 ORDER BY p.id DESC LIMIT 51`, id)
}

func (s *svc) supplierDispute(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Order   ids.ID  `json:"order_id"`
		Version int64   `json:"order_version"`
		Resolve *ids.ID `json:"resolve_id"`
		Detail  string  `json:"detail"`
	}
	s.rt.Command(w, r, "procurement.dispute", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !jobText(input.Detail) {
			return domainkit.Change{}, procurementInput()
		}
		actor := domainkit.ActorID(ctx)
		var workspace ids.ID
		var state string
		e := tx.QueryRow(ctx, `SELECT r.workspace_id,o.state FROM vendor_purchase_orders o JOIN vendor_supplier_bids b ON b.id=o.bid_id JOIN vendor_rfqs r ON r.id=b.rfq_id
 WHERE o.id=$1 AND o.version=$2 AND b.supplier_id=$3 AND r.created_by=$4 AND o.state NOT IN ('CANCELLED','MATCHED') FOR UPDATE OF o`, input.Order, input.Version, id, actor).Scan(&workspace, &state)
		if e != nil {
			return domainkit.Change{}, procurementErr(e)
		}
		if e = procurementOwner(ctx, tx, workspace); e != nil {
			return domainkit.Change{}, e
		}
		var dispute ids.ID
		action := "OPEN"
		if input.Resolve == nil {
			e = tx.QueryRow(ctx, `INSERT INTO vendor_supplier_disputes(id,order_id,reported_by,reason) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING RETURNING id`, ids.New(), input.Order, actor, input.Detail).Scan(&dispute)
		} else {
			action = "RESOLVED"
			e = tx.QueryRow(ctx, `UPDATE vendor_supplier_disputes SET resolution=$3,resolved_at=clock_timestamp()
 WHERE id=$1 AND order_id=$2 AND resolved_at IS NULL RETURNING id`, input.Resolve, input.Order, input.Detail).Scan(&dispute)
		}
		if e != nil {
			return domainkit.Change{}, procurementErr(e)
		}
		if _, e = tx.Exec(ctx, "UPDATE vendor_purchase_orders SET version=version+1 WHERE id=$1", input.Order); e != nil {
			return domainkit.Change{}, e
		}
		e = s.purchaseEvent(ctx, tx, input.Order, state, input.Version+1)
		return procurementChange("dispute_"+strings.ToLower(action), "supplier_dispute", dispute, 200, map[string]any{"state": action, "order_version": input.Version + 1}), e
	})
}

func (s *svc) supplierDisputes(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	s.privatePage(w, r, `SELECT d.id,jsonb_build_object('id',d.id,'order_id',d.order_id,'reason',d.reason,'opened_at',d.opened_at,'resolved_at',d.resolved_at,'resolution',d.resolution)
 FROM vendor_supplier_disputes d JOIN vendor_purchase_orders o ON o.id=d.order_id JOIN vendor_supplier_bids b ON b.id=o.bid_id
 WHERE b.supplier_id=$3 AND o.approved_by=$1 AND ($2::uuid IS NULL OR d.id<$2) ORDER BY d.id DESC LIMIT 51`, id)
}
