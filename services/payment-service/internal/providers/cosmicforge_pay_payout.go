package providers

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// VerifyBank asks the core whose account a number is. Its sandbox knows made-up
// accounts only.
func (p *CosmicForgePay) VerifyBank(ctx context.Context, in Bank) (Bank, error) {
	if len(in.AccountNumber) < 4 {
		return Bank{}, ErrMismatch
	}
	var out struct {
		Code  string `json:"bank_code"`
		Name  string `json:"account_name"`
		Last4 string `json:"last4"`
	}
	if e := p.call(ctx, http.MethodPost, "/banks/resolve", "", map[string]string{"bank_code": in.BankCode, "account_number": in.AccountNumber}, &out); e != nil {
		return Bank{}, e
	}
	if out.Code != in.BankCode || out.Name == "" || !strings.HasSuffix(in.AccountNumber, out.Last4) || len(out.Last4) != 4 {
		return Bank{}, ErrMismatch
	}
	return Bank{BankCode: in.BankCode, AccountNumber: in.AccountNumber, Name: out.Name}, nil
}

type payRecipient struct {
	ID       string `json:"id"`
	BankCode string `json:"bank_code"`
	Name     string `json:"account_name"`
	Last4    string `json:"last4"`
	Currency string `json:"currency"`
	State    string `json:"state"`
}

// CreateRecipient keeps an account as a payout destination. The core stores the
// name it finds itself and never the number, so the reference that makes a
// repeat return the same recipient is a keyed hash and not the number.
func (p *CosmicForgePay) CreateRecipient(ctx context.Context, in Bank) (string, error) {
	if len(in.AccountNumber) < 4 {
		return "", ErrMismatch
	}
	mac := hmac.New(sha256.New, []byte(p.token.Reveal()))
	mac.Write([]byte(in.BankCode + "|" + in.AccountNumber))
	var out payRecipient
	if e := p.call(ctx, http.MethodPost, "/recipients", "", map[string]string{"bank_code": in.BankCode, "account_number": in.AccountNumber, "reference": "cfd-" + hex.EncodeToString(mac.Sum(nil))[:40]}, &out); e != nil {
		return "", e
	}
	if out.ID == "" || out.BankCode != in.BankCode || !strings.HasSuffix(in.AccountNumber, out.Last4) || out.State != "active" || in.Name != "" && !strings.EqualFold(in.Name, out.Name) {
		return "", ErrMismatch
	}
	return out.ID, nil
}

func (p *CosmicForgePay) FetchRecipient(ctx context.Context, ref string) (Recipient, error) {
	if !payMerchant.MatchString(ref) {
		return Recipient{}, ErrMismatch
	}
	var out payRecipient
	if e := p.call(ctx, http.MethodGet, "/recipients/"+ref, "", nil, &out); e != nil {
		return Recipient{}, e
	}
	if out.ID != ref {
		return Recipient{}, ErrMismatch
	}
	return Recipient{Reference: out.ID, Currency: out.Currency, Mode: "test", Merchant: p.merchant, Active: out.State == "active"}, nil
}

// InitiateTransfer asks for a payout. A person at the core still approves it, and
// a repeat gives the same payout.
func (p *CosmicForgePay) InitiateTransfer(ctx context.Context, in Transfer) (Transfer, error) {
	if in.Reference == "" || in.RecipientRef == "" || in.Currency == "" || in.AmountMinor <= 0 {
		return Transfer{}, ErrMismatch
	}
	var out payIntent
	if e := p.call(ctx, http.MethodPost, "/payouts", in.Reference, map[string]any{"amount_minor": in.AmountMinor, "currency": in.Currency, "recipient_id": in.RecipientRef, "reference": in.Reference, "reason": "Authorised beneficiary withdrawal"}, &out); e != nil {
		return Transfer{}, e
	}
	t, e := p.payout(out)
	if e == nil && (t.Reference != in.Reference || t.RecipientRef != in.RecipientRef || t.AmountMinor != in.AmountMinor || t.Currency != in.Currency) {
		return Transfer{}, ErrMismatch
	}
	return t, e
}

func (p *CosmicForgePay) VerifyTransfer(ctx context.Context, reference string) (Transfer, error) {
	i, e := p.find(ctx, "transfer", reference)
	if e != nil {
		return Transfer{}, e
	}
	return p.payout(i)
}

func (p *CosmicForgePay) payout(i payIntent) (Transfer, error) {
	if i.ID == "" || i.Kind != "transfer" || i.Mode != "sandbox" || i.Recipient.ID == "" || i.AmountMinor <= 0 {
		return Transfer{}, ErrMismatch
	}
	// The core's price list charges payments only, so a payout's fee is none
	// unless the core names one.
	t := Transfer{Reference: i.Reference, RecipientRef: i.Recipient.ID, Mode: "test", Merchant: p.merchant, AmountMinor: i.AmountMinor, Currency: i.Currency, FeeMinor: i.FeeMinor, FeeKnown: true, State: "UNKNOWN_OUTCOME"}
	switch i.State {
	case "approval_pending", "approved", "processing":
		// Permission is not a payment. Older versions of the core stop at
		// "approved" without moving any money.
		t.State = "PROCESSING"
	case "succeeded":
		t.State = "CONFIRMED_PAID"
	case "rejected", "failed":
		t.State, t.NoEffectConfirmed = "CONFIRMED_FAILED", true
	}
	return t, nil
}

// FinalizeOTP does not exist there: a person approves a payout in the core's own
// console.
func (p *CosmicForgePay) FinalizeOTP(context.Context, string, string) error { return ErrUnsupported }

// FetchSettlement reads one batch that the core paid out to the merchant's bank
// account. The batches that are still open have no ID and are not settled.
func (p *CosmicForgePay) FetchSettlement(ctx context.Context, ref string) (Settlement, error) {
	if !payMerchant.MatchString(ref) {
		return Settlement{}, ErrMismatch
	}
	var x struct {
		ID     string     `json:"id"`
		State  string     `json:"state"`
		Gross  string     `json:"gross_minor"`
		Fees   string     `json:"fees_minor"`
		PaidAt *time.Time `json:"paid_at"`
	}
	if e := p.call(ctx, http.MethodGet, "/settlements/"+ref, "", nil, &x); e != nil {
		return Settlement{}, e
	}
	gross, e := strconv.ParseInt(x.Gross, 10, 64)
	fees, e2 := strconv.ParseInt(x.Fees, 10, 64)
	if e != nil || e2 != nil || x.ID != ref || gross < 0 || fees < 0 {
		return Settlement{}, ErrMismatch
	}
	// Refunds and transfers that the core took off the batch are booked on their
	// own; these two are what the batch's payments add up to.
	out := Settlement{Reference: ref, AmountMinor: gross, FeeMinor: fees, Currency: "NGN", State: x.State, SettledAt: x.PaidAt}
	if x.State == "paid" || x.State == "reconciled" {
		out.State = "settled"
	}
	return out, nil
}

// FetchBalance gives the money a payout can use now. It is a merchant balance
// and no proof of custody.
func (p *CosmicForgePay) FetchBalance(ctx context.Context) ([]MerchantBalance, error) {
	var x struct {
		Currency  string `json:"currency"`
		Mode      string `json:"mode"`
		Available string `json:"available_minor"`
	}
	if e := p.call(ctx, http.MethodGet, "/balances", "", nil, &x); e != nil {
		return nil, e
	}
	n, e := strconv.ParseInt(x.Available, 10, 64)
	if e != nil || n < 0 || x.Mode != "sandbox" || x.Currency == "" {
		return nil, ErrMismatch
	}
	return []MerchantBalance{{Currency: x.Currency, AmountMinor: n}}, nil
}

const payPage = 100

func (p *CosmicForgePay) ListTransactions(ctx context.Context, page string) ([]Charge, error) {
	if page == "" {
		page = "1"
	}
	n, e := strconv.Atoi(page)
	if e != nil || n < 1 {
		return nil, ErrMismatch
	}
	xs, e := p.payments(ctx, "/intents?kind=payment&", n)
	if e != nil {
		return nil, e
	}
	out := []Charge{}
	for _, x := range xs {
		c, e := p.payment(ctx, x)
		if e != nil {
			return nil, e
		}
		out = append(out, c)
	}
	return out, nil
}

// SettlementTransactions gives every payment of a batch.
func (p *CosmicForgePay) SettlementTransactions(ctx context.Context, ref string) ([]Charge, error) {
	if !payMerchant.MatchString(ref) {
		return nil, ErrMismatch
	}
	out, seen := []Charge{}, map[string]bool{}
	for page := 1; page <= 100; page++ { // the core lists no further
		xs, e := p.payments(ctx, "/settlements/"+ref+"/payments?", page)
		if e != nil {
			return nil, e
		}
		for _, x := range xs {
			if seen[x.Reference] {
				return nil, ErrMismatch
			}
			seen[x.Reference] = true
			c, e := p.payment(ctx, x)
			if e != nil {
				return nil, e
			}
			out = append(out, c)
		}
		if len(xs) < payPage {
			return out, nil
		}
	}
	return nil, ErrUnknown
}

func (p *CosmicForgePay) payments(ctx context.Context, path string, page int) ([]payIntent, error) {
	var x struct {
		Items []payIntent `json:"items"`
	}
	e := p.call(ctx, http.MethodGet, path+url.Values{"limit": {strconv.Itoa(payPage)}, "offset": {strconv.Itoa((page - 1) * payPage)}}.Encode(), "", nil, &x)
	return x.Items, e
}

// payment reads a listed payment. Which intent of ours it pays is on its
// checkout; a payment without one, such as another shop system's, has none.
func (p *CosmicForgePay) payment(ctx context.Context, i payIntent) (Charge, error) {
	if i.ID == "" || i.Kind != "payment" || i.Mode != "sandbox" || i.Reference == "" || i.AmountMinor <= 0 || i.FeeMinor < 0 {
		return Charge{}, ErrMismatch
	}
	c := Charge{Reference: i.Reference, AmountMinor: i.AmountMinor, FeeMinor: i.FeeMinor, Currency: i.Currency, Mode: "test", Merchant: p.merchant, State: "PENDING"}
	switch i.State {
	case "sandbox_confirmed":
		c.State = "VERIFIED_SUCCESS"
	case "sandbox_failed":
		c.State = "VERIFIED_FAILURE"
	}
	switch s, e := p.session(ctx, i.Reference); {
	case e == nil && s.PaymentID == i.ID:
		c.IntentID = s.Metadata.IntentID
	case e == nil:
		return Charge{}, ErrMismatch
	case !errors.Is(e, errNoCheckout):
		return Charge{}, e
	}
	return c, nil
}

// VerifyReversal confirms a dispute that the merchant lost: only then has the
// core taken the money. An open or a won dispute reverses nothing.
func (p *CosmicForgePay) VerifyReversal(ctx context.Context, ref string) (Reversal, error) {
	id, ok := strings.CutPrefix(ref, "dispute:")
	if !ok || !payMerchant.MatchString(id) {
		return Reversal{}, ErrUnsupported
	}
	var d struct {
		ID        string `json:"id"`
		PaymentID string `json:"payment_id"`
		Reference string `json:"payment_reference"`
		Amount    string `json:"amount_minor"`
		State     string `json:"state"`
	}
	if e := p.call(ctx, http.MethodGet, "/disputes/"+id, "", nil, &d); e != nil {
		return Reversal{}, e
	}
	if d.ID != id {
		return Reversal{}, ErrMismatch
	}
	if d.State != "lost" {
		return Reversal{}, ErrUnknown
	}
	var i payIntent
	if e := p.call(ctx, http.MethodGet, "/intents/"+url.PathEscape(d.PaymentID), "", nil, &i); e != nil {
		return Reversal{}, e
	}
	amount, e := strconv.ParseInt(d.Amount, 10, 64)
	if e != nil || i.ID == "" || i.ID != d.PaymentID || i.Kind != "payment" || i.Mode != "sandbox" || i.Reference != d.Reference || amount <= 0 || amount > i.AmountMinor {
		return Reversal{}, ErrMismatch
	}
	return Reversal{Reference: ref, EconomicReference: ref, ChargeReference: i.Reference, AmountMinor: amount, Currency: i.Currency, Mode: "test", Merchant: p.merchant, Confirmed: true}, nil
}

var (
	_ Payout                 = (*CosmicForgePay)(nil)
	_ RecipientLookup        = (*CosmicForgePay)(nil)
	_ SettlementProvider     = (*CosmicForgePay)(nil)
	_ SettlementTransactions = (*CosmicForgePay)(nil)
	_ ReversalProvider       = (*CosmicForgePay)(nil)
)
