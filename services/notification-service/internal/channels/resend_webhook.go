package channels

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// ErrWebhookSignature is the only thing a caller learns about a refused report.
var ErrWebhookSignature = errors.New("webhook signature refused")

const webhookAge = 5 * time.Minute

// ReceiptReader authenticates one provider's delivery reports.
type ReceiptReader interface {
	Name() string
	ReadReceipt(h http.Header, body []byte, now time.Time) (Receipt, error)
}

// Receipt is what a provider reports about a message it accepted earlier.
type Receipt struct {
	EventID           string
	ProviderMessageID string
	DeliveryID        ids.ID // from the tag; zero when absent
	Type              string // the provider's event name
	Status            string // DELAYED, DELIVERED, BOUNCED, FAILED, COMPLAINED or "" when it has no meaning here
	Permanent         bool   // the address does not work (bounces only)
	At                time.Time
}

// ResendReceipts reads Resend webhooks. Resend signs them the Svix way.
type ResendReceipts struct{ key []byte }

// NewResendReceipts takes the endpoint's signing secret (whsec_...).
func NewResendReceipts(secret security.Secret) (*ResendReceipts, error) {
	raw, ok := strings.CutPrefix(secret.Reveal(), "whsec_")
	key, err := base64.StdEncoding.DecodeString(raw)
	if !ok || err != nil || len(key) < 16 {
		return nil, errors.New("resend: the webhook secret must be the endpoint's whsec_ signing secret")
	}
	return &ResendReceipts{key: key}, nil
}

func (r *ResendReceipts) Name() string { return "resend" }

// ReadReceipt checks the signature over the exact bytes, then reads the report.
func (r *ResendReceipts) ReadReceipt(h http.Header, body []byte, now time.Time) (Receipt, error) {
	id, stamp := h.Get("Svix-Id"), h.Get("Svix-Timestamp")
	sec, err := strconv.ParseInt(stamp, 10, 64)
	if id == "" || len(id) > 200 || err != nil {
		return Receipt{}, ErrWebhookSignature
	}
	if age := now.Sub(time.Unix(sec, 0)); age > webhookAge || age < -webhookAge {
		return Receipt{}, ErrWebhookSignature
	}
	mac := hmac.New(sha256.New, r.key)
	mac.Write([]byte(id + "." + stamp + "."))
	mac.Write(body)
	want, valid := mac.Sum(nil), false
	// Several signatures are present while a secret is being replaced.
	for _, s := range strings.Fields(h.Get("Svix-Signature")) {
		version, value, _ := strings.Cut(s, ",")
		got, err := base64.StdEncoding.DecodeString(value)
		if version == "v1" && err == nil && hmac.Equal(got, want) {
			valid = true
		}
	}
	if !valid {
		return Receipt{}, ErrWebhookSignature
	}
	var in struct {
		Type      string    `json:"type"`
		CreatedAt time.Time `json:"created_at"`
		Data      struct {
			EmailID string          `json:"email_id"`
			Tags    json.RawMessage `json:"tags"`
			Bounce  struct {
				Type string `json:"type"`
			} `json:"bounce"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &in); err != nil || in.Type == "" || len(in.Type) > 100 || len(in.Data.EmailID) > 200 {
		return Receipt{}, errors.New("webhook body cannot be read")
	}
	out := Receipt{EventID: id, ProviderMessageID: in.Data.EmailID, Type: in.Type, At: in.CreatedAt}
	if out.At.IsZero() || out.At.After(now) {
		out.At = now
	}
	var tags map[string]string
	if json.Unmarshal(in.Data.Tags, &tags) == nil {
		if d, err := ids.ParseV7(tags["delivery_id"]); err == nil {
			out.DeliveryID = d
		}
	}
	switch in.Type {
	case "email.delivered":
		out.Status = "DELIVERED"
	case "email.delivery_delayed":
		out.Status = "DELAYED"
	case "email.bounced":
		out.Status, out.Permanent = "BOUNCED", in.Data.Bounce.Type == "Permanent"
	case "email.complained":
		out.Status = "COMPLAINED"
	case "email.failed", "email.suppressed":
		out.Status = "FAILED"
	}
	return out, nil
}
