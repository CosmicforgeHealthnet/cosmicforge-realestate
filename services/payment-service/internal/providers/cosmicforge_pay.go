package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
// cosmicforge-ledger-engine, api/openapi.yaml 0.1.0) really offers: create an
// intent, read it, and ask for the refund of a confirmed payment. That core is
// sandbox only. It has no hosted checkout, callback, transfer, settlement or
// executed refund, so those answer ErrUnsupported here, or stay unfinished,
// until it does. Results are learned by reading them back.
type CosmicForgePay struct {
	base, merchant string
	token          security.Secret
	client         *http.Client
}

var payMerchant = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// NewCosmicForgePay takes the merchant's tenant ID and an access token of a
// maker there.
func NewCosmicForgePay(base string, token security.Secret, merchant, mode string, client *http.Client) (*CosmicForgePay, error) {
	u, e := url.Parse(base)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && (u.Scheme != "http" || u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") {
		return nil, errors.New("cosmicforge pay requires HTTPS (loopback only for tests)")
	}
	if mode != "test" || token.IsEmpty() || !payMerchant.MatchString(merchant) {
		return nil, errors.New("cosmicforge pay is sandbox only and requires a token and the merchant's tenant ID")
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
	return &CosmicForgePay{base: strings.TrimSuffix(base, "/") + "/v1/merchants/" + merchant + "/intents", merchant: merchant, token: token, client: &c}, nil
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

// find reads the merchant's intents, newest first, for a reference, which the
// core keeps unique per merchant. The core serves no lookup by reference and
// no page past 10000; nothing found is an unknown outcome, never a failure.
func (p *CosmicForgePay) find(ctx context.Context, kind, reference string) (payIntent, error) {
	const size = 100
	for offset := 0; offset <= 10000; offset += size {
		var page struct {
			Items []payIntent `json:"items"`
		}
		if e := p.call(ctx, http.MethodGet, "?limit="+strconv.Itoa(size)+"&offset="+strconv.Itoa(offset), "", nil, &page); e != nil {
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
		if len(page.Items) < size {
			break
		}
	}
	return payIntent{}, ErrUnknown
}

// InitializeCharge registers the payment. There is no checkout to send the
// payer to.
func (p *CosmicForgePay) InitializeCharge(ctx context.Context, in ChargeRequest) (Initialized, error) {
	if in.Reference != "cf-"+in.IntentID {
		return Initialized{}, ErrMismatch
	}
	var out payIntent
	if e := p.call(ctx, http.MethodPost, "", in.Reference, map[string]any{"kind": "payment", "amount_minor": in.AmountMinor, "currency": in.Currency, "reference": in.Reference}, &out); e != nil {
		return Initialized{}, e
	}
	if out.ID == "" || out.Kind != "payment" || out.Mode != "sandbox" || out.Reference != in.Reference || out.AmountMinor != in.AmountMinor || out.Currency != in.Currency {
		return Initialized{}, ErrMismatch
	}
	return Initialized{Reference: out.Reference}, nil
}

func (p *CosmicForgePay) VerifyCharge(ctx context.Context, reference string) (Charge, error) {
	i, e := p.find(ctx, "payment", reference)
	if e != nil {
		return Charge{}, e
	}
	// The core carries no metadata; the reference is made of the intent's ID.
	c := Charge{Reference: i.Reference, IntentID: strings.TrimPrefix(i.Reference, "cf-"), AmountMinor: i.AmountMinor, Currency: i.Currency, Mode: "test", Merchant: p.merchant, State: "UNKNOWN_OUTCOME"}
	switch i.State {
	case "created":
		c.State = "PENDING"
	case "sandbox_confirmed":
		c.State = "VERIFIED_SUCCESS"
	}
	return c, nil
}

func (p *CosmicForgePay) CancelCharge(context.Context, string) error { return ErrUnsupported }

// ReceiveWebhook refuses everything: the core sends no callbacks, so nothing
// that claims to be one can be genuine.
func (p *CosmicForgePay) ReceiveWebhook([]byte, string) (Callback, error) {
	return Callback{}, ErrSignature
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
	if e = p.call(ctx, http.MethodPost, "", in.Reference, map[string]any{"kind": "refund", "amount_minor": in.AmountMinor, "currency": in.Currency, "reference": in.Reference, "payment_id": payment.ID}, &out); e != nil {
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
		e = p.call(ctx, http.MethodGet, "/"+url.PathEscape(in.ID), "", nil, &out)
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
	case "approval_pending", "approved":
		// Approval by the core's checker is not execution, and it executes none.
		in.State = "PROCESSING"
	case "rejected":
		// The checker refused before anything moved.
		in.State, in.NoEffectConfirmed = "CONFIRMED_FAILED", true
	}
	return in, nil
}
