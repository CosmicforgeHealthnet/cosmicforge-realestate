package providers

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/observability"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"go.opentelemetry.io/otel/attribute"
)

// CosmicForgePay speaks the API that the CosmicForge Pay core (CUFS,
// cosmicforge-ledger-engine, api/openapi.yaml 0.1.0 on its staging branch)
// offers a shop's own server: hosted checkout, lookup by reference, refunds,
// payouts to bank accounts, settlements, balances, disputes and signed
// callbacks. That core is sandbox only. Results are learned by reading
// them back; a callback only says when to read.
type CosmicForgePay struct {
	base, merchant, returnURL string
	loopback                  bool
	token, webhook            security.Secret
	client                    *http.Client
}

var payMerchant = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// CosmicForgePayAccount is one merchant there. Token is its secret API key.
// Webhook is the signing secret of the callback endpoint; without it every
// callback is refused. ReturnURL is where the checkout page sends the payer.
type CosmicForgePayAccount struct {
	Token, Webhook security.Secret
	Merchant, Mode string
	ReturnURL      string
}

func NewCosmicForgePay(base string, in CosmicForgePayAccount, client *http.Client) (*CosmicForgePay, error) {
	local := func(u *url.URL) bool { return u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" }
	u, e := url.Parse(base)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && (u.Scheme != "http" || !local(u)) {
		return nil, errors.New("cosmicforge pay requires HTTPS (loopback only for tests)")
	}
	if in.Mode != "test" || in.Token.IsEmpty() || !payMerchant.MatchString(in.Merchant) {
		return nil, errors.New("cosmicforge pay is sandbox only and requires a secret key and the merchant's tenant ID")
	}
	back, e := url.Parse(in.ReturnURL)
	if e != nil || back.Host == "" || back.User != nil || back.Scheme != "https" && (back.Scheme != "http" || !local(back)) {
		return nil, errors.New("cosmicforge pay requires the HTTPS address payers return to")
	}
	c := http.Client{}
	if client != nil {
		c = *client
	}
	c.Transport = observability.HTTPTransport(c.Transport)
	if c.Timeout <= 0 {
		c.Timeout = 15 * time.Second
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &CosmicForgePay{base: strings.TrimSuffix(base, "/") + "/v1/merchants/" + in.Merchant, merchant: in.Merchant, returnURL: in.ReturnURL, loopback: local(u), token: in.Token, webhook: in.Webhook, client: &c}, nil
}

type payIntent struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
	Reference   string `json:"reference"`
	State       string `json:"state"`
	Mode        string `json:"mode"`
	PaymentID   string `json:"payment_id"`
	FeeMinor    int64  `json:"fee_minor"`
	Recipient   struct {
		ID string `json:"id"`
	} `json:"recipient"`
}

func (p *CosmicForgePay) call(ctx context.Context, method, path, key string, in, out any) (err error) {
	start := time.Now()
	defer func() {
		outcome := "success"
		if err != nil {
			outcome = "unknown"
		}
		providerCalls.Add(ctx, 1, attribute.String("provider", "cosmicforge-pay"), attribute.String("outcome", outcome))
		providerDuration.Record(ctx, time.Since(start).Seconds(), attribute.String("provider", "cosmicforge-pay"))
	}()
	var body io.Reader
	if in != nil {
		b, e := json.Marshal(in)
		if e != nil {
			return e
		}
		body = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, p.base+path, body)
	if e != nil {
		return ErrUnknown
	}
	req.Header.Set("Authorization", "Bearer "+p.token.Reveal())
	// The core refuses the request if it ever runs in another mode.
	req.Header.Set("X-Processing-Mode", "sandbox")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	res, e := p.client.Do(req)
	if e != nil {
		return ErrUnknown
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated {
		return ErrUnknown
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out) != nil {
		return ErrUnknown
	}
	return nil
}

// find reads the one record of a reference, which the core keeps unique per
// merchant. Nothing found is an unknown outcome, never a failure.
func (p *CosmicForgePay) find(ctx context.Context, kind, reference string) (payIntent, error) {
	var page struct {
		Items []payIntent `json:"items"`
	}
	// q also matches parts of references, so the answer is compared in full.
	if e := p.call(ctx, http.MethodGet, "/intents?"+url.Values{"limit": {"100"}, "q": {reference}}.Encode(), "", nil, &page); e != nil {
		return payIntent{}, e
	}
	for _, i := range page.Items {
		if i.Reference == reference {
			if i.Kind != kind || i.Mode != "sandbox" || i.ID == "" {
				return payIntent{}, ErrMismatch
			}
			return i, nil
		}
	}
	return payIntent{}, ErrUnknown
}

type payCheckout struct {
	ID          string `json:"id"`
	PaymentID   string `json:"payment_id"`
	State       string `json:"state"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
	Reference   string `json:"reference"`
	URL         string `json:"url"`
	Metadata    struct {
		IntentID string `json:"intent_id"`
	} `json:"metadata"`
}

// InitializeCharge opens a checkout session. A repeat gives the same one.
func (p *CosmicForgePay) InitializeCharge(ctx context.Context, in ChargeRequest) (Initialized, error) {
	if in.Reference == "" || in.IntentID == "" || in.AmountMinor <= 0 {
		return Initialized{}, ErrMismatch
	}
	body := map[string]any{"amount_minor": in.AmountMinor, "currency": in.Currency, "reference": in.Reference, "return_url": p.returnURL, "metadata": map[string]string{"intent_id": in.IntentID}}
	if in.Email != "" {
		body["customer"] = map[string]string{"email": in.Email}
	}
	if len(in.Channels) > 0 {
		body["methods"] = in.Channels
	}
	var out payCheckout
	if e := p.call(ctx, http.MethodPost, "/checkout-sessions", in.Reference, body, &out); e != nil {
		return Initialized{}, e
	}
	u, e := url.Parse(out.URL)
	if e != nil || u.Host == "" || u.Scheme != "https" && (!p.loopback || u.Scheme != "http") || out.ID == "" || out.Reference != in.Reference || out.AmountMinor != in.AmountMinor || out.Currency != in.Currency || out.Metadata.IntentID != in.IntentID {
		return Initialized{}, ErrMismatch
	}
	return Initialized{Reference: out.Reference, CheckoutURL: out.URL}, nil
}

var errNoCheckout = fmt.Errorf("no checkout has this reference: %w", ErrUnknown)

// session reads the one checkout of a reference.
func (p *CosmicForgePay) session(ctx context.Context, reference string) (payCheckout, error) {
	var page struct {
		Items []payCheckout `json:"items"`
	}
	if e := p.call(ctx, http.MethodGet, "/checkout-sessions?"+url.Values{"reference": {reference}}.Encode(), "", nil, &page); e != nil {
		return payCheckout{}, e
	}
	if len(page.Items) == 0 {
		return payCheckout{}, errNoCheckout
	}
	s := page.Items[0]
	if len(page.Items) != 1 || s.Reference != reference || s.ID == "" || s.PaymentID == "" {
		return payCheckout{}, ErrMismatch
	}
	return s, nil
}

func (p *CosmicForgePay) VerifyCharge(ctx context.Context, reference string) (Charge, error) {
	s, e := p.session(ctx, reference)
	if e != nil {
		return Charge{}, e
	}
	c := Charge{Reference: s.Reference, IntentID: s.Metadata.IntentID, AmountMinor: s.AmountMinor, Currency: s.Currency, Mode: "test", Merchant: p.merchant, State: "UNKNOWN_OUTCOME"}
	switch s.State {
	case "open", "awaiting_transfer":
		c.State = "PENDING"
	case "authorising":
		c.State = "PROCESSING"
	case "cancelled", "expired":
		// Closed for good; the core gives back money that comes later.
		c.State = "VERIFIED_FAILURE"
	case "paid":
		// The page's word is not enough: the payment itself must be confirmed.
		var i payIntent
		if e := p.call(ctx, http.MethodGet, "/intents/"+url.PathEscape(s.PaymentID), "", nil, &i); e != nil {
			return Charge{}, e
		}
		if i.ID != s.PaymentID || i.Kind != "payment" || i.Mode != "sandbox" || i.Reference != reference || i.AmountMinor != s.AmountMinor || i.Currency != s.Currency {
			return Charge{}, ErrMismatch
		}
		if i.State == "sandbox_confirmed" {
			c.State, c.FeeMinor = "VERIFIED_SUCCESS", i.FeeMinor
		}
	}
	return c, nil
}

// CancelCharge closes a checkout that nobody has paid. Once it is paid, or being
// paid, the core refuses and the outcome has to be read.
func (p *CosmicForgePay) CancelCharge(ctx context.Context, reference string) error {
	s, e := p.session(ctx, reference)
	if e != nil || s.State == "cancelled" || s.State == "expired" {
		return e
	}
	var out payCheckout
	if e = p.call(ctx, http.MethodPost, "/checkout-sessions/"+url.PathEscape(s.ID)+"/cancel", "", struct{}{}, &out); e != nil {
		return e
	}
	if out.ID != s.ID || out.State != "cancelled" {
		return ErrUnknown
	}
	return nil
}

// payTolerance is the age at which the core tells receivers to refuse a
// signature.
const payTolerance = 5 * time.Minute

// ReceiveWebhook checks "t=<unix time>,v1=<hex HMAC-SHA256 of t.body>". While a
// secret is rotated the core sends one v1 for each. The events take the names
// that the inbox knows; it reads the result back and trusts no other field.
func (p *CosmicForgePay) ReceiveWebhook(body []byte, signature string) (Callback, error) {
	if p.webhook.IsEmpty() {
		return Callback{}, ErrSignature
	}
	var at string
	var given [][]byte
	for part := range strings.SplitSeq(signature, ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch name {
		case "t":
			at = value
		case "v1":
			if b, e := hex.DecodeString(value); e == nil {
				given = append(given, b)
			}
		}
	}
	seconds, e := strconv.ParseInt(at, 10, 64)
	if e != nil || time.Since(time.Unix(seconds, 0)).Abs() > payTolerance {
		return Callback{}, ErrSignature
	}
	mac := hmac.New(sha256.New, []byte(p.webhook.Reveal()))
	mac.Write([]byte(at + "."))
	mac.Write(body)
	want, valid := mac.Sum(nil), false
	for _, b := range given {
		valid = hmac.Equal(b, want) || valid
	}
	if !valid {
		return Callback{}, ErrSignature
	}
	var in struct {
		Type string `json:"type"`
		Live *bool  `json:"livemode"`
		Data struct {
			ID        string `json:"id"`
			Status    string `json:"status"`
			Reference string `json:"reference"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &in) != nil || in.Type == "" || in.Live == nil || *in.Live {
		return Callback{}, ErrSignature
	}
	switch in.Type {
	case "payment.succeeded", "checkout.completed":
		in.Type = "charge.success"
	case "payment.failed", "checkout.expired":
		in.Type = "charge.failed"
	case "refund.succeeded":
		in.Type = "refund.processed"
	case "payout.succeeded":
		in.Type = "transfer.success"
	case "payout.failed":
		in.Type = "transfer.failed"
	case "dispute.updated":
		in.Type, in.Data.Reference = "charge.dispute.create", "dispute:"+in.Data.ID
		if in.Data.Status == "lost" {
			in.Type = "charge.dispute.resolve"
		}
	}
	return Callback{EventType: in.Type, Reference: in.Data.Reference}, nil
}

func (p *CosmicForgePay) InitiateRefund(ctx context.Context, in Refund) (Refund, error) {
	if in.AmountMinor <= 0 || in.Currency == "" || in.Reference == "" || in.ChargeReference == "" {
		return Refund{}, ErrMismatch
	}
	payment, e := p.find(ctx, "payment", in.ChargeReference)
	if e != nil {
		return Refund{}, e
	}
	var out payIntent
	if e = p.call(ctx, http.MethodPost, "/intents", in.Reference, map[string]any{"kind": "refund", "amount_minor": in.AmountMinor, "currency": in.Currency, "reference": in.Reference, "payment_id": payment.ID}, &out); e != nil {
		return Refund{}, e
	}
	return p.refund(out, payment.ID, in)
}

func (p *CosmicForgePay) VerifyRefund(ctx context.Context, in Refund) (Refund, error) {
	payment, e := p.find(ctx, "payment", in.ChargeReference)
	if e != nil {
		return Refund{}, e
	}
	var out payIntent
	if in.ID == "" {
		out, e = p.find(ctx, "refund", in.Reference)
	} else {
		e = p.call(ctx, http.MethodGet, "/intents/"+url.PathEscape(in.ID), "", nil, &out)
	}
	if e != nil {
		return Refund{}, e
	}
	return p.refund(out, payment.ID, in)
}

func (p *CosmicForgePay) refund(i payIntent, payment string, in Refund) (Refund, error) {
	if i.ID == "" || in.ID != "" && i.ID != in.ID || i.Kind != "refund" || i.Mode != "sandbox" || i.PaymentID != payment || i.Reference != in.Reference || i.AmountMinor != in.AmountMinor || i.Currency != in.Currency {
		return Refund{}, ErrMismatch
	}
	in.ID, in.Mode, in.Merchant, in.State = i.ID, "test", p.merchant, "UNKNOWN_OUTCOME"
	switch i.State {
	case "approval_pending", "approved", "processing":
		// Approval by the core's checker is not yet execution.
		in.State = "PROCESSING"
	case "succeeded":
		in.State = "CONFIRMED_REFUNDED"
	case "rejected", "failed":
		// The checker or the bank refused, and the core's balance did not move.
		in.State, in.NoEffectConfirmed = "CONFIRMED_FAILED", true
	}
	return in, nil
}
