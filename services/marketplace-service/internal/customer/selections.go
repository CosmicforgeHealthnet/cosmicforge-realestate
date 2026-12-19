package customer

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
	"net/http"
	"slices"
)

type selection struct {
	RequestedUnit     string `json:"requested_unit,omitempty"`
	RequestedQuantity string `json:"requested_quantity,omitempty"`
	ID                ids.ID `json:"id"`
	Version           int64  `json:"version"`
	Product           ids.ID `json:"product_id"`
	Revision          int64  `json:"product_version"`
	Variant           ids.ID `json:"variant_id"`
	Unit              string `json:"unit"`
	Quantity          string `json:"quantity"`
}

const selectionFields = "id,version,product_id,product_version,variant_id,unit,trim_scale(quantity)::text,requested_unit,requested_quantity"

func scanSelection(row pgx.Row) (selection, error) {
	var item selection
	err := row.Scan(&item.ID, &item.Version, &item.Product, &item.Revision, &item.Variant, &item.Unit, &item.Quantity, &item.RequestedUnit, &item.RequestedQuantity)
	if errors.Is(err, pgx.ErrNoRows) {
		return item, apperrors.NotFound("SELECTION_NOT_FOUND", "Selection not found.")
	}
	return item, err
}

func (s *svc) selections(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		w.Header().Set("Cache-Control", "private, no-store")
		actor := domainkit.ActorID(ctx)
		if r.Method == "GET" {
			rows, err := s.rt.Pool.Query(ctx, "SELECT "+selectionFields+" FROM commerce_selections WHERE account_id=$1 AND kind=$2 ORDER BY id", actor, kind)
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (selection, error) { return scanSelection(row) })
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			domainkit.Data(w, http.StatusOK, map[string]any{"items": list})
			return
		}
		var id ids.ID
		var err error
		if r.Method != "POST" {
			id, err = pathID(r)
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
		}
		var in struct {
			RequestedUnit string `json:"requested_unit,omitempty"`
			Product       ids.ID `json:"product_id"`
			Revision      int64  `json:"product_version"`
			Variant       ids.ID `json:"variant_id"`
			Quantity      string `json:"quantity"`
			Version       int64  `json:"version"`
		}
		var unit, original, quantity string
		var body any = &in
		if r.Method == "DELETE" {
			body = nil
		}
		pre := func(ctx context.Context) error {
			if r.Method == "DELETE" {
				return nil
			}
			if in.Product.ValidateV7() != nil || in.Variant.ValidateV7() != nil || in.Revision < 1 {
				return apperrors.InvalidRequest("Choose a current product and variant.")
			}
			if s.deps.Artisans == nil {
				return apperrors.Unavailable("Product catalogue unavailable.")
			}
			var result struct{ Data domainkit.PublicProduct }
			if err := s.sourceRead(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/products/" + in.Product.String()}, &result, "products", "stock"); err != nil {
				return httpx.ToAppError(err)
			}
			p := result.Data
			if p.ID != in.Product || p.Version != in.Revision || !slices.ContainsFunc(p.Variants, func(v domainkit.PublicVariant) bool { return v.ID == in.Variant }) {
				return apperrors.Conflict("PRODUCT_CHANGED", "Check the current product details before saving.")
			}
			unit = p.Unit
			if in.Quantity == "" && kind != "CART" {
				in.Quantity = "1"
			}
			quantity = in.Quantity
			if in.RequestedUnit != "" {
				conversion, ok := domainkit.ConvertStock(in.Quantity, in.RequestedUnit, p.Unit, p.PackQuantity)
				if !ok || kind != "CART" {
					return apperrors.InvalidRequest("Choose a compatible measure and an exact quantity in the product sale unit.")
				}
				original, quantity = in.Quantity, conversion.Result
			}
			if !domainkit.ValidStockQuantity(quantity, unit) || kind != "CART" && in.Quantity != "1" {
				return apperrors.InvalidRequest("Choose a valid quantity for the product unit.")
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, "marketplace.selection."+kind+"."+r.Method, body, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if r.Method == "DELETE" {
				tag, err := tx.Exec(ctx, `DELETE FROM commerce_selections WHERE id=$1 AND account_id=$2 AND kind=$3`, id, actor, kind)
				if err != nil {
					return domainkit.Change{}, err
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, apperrors.NotFound("SELECTION_NOT_FOUND", "Selection not found.")
				}
				return domainkit.Change{Body: map[string]any{"removed": true}, Audit: &audit.Event{Action: "marketplace.selection.removed", TargetType: "commerce_selection", TargetID: id}}, nil
			}
			if _, err := tx.Exec(ctx, `SELECT id FROM domain_accounts WHERE id=$1 FOR UPDATE`, actor); err != nil {
				return domainkit.Change{}, err
			}
			var count int
			var duplicate bool
			// A new line has no ID yet, so the SQL parameter is NULL.
			err := tx.QueryRow(ctx, `SELECT count(*),coalesce(bool_or(product_id=$3 AND variant_id=$4 AND id IS DISTINCT FROM $5),false) FROM commerce_selections WHERE account_id=$1 AND kind=$2`, actor, kind, in.Product, in.Variant, id).Scan(&count, &duplicate)
			if err != nil {
				return domainkit.Change{}, err
			}
			if duplicate {
				return domainkit.Change{}, apperrors.Conflict("ALREADY_SELECTED", "This variant is already on your list.")
			}
			var item selection
			status := 200
			if r.Method == "POST" {
				if count >= 100 || kind == "COMPARE" && count >= 4 {
					return domainkit.Change{}, apperrors.Conflict("LIST_FULL", "Remove an item before adding another.")
				}
				status = 201
				id = ids.New()
				item, err = scanSelection(tx.QueryRow(ctx, `INSERT INTO commerce_selections(id,account_id,kind,product_id,product_version,variant_id,unit,quantity,requested_unit,requested_quantity)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8::text::numeric,$9,$10) RETURNING `+selectionFields, id, actor, kind, in.Product, in.Revision, in.Variant, unit, quantity, in.RequestedUnit, original))
			} else {
				item, err = scanSelection(tx.QueryRow(ctx, `UPDATE commerce_selections SET variant_id=$1,product_version=$2,unit=$3,quantity=$4::text::numeric,requested_unit=$10,requested_quantity=$11,version=version+1,updated_at=now()
 WHERE account_id=$5 AND kind=$6 AND id=$7 AND version=$8 AND product_id=$9 RETURNING `+selectionFields, in.Variant, in.Revision, unit, quantity, actor, kind, id, in.Version, in.Product, in.RequestedUnit, original))
			}
			return domainkit.Change{Status: status, Body: item, Audit: &audit.Event{Action: "marketplace.selection.saved", TargetType: "commerce_selection", TargetID: id}}, err
		})
	}
}
