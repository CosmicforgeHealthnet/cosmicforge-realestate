package channels

import (
	"bytes"
	"context"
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

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// TermiiConfig configures Termii, the selected SMS provider
// (https://developers.termii.com/messaging-api). Every Termii account has its
// own base URL, shown on its dashboard with the API key.
type TermiiConfig struct {
	BaseURL  string
	APIKey   security.Secret
	SenderID string // approved sender ID, 3 to 11 letters, digits or spaces
	// Route is "dnd" (transactional, the default) or "generic" (promotional).
	// Termii warns against sending codes by the generic route.
	Route      string
	HTTPClient *http.Client
	Timeout    time.Duration
}

var termiiSender = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ]{1,9}[A-Za-z0-9]$`)

// Validate names the first setting that Termii would not accept.
func (c TermiiConfig) Validate() error {
	u, err := url.Parse(c.BaseURL)
	switch {
	case err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && u.Scheme != "http":
		return errors.New("termii: the account's base URL is required")
	case c.APIKey.IsEmpty():
		return errors.New("termii: API key is required")
	case !termiiSender.MatchString(c.SenderID):
		return errors.New("termii: sender ID must be 3 to 11 letters, digits or spaces")
	case c.Route != "dnd" && c.Route != "generic":
		return errors.New("termii: route must be dnd or generic")
	}
	return nil
}

// Termii sends SMS.
type Termii struct{ cfg TermiiConfig }

// NewTermii validates configuration.
func NewTermii(cfg TermiiConfig) (*Termii, error) {
	if cfg.Route == "" {
		cfg.Route = "dnd"
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	client := http.Client{Timeout: cfg.Timeout}
	if cfg.HTTPClient != nil {
		client = *cfg.HTTPClient
	}
	// The API key travels in the body, so it is never repeated to an address
	// that a redirect names.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	cfg.HTTPClient = &client
	return &Termii{cfg: cfg}, nil
}

func (t *Termii) Name() string { return "termii" }

// SendSMS delivers one SMS.
func (t *Termii) SendSMS(ctx context.Context, m Message) (Result, error) {
	kind := "plain"
	for _, r := range m.Body {
		if r > 127 {
			kind = "unicode"
			break
		}
	}
	// Termii takes the international number without the plus sign.
	body, err := json.Marshal(map[string]string{"api_key": t.cfg.APIKey.Reveal(), "to": strings.TrimPrefix(m.Destination, "+"),
		"from": t.cfg.SenderID, "sms": m.Body, "type": kind, "channel": t.cfg.Route})
	if err != nil {
		return Result{}, &Error{Kind: Permanent, Code: "SMS_REQUEST", Err: errors.New("message cannot be encoded")}
	}
	ctx, cancel := context.WithTimeout(ctx, t.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(t.cfg.BaseURL, "/")+"/api/sms/send", bytes.NewReader(body))
	if err != nil {
		return Result{}, &Error{Kind: Permanent, Code: "SMS_REQUEST", Err: errors.New("invalid base URL")}
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := t.cfg.HTTPClient.Do(req)
	if err != nil {
		return Result{}, &Error{Kind: Transient, Code: "SMS_NETWORK", Err: errors.New("request failed")}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	// message_id_str keeps the digits that a number would lose.
	var out struct {
		Code    any    `json:"code"`
		ID      string `json:"message_id_str"`
		Message string `json:"message"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	_ = d.Decode(&out)
	if resp.StatusCode == http.StatusOK && out.Code == "ok" && out.ID != "" {
		return Result{ProviderMessageID: out.ID, HTTPStatus: resp.StatusCode, ProviderCode: "ok"}, nil
	}
	e := &Error{Kind: Permanent, Code: termiiCode(out.Message), HTTPStatus: resp.StatusCode, Err: fmt.Errorf("sms status %d", resp.StatusCode)}
	if e.Code == "" {
		e.Code = "SMS_HTTP_" + strconv.Itoa(resp.StatusCode)
	}
	if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n > 0 {
		e.RetryAfter = time.Duration(n) * time.Second
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError {
		e.Kind = Transient
	}
	return Result{}, e
}

// termiiCode names the documented refusals that somebody has to fix on the
// Termii dashboard. The provider's own text is never logged.
func termiiCode(message string) string {
	message = strings.ToLower(message)
	for _, known := range []struct{ text, code string }{
		{"insufficient balance", "SMS_INSUFFICIENT_BALANCE"},
		{"invalid sender id", "SMS_SENDER_NOT_APPROVED"},
		{"not set up on this route", "SMS_ROUTE_NOT_ACTIVE"},
		{"not active on your account", "SMS_ROUTE_NOT_ACTIVE"},
		{"account is not active", "SMS_ACCOUNT_NOT_ACTIVE"},
	} {
		if strings.Contains(message, known.text) {
			return known.code
		}
	}
	return ""
}
