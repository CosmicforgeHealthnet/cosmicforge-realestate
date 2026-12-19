package customer

import (
	"context"
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"net/http"
	"net/url"
	"time"
)

const mixedBase = "/internal/v1/vendor-artisan/combined/"

func (s *svc) mixedRead(detail bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.deps.Artisans == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Package details are unavailable."))
			return
		}
		q := url.Values{}
		path := "packages"
		if detail {
			id, e := pathID(r)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			path = "transactions/" + id.String()
		} else if cursor := r.URL.Query().Get("before"); cursor != "" {
			q.Set("before", cursor)
		}
		var result struct{ Data json.RawMessage }
		if e := s.sourceRead(r.Context(), httpx.Request{Method: "GET", Path: mixedBase + path, Query: q}, &result, "products", "stock", "services", "slots", "packages", "bookings", "orders"); e != nil {
			domainkit.Fail(w, r, httpx.ToAppError(e))
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, 200, result.Data)
	}
}

func (s *svc) mixedQuote(w http.ResponseWriter, r *http.Request) {
	var in domainkit.MixedSelection
	var c commerceCheckout
	pre := func(ctx context.Context) error {
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Package quotes are unavailable.")
		}
		c = commerceCheckout{ID: ids.New(), Version: 1, State: "QUOTED"}
		var result struct{ Data domainkit.CommerceQuote }
		body := domainkit.MixedQuoteRequest{MixedSelection: in, Checkout: c.ID, Buyer: domainkit.ActorID(ctx)}
		if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: mixedBase + "checkout", Body: body, IdempotencyKey: "combined-" + c.ID.String()}, &result); e != nil {
			return httpx.ToAppError(e)
		}
		q := result.Data
		v := q.Visit
		validPurpose := v != nil && (q.Kind == "SUPPLY_AND_INSTALL" && v.Dependency == "COLLECT_BEFORE_INSTALL" || q.Kind == "SUPPLY_AND_MAINTAIN" && v.Dependency == "COLLECT_BEFORE_MAINTENANCE")
		if q.ID.ValidateV7() != nil || q.Checkout != c.ID || !validPurpose || v.Package != in.Package || v.Version != in.Version || v.Terms.Slot.ID != in.Slot || v.Terms.Property != in.Property || v.Booking.ValidateV7() != nil || v.Terms.Service.Rate <= 0 || v.Terms.Service.Currency != "NGN" || len(q.Lines) != 1 || q.Amount <= 0 || q.Amount != q.Lines[0].Amount || q.Currency != "NGN" || !q.Expires.After(s.rt.Now()) || q.Expires.After(s.rt.Now().Add(10*time.Minute)) {
			return checkoutChanged()
		}
		q.Digest = ""
		raw, e := json.Marshal(q)
		if e != nil || security.SHA256Hex(raw) != result.Data.Digest {
			return checkoutChanged()
		}
		c.Lines = []domainkit.CommerceLine{q.Lines[0].CommerceLine}
		c.Quote = &result.Data
		return nil
	}
	s.rt.CommandWithPre(w, r, "combined.quote", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		_, e := tx.Exec(ctx, "INSERT INTO commerce_checkouts(id,account_id,lines,state,quote) VALUES($1,$2,$3,'QUOTED',$4)", c.ID, domainkit.ActorID(ctx), c.Lines, c.Quote)
		return domainkit.Change{Status: 201, Body: c, Audit: &audit.Event{Action: "combined.quote", TargetType: "commerce_checkout", TargetID: c.ID}}, e
	})
}

// Use the same durable buyer commands and recovery processing for package
// and standalone checkouts. Query scope is validated before dispatch.
func (s *svc) mixedAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := ids.ParseV7(r.URL.Query().Get("checkout_id"))
		if e != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a package checkout."))
			return
		}
		c, e := s.buyerCheckout(r.Context(), id)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if c.Quote == nil || c.Quote.Visit == nil {
			domainkit.Fail(w, r, checkoutChanged())
			return
		}
		// Include the checkout in the command fingerprint. Generic command
		// hashing intentionally ignores query parameters.
		r = r.Clone(r.Context())
		r.URL.Path += "/" + id.String()
		chi.RouteContext(r.Context()).URLParams.Add("id", id.String())
		if action == "confirm" {
			s.reviewTerms(w, r)
			return
		}
		s.changeCommerce(action)(w, r)
	}
}

func componentCosts(p goodsPolicy, kind string, amount int64) (tax, fee int64, e error) {
	return categoryCosts(p, kind, "", amount)
}
func categoryCosts(p goodsPolicy, kind, category string, amount int64) (tax, fee int64, e error) {
	var taxed, charged bool
	for _, x := range p.Taxes {
		if x.Component != kind {
			continue
		}
		if taxed || x.Bearer != "PAYER" || x.Base != "COMPONENT_GROSS" {
			return 0, 0, checkoutChanged()
		}
		taxed = true
		if !domainkit.ValidCategoryRates(p.Key, p.Contract, p.Product, kind, x.Categories) {
			return 0, 0, checkoutChanged()
		}
		rate, err := domainkit.CategoryRateFor(kind, category, x.Rate, x.Categories)
		if err != nil {
			return 0, 0, checkoutChanged()
		}
		tax, e = rate.Apply(amount)
		if e != nil || tax < 0 || tax > amount {
			return 0, 0, checkoutChanged()
		}
	}
	if !taxed {
		return 0, 0, checkoutChanged()
	}
	for _, x := range p.Fees {
		if x.Component != kind {
			continue
		}
		if charged || x.Bearer != "BENEFICIARY" || x.Base != "COMPONENT_GROSS" {
			return 0, 0, checkoutChanged()
		}
		charged = true
		if !domainkit.ValidCategoryRates(p.Key, p.Contract, p.Product, kind, x.Categories) {
			return 0, 0, checkoutChanged()
		}
		rate, err := domainkit.CategoryRateFor(kind, category, x.Rate, x.Categories)
		if err != nil {
			return 0, 0, checkoutChanged()
		}
		fee, e = rate.Apply(amount)
		if e != nil || fee < 0 || fee >= amount {
			return 0, 0, checkoutChanged()
		}
	}
	return tax, fee, nil
}
