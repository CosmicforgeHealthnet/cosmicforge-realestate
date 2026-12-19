package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func quoteProduct(ctx context.Context, tx pgx.Tx, line domainkit.CommerceLine, hold *ids.ID) (domainkit.QuotedLine, error) {
	return priceProduct(ctx, tx, line, hold, pricingContext{})
}

func priceProduct(ctx context.Context, tx pgx.Tx, line domainkit.CommerceLine, hold *ids.ID, scope pricingContext) (domainkit.QuotedLine, error) {
	out := domainkit.QuotedLine{CommerceLine: line}
	rows, err := tx.Query(ctx, publicProductsSQL, line.Product, nil, "", "", "", "", "", false, nil, 1)
	if err != nil {
		return out, err
	}
	p, err := pgx.CollectOneRow(rows, pgx.RowTo[domainkit.PublicProduct])
	changed := apperrors.Conflict("PRODUCT_CHANGED", "Refresh the product and check its version, unit and availability.")
	if errors.Is(err, pgx.ErrNoRows) {
		return out, changed
	}
	if err != nil {
		return out, err
	}
	index := slices.IndexFunc(p.Variants, func(v domainkit.PublicVariant) bool { return v.ID == line.Variant })
	model, ceiling, e := bindScheduledPrice(ctx, tx, scope, line)
	if e != nil {
		return out, e
	}
	if index < 0 || p.Version != line.Revision || p.Unit != line.Unit || p.Currency != "NGN" || (!slices.Contains(p.Modes, "READY_STOCK") && (model != "PREORDER" || !slices.Contains(p.Modes, "PREORDER"))) {
		return out, changed
	}
	if line.RequestedUnit != "" || line.RequestedQuantity != "" {
		conversion, ok := domainkit.ConvertStock(line.RequestedQuantity, line.RequestedUnit, p.Unit, p.PackQuantity)
		if !ok || conversion.Result != line.Quantity {
			return out, changed
		}
		out.Conversion = &conversion
	} else if p.PackQuantity != "" {
		conversion, ok := domainkit.ConvertStock(line.Quantity, p.Unit, p.Unit, p.PackQuantity)
		if !ok {
			return out, changed
		}
		out.Conversion = &conversion
	}
	v := p.Variants[index]
	out.Options, out.Supply, out.Characteristics = v.Options, p.Supply, v.Characteristics
	var available bool
	err = tx.QueryRow(ctx, `SELECT coalesce(sum(l.on_hand-h.held),0)>=$2::text::numeric FROM vendor_stock_lots l
 CROSS JOIN LATERAL (SELECT coalesce(sum(qty),0) held FROM vendor_stock_reservations
 WHERE lot_id=l.id AND ($4::uuid IS NULL OR commerce_hold IS DISTINCT FROM $4) AND state='HELD' AND expires_at>now()) h
 WHERE l.sku_id=$1 AND l.owner_ref='VENDOR' AND l.unit=$3 AND (l.expires_at IS NULL OR l.expires_at>now())`, v.ID, line.Quantity, line.Unit, hold).Scan(&available)
	if err != nil {
		return out, err
	}
	if !available {
		return out, apperrors.Conflict("INSUFFICIENT_STOCK", "Requested stock is no longer available.")
	}
	book := priceBook{Unit: p.Unit, Product: p.ID}
	var scoped bool
	err = tx.QueryRow(ctx, `SELECT id,mode,tiers,coalesce(trim_scale(minimum_qty)::text,''),starts_at,ends_at,wholesale,
 EXISTS(SELECT FROM vendor_price_audiences a WHERE a.price_book_id=b.id) FROM vendor_price_books b WHERE sku_id=$1 AND product_id=$2 AND product_version=$3 ORDER BY version DESC LIMIT 1`, v.ID, p.ID, p.Version).Scan(&book.ID, &book.Mode, &book.Tiers, &book.Minimum, &book.Starts, &book.Ends, &book.Wholesale, &scoped)
	if errors.Is(err, pgx.ErrNoRows) {
		book.Mode = "ALL_UNITS"
		book.Tiers = []volumeTier{{Price: v.Price}}
		out.Pricing = "RETAIL"
	} else if err != nil {
		return out, err
	} else {
		if e := book.active(time.Now()); e != nil {
			return out, e
		}
		if book.Ends != nil && book.Ends.Before(scope.Through) {
			return out, quoteExpired()
		}
		if book.Wholesale {
			if scope.BusinessBook != nil {
				// A company can buy from the current public book only. Its account is
				// never evaluated as a Marketplace customer or private tier member.
				if scoped || *scope.BusinessBook != book.ID || scope.Buyer != nil || scope.Checkout != nil {
					return out, wholesaleUnavailable()
				}
			} else if scope.Buyer == nil || scope.Checkout == nil {
				return out, wholesaleUnavailable()
			}
			if e := requireWholesale(ctx, tx, p.ID, p.Version); e != nil {
				return out, e
			}
			out.Wholesale = true
		}
		if scoped {
			audience, e := book.selectTiers(ctx, tx, scope)
			if e != nil {
				return out, e
			}
			out.PriceScope = audience
		}
		out.Book = &book.ID
		out.Pricing = book.Mode
	}
	out.AllowWarrantyHandover = p.AllowWarrantyHandover
	out.AllowWarrantyTransfer = p.AllowWarrantyTransfer
	out.ReturnDays, out.WarrantyDays, out.Issuer = p.ReturnDays, p.WarrantyDays, p.Issuer
	out.Title, out.Label, out.Delivery, out.Returns, out.Warranty = p.Title, v.Label, p.Delivery, p.Returns, p.Warranty
	out.Amount, err = book.subtotal(line.Quantity)
	if err == nil && ceiling > 0 && out.Amount > ceiling {
		return out, changed
	}
	return out, err
}

func (s *svc) commerceQuote(w http.ResponseWriter, r *http.Request) {
	var in domainkit.QuoteRequest
	s.rt.Command(w, r, "vendor.commerce.quote", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !signedBuyer(ctx, in.Buyer) || in.Checkout.ValidateV7() != nil || len(in.Lines) == 0 || len(in.Lines) > 50 || in.Currency != "NGN" || in.Delivery != "UNSELECTED" {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a buyer, checkout and up to 50 NGN product lines for a subtotal.")
		}
		quote := domainkit.CommerceQuote{ID: ids.New(), Checkout: in.Checkout, Kind: "PRODUCT_SUBTOTAL", Currency: in.Currency, Expires: s.rt.Now().UTC().Truncate(time.Microsecond).Add(15 * time.Minute)}
		seen := map[ids.ID]bool{}
		applied := 0
		for _, line := range in.Lines {
			if line.Product.ValidateV7() != nil || line.Variant.ValidateV7() != nil || seen[line.Variant] || !validStockQuantity(line.Quantity, line.Unit) {
				return domainkit.Change{}, apperrors.InvalidRequest("Choose distinct variants and valid quantities.")
			}
			seen[line.Variant] = true
			item, err := priceProduct(ctx, tx, line, nil, pricingContext{Buyer: &in.Buyer, Checkout: &in.Checkout, Through: quote.Expires})
			if err != nil {
				return domainkit.Change{}, err
			}
			if code, ok := in.Coupons[line.Variant.String()]; ok {
				if err = discountLine(ctx, tx, &item, in.Buyer, code, nil, quote.Expires, nil, quote.ID); err != nil {
					return domainkit.Change{}, err
				}
				applied++
			}
			if len(quote.Lines) > 0 && quote.Lines[0].Wholesale != item.Wholesale {
				return domainkit.Change{}, wholesaleUnavailable()
			}
			if item.Amount > math.MaxInt64-quote.Amount {
				return domainkit.Change{}, apperrors.InvalidRequest("Subtotal exceeds the supported range.")
			}
			quote.Lines = append(quote.Lines, item)
			quote.Amount += item.Amount
		}
		if applied != len(in.Coupons) {
			return domainkit.Change{}, promoChanged()
		}
		scopes, err := saleScopes(ctx, tx, quote.Lines, false)
		if err != nil {
			return domainkit.Change{}, err
		}
		quote.Categories = quoteCategories(quote, scopes)
		payload, err := json.Marshal(quote)
		if err != nil {
			return domainkit.Change{}, err
		}
		quote.Digest = security.SHA256Hex(payload)
		tag, err := tx.Exec(ctx, `INSERT INTO vendor_commerce_quotes(id,buyer_ref,checkout_ref,digest,snapshot,expires_at) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(checkout_ref) DO NOTHING`, quote.ID, in.Buyer, in.Checkout, quote.Digest, quote, quote.Expires)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.Conflict("ALREADY_QUOTED", "This checkout already has a quote.")
		}
		// Bind each quoted code inside the transaction that locked it. Only
		// opaque ids survive checkout. Retiring one code cannot revoke its siblings.
		for _, line := range quote.Lines {
			if line.Promotion == nil {
				continue
			}
			tag, err := tx.Exec(ctx, `INSERT INTO vendor_quote_coupons(quote_id,promotion_id,coupon_id)
            SELECT $1,promotion_id,id FROM vendor_coupon_codes WHERE promotion_id=$2 AND code_digest=$3 AND retired_at IS NULL`,
				quote.ID, line.Promotion, promoKey(in.Coupons[line.Variant.String()]))
			if err != nil {
				return domainkit.Change{}, err
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, promoChanged()
			}
		}
		return domainkit.Change{Body: quote, Audit: &audit.Event{Action: "vendor.commerce.quoted", TargetType: "commerce_quote", TargetID: quote.ID}}, nil
	})
}
