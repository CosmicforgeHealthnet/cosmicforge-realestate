package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Each tier covers the interval after the preceding threshold through its
// inclusive upper bound. Only the last tier may be unbounded.
type volumeTier struct {
	Through string `json:"through_qty,omitempty"`
	Price   int64  `json:"unit_price_minor"`
}

type priceBook struct {
	sellingTerms
	ID             ids.ID       `json:"id"`
	Product        ids.ID       `json:"product_id"`
	ProductVersion int64        `json:"product_version"`
	SKU            ids.ID       `json:"sku_id"`
	Version        int64        `json:"version"`
	Currency       string       `json:"currency"`
	Unit           string       `json:"unit"`
	Mode           string       `json:"mode"`
	Tiers          []volumeTier `json:"tiers"`
}

func (b priceBook) validate() error {
	if (b.Mode != "ALL_UNITS" && b.Mode != "MARGINAL") || len(b.Tiers) == 0 || len(b.Tiers) > 100 {
		return apperrors.InvalidRequest("Choose ALL_UNITS or MARGINAL with one to 100 tiers.")
	}
	if b.Wholesale && b.Minimum == "" || b.Minimum != "" && !validStockQuantity(b.Minimum, b.Unit) {
		return apperrors.InvalidRequest("Specify a minimum quantity in the SKU unit.")
	}
	if b.Starts != nil && b.Ends != nil && !b.Ends.After(*b.Starts) {
		return apperrors.InvalidRequest("The selling period must end after it starts.")
	}
	last := new(big.Rat)
	for i, tier := range b.Tiers {
		if tier.Price <= 0 {
			return apperrors.InvalidRequest("Tier prices must be positive minor-unit amounts.")
		}
		if i == len(b.Tiers)-1 && tier.Through == "" {
			continue
		}
		if !validStockQuantity(tier.Through, b.Unit) {
			return apperrors.InvalidRequest("Use positive tier thresholds in the SKU unit.")
		}
		limit, _ := new(big.Rat).SetString(tier.Through)
		if limit.Cmp(last) <= 0 {
			return apperrors.InvalidRequest("Tier thresholds must increase strictly.")
		}
		if i == len(b.Tiers)-1 && b.Minimum != "" {
			minimum, _ := new(big.Rat).SetString(b.Minimum)
			if limit.Cmp(minimum) < 0 {
				return apperrors.InvalidRequest("The final quantity must include the minimum order.")
			}
		}
		last = limit
	}
	return nil
}

func (b priceBook) subtotal(quantity string) (int64, error) {
	if err := b.validate(); err != nil {
		return 0, err
	}
	if !validStockQuantity(quantity, b.Unit) {
		return 0, apperrors.InvalidRequest("Enter a positive quantity in the SKU unit.")
	}
	qty, _ := new(big.Rat).SetString(quantity)
	if b.Minimum != "" {
		minQty, _ := new(big.Rat).SetString(b.Minimum)
		if qty.Cmp(minQty) < 0 {
			return 0, apperrors.Unprocessable("MINIMUM_ORDER", "The requested quantity is below the minimum order.")
		}
	}
	previous, total := new(big.Rat), new(big.Rat)
	for _, tier := range b.Tiers {
		end := qty
		if tier.Through != "" {
			limit, _ := new(big.Rat).SetString(tier.Through)
			if limit.Cmp(qty) < 0 {
				end = limit
			}
		}
		if b.Mode == "MARGINAL" {
			units := new(big.Rat).Sub(end, previous)
			total.Add(total, units.Mul(units, big.NewRat(tier.Price, 1)))
		}
		if end.Cmp(qty) == 0 {
			if b.Mode == "ALL_UNITS" {
				total.Mul(qty, big.NewRat(tier.Price, 1))
			}
			// Sum exact tier amounts before rounding half up once per line.
			total.Add(total, big.NewRat(1, 2))
			minor := new(big.Int).Quo(total.Num(), total.Denom())
			if !minor.IsInt64() || minor.Sign() <= 0 {
				return 0, apperrors.InvalidRequest("The subtotal is outside the supported monetary range.")
			}
			return minor.Int64(), nil
		}
		previous = end
	}
	return 0, apperrors.Unprocessable("VOLUME_LIMIT", "The requested quantity exceeds the maximum tier.")
}

// Only an explicit company pricing grant can delegate a price change.
// Lock the membership and the exact category for the duration of the write.
func checkPricingStaff(ctx context.Context, tx pgx.Tx, workspace, category ids.ID) error {
	seed, err := catalogue.Open()
	if err != nil {
		return err
	}
	node, err := taxonomyNode(seed, category.String(), vendorRole)
	if err != nil {
		return err
	}
	parts := strings.Split(node.Key, "/")
	if len(parts) != 5 {
		return staffChanged()
	}
	var ok bool
	err = tx.QueryRow(ctx, `SELECT true`+staffFrom+`
 JOIN domain_accounts a ON a.id=g.account_id AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 JOIN domain_accounts owner ON owner.id=w.created_by AND owner.status='ACTIVE' AND owner.email_verified_at IS NOT NULL
 JOIN provider_role_grants r ON r.workspace_id=w.id AND r.role='VENDOR' AND r.state='ACTIVE'
 JOIN provider_category_grants c ON c.role_id=r.id AND c.category_key=$3 AND c.state='ACTIVE'
 JOIN provider_eligibility_reviews v ON v.category_case_id=c.category_case_id AND v.state='APPROVED' AND v.expires_at>clock_timestamp()
 WHERE g.workspace_id=$1 AND g.account_id=$2 AND g.state='ACTIVE' AND w.closed_at IS NULL
 AND 'VENDOR_PRICING'=ANY(g.permissions) FOR SHARE OF g,a,w,owner,r,c,v`, workspace, domainkit.ActorID(ctx), strings.Join(parts[:3], "/")).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return missingStaff()
	}
	if err != nil {
		return err
	}
	return requireStaffStepUp(ctx, tx)
}

func (s *svc) setPrices(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct {
		sellingTerms
		SKU             ids.ID       `json:"sku_id"`
		ProductVersion  int64        `json:"product_version"`
		ExpectedVersion int64        `json:"expected_version"`
		Mode            string       `json:"mode"`
		Tiers           []volumeTier `json:"tiers"`
	}
	s.rt.Command(w, r, "vendor.prices.set", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Ends != nil && !in.Ends.After(s.rt.Now()) {
			return domainkit.Change{}, apperrors.InvalidRequest("The price book has already expired.")
		}
		book := priceBook{sellingTerms: in.sellingTerms, ID: ids.New(), Product: id, ProductVersion: in.ProductVersion, SKU: in.SKU, Mode: in.Mode, Tiers: in.Tiers}
		var workspace, category ids.ID
		var owner bool
		err := tx.QueryRow(ctx, `SELECT v.payload->>'currency',v.payload->'attributes'->>'unit_of_sale',p.workspace_id,p.category_type_id,
 m.account_id IS NOT NULL
 FROM vendor_products p JOIN vendor_product_versions v ON p.id=v.product_id AND v.version=p.version
 LEFT JOIN provider_workspace_memberships m ON m.workspace_id=p.workspace_id AND m.account_id=$3 AND m.membership='OWNER'
 WHERE p.id=$1 AND p.version=$2 AND p.state<>'ARCHIVED'
 AND (m.account_id IS NOT NULL
 OR EXISTS(SELECT FROM provider_staff g WHERE g.workspace_id=p.workspace_id AND g.account_id=$3 AND g.state='ACTIVE' AND 'VENDOR_PRICING'=ANY(g.permissions)))
			AND v.payload->'variants' @> jsonb_build_array(jsonb_build_object('id',$4::uuid)) FOR UPDATE OF p`,
			id, in.ProductVersion, domainkit.ActorID(ctx), in.SKU).Scan(&book.Currency, &book.Unit, &workspace, &category, &owner)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("SKU_NOT_FOUND", "Choose a variant on the current product version.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if !owner {
			if err := checkPricingStaff(ctx, tx, workspace, category); err != nil {
				return domainkit.Change{}, err
			}
		}
		if err := book.validate(); err != nil {
			return domainkit.Change{}, err
		}
		if book.Wholesale {
			if err := requireWholesale(ctx, tx, id, book.ProductVersion); err != nil {
				return domainkit.Change{}, err
			}
		}
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(version),0)+1 FROM vendor_price_books WHERE sku_id=$1`, in.SKU).Scan(&book.Version); err != nil {
			return domainkit.Change{}, err
		}
		if in.ExpectedVersion != book.Version-1 {
			return domainkit.Change{}, apperrors.Conflict("PRICE_BOOK_CHANGED", "Reload the current prices before saving.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO vendor_price_books(id,product_id,product_version,sku_id,version,currency,mode,tiers,minimum_qty,starts_at,ends_at,wholesale)
   VALUES($1,$2,$3,$4,$5,$6,$7,$8,nullif($9::text,'')::numeric,$10,$11,$12)`, book.ID, id, book.ProductVersion, book.SKU, book.Version, book.Currency, book.Mode, book.Tiers, book.Minimum, book.Starts, book.Ends, book.Wholesale)
		if err == nil {
			err = book.addAudiences(ctx, tx)
		}
		if err == nil {
			err = s.emit(ctx, tx, "artisan.price_book.changed.v1", "price_book", book.ID, map[string]any{"product_id": book.Product, "product_version": book.ProductVersion, "sku_id": book.SKU, "version": book.Version})
		}
		return domainkit.Change{Body: book, Status: http.StatusCreated, Audit: &audit.Event{Action: "vendor.prices.saved", TargetType: "price_book", TargetID: book.ID}}, err
	})
}

func (s *svc) listPriceBooks(w http.ResponseWriter, r *http.Request) {
	product, err := ids.ParseV7(r.URL.Query().Get("product_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a product."))
		return
	}
	ctx := r.Context()
	rows, err := s.rt.Pool.Query(ctx, `SELECT DISTINCT ON (b.sku_id) `+priceBookSelect+`
		WHERE b.product_id=$1 AND m.account_id=$2 AND m.membership='OWNER' ORDER BY b.sku_id,b.version DESC`, product, domainkit.ActorID(ctx))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (priceBook, error) {
		var book priceBook
		err := row.Scan(&book.ID, &book.Product, &book.ProductVersion, &book.SKU, &book.Version, &book.Currency, &book.Mode, &book.Tiers, &book.Unit, &book.Minimum, &book.Starts, &book.Ends, &book.Wholesale, &book.Audiences)
		return book, err
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items})
}

func (s *svc) previewPrice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PriceBook ids.ID `json:"price_book_id"`
		Qty       string `json:"qty"`
	}
	s.rt.Command(w, r, "vendor.prices.preview", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var book priceBook
		actor := domainkit.ActorID(ctx)
		err := tx.QueryRow(ctx, `SELECT b.id,b.product_id,b.product_version,b.sku_id,b.version,b.currency,b.mode,b.tiers,
			v.payload->'attributes'->>'unit_of_sale',`+readSellingTerms+` FROM vendor_price_books b
			JOIN vendor_products p ON p.id=b.product_id AND p.version=b.product_version
			JOIN vendor_product_versions v ON v.product_id=p.id AND v.version=p.version
			JOIN provider_workspace_memberships m ON p.workspace_id=m.workspace_id
			WHERE b.id=$1 AND m.account_id=$2 AND m.membership='OWNER' AND p.state<>'ARCHIVED'
			AND NOT EXISTS(SELECT 1 FROM vendor_price_books newer WHERE newer.sku_id=b.sku_id AND newer.version>b.version)`, in.PriceBook, actor).
			Scan(&book.ID, &book.Product, &book.ProductVersion, &book.SKU, &book.Version, &book.Currency, &book.Mode, &book.Tiers, &book.Unit, &book.Minimum, &book.Starts, &book.Ends, &book.Wholesale, &book.Audiences)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("PRICE_BOOK_NOT_CURRENT", "Choose a current price book.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if book.Wholesale {
			if e := requireWholesale(ctx, tx, book.Product, book.ProductVersion); e != nil {
				return domainkit.Change{}, e
			}
		}
		if err := book.active(s.rt.Now()); err != nil {
			return domainkit.Change{}, err
		}
		total, err := book.subtotal(in.Qty)
		if err != nil {
			return domainkit.Change{}, err
		}
		id, expiry := ids.New(), s.rt.Now().Add(15*time.Minute)
		if book.Ends != nil && book.Ends.Before(expiry) {
			expiry = *book.Ends
		}
		preview := map[string]any{"id": id, "price_book": book, "qty": in.Qty, "subtotal_minor": total, "expires_at": expiry, "kind": "PRODUCT_SUBTOTAL_PREVIEW"}
		_, err = tx.Exec(ctx, `INSERT INTO vendor_price_previews(id,price_book_id,created_by,snapshot,expires_at) VALUES($1,$2,$3,$4,$5)`, id, book.ID, actor, preview, expiry)
		return domainkit.Change{Status: http.StatusCreated, Body: preview}, err
	})
}

func (s *svc) getPricePreview(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var snapshot json.RawMessage
	ctx := r.Context()
	err = s.rt.Pool.QueryRow(ctx, `SELECT snapshot FROM vendor_price_previews WHERE id=$1 AND created_by=$2`, id, domainkit.ActorID(ctx)).Scan(&snapshot)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("PREVIEW_NOT_FOUND", "Price preview not found.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, snapshot)
}

const priceBookSelect = `b.id,b.product_id,b.product_version,b.sku_id,b.version,
 b.currency,b.mode,b.tiers,v.payload->'attributes'->>'unit_of_sale',` + readSellingTerms + `
		FROM vendor_price_books b JOIN vendor_products p ON p.id=b.product_id
		JOIN vendor_product_versions v ON v.product_id=b.product_id AND v.version=b.product_version
		JOIN provider_workspace_memberships m ON p.workspace_id=m.workspace_id
		`

func (s *svc) priceBookRevision(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var b priceBook
	err = s.rt.Pool.QueryRow(r.Context(), `SELECT `+priceBookSelect+` WHERE b.id=$1 AND m.account_id=$2 AND m.membership='OWNER'`, id, domainkit.ActorID(r.Context())).Scan(&b.ID, &b.Product, &b.ProductVersion, &b.SKU, &b.Version, &b.Currency, &b.Mode, &b.Tiers, &b.Unit, &b.Minimum, &b.Starts, &b.Ends, &b.Wholesale, &b.Audiences)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("PRICE_BOOK_NOT_FOUND", "Price book not found.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, b)
}
