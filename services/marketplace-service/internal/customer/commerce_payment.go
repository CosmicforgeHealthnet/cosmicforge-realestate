package customer

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type commercePaymentLine struct {
	Category   string  `json:"category_key,omitempty"`
	Ref        string  `json:"component_ref"`
	Kind       string  `json:"kind"`
	Amount     int64   `json:"amount_minor"`
	Fee        int64   `json:"fee_minor,omitempty"`
	Authority  *ids.ID `json:"beneficiary_authority_id,omitempty"`
	TaxBase    string  `json:"tax_base_ref,omitempty"`
	Payer      string  `json:"payer_ref"`
	Recurrence string  `json:"recurrence"`
}
type commercePaymentQuote struct {
	ID               ids.ID                `json:"quote_id"`
	Expires          time.Time             `json:"expires_at"`
	Domain           string                `json:"domain"`
	Business         string                `json:"business_ref"`
	Wallet           ids.ID                `json:"payer_wallet_id"`
	Type             string                `json:"payer_type"`
	Consent          string                `json:"payer_consent_ref"`
	Party            string                `json:"legal_party_ref"`
	Digest           string                `json:"quote_version"`
	Agreement        string                `json:"agreement_ref"`
	AgreementVersion string                `json:"agreement_version"`
	Policy           ids.ID                `json:"policy_id"`
	Currency         string                `json:"currency"`
	Country          string                `json:"jurisdiction"`
	Schedule         string                `json:"schedule"`
	Amount           int64                 `json:"amount_minor"`
	Lines            []commercePaymentLine `json:"components"`
}
type paymentReview struct {
	Acceptance ids.ID `json:"acceptance_id"`
	Digest     string `json:"digest"`
	Amount     int64  `json:"amount_minor"`
}

func (s *svc) lockGoodsQuote(ctx context.Context, id ids.ID, in paymentReview) (commercePaymentQuote, error) {
	var q commercePaymentQuote
	buyer := domainkit.ActorID(ctx)
	c, err := s.buyerCheckout(ctx, id)
	if err != nil {
		return q, err
	}
	var accepted ids.ID
	err = s.rt.Pool.QueryRow(ctx, `SELECT id FROM commerce_acceptances WHERE checkout_id=$1 AND buyer_id=$2 AND digest=$3 AND id=$4`, id, buyer, in.Digest, in.Acceptance).Scan(&accepted)
	if errors.Is(err, pgx.ErrNoRows) {
		return q, checkoutChanged()
	}
	if err != nil {
		return q, err
	}
	t, err := s.currentTerms(ctx, c)
	if err != nil {
		return q, err
	}
	if t.Digest != in.Digest || t.Amount != in.Amount {
		return q, checkoutChanged()
	}
	t.Acceptance = &accepted
	var group struct{ Data domainkit.OrderGroup }
	query := url.Values{"buyer_ref": {buyer.String()}, "checkout_ref": {id.String()}, "quote_digest": {c.Quote.Digest}}
	if err = s.deps.Artisans.Do(ctx, httpx.Request{Method: "GET", Path: commitmentPath + c.Quote.ID.String() + "/orders", Query: query}, &group); err != nil {
		return q, httpx.ToAppError(err)
	}
	if !validOrderGroup(c, t, group.Data) {
		return q, checkoutChanged()
	}
	authority := map[ids.ID]ids.ID{}
	for _, o := range group.Data.Orders {
		if !o.EarningsReady || o.State != "AWAITING_PAYMENT" {
			return q, apperrors.Conflict("SELLER_NOT_READY", "Wait for each seller to confirm availability and earnings.")
		}
		for _, line := range o.Lines {
			authority[line.Product.Variant] = o.ID
		}
	}
	var wallet struct {
		ID       ids.ID `json:"wallet_id"`
		Domain   string `json:"domain"`
		Currency string `json:"currency"`
		State    string `json:"state"`
		Entity   string `json:"legal_entity"`
	}
	err = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/wallets/ensure", IdempotencyKey: "customer-" + buyer.String(), Body: map[string]any{
		"domain": "marketplace", "account_id": buyer, "role": "CUSTOMER", "party_kind": "PERSON", "currency": "NGN", "legal_entity": s.deps.LegalEntity, "registration_ref": "marketplace-account:" + buyer.String(),
	}}, &wallet)
	if err != nil {
		return q, httpx.ToAppError(err)
	}
	mismatch := apperrors.Unavailable("Payment could not confirm the reviewed checkout.")
	if wallet.ID.ValidateV7() != nil || wallet.Domain != "marketplace" || wallet.Currency != "NGN" || wallet.State != "ACTIVE" || wallet.Entity != s.deps.LegalEntity {
		return q, mismatch
	}
	q = commercePaymentQuote{ID: accepted, Expires: t.Expires.UTC(), Domain: "marketplace", Business: "commerce:" + id.String(), Wallet: wallet.ID, Type: "CUSTOMER", Consent: "acceptance:" + accepted.String(), Party: "marketplace:" + buyer.String(), Digest: t.Digest, Agreement: c.Quote.ID.String(), AgreementVersion: t.QuoteDigest, Policy: t.Policy.ID, Currency: "NGN", Country: "NG", Schedule: "ONE_TIME", Amount: t.Amount}
	for _, line := range t.Lines {
		ref := line.Variant.String()
		recipient := authority[line.Variant]
		q.Lines = append(q.Lines, commercePaymentLine{Category: c.Quote.Categories[ref], Ref: ref, Kind: "GOODS", Amount: line.Goods, Fee: line.Fee, Authority: &recipient, Payer: q.Party, Recurrence: "ONE_TIME"})
		if line.Tax > 0 {
			q.Lines = append(q.Lines, commercePaymentLine{Ref: "tax-" + ref, Kind: "TAX", Amount: line.Tax, TaxBase: ref, Payer: q.Party, Recurrence: "TAX"})
		}
	}
	if l := t.Labour; l != nil {
		ref := "labour-" + l.Booking.String()
		q.Lines = append(q.Lines, commercePaymentLine{Category: c.Quote.Categories[ref], Ref: ref, Kind: "LABOUR", Amount: l.Amount, Fee: l.Fee, Authority: &l.Booking, Payer: q.Party, Recurrence: "ONE_TIME"})
		if l.Tax > 0 {
			q.Lines = append(q.Lines, commercePaymentLine{Ref: "tax-" + ref, Kind: "TAX", Amount: l.Tax, TaxBase: ref, Payer: q.Party, Recurrence: "TAX"})
		}
	}
	var locked commercePaymentQuote
	err = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/locked-quotes", Body: q, IdempotencyKey: "goods-" + accepted.String()}, &locked)
	if err != nil {
		var remote *httpx.RemoteError
		if errors.As(err, &remote) && remote.Status < 500 {
			return q, httpx.ToAppError(err)
		}
		if e := s.payment(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/locked-quotes/" + accepted.String()}, &locked); e != nil {
			return q, httpx.ToAppError(err)
		}
	}
	if !reflect.DeepEqual(q, locked) || !q.Expires.After(s.rt.Now()) {
		return q, mismatch
	}
	return q, nil
}

func (s *svc) preparePayment(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input paymentReview
	var q commercePaymentQuote
	pre := func(ctx context.Context) error {
		var e error
		q, e = s.lockGoodsQuote(ctx, id, input)
		return e
	}
	s.rt.CommandWithPre(w, r, "commerce.prepare_payment", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var active bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM commerce_checkouts WHERE id=$1 AND account_id=$2 AND pending_action IS NULL AND state='HELD' AND clock_timestamp()<$3)`, id, domainkit.ActorID(ctx), q.Expires).Scan(&active)
		if err != nil {
			return domainkit.Change{}, err
		}
		if !active {
			return domainkit.Change{}, checkoutChanged()
		}
		return domainkit.Change{Body: map[string]any{"quote_id": q.ID, "digest": q.Digest, "amount_minor": q.Amount, "expires_at": q.Expires, "currency": q.Currency}, Audit: &audit.Event{Action: "commerce.payment.prepared", TargetType: "commerce_checkout", TargetID: id}}, nil
	})
}
