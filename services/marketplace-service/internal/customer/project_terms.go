package customer

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/market"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// ProjectTerms says what a payment of a building project costs. The bill caps
// the gross amount, so the tax is found inside it. Payment checks it all again.
func (s *svc) ProjectTerms(ctx context.Context, buyer ids.ID, bill domainkit.ProjectPayable, gross int64) (market.ProjectTerms, error) {
	var t market.ProjectTerms
	changed := apperrors.Unavailable("Payment could not confirm the terms of this payment. Try again later.")
	if s.deps.Payment == nil || s.deps.LegalEntity == "" {
		return t, changed
	}
	var wallet struct {
		ID       ids.ID `json:"wallet_id"`
		Domain   string `json:"domain"`
		Currency string `json:"currency"`
		State    string `json:"state"`
		Entity   string `json:"legal_entity"`
	}
	if err := s.payment(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/wallets/ensure", IdempotencyKey: "customer-" + buyer.String(), Body: map[string]any{
		"domain": "marketplace", "account_id": buyer, "role": "CUSTOMER", "party_kind": "PERSON", "currency": "NGN", "legal_entity": s.deps.LegalEntity, "registration_ref": "marketplace-account:" + buyer.String(),
	}}, &wallet); err != nil {
		return t, httpx.ToAppError(err)
	}
	if wallet.ID.ValidateV7() != nil || wallet.Domain != "marketplace" || wallet.Currency != "NGN" || wallet.State != "ACTIVE" || wallet.Entity != s.deps.LegalEntity {
		return t, changed
	}
	key, contract, product, component, category := "VENDOR_GOODS", "READY_STOCK", "GOODS", "GOODS", bill.Category
	if bill.Kind == domainkit.ProjectTrade {
		// The published trade policy has one rate for every kind of stage.
		key, contract, product, component, category = "ARTISAN_TRADE", domainkit.TradeMilestone, "SERVICE", "MILESTONE", ""
	}
	now := s.rt.Now().UTC()
	var p goodsPolicy
	if err := s.payment(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/financial-policies/resolve", Body: map[string]any{"policy_key": key, "currency": "NGN", "jurisdiction": "NG", "contract_type": contract, "product": product, "effective_at": now}}, &p); err != nil {
		return t, httpx.ToAppError(err)
	}
	if p.ID.ValidateV7() != nil || !p.Active || p.Key != key || p.Currency != "NGN" || p.Jurisdiction != "NG" || p.Contract != contract || p.Product != product || p.Version == "" || !slices.Contains(p.Schedules, "ONE_TIME") || p.From.IsZero() || p.From.After(now) || p.Until != nil && !p.Until.After(now) {
		return t, changed
	}
	t = market.ProjectTerms{Wallet: wallet.ID, Policy: p.ID, Version: p.Version, Custody: p.Custody, Until: now.Add(24 * time.Hour)}
	if p.Until != nil && p.Until.Before(t.Until) {
		t.Until = p.Until.UTC()
	}
	var err error
	t.Amount, t.Tax, t.Fee, err = within(gross, func(net int64) (int64, int64, error) { return categoryCosts(p, component, category, net) })
	return t, err
}

// within finds the largest net amount that fits into gross with its tax. The
// result can be one kobo below gross, where rounding allows no exact amount.
func within(gross int64, cost func(int64) (tax, fee int64, err error)) (total, tax, fee int64, err error) {
	low, high := int64(1), gross
	for low <= high {
		net := low + (high-low)/2
		x, f, err := cost(net)
		if err != nil {
			return 0, 0, 0, err
		}
		if net > gross-x {
			high = net - 1
			continue
		}
		total, tax, fee, low = net+x, x, f, net+1
	}
	if total == 0 {
		return 0, 0, 0, apperrors.InvalidRequest("This amount is too small to be paid.")
	}
	return total, tax, fee, nil
}
