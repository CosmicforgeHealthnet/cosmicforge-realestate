package customer

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

type commerceRule struct {
	Categories []domainkit.CategoryRate `json:"category_rates,omitempty"`
	Component  string                   `json:"component"`
	Bearer     string                   `json:"bearer"`
	Base       string                   `json:"base"`
	Rate       money.Rate               `json:"rate"`
}
type goodsPolicy struct {
	ID           ids.ID         `json:"policy_id"`
	Version      string         `json:"version"`
	Key          string         `json:"policy_key"`
	Currency     string         `json:"currency"`
	Jurisdiction string         `json:"jurisdiction"`
	Contract     string         `json:"contract_type"`
	Product      string         `json:"product"`
	Active       bool           `json:"active"`
	From         time.Time      `json:"effective_from"`
	Until        *time.Time     `json:"effective_until,omitempty"`
	Schedules    []string       `json:"schedules"`
	Fees         []commerceRule `json:"component_fees"`
	Taxes        []commerceRule `json:"component_taxes"`
	Custody      bool           `json:"requires_custody"`
}
type lineTotal = domainkit.CommerceAmount
type checkoutTerms struct {
	Labour      *domainkit.MixedCharge `json:"labour,omitempty"`
	Checkout    ids.ID                 `json:"checkout_id"`
	Version     int64                  `json:"version"`
	QuoteDigest string                 `json:"quote_digest"`
	Pickup      domainkit.PickupPlan   `json:"pickup"`
	Policy      goodsPolicy            `json:"policy"`
	Lines       []lineTotal            `json:"lines"`
	Amount      int64                  `json:"amount_minor"`
	Expires     time.Time              `json:"expires_at"`
	Digest      string                 `json:"digest"`
	Acceptance  *ids.ID                `json:"acceptance_id,omitempty"`
}

func matchesPickup(c commerceCheckout, plan domainkit.PickupPlan) bool {
	if !plan.Addresses.Valid() || c.Hold == nil || c.Quote == nil || plan.Hold != *c.Hold || !plan.Expires.Equal(c.Quote.Expires) || len(plan.Groups) == 0 {
		return false
	}
	remaining := map[ids.ID]*big.Rat{}
	units := map[ids.ID]string{}
	for _, line := range c.Quote.Lines {
		qty, ok := new(big.Rat).SetString(line.Quantity)
		if !ok || qty.Sign() <= 0 {
			return false
		}
		remaining[line.Variant] = qty
		units[line.Variant] = line.Unit
	}
	seen := map[ids.ID]bool{}
	for _, g := range plan.Groups {
		if g.Selected == nil || g.Selected.ValidateV7() != nil || seen[*g.Selected] || len(g.Options) != 1 || g.Options[0].ID != *g.Selected || g.Options[0].Point == "" || g.Options[0].Start.Before(plan.Expires) || !g.Options[0].End.After(g.Options[0].Start) || len(g.Items) == 0 {
			return false
		}
		seen[*g.Selected] = true
		for _, item := range g.Items {
			qty, ok := new(big.Rat).SetString(item.Quantity)
			left := remaining[item.Variant]
			if !ok || qty.Sign() <= 0 || left == nil || units[item.Variant] != item.Unit || left.Cmp(qty) < 0 {
				return false
			}
			left.Sub(left, qty)
		}
	}
	for _, qty := range remaining {
		if qty.Sign() != 0 {
			return false
		}
	}
	return true
}

func (s *svc) currentTerms(ctx context.Context, c commerceCheckout) (checkoutTerms, error) {
	var t checkoutTerms
	if c.State != "HELD" || c.Pending != "" || c.Quote == nil || c.Hold == nil || !c.Quote.Expires.After(s.rt.Now()) || c.Quote.Currency != "NGN" {
		return t, checkoutChanged()
	}
	unavailable := apperrors.Unavailable("Approved fee and tax terms are unavailable. No payment has been taken.")
	if s.deps.Payment == nil || s.deps.Artisans == nil {
		return t, unavailable
	}
	buyer := domainkit.ActorID(ctx)
	var response struct{ Data domainkit.PickupPlan }
	query := url.Values{"buyer_ref": {buyer.String()}, "checkout_ref": {c.ID.String()}, "quote_digest": {c.Quote.Digest}}
	err := s.deps.Artisans.Do(ctx, httpx.Request{Method: "GET", Path: commitmentPath + c.Quote.ID.String() + "/pickup", Query: query}, &response)
	if err != nil {
		return t, httpx.ToAppError(err)
	}
	if !matchesPickup(c, response.Data) {
		return t, apperrors.Conflict("COLLECTION_REQUIRED", "Review and reserve collection times for all products.")
	}
	t = checkoutTerms{Checkout: c.ID, Version: c.Version, QuoteDigest: c.Quote.Digest, Pickup: response.Data, Expires: c.Quote.Expires.UTC()}
	family, contract, product, components := "VENDOR_GOODS", "READY_STOCK", "GOODS", 1
	if len(c.Quote.Lines) == 0 {
		return t, checkoutChanged()
	}
	for _, line := range c.Quote.Lines {
		if line.Wholesale != c.Quote.Lines[0].Wholesale || line.Wholesale && (line.Book == nil || line.Book.ValidateV7() != nil || c.Quote.Visit != nil) {
			return t, checkoutChanged()
		}
	}
	if c.Quote.Lines[0].Wholesale {
		family, contract = "VENDOR_WHOLESALE", "WHOLESALE"
	}
	if c.Quote.Visit != nil {
		family, contract, product, components = "MIXED_GOODS_SERVICES", "SUPPLY_AND_INSTALL", "PACKAGE", 2
		if c.Quote.Kind == "SUPPLY_AND_MAINTAIN" && c.Quote.Visit.Dependency == "COLLECT_BEFORE_MAINTENANCE" {
			contract = c.Quote.Kind
		}
		if c.Quote.Kind != contract {
			return t, checkoutChanged()
		}
		for _, g := range t.Pickup.Groups {
			if g.Options[0].End.After(c.Quote.Visit.Terms.Slot.Start) {
				return t, checkoutChanged()
			}
		}
	}
	err = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/financial-policies/resolve", Body: map[string]any{"policy_key": family, "currency": "NGN", "jurisdiction": "NG", "contract_type": contract, "product": product, "effective_at": s.rt.Now().UTC()}}, &t.Policy)
	p := t.Policy
	now := s.rt.Now()
	if err != nil || p.ID.ValidateV7() != nil || !p.Active || p.Key != family || p.Currency != "NGN" || p.Jurisdiction != "NG" || p.Contract != contract || p.Product != product || p.Version == "" || !slices.Contains(p.Schedules, "ONE_TIME") || p.From.IsZero() || p.From.After(now) || len(p.Taxes) != components || len(p.Fees) > components {
		return t, unavailable
	}
	if p.Until != nil && p.Until.Before(t.Expires) {
		t.Expires = p.Until.UTC()
	}
	if !t.Expires.After(now) {
		return t, checkoutChanged()
	}
	for _, fee := range p.Fees {
		if fee.Component != "GOODS" && (components == 1 || fee.Component != "LABOUR") {
			return t, unavailable
		}
	}
	var subtotal int64
	for _, line := range c.Quote.Lines {
		x := lineTotal{Variant: line.Variant, Goods: line.Amount}
		x.Tax, x.Fee, err = categoryCosts(p, "GOODS", c.Quote.Categories[line.Variant.String()], line.Amount)
		if err != nil || line.Amount <= 0 || line.Amount > math.MaxInt64-t.Amount-x.Tax {
			return t, unavailable
		}
		subtotal += line.Amount
		t.Amount += line.Amount + x.Tax
		t.Lines = append(t.Lines, x)
	}
	if subtotal != c.Quote.Amount || t.Amount <= 0 {
		return t, checkoutChanged()
	}
	if v := c.Quote.Visit; v != nil {
		work := &domainkit.MixedCharge{Booking: v.Booking, Amount: v.Terms.Service.Rate}
		work.Tax, work.Fee, err = categoryCosts(p, "LABOUR", c.Quote.Categories["labour-"+work.Booking.String()], work.Amount)
		if err != nil || work.Amount <= 0 || work.Amount > math.MaxInt64-t.Amount-work.Tax {
			return t, unavailable
		}
		t.Labour = work
		t.Amount += work.Amount + work.Tax
	}
	raw, err := json.Marshal(t)
	if err != nil {
		return t, err
	}
	t.Digest = security.SHA256Hex(raw)
	return t, nil
}

func (s *svc) reviewTerms(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct {
		Digest   string `json:"digest"`
		Version  int64  `json:"version"`
		Self     bool   `json:"collect_in_person"`
		Delivery bool   `json:"accept_delivery,omitempty"`
	}
	var terms checkoutTerms
	load := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		terms, e = s.currentTerms(ctx, c)
		if e != nil {
			return e
		}
		var acceptance ids.ID
		var digest string
		e = s.rt.Pool.QueryRow(ctx, `SELECT id,digest FROM commerce_acceptances WHERE checkout_id=$1 AND buyer_id=$2`, id, domainkit.ActorID(ctx)).Scan(&acceptance, &digest)
		if e == nil {
			if terms.Digest != digest {
				return apperrors.Conflict("TERMS_CHANGED", "Release this hold and request a new quote to review the updated terms.")
			}
			terms.Acceptance = &acceptance
		} else if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if r.Method == "POST" && (in.Self == in.Delivery || in.Delivery != (terms.Pickup.Addresses != nil) || in.Digest != terms.Digest || in.Version != terms.Version) {
			return checkoutChanged()
		}
		return nil
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "GET" {
		if err = load(r.Context()); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		domainkit.Data(w, http.StatusOK, terms)
		return
	}
	s.rt.CommandWithPre(w, r, "commerce.accept_terms", &in, load, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		var current ids.ID
		err := tx.QueryRow(ctx, `SELECT id FROM commerce_checkouts WHERE id=$1 AND account_id=$2 AND version=$3 AND state='HELD' AND pending_action IS NULL AND hold_ref=$4 AND clock_timestamp()<$5 FOR UPDATE`, id, actor, terms.Version, terms.Pickup.Hold, terms.Expires).Scan(&current)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, checkoutChanged()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		var accepted ids.ID
		err = tx.QueryRow(ctx, `INSERT INTO commerce_acceptances(checkout_id,id,buyer_id,digest,snapshot) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(checkout_id) DO NOTHING RETURNING id`, id, ids.New(), actor, terms.Digest, terms).Scan(&accepted)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT id FROM commerce_acceptances WHERE checkout_id=$1 AND buyer_id=$2 AND digest=$3`, id, actor, terms.Digest).Scan(&accepted)
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, checkoutChanged()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			terms.Acceptance = &accepted
			return domainkit.Change{Body: terms}, nil
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		terms.Acceptance = &accepted
		return domainkit.Change{Body: terms, Audit: &audit.Event{Action: "commerce.terms.accepted", TargetType: "commerce_checkout", TargetID: id}}, nil
	})
}
