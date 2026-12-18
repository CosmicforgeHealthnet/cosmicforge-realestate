package usecases

import (
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"github.com/jackc/pgx/v5"
)

// A preview is informational. Payment resolves the policy again at quote lock.
func (s *svc) feePreview(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseV7(r.URL.Query().Get("preview_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a price preview."))
		return
	}
	ctx := r.Context()
	var amount int64
	var currency string
	var expires time.Time
	err = s.rt.Pool.QueryRow(ctx, `SELECT (v.snapshot->>'subtotal_minor')::bigint,b.currency,v.expires_at
 FROM vendor_price_previews v JOIN vendor_price_books b ON b.id=v.price_book_id
 JOIN vendor_products p ON p.id=b.product_id AND p.version=b.product_version
 JOIN provider_workspace_memberships m ON m.workspace_id=p.workspace_id AND m.account_id=v.created_by AND m.membership='OWNER'
 WHERE v.id=$1 AND v.created_by=$2 AND p.state<>'ARCHIVED' AND v.expires_at>$3
 AND NOT EXISTS (SELECT 1 FROM vendor_price_books n WHERE n.sku_id=b.sku_id AND n.version>b.version)`, id, domainkit.ActorID(ctx), s.rt.Now()).Scan(&amount, &currency, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("PREVIEW_NOT_CURRENT", "Calculate a new subtotal for this product.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	unavailable := apperrors.Unavailable("An approved goods fee is unavailable. Try again later.")
	if s.payment == nil || currency != "NGN" {
		domainkit.Fail(w, r, unavailable)
		return
	}
	var out struct {
		Data struct {
			ID           ids.ID     `json:"policy_id"`
			Version      string     `json:"version"`
			Key          string     `json:"policy_key"`
			Currency     string     `json:"currency"`
			Jurisdiction string     `json:"jurisdiction"`
			Contract     string     `json:"contract_type"`
			Product      string     `json:"product"`
			Active       bool       `json:"active"`
			From         time.Time  `json:"effective_from"`
			Until        *time.Time `json:"effective_until"`
			Fees         []struct {
				Component string     `json:"component"`
				Base      string     `json:"base"`
				Bearer    string     `json:"bearer"`
				Rate      money.Rate `json:"rate"`
			} `json:"component_fees"`
		} `json:"data"`
	}
	err = s.payment.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/financial-policies/resolve", Body: map[string]any{
		"policy_key": "VENDOR_GOODS", "currency": currency, "jurisdiction": "NG", "contract_type": "READY_STOCK", "product": "GOODS", "effective_at": s.rt.Now().UTC(),
	}}, &out)
	p := out.Data
	now := s.rt.Now()
	if err != nil || p.ID.ValidateV7() != nil || p.Version == "" || p.Key != "VENDOR_GOODS" || p.Currency != currency || p.Jurisdiction != "NG" || p.Contract != "READY_STOCK" || p.Product != "GOODS" || !p.Active || p.From.IsZero() || p.From.After(now) || !now.Before(expires) || (p.Until != nil && !now.Before(*p.Until)) {
		domainkit.Fail(w, r, unavailable)
		return
	}
	if p.Until != nil && p.Until.Before(expires) {
		expires = *p.Until
	}
	var fee int64
	var rate *money.Rate
	for _, f := range p.Fees {
		if f.Component != "GOODS" || rate != nil || f.Bearer != "BENEFICIARY" || f.Base != "COMPONENT_GROSS" || f.Rate.BPS <= 0 {
			domainkit.Fail(w, r, unavailable)
			return
		}
		rate = &f.Rate
		fee, err = rate.Apply(amount)
		if err != nil {
			domainkit.Fail(w, r, unavailable)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"preview_id": id, "policy_id": p.ID, "policy_version": p.Version, "expires_at": expires, "currency": currency, "component": "GOODS", "bearer": "BENEFICIARY", "base": "COMPONENT_GROSS", "rate": rate, "gross_minor": amount, "fee_minor": fee, "after_fee_minor": amount - fee})
}
