package customer

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func validOrderGroup(c commerceCheckout, t checkoutTerms, g domainkit.OrderGroup) bool {
	if t.Acceptance == nil || *t.Acceptance != g.Acceptance || t.Digest != g.Terms || c.Quote == nil || c.Quote.Digest != t.QuoteDigest || len(t.Lines) != len(c.Quote.Lines) || len(g.Orders) == 0 {
		return false
	}
	expected := map[ids.ID]int{}
	for i, l := range t.Lines {
		expected[l.Variant] = i
	}
	windows := map[ids.ID]domainkit.PickupGroup{}
	for _, p := range t.Pickup.Groups {
		if p.Selected == nil {
			return false
		}
		windows[*p.Selected] = p
	}
	seen := map[ids.ID]bool{}
	region := ""
	if t.Pickup.Addresses != nil {
		region = t.Pickup.Addresses.Region
	}
	for _, order := range g.Orders {
		if order.DeliveryRegion != region {
			return false
		}
		if order.ID.ValidateV7() != nil || seen[order.ID] || order.Version < 1 || len(order.Lines) == 0 || len(order.Pickup) == 0 || !order.Expires.Equal(t.Expires) {
			return false
		}
		seen[order.ID] = true
		switch order.State {
		case "AWAITING_SELLER", "AWAITING_PAYMENT", "PAYMENT_PENDING", "PAID", "PARTIAL", "EXCEPTION", "COLLECTED", "CANCELLED", "EXPIRED":
		default:
			return false
		}
		variants := map[ids.ID]bool{}
		for _, l := range order.Lines {
			i, ok := expected[l.Product.Variant]
			if !ok || l.ID.ValidateV7() != nil || seen[l.ID] || !reflect.DeepEqual(l.Product, c.Quote.Lines[i]) || l.Fee != t.Lines[i].Fee || l.Tax != t.Lines[i].Tax {
				return false
			}
			seen[l.ID] = true
			variants[l.Product.Variant] = true
			delete(expected, l.Product.Variant)
		}
		for _, p := range order.Pickup {
			if p.Selected == nil || !reflect.DeepEqual(windows[*p.Selected], p) {
				return false
			}
			for _, item := range p.Items {
				if !variants[item.Variant] {
					return false
				}
			}
			delete(windows, *p.Selected)
		}
	}
	return len(expected) == 0 && len(windows) == 0
}

func (s *svc) checkoutOrders(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Acceptance ids.ID `json:"acceptance_id"`
		Digest     string `json:"digest"`
	}
	var result struct{ Data domainkit.OrderGroup }
	load := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		buyer := domainkit.ActorID(ctx)
		var t checkoutTerms
		var accepted ids.ID
		e = s.rt.Pool.QueryRow(ctx, `SELECT id,snapshot FROM commerce_acceptances WHERE checkout_id=$1 AND buyer_id=$2`, id, buyer).Scan(&accepted, &t)
		if errors.Is(e, pgx.ErrNoRows) {
			return apperrors.NotFound("TERMS_NOT_FOUND", "Review and accept the current terms.")
		}
		if e != nil {
			return e
		}
		t.Acceptance = &accepted
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Seller orders unavailable.")
		}
		if c.Quote == nil {
			return checkoutChanged()
		}
		read := func() error {
			query := url.Values{"buyer_ref": {buyer.String()}, "checkout_ref": {id.String()}, "quote_digest": {c.Quote.Digest}}
			return s.sourceRead(ctx, httpx.Request{Method: "GET", Path: commitmentPath + c.Quote.ID.String() + "/orders", Query: query}, &result, "orders", "returns", "product_warranties")
		}
		if r.Method == "POST" {
			if input.Acceptance != accepted || input.Digest != t.Digest {
				return checkoutChanged()
			}
			current, err := s.currentTerms(ctx, c)
			if err != nil {
				return err
			}
			if current.Digest != t.Digest {
				return checkoutChanged()
			}
			req := domainkit.SellerOrderRequest{Addresses: t.Pickup.Addresses, Labour: t.Labour, CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: buyer, Quote: c.Quote.ID, Digest: c.Quote.Digest, Checkout: id}, Acceptance: accepted, Terms: t.Digest, Expires: t.Expires, Policy: t.Policy.ID, Version: t.Policy.Version, Lines: t.Lines}
			e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: commitmentPath + "orders", Body: req, IdempotencyKey: "orders-" + accepted.String()}, &result)
			if e != nil {
				var remote *httpx.RemoteError
				if errors.As(e, &remote) && remote.Status < 500 {
					return httpx.ToAppError(e)
				}
				if read() != nil {
					return httpx.ToAppError(e)
				}
			}
		} else if e = read(); e != nil {
			return httpx.ToAppError(e)
		}
		if !validOrderGroup(c, t, result.Data) {
			return apperrors.Unavailable("Seller orders do not match the reviewed checkout.")
		}
		return nil
	}
	if r.Method == "GET" {
		if err = load(r.Context()); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		rows, e := s.rt.Pool.Query(r.Context(), "SELECT shipment_id FROM commerce_goods_releases WHERE checkout_id=$1 AND journal_ref IS NOT NULL", id)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		paid, e := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		released := map[ids.ID]bool{}
		for _, v := range paid {
			released[v] = true
		}
		for i, o := range result.Data.Orders {
			for j, ship := range o.Shipments {
				result.Data.Orders[i].Shipments[j].Released = released[ship.ID]
			}
		}
		domainkit.Data(w, http.StatusOK, result.Data)
		return
	}
	s.rt.CommandWithPre(w, r, "commerce.orders", &input, load, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: result.Data, Audit: &audit.Event{Action: "commerce.orders.requested", TargetType: "commerce_checkout", TargetID: id}}, nil
	})
}
