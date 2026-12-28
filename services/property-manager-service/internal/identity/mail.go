package identity

import (
	"context"
	"errors"
	"net/http"
	"time"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Templates seeded by notification-service (00002_seed_templates.sql).
const (
	TemplateVerificationCode = "account.verification_code" // variable: code
	TemplateSecurityAlert    = "account.security_alert"    // variable: event
)

// Mail is one message to an account, by email or SMS. Delivery is owned by notification-service:
// acceptance is not delivery, and this service never claims delivery.
type Mail struct {
	AccountID   ids.ID
	Channel     string // EMAIL or SMS
	Destination string
	Template    string
	Variables   map[string]string
	// Key makes retries of the same message idempotent at notification-service.
	Key string
	// Reference is an opaque caller reference (never the code).
	Reference string
}

// Mailer sends mail through notification-service.
type Mailer interface {
	Send(ctx context.Context, m Mail) (notificationID ids.ID, err error)
}

// ErrDefinite marks a rejection that a retry with the same request cannot fix.
var ErrDefinite = errors.New("identity: mail request rejected")

// NotificationMailer implements Mailer over the notification-service
// internal API (POST /internal/v1/notifications).
type NotificationMailer struct{ c *httpx.Client }

// NewNotificationMailer builds a client authenticated with service tokens.
func NewNotificationMailer(baseURL string, tokens httpx.TokenSource) (*NotificationMailer, error) {
	c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: baseURL, Audience: string(platform.NotificationService), Tokens: tokens, Timeout: 8 * time.Second, MaxAttempts: 2})
	if err != nil {
		return nil, err
	}
	return &NotificationMailer{c: c}, nil
}

type sendRequest struct {
	Recipient struct {
		Domain string `json:"recipient_domain"`
		ID     ids.ID `json:"recipient_id"`
	} `json:"recipient"`
	TemplateKey  string            `json:"template_key"`
	Channels     []string          `json:"channels"`
	Variables    map[string]string `json:"variables"`
	Destinations struct {
		Email string `json:"email,omitempty"`
		Phone string `json:"phone,omitempty"`
	} `json:"destinations"`
	CallerReference string `json:"caller_reference,omitempty"`
}

// Send implements Mailer.
func (n *NotificationMailer) Send(ctx context.Context, m Mail) (ids.ID, error) {
	var req sendRequest
	req.Recipient.Domain, req.Recipient.ID = string(platform.DomainPropertyManager), m.AccountID
	req.TemplateKey, req.Channels, req.Variables, req.CallerReference = m.Template, []string{m.Channel}, m.Variables, m.Reference
	if m.Channel == "SMS" {
		req.Destinations.Phone = m.Destination
	} else {
		req.Destinations.Email = m.Destination
	}
	var out struct {
		Data struct {
			NotificationID ids.ID `json:"notification_id"`
		} `json:"data"`
	}
	err := n.c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/notifications", Body: req, IdempotencyKey: m.Key}, &out)
	var re *httpx.RemoteError
	if errors.As(err, &re) && re.Status >= 400 && re.Status < 500 && re.Status != 408 && re.Status != 429 && re.Code != "IDEMPOTENCY_IN_PROGRESS" {
		return ids.Nil, errors.Join(ErrDefinite, err)
	}
	return out.Data.NotificationID, err
}

// Status reads a notification back from notification-service: DELIVERED
// once a delivery was sent, FAILED when every delivery failed for good,
// otherwise PENDING.
func (n *NotificationMailer) Status(ctx context.Context, id ids.ID) (string, error) {
	var out struct {
		Data struct {
			Deliveries []struct {
				Status string `json:"status"`
			} `json:"deliveries"`
		} `json:"data"`
	}
	if err := n.c.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/notifications/" + id.String()}, &out); err != nil {
		return "", err
	}
	failed := 0
	for _, d := range out.Data.Deliveries {
		switch d.Status {
		case "SENT":
			return "DELIVERED", nil
		case "FAILED_FINAL":
			failed++
		}
	}
	if len(out.Data.Deliveries) > 0 && failed == len(out.Data.Deliveries) {
		return "FAILED", nil
	}
	return "PENDING", nil
}
