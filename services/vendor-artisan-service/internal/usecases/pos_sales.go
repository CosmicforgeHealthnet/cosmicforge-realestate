package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type posLine struct {
	domainkit.CommerceLine
	Lot    ids.ID `json:"lot_id"`
	Amount int64  `json:"subtotal_minor"`
}
type posCart struct {
	Shift    ids.ID    `json:"shift_id"`
	Local    ids.ID    `json:"local_id"`
	Device   ids.ID    `json:"device_id"`
	Occurred time.Time `json:"occurred_at"`
	Currency string    `json:"currency"`
	Mode     string    `json:"mode"`
	Amount   int64     `json:"amount_minor"`
	Items    []posLine `json:"lines"`
	Discount int64     `json:"discount_minor,omitempty"`
	Tax      *int64    `json:"included_tax_minor,omitempty"`
	Basis    string    `json:"tax_basis,omitempty"`
}

func (c posCart) validate(offline bool) error {
	bad := apperrors.InvalidRequest("Specify the cash method, shift, device, receipt ID, original time and up to 50 distinct SKU lines at the exact NGN total.")
	if c.Shift.ValidateV7() != nil || c.Device.ValidateV7() != nil || c.Local.ValidateV7() != nil || c.Occurred.IsZero() || c.Currency != "NGN" || c.Amount < 1 || c.Amount > maxCash || len(c.Items) < 1 || len(c.Items) > 50 || offline && c.Mode != "OFFLINE_CASH" || !offline && c.Mode != "CASH" {
		return bad
	}
	if c.Discount < 0 || c.Discount > maxCash-c.Amount || c.Tax == nil && c.Basis != "" || c.Tax != nil && (*c.Tax < 0 || *c.Tax > c.Amount || !jobText(c.Basis)) {
		return bad
	}
	remainder := c.Amount + c.Discount
	seen := map[ids.ID]bool{}
	for _, l := range c.Items {
		if seen[l.Variant] || l.Lot.ValidateV7() != nil || l.Variant.ValidateV7() != nil || l.Product.ValidateV7() != nil || l.Revision < 1 || l.Amount < 1 || l.Amount > remainder || !validStockQuantity(l.Quantity, l.Unit) {
			return bad
		}
		seen[l.Variant] = true
		remainder -= l.Amount
	}
	if remainder != 0 {
		return bad
	}
	return nil
}

// Lock lots in a consistent order, then re-read all reservations in a new
// statement. No stock is deducted until every line is validated.
func (c posCart) price(ctx context.Context, tx pgx.Tx, a posAccess, q domainkit.CommerceQuote, checks saleChecks) ([]domainkit.QuotedLine, error) {
	if e := checks.lock(ctx, tx, q); e != nil {
		return nil, e
	}
	for _, sc := range checks.scopes {
		if sc.Workspace != a.Workspace {
			return nil, posMissing()
		}
	}
	lines := slices.Clone(c.Items)
	slices.SortFunc(lines, func(l, r posLine) int { return ids.Compare(l.Lot, r.Lot) })
	for _, l := range lines {
		var id ids.ID
		e := tx.QueryRow(ctx, `SELECT id FROM vendor_stock_lots WHERE id=$1 AND warehouse_id=$2 AND sku_id=$3 AND unit=$4 AND owner_ref='VENDOR' FOR UPDATE`, l.Lot, a.Warehouse, l.Variant, l.Unit).Scan(&id)
		if e != nil {
			return nil, posError(e)
		}
	}
	priced := make([]domainkit.QuotedLine, 0, len(lines))
	for _, l := range c.Items {
		var enough bool
		e := tx.QueryRow(ctx, `SELECT (expires_at IS NULL OR expires_at>clock_timestamp()) AND on_hand >= $2::text::numeric+
 (SELECT coalesce(sum(qty),0) FROM vendor_stock_reservations WHERE lot_id=$1 AND state='HELD' AND expires_at>clock_timestamp())
 FROM vendor_stock_lots WHERE id=$1`, l.Lot, l.Quantity).Scan(&enough)
		if e != nil {
			return nil, e
		}
		if !enough {
			return nil, apperrors.Conflict("INSUFFICIENT_STOCK", "Stock at this register is unavailable.")
		}
		line, e := priceProduct(ctx, tx, l.CommerceLine, nil, pricingContext{Warehouse: &a.Warehouse})
		if e != nil {
			return nil, e
		}
		if line.Amount != l.Amount {
			return nil, staleSale()
		}
		priced = append(priced, line)
	}
	return priced, nil
}

func (s *svc) posSale(offline bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var c posCart
		var checks saleChecks
		var q domainkit.CommerceQuote
		var digest string
		var conflict string
		classify := func(e error) error {
			var app *apperrors.Error
			if offline && errors.As(e, &app) && (app.Status == 409 || app.Status == 422) {
				conflict = app.Code
				return nil
			}
			return e
		}
		pre := func(ctx context.Context) error {
			if e := c.validate(offline); e != nil {
				return e
			}
			raw, _ := json.Marshal(c)
			digest = security.SHA256Hex(raw)
			a, e := shiftAccess(ctx, s.rt.Pool, c.Shift, false)
			if e != nil {
				return e
			}
			var replay, valid bool
			e = s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_pos_receipts WHERE device_id=$2 AND local_id=$3),
 EXISTS(SELECT FROM vendor_pos_shifts WHERE id=$1 AND cashier=$4 AND device_id=$2 AND membership_id IS NOT DISTINCT FROM $5::uuid)`, c.Shift, c.Device, c.Local, domainkit.ActorID(ctx), a.Member).Scan(&replay, &valid)
			if e != nil {
				return e
			}
			if !valid {
				return posMissing()
			}
			if replay {
				return nil
			}
			q.Expires = s.rt.Now().Add(2 * time.Minute)
			for _, line := range c.Items {
				q.Lines = append(q.Lines, domainkit.QuotedLine{CommerceLine: line.CommerceLine})
			}
			checks, e = s.verifySale(ctx, q)
			return classify(e)
		}
		action := "pos.sale"
		if offline {
			action = "pos.sync"
		}
		s.rt.CommandWithPre(w, r, action, &c, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			a, e := shiftAccess(ctx, tx, c.Shift, true)
			if e != nil {
				return domainkit.Change{}, e
			}
			var canSell bool
			e = tx.QueryRow(ctx, `SELECT state='OPEN' AND opened_at<=$4 AND $4<=clock_timestamp()
 FROM vendor_pos_shifts WHERE id=$1 AND cashier=$2 AND device_id=$3 AND membership_id IS NOT DISTINCT FROM $5::uuid FOR UPDATE`, c.Shift, domainkit.ActorID(ctx), c.Device, c.Occurred, a.Member).Scan(&canSell)
			if e != nil {
				return domainkit.Change{}, posError(e)
			}
			var id ids.ID
			if e = lockPOSLocal(ctx, tx, c, false); e != nil {
				return domainkit.Change{}, e
			}
			var prior string
			e = tx.QueryRow(ctx, "SELECT id,digest FROM vendor_pos_receipts WHERE device_id=$1 AND local_id=$2", c.Device, c.Local).Scan(&id, &prior)
			if e == nil {
				if prior != digest {
					return domainkit.Change{}, posChanged()
				}
				return posResult(ctx, tx, id, 200)
			}
			if !errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, e
			}
			if e = requireIntake(ctx, tx, vendorRole, a.Workspace); e != nil {
				return domainkit.Change{}, e
			}
			if !canSell {
				return domainkit.Change{}, posChanged()
			}
			var approval *ids.ID
			if c.Discount != 0 || c.Tax != nil {
				e = tx.QueryRow(ctx, `SELECT id FROM vendor_pos_approvals WHERE shift_id=$1 AND local_id=$2 AND digest=$3 AND expires_at>clock_timestamp() AND approved_by=$4 FOR SHARE`, c.Shift, c.Local, digest, a.Owner).Scan(&approval)
				if errors.Is(e, pgx.ErrNoRows) {
					return domainkit.Change{}, apperrors.PermissionDenied("The owner must approve this exact receipt.")
				}
				if e != nil {
					return domainkit.Change{}, e
				}
			}
			var number *int64
			var lines any = c.Items
			if conflict == "" {
				prices, e := c.price(ctx, tx, a, q, checks)
				if e == nil && !checks.validUntil.After(s.rt.Now()) {
					e = staleSale()
				}
				if e = classify(e); e != nil {
					return domainkit.Change{}, e
				}
				if conflict == "" {
					lines = prices
					if e = tx.QueryRow(ctx, "UPDATE vendor_pos_registers SET next_number=next_number+1 WHERE id=$1 RETURNING next_number-1", a.Register).Scan(&number); e != nil {
						return domainkit.Change{}, e
					}
				}
			}
			id = ids.New()
			tag, e := tx.Exec(ctx, `INSERT INTO vendor_pos_receipts(id,shift_id,register_id,device_id,local_id,digest,number,mode,occurred_at,amount_minor,currency,lines,conflict,approval_id,discount_minor,tax_minor,tax_basis)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,nullif($13,''),$14,$15,$16,nullif($17,'')) ON CONFLICT DO NOTHING`, id, c.Shift, a.Register, c.Device, c.Local, digest, number, c.Mode, c.Occurred, c.Amount, c.Currency, lines, conflict, approval, c.Discount, c.Tax, c.Basis)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, posChanged()
			}
			state, status := "RECORDED", 201
			if conflict != "" {
				state, status = "REVIEW", 202
			} else {
				for _, l := range c.Items {
					if _, e = tx.Exec(ctx, `WITH sold AS (UPDATE vendor_stock_lots SET on_hand=on_hand-$2::text::numeric,version=version+1 WHERE id=$1 RETURNING id)
 INSERT INTO vendor_pos_movements(receipt_id,lot_id,action,qty) SELECT $3,id,'SALE',$2::text::numeric FROM sold`, l.Lot, l.Quantity, id); e != nil {
						return domainkit.Change{}, e
					}
				}
			}
			if e = s.posEvent(ctx, tx, id, state); e != nil {
				return domainkit.Change{}, e
			}
			result, e := posResult(ctx, tx, id, status)
			result.Audit = posAudit("recorded", "pos_receipt", id)
			return result, e
		})
	}
}
func (s *svc) posEvent(ctx context.Context, tx pgx.Tx, id ids.ID, state string) error {
	return s.emit(ctx, tx, "artisan.pos.receipt_changed.v1", "pos_receipt", id, map[string]any{"id": id, "state": state})
}
