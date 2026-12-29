package channels

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// The answers follow Resend's documentation; nothing leaves this machine.
func TestResend(t *testing.T) {
	var redirected bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected = true }))
	defer other.Close()
	id := ids.New()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			From, Subject, Text, HTML string
			To                        []string
			ReplyTo                   string `json:"reply_to"`
			Tags                      []struct{ Name, Value string }
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || r.Method != "POST" || r.URL.String() != "/emails" || len(in.To) != 1 {
			t.Errorf("bad request %s %s %v", r.Method, r.URL, err)
			return
		}
		if r.Header.Get("Authorization") != "Bearer re_key" || r.Header.Get("Idempotency-Key") != id.String() || r.Header.Get("User-Agent") == "" ||
			in.From != `"CosmicForge Real Estate" <no-reply@example.com>` || in.ReplyTo != "help@example.com" || in.Subject != "Your code" || in.Text != "123456" ||
			in.HTML != "<b>123456</b>" || len(in.Tags) != 1 || in.Tags[0].Name != "delivery_id" || in.Tags[0].Value != id.String() {
			t.Errorf("message %+v", in)
		}
		user, _, _ := strings.Cut(in.To[0], "@")
		status, name, _ := strings.Cut(user, "-")
		code, _ := strconv.Atoi(status)
		switch {
		case code == 307:
			http.Redirect(w, r, other.URL, code)
		case user == "empty":
			_, _ = io.WriteString(w, `{}`)
		case code == 0:
			_, _ = io.WriteString(w, `{"id":"49a3999c-0ce1-4ea6-ab68-afcd6dc2e794"}`)
		default:
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(code)
			_, _ = io.WriteString(w, `{"name":"`+name+`","message":"about `+in.To[0]+` re_key"}`)
		}
	}))
	defer srv.Close()
	p, err := NewResend(ResendConfig{BaseURL: srv.URL + "/", APIKey: security.NewSecret("re_key"), From: "no-reply@example.com", FromName: "CosmicForge Real Estate", ReplyTo: "help@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	send := func(user string) (Result, error) {
		return p.SendEmail(context.Background(), Message{DeliveryID: id, Destination: user + "@example.org", Subject: "Your code", Body: "123456", HTML: "<b>123456</b>"})
	}
	if r, err := send("ada"); err != nil || r.ProviderMessageID != "49a3999c-0ce1-4ea6-ab68-afcd6dc2e794" {
		t.Fatalf("%+v %v", r, err)
	}
	for user, want := range map[string]struct {
		kind Kind
		code string
	}{
		"429-rate_limit_exceeded": {Transient, "EMAIL_RATE_LIMITED"}, "429-daily_quota_exceeded": {Transient, "EMAIL_QUOTA_EXCEEDED"},
		"409-concurrent_idempotent_requests": {Transient, "EMAIL_IDEMPOTENCY"}, "409-invalid_idempotent_request": {Permanent, "EMAIL_IDEMPOTENCY"},
		"401-missing_api_key": {Transient, "EMAIL_PROVIDER_CONFIGURATION"}, "403-validation_error": {Transient, "EMAIL_PROVIDER_CONFIGURATION"},
		"422-validation_error": {Permanent, "EMAIL_HTTP_422"}, "500-application_error": {Transient, "EMAIL_HTTP_500"},
		"307": {Permanent, "EMAIL_HTTP_307"}, "empty": {Permanent, "EMAIL_HTTP_200"},
	} {
		_, err := send(user)
		e := Classify(err)
		if err == nil || e.Kind != want.kind || e.Code != want.code || strings.Contains(err.Error(), "example.org") || strings.Contains(err.Error(), "re_key") {
			t.Errorf("%s: %+v", user, e)
		}
		if e.HTTPStatus == 429 && e.RetryAfter != 7*time.Second {
			t.Errorf("%s: retry after %v", user, e.RetryAfter)
		}
	}
	if redirected {
		t.Fatal("the key followed a redirect")
	}
	for _, to := range []string{"nobody@test.invalid", "Ada <ada@example.org>", "x", "a@example.org,b@example.org"} {
		if _, err := p.SendEmail(context.Background(), Message{DeliveryID: id, Destination: to}); Classify(err).Kind != InvalidDestination {
			t.Errorf("%s accepted", to)
		}
	}
	for _, c := range []ResendConfig{{APIKey: security.NewSecret("key"), From: "a@example.com"}, {APIKey: security.NewSecret("re_1"), From: "Ada <a@example.com>"},
		{APIKey: security.NewSecret("re_1"), From: "a@example.com", FromName: "A\r\nBcc: x"}, {APIKey: security.NewSecret("re_1"), From: "a@example.com", BaseURL: "https://u:p@x"}} {
		if _, err := NewResend(c); err == nil {
			t.Errorf("accepted %+v", c)
		}
	}
	// The account's rate is kept, and a message that cannot be sent in time is
	// tried again later.
	p.cfg.Interval = 60 * time.Millisecond
	start := time.Now()
	for range 3 {
		if _, err := send("ada"); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < 120*time.Millisecond {
		t.Fatalf("three requests in %v", d)
	}
	p.cfg.Interval, p.cfg.Timeout = time.Hour, 20*time.Millisecond
	_, _ = send("ada")
	if _, err := send("ada"); Classify(err).Code != "EMAIL_PACED" || Classify(err).Kind != Transient {
		t.Fatal(err)
	}
}

func TestResendReceipts(t *testing.T) {
	key := []byte("0123456789abcdef01234567")
	r, err := NewResendReceipts(security.NewSecret("whsec_" + base64.StdEncoding.EncodeToString(key)))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_790_000_000, 0)
	d := ids.New()
	body := `{"type":"email.bounced","created_at":"2026-09-01T00:00:00.000Z","data":{"email_id":"m1","to":["ada@example.org"],"tags":{"delivery_id":"` + d.String() + `"},"bounce":{"type":"Permanent"}}}`
	read := func(age time.Duration, body, signed string, k []byte, prefix string) (Receipt, error) {
		stamp := strconv.FormatInt(now.Add(-age).Unix(), 10)
		mac := hmac.New(sha256.New, k)
		mac.Write([]byte("evt_1." + stamp + "." + signed))
		h := http.Header{}
		h.Set("svix-id", "evt_1")
		h.Set("svix-timestamp", stamp)
		h.Set("svix-signature", "v1,b2xkIHNpZ25hdHVyZQ== "+prefix+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
		return r.ReadReceipt(h, []byte(body), now)
	}
	got, err := read(time.Minute, body, body, key, "v1,")
	if err != nil || got.EventID != "evt_1" || got.ProviderMessageID != "m1" || got.DeliveryID != d || got.Status != "BOUNCED" || !got.Permanent || got.At.Year() != 2026 {
		t.Fatalf("%+v %v", got, err)
	}
	for name, try := range map[string]func() (Receipt, error){
		"old":           func() (Receipt, error) { return read(6*time.Minute, body, body, key, "v1,") },
		"future":        func() (Receipt, error) { return read(-6*time.Minute, body, body, key, "v1,") },
		"changed":       func() (Receipt, error) { return read(0, body+" ", body, key, "v1,") },
		"other key":     func() (Receipt, error) { return read(0, body, body, []byte("another key of some length"), "v1,") },
		"other version": func() (Receipt, error) { return read(0, body, body, key, "v2,") },
		"unsigned":      func() (Receipt, error) { return r.ReadReceipt(http.Header{}, []byte(body), now) },
	} {
		if _, err := try(); !errors.Is(err, ErrWebhookSignature) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for event, want := range map[string]string{"email.sent": "", "email.opened": "", "email.delivered": "DELIVERED", "email.delivery_delayed": "DELAYED", "email.complained": "COMPLAINED", "email.failed": "FAILED"} {
		b := `{"type":"` + event + `","data":{"email_id":"m1","tags":[]}}`
		if got, err := read(0, b, b, key, "v1,"); err != nil || got.Status != want || !got.DeliveryID.IsZero() || !got.At.Equal(now) {
			t.Errorf("%s: %+v %v", event, got, err)
		}
	}
	for _, s := range []string{"", "whsec_", "whsec_!!", "abc", "whsec_YWJj"} {
		if _, err := NewResendReceipts(security.NewSecret(s)); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}
