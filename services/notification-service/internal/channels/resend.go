package channels

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// ResendConfig configures Resend, the selected email provider
// (https://resend.com/docs/api-reference/emails/send-email). The sender's
// domain must be verified in the Resend account, and the key should be limited
// to sending from that domain.
type ResendConfig struct {
	BaseURL  string // default https://api.resend.com
	APIKey   security.Secret
	From     string // address on the verified domain
	FromName string
	ReplyTo  string
	// Interval is the shortest time between two requests. Resend refuses more
	// than two requests a second on a new account.
	Interval   time.Duration
	HTTPClient *http.Client
	Timeout    time.Duration
}

const resendURL = "https://api.resend.com"

// Validate names the first setting that Resend would not accept.
func (c ResendConfig) Validate() error {
	u, err := url.Parse(c.BaseURL)
	switch {
	case err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && u.Scheme != "http":
		return errors.New("resend: invalid base URL")
	case !strings.HasPrefix(c.APIKey.Reveal(), "re_"):
		return errors.New("resend: an API key starting with re_ is required")
	case !bareAddress(c.From):
		return errors.New("resend: the sender must be one address on the verified domain")
	case c.ReplyTo != "" && !bareAddress(c.ReplyTo):
		return errors.New("resend: invalid reply-to address")
	case strings.ContainsAny(c.FromName, "\r\n<>"):
		return errors.New("resend: invalid sender name")
	}
	return nil
}

func bareAddress(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && a.Name == ""
}

// Resend sends email over HTTPS.
type Resend struct {
	cfg  ResendConfig
	mu   sync.Mutex
	next time.Time
}

// NewResend validates configuration.
func NewResend(cfg ResendConfig) (*Resend, error) {
	if cfg.BaseURL == "" {
		cfg.BaseURL = resendURL
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 15 * time.Second
	}
	client := http.Client{Timeout: cfg.Timeout}
	if cfg.HTTPClient != nil {
		client = *cfg.HTTPClient
	}
	// The key and the message are never repeated to an address that a redirect
	// names.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	cfg.HTTPClient = &client
	return &Resend{cfg: cfg}, nil
}

func (r *Resend) Name() string { return "resend" }

// wait keeps to the account's request rate.
func (r *Resend) wait(ctx context.Context) error {
	r.mu.Lock()
	now := time.Now()
	at := r.next
	if at.Before(now) {
		at = now
	}
	r.next = at.Add(r.cfg.Interval)
	r.mu.Unlock()
	if at.Equal(now) {
		return nil
	}
	t := time.NewTimer(at.Sub(now))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// SendEmail delivers one email. The delivery ID is the idempotency key, so a
// repeated attempt within 24 hours cannot reach the recipient twice.
func (r *Resend) SendEmail(ctx context.Context, m Message) (Result, error) {
	if !bareAddress(m.Destination) || strings.HasSuffix(strings.ToLower(m.Destination), ".invalid") {
		return Result{}, &Error{Kind: InvalidDestination, Code: "EMAIL_INVALID_ADDRESS", Err: errors.New("invalid recipient address")}
	}
	body := map[string]any{"from": (&mail.Address{Name: r.cfg.FromName, Address: r.cfg.From}).String(), "to": []string{m.Destination},
		"subject": m.Subject, "text": m.Body, "headers": map[string]string{"Auto-Submitted": "auto-generated"},
		// The tag finds the delivery again if a report overtakes the answer.
		"tags": []map[string]string{{"name": "delivery_id", "value": m.DeliveryID.String()}}}
	if m.HTML != "" {
		body["html"] = m.HTML
	}
	if r.cfg.ReplyTo != "" {
		body["reply_to"] = r.cfg.ReplyTo
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return Result{}, &Error{Kind: Permanent, Code: "EMAIL_REQUEST", Err: errors.New("message cannot be encoded")}
	}
	ctx, cancel := context.WithTimeout(ctx, r.cfg.Timeout)
	defer cancel()
	if err := r.wait(ctx); err != nil {
		return Result{}, &Error{Kind: Transient, Code: "EMAIL_PACED", Err: errors.New("no time left to send")}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(r.cfg.BaseURL, "/")+"/emails", bytes.NewReader(raw))
	if err != nil {
		return Result{}, &Error{Kind: Permanent, Code: "EMAIL_REQUEST", Err: errors.New("invalid base URL")}
	}
	req.Header.Set("Authorization", "Bearer "+r.cfg.APIKey.Reveal())
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", m.DeliveryID.String())
	req.Header.Set("User-Agent", "cosmicforge-realestate-notification")
	resp, err := r.cfg.HTTPClient.Do(req)
	if err != nil {
		return Result{}, &Error{Kind: Transient, Code: "EMAIL_NETWORK", Err: errors.New("request failed")}
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var out struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	_ = json.Unmarshal(answer, &out)
	if resp.StatusCode == http.StatusOK && out.ID != "" {
		return Result{ProviderMessageID: out.ID, HTTPStatus: resp.StatusCode, ProviderCode: "accepted"}, nil
	}
	return Result{}, resendError(resp, out.Name)
}

// resendError sorts Resend's documented refusals. The provider's own text is
// never logged: it can repeat the recipient's address.
func resendError(resp *http.Response, name string) *Error {
	e := &Error{Kind: Permanent, Code: "EMAIL_HTTP_" + strconv.Itoa(resp.StatusCode), HTTPStatus: resp.StatusCode, Err: fmt.Errorf("email status %d", resp.StatusCode)}
	if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n > 0 {
		e.RetryAfter = time.Duration(n) * time.Second
	}
	switch s := resp.StatusCode; {
	case s == http.StatusTooManyRequests:
		e.Kind, e.Code = Transient, "EMAIL_RATE_LIMITED"
		if name == "daily_quota_exceeded" || name == "monthly_quota_exceeded" {
			e.Code = "EMAIL_QUOTA_EXCEEDED"
		}
	case s == http.StatusConflict:
		e.Code = "EMAIL_IDEMPOTENCY"
		if name == "concurrent_idempotent_requests" {
			e.Kind = Transient
		}
	case s == http.StatusUnauthorized || s == http.StatusForbidden:
		// The key, the domain or the account needs somebody's attention. The
		// message stays queued for as long as it is worth sending.
		e.Kind, e.Code = Transient, "EMAIL_PROVIDER_CONFIGURATION"
	case s >= http.StatusInternalServerError || s == http.StatusRequestTimeout:
		e.Kind = Transient
	}
	return e
}
