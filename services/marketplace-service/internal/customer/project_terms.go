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
	wallet, err := s.purse(ctx, buyer, "NGN")
	if err != nil {
		return t, err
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

type purse struct {
	ID       ids.ID `json:"wallet_id"`
	Identity ids.ID `json:"identity_id"`
	Domain   string `json:"domain"`
	Currency string `json:"currency"`
	State    string `json:"state"`
	Entity   string `json:"legal_entity"`
}

// purse makes or finds the customer's own wallet.
func (s *svc) purse(ctx context.Context, buyer ids.ID, currency string) (purse, error) {
	var w purse
	changed := apperrors.Unavailable("Payment could not confirm the terms of this payment. Try again later.")
	if s.deps.Payment == nil || s.deps.LegalEntity == "" {
		return w, changed
	}
	if err := s.payment(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/wallets/ensure", IdempotencyKey: "customer-" + buyer.String(), Body: map[string]any{
		"domain": "marketplace", "account_id": buyer, "role": "CUSTOMER", "party_kind": "PERSON", "currency": currency, "legal_entity": s.deps.LegalEntity, "registration_ref": "marketplace-account:" + buyer.String(),
	}}, &w); err != nil {
		return w, httpx.ToAppError(err)
	}
	if w.ID.ValidateV7() != nil || w.Identity.ValidateV7() != nil || w.Domain != "marketplace" || w.Currency != currency || w.State != "ACTIVE" || w.Entity != s.deps.LegalEntity {
		return w, changed
	}
	return w, nil
}

// Purse is the customer's wallet and how Payment names its holder.
func (s *svc) Purse(ctx context.Context, buyer ids.ID, currency string) (market.Purse, error) {
	w, err := s.purse(ctx, buyer, currency)
	if err != nil {
		return market.Purse{}, err
	}
	var profile struct {
		Party  string `json:"canonical_party_ref"`
		Wallet purse  `json:"wallet"`
	}
	if err = s.payment(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/wallets/" + w.ID.String() + "/profile"}, &profile); err != nil {
		return market.Purse{}, httpx.ToAppError(err)
	}
	if profile.Party == "" || profile.Wallet.ID != w.ID {
		return market.Purse{}, apperrors.Unavailable("Payment could not confirm your wallet. Try again later.")
	}
	return market.Purse{Wallet: w.ID, Identity: w.Identity, Party: profile.Party, Entity: w.Entity}, nil
}

// KeepDeposit says at Payment that a deposit stays the customer's until it
// is returned or a claim on it is decided.
func (s *svc) KeepDeposit(ctx context.Context, p market.Purse, d market.Deposit) error {
	return s.payment(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/beneficiary-authorities", IdempotencyKey: "deposit-" + d.ID.String(), Body: map[string]any{
		"authority_id": d.ID, "wallet_id": p.Wallet, "domain": "marketplace", "role": "CUSTOMER", "business_ref": d.Business, "legal_party_ref": p.Party, "currency": d.Currency, "legal_entity": p.Entity,
		"components": []string{"DEPOSIT"}, "evidence_ref": d.Evidence, "max_minor": d.Amount, "expires_at": d.Until,
	}}, nil)
}
