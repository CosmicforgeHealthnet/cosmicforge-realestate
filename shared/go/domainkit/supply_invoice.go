package domainkit

import (
	"context"
	"encoding/json"
	"math/big"
	"net/mail"
	"reflect"
	"time"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

type SupplyInvoice struct {
	WholesaleBook *ids.ID            `json:"wholesale_price_book_id,omitempty"`
	Rental        *SupplyRentalTerms `json:"rental,omitempty"`
	Order         ids.ID             `json:"order_id"`
	Command       ids.ID             `json:"command_id"`
	SourceDigest  string             `json:"source_digest"`
	Delivery      string             `json:"delivery_digest"`
	Amount        int64              `json:"amount_minor"`
	Tax           int64              `json:"tax_minor"`
	Fee           int64              `json:"fee_minor"`
	Currency      string             `json:"currency"`
	Policy        ids.ID             `json:"policy_id"`
	Revision      string             `json:"policy_version"`
	Custody       bool               `json:"requires_custody"`
	Expires       time.Time          `json:"expires_at"`
	Digest        string             `json:"digest"`
}

func (i SupplyInvoice) ComputeDigest() string {
	i.Digest = ""
	raw, _ := json.Marshal(i)
	return security.SHA256Hex(raw)
}
func (i SupplyInvoice) Valid(o SupplyOrder) bool {
	p := o.Provider
	if !reflect.DeepEqual(i.WholesaleBook, o.Terms.WholesaleBook) || i.WholesaleBook != nil && (i.WholesaleBook.ValidateV7() != nil || i.Rental != nil || !o.Direct || o.Terms.RFQ != nil) {
		return false
	}
	if i.Rental != nil {
		return i.validRental(o)
	}
	return o.Action == ManagedPurchase && o.State == "ACCEPTED" && p != nil && p.Command == o.ID && p.ID == i.Order && i.Command == o.ID &&
		p.State == "ACCEPTED" && p.Digest == o.Digest && i.SourceDigest == o.Digest && i.received(o.Terms, p.Deliveries) &&
		i.Currency == o.Terms.Currency && i.Amount == o.Terms.Amount && i.Tax == o.Terms.Tax && i.Fee >= 0 && i.Fee < i.Amount-i.Tax &&
		i.Policy.ValidateV7() == nil && i.Revision != "" && i.ComputeDigest() == i.Digest
}

// The delivery digest pins the last dispatch. The receipt must also account
// for the entire approved quantity, including every earlier partial delivery.
func (i SupplyInvoice) received(t ManagedTerms, deliveries []SupplyDelivery) bool {
	if !ValidStockQuantity(t.Quantity, t.Unit) || len(deliveries) == 0 || deliveries[0].Digest != i.Delivery {
		return false
	}
	target, ok := new(big.Rat).SetString(t.Quantity)
	if !ok {
		return false
	}
	seen := make(map[ids.ID]bool, len(deliveries))
	var total big.Rat
	for _, delivery := range deliveries {
		if delivery.ID.ValidateV7() != nil || seen[delivery.ID] || delivery.Decision != "ACCEPT" || len(delivery.Digest) != 64 || !ValidStockQuantity(delivery.Quantity, t.Unit) {
			return false
		}
		seen[delivery.ID] = true
		q, ok := new(big.Rat).SetString(delivery.Quantity)
		if !ok {
			return false
		}
		total.Add(&total, q)
	}
	return total.Cmp(target) == 0
}

func currentSupplyInvoice(o SupplyOrder, p SupplyStatus) bool {
	if o.Provider != nil && o.Provider.Invoice != nil {
		if p.Invoice == nil || p.Invoice.Digest != o.Provider.Invoice.Digest || !reflect.DeepEqual(o.Provider.Deliveries, p.Deliveries) {
			return false
		}
	}
	if p.Invoice == nil {
		return o.Payment == nil && o.PaymentApproval == nil
	}
	o.Provider, o.State = &p, p.State
	return p.Invoice.Valid(o) && (o.PaymentApproval == nil || o.PaymentDigest == p.Invoice.Digest)
}

type SupplyCheckout struct {
	Version int64  `json:"version"`
	Digest  string `json:"digest"`
	Email   string `json:"email"`
}
type SupplyObservation struct {
	Provider SupplyStatus
	Payment  *SupplyPayment
}
type SupplyPayment struct {
	Allocation *SupplyAllocation `json:"allocation,omitempty"`
	Review     bool              `json:"review_required,omitempty"`
	Intent     ids.ID            `json:"intent_id"`
	Amount     int64             `json:"amount_minor"`
	Currency   string            `json:"currency"`
	State      string            `json:"state"`
	Settlement string            `json:"settlement_state"`
	Funded     bool              `json:"funding_confirmed"`
	Refunded   int64             `json:"refunded_minor"`
	Reversed   int64             `json:"reversed_minor"`
}
type SupplyCheckoutResult struct {
	SupplyPayment
	Checkout *string `json:"checkout_url,omitempty"`
}
type supplyCharge struct {
	Ref        string  `json:"component_ref"`
	Kind       string  `json:"kind"`
	Amount     int64   `json:"amount_minor"`
	Fee        int64   `json:"fee_minor,omitempty"`
	Authority  *ids.ID `json:"beneficiary_authority_id,omitempty"`
	TaxBase    string  `json:"tax_base_ref,omitempty"`
	Payer      string  `json:"payer_ref"`
	Recurrence string  `json:"recurrence"`
}
type supplyQuote struct {
	ID         ids.ID         `json:"quote_id"`
	Domain     string         `json:"domain"`
	Business   string         `json:"business_ref"`
	PayerType  string         `json:"payer_type"`
	Wallet     ids.ID         `json:"payer_wallet_id"`
	Party      string         `json:"legal_party_ref"`
	Consent    string         `json:"payer_consent_ref"`
	Version    string         `json:"quote_version"`
	Agreement  string         `json:"agreement_ref"`
	Revision   string         `json:"agreement_version"`
	Policy     ids.ID         `json:"policy_id"`
	Currency   string         `json:"currency"`
	Country    string         `json:"jurisdiction"`
	Schedule   string         `json:"schedule"`
	Amount     int64          `json:"amount_minor"`
	Expires    time.Time      `json:"expires_at"`
	Components []supplyCharge `json:"components"`
}

func (s SupplyRecord) supplyQuote(ctx context.Context, c *httpx.Client, source platform.Domain, entity string) (context.Context, supplyQuote, error) {
	var q supplyQuote
	o := s.Order
	if o.Provider == nil || o.Provider.Invoice == nil || !o.Provider.Invoice.Valid(o) || o.PaymentApproval == nil || o.PaymentDigest != o.Provider.Invoice.Digest {
		return ctx, q, SupplyConflict()
	}
	if o.Terms.WholesaleBook != nil && source != platform.DomainBusinessOperations {
		return ctx, q, SupplyConflict()
	}
	if c == nil || entity == "" {
		return ctx, q, apperrors.Unavailable("Payment unavailable.")
	}
	role, kind, payer := "OWNER", "PERSON", "OWNER"
	switch source {
	case platform.DomainBusinessOperations:
		role, kind, payer = "CORPORATE_OWNER", "ORGANIZATION", "BUSINESS"
		ctx = requestcontext.WithOrganization(ctx, s.Principal)
	case platform.DomainIndividualOwner:
		if ActorID(ctx) != s.Principal {
			return ctx, q, SupplyConflict()
		}
	default:
		return ctx, q, SupplyConflict()
	}
	if ActorID(ctx).ValidateV7() != nil || requestcontext.From(ctx).Actor.Domain != string(source) {
		return ctx, q, SupplyConflict()
	}
	var wallet struct {
		Data struct {
			ID       ids.ID `json:"wallet_id"`
			Domain   string `json:"domain"`
			Currency string `json:"currency"`
			Entity   string `json:"legal_entity"`
			State    string `json:"state"`
		}
	}
	err := c.Do(requestcontext.WithActor(ctx, requestcontext.Actor{}), httpx.Request{Method: "POST", Path: "/internal/v1/wallets/ensure", IdempotencyKey: "supply-" + s.Principal.String(), Body: map[string]any{"domain": source, "account_id": s.Principal, "party_kind": kind, "role": role, "legal_entity": entity, "currency": "NGN", "registration_ref": "property-supply:" + s.Principal.String()}}, &wallet)
	if err != nil {
		return ctx, q, httpx.ToAppError(err)
	}
	w := wallet.Data
	if w.ID.ValidateV7() != nil || w.Domain != string(source) || w.Entity != entity || w.Currency != "NGN" || w.State != "ACTIVE" {
		return ctx, q, SupplyConflict()
	}
	party := string(source) + ":" + s.Principal.String()
	return ctx, s.invoiceQuote(source, w.ID, payer, party), nil
}
func (s SupplyRecord) invoiceQuote(source platform.Domain, wallet ids.ID, payer, party string) supplyQuote {
	o := s.Order
	i := o.Provider.Invoice
	q := supplyQuote{ID: o.ID, Domain: string(source), Business: "property-supply:" + i.Order.String(), PayerType: payer, Wallet: wallet, Party: party, Consent: "approved:" + o.PaymentApproval.String(), Version: i.Digest, Agreement: i.Order.String(), Revision: i.Delivery, Policy: i.Policy, Currency: i.Currency, Country: "NG", Schedule: "ONE_TIME", Amount: i.Amount, Expires: i.Expires.UTC()}
	if i.Rental != nil {
		q.Business = "property-rental:" + i.Order.String()
		q.Revision = i.Rental.Agreement
		q.Components = []supplyCharge{{Ref: "rent", Kind: "RENTAL", Amount: i.Rental.Rent, Fee: i.Fee, Authority: &i.Order, Payer: party, Recurrence: "ONE_TIME"}}
		if i.Tax > 0 {
			q.Components = append(q.Components, supplyCharge{Ref: "tax", Kind: "TAX", TaxBase: "rent", Amount: i.Tax, Payer: party, Recurrence: "TAX"})
		}
		if i.Rental.Deposit > 0 {
			q.Components = append(q.Components, supplyCharge{Ref: "deposit", Kind: "DEPOSIT", Amount: i.Rental.Deposit, Payer: party, Recurrence: "REFUNDABLE_DEPOSIT"})
		}
		return q
	}
	q.Components = []supplyCharge{{Ref: "goods", Kind: "GOODS", Amount: i.Amount - i.Tax, Fee: i.Fee, Authority: &i.Order, Payer: party, Recurrence: "ONE_TIME"}}
	if i.Tax > 0 {
		q.Components = append(q.Components, supplyCharge{Ref: "tax", Kind: "TAX", TaxBase: "goods", Amount: i.Tax, Payer: party, Recurrence: "TAX"})
	}
	return q
}

func (s SupplyRecord) CheckoutSupply(ctx context.Context, c *httpx.Client, source platform.Domain, entity string, in SupplyCheckout, now time.Time) (SupplyCheckoutResult, error) {
	var out SupplyCheckoutResult
	email, e := mail.ParseAddress(in.Email)
	if e != nil || email.Address != in.Email || in.Digest != s.Order.PaymentDigest || s.Order.Version != in.Version || s.Order.Payment != nil {
		return out, SupplyConflict()
	}
	ctx, q, e := s.supplyQuote(ctx, c, source, entity)
	if e != nil {
		return out, e
	}
	if !q.Expires.After(now) || s.Order.Action == ManagedRental && s.Order.Provider.State != "PAYMENT_PENDING" {
		return out, SupplyConflict()
	}
	var locked struct{ Data supplyQuote }
	key := "supply-" + q.ID.String()
	if e = c.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/locked-quotes", Body: q, IdempotencyKey: key}, &locked); e != nil {
		return out, httpx.ToAppError(e)
	}
	if !reflect.DeepEqual(q, locked.Data) {
		return out, SupplyConflict()
	}
	var intent struct {
		Data struct {
			SupplyCheckoutResult
			Wallet ids.ID `json:"wallet_id"`
		}
	}
	invoice := s.Order.Provider.Invoice
	category := "VENDOR_GOODS"
	if invoice.WholesaleBook != nil {
		category = "VENDOR_WHOLESALE"
	}
	if invoice.Rental != nil {
		category = "VENDOR_RENTAL"
	}
	e = c.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/payment-intents", IdempotencyKey: key + "-collect", Body: map[string]any{"locked_quote_id": q.ID, "wallet_id": q.Wallet, "amount_minor": q.Amount, "currency": q.Currency, "country": q.Country, "category": category, "evidence_ref": q.Version, "policy_version": invoice.Revision, "requires_custody": invoice.Custody, "email": in.Email}}, &intent)
	if e != nil {
		return out, httpx.ToAppError(e)
	}
	out = intent.Data.SupplyCheckoutResult
	if intent.Data.Wallet != q.Wallet || out.Intent.ValidateV7() != nil || out.Amount != q.Amount || out.Currency != q.Currency || out.State == "" {
		return SupplyCheckoutResult{}, SupplyConflict()
	}
	return out, nil
}
func (s SupplyRecord) ReadSupplyPayment(ctx context.Context, c *httpx.Client, source platform.Domain, entity string) (SupplyPayment, error) {
	return s.readSupplyPayment(ctx, c, source, entity, false)
}
func (s SupplyRecord) readSupplyPayment(ctx context.Context, c *httpx.Client, source platform.Domain, entity string, worker bool) (SupplyPayment, error) {
	var out SupplyPayment
	o := s.Order
	if o.Provider == nil || o.Provider.Invoice == nil || !o.Provider.Invoice.Valid(o) || o.PaymentApproval == nil || o.PaymentDigest != o.Provider.Invoice.Digest || o.Payment == nil {
		return out, SupplyConflict()
	}
	if c == nil || entity == "" {
		return out, apperrors.Unavailable("Payment unavailable.")
	}
	payer := "OWNER"
	if source == platform.DomainBusinessOperations {
		ctx = requestcontext.WithOrganization(ctx, s.Principal)
		payer = "BUSINESS"
	} else if source != platform.DomainIndividualOwner || !worker && ActorID(ctx) != s.Principal {
		return out, SupplyConflict()
	}
	if !worker && (ActorID(ctx).ValidateV7() != nil || requestcontext.From(ctx).Actor.Domain != string(source)) {
		return out, SupplyConflict()
	}
	var receipt struct {
		Data struct {
			SupplyPayment
			Collection  string                     `json:"collection_state"`
			Allocations []supplyAllocationSnapshot `json:"allocations"`
			Pending     int64                      `json:"refund_pending_minor"`
			Remedy      bool                       `json:"remedy_review_required"`
			Quote       supplyQuote                `json:"quote"`
		}
	}
	if e := c.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/locked-quotes/" + o.ID.String() + "/receipt"}, &receipt); e != nil {
		return out, httpx.ToAppError(e)
	}
	v := receipt.Data
	if v.Quote.Wallet.ValidateV7() != nil {
		return out, SupplyConflict()
	}
	q := s.invoiceQuote(source, v.Quote.Wallet, payer, string(source)+":"+s.Principal.String())
	if !reflect.DeepEqual(v.Quote, q) || v.Collection == "" || v.Intent.ValidateV7() != nil || s.Order.Payment != nil && s.Order.Payment.Intent != v.Intent || v.Refunded < 0 || v.Reversed < 0 || v.Refunded > q.Amount || v.Reversed > q.Amount {
		return out, SupplyConflict()
	}
	out = v.SupplyPayment
	out.Amount, out.Currency, out.State = q.Amount, q.Currency, v.Collection
	out.Allocation = nil
	out.Review = v.Remedy || v.Pending != 0 || v.Reversed != 0
	prior := o.Payment.Allocation
	if len(v.Allocations) > 0 {
		latest := v.Allocations[len(v.Allocations)-1]
		allocation, e := latest.match(*o.Provider.Invoice, out)
		if e != nil || allocation.Version != len(v.Allocations) || prior != nil && (prior.Version < 1 || prior.Version > allocation.Version || prior.ID != v.Allocations[prior.Version-1].ID || prior.Version == allocation.Version && prior.Released > allocation.Released) {
			return SupplyPayment{}, SupplyConflict()
		}
		out.Allocation = allocation
	} else if prior != nil {
		return SupplyPayment{}, SupplyConflict()
	}
	return out, nil
}
func (s *SupplyRecord) ApplySupplyPayment(version int64, p SupplyPayment) error {
	o := &s.Order
	if o.Version != version || o.PaymentApproval == nil || p.Intent.ValidateV7() != nil || p.Currency != o.Terms.Currency || p.Amount != o.Terms.Amount || o.Payment != nil && o.Payment.Intent != p.Intent {
		return SupplyConflict()
	}
	o.Payment = &p
	o.Version++
	return nil
}
