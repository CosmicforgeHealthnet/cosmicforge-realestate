package enterprise

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/webhooks"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Version names the callback contract.
const Version = "2026-10-01"

func sum(s string) string { return security.SHA256Hex([]byte(s)) }

// sender signs and sends callbacks. Secrets are derived from one key, the
// webhook and its revision, so none is stored.
type sender struct {
	key    []byte
	client *webhooks.Client
}

// loopback answers every name with this machine. Only tests use it.
type loopback struct{}

func (loopback) LookupIPAddr(context.Context, string) ([]net.IPAddr, error) {
	return []net.IPAddr{{IP: net.IPv4(127, 0, 0, 1)}}, nil
}

func newSender(l *config.Loader) sender {
	if l == nil {
		return sender{}
	}
	key, err := base64.StdEncoding.DecodeString(l.Secret("PROFESSIONAL_WEBHOOK_SECRET_KEY", false).Reveal())
	if err != nil || len(key) != 32 {
		return sender{}
	}
	cfg := webhooks.ClientConfig{Environment: l.Environment(), ConnectTimeout: 3 * time.Second, TotalTimeout: 6 * time.Second}
	if ca := l.String("PROFESSIONAL_WEBHOOK_TEST_CA", ""); ca != "" && l.Environment() == config.EnvTest {
		cfg.RootCAs = x509.NewCertPool()
		cfg.RootCAs.AppendCertsFromPEM([]byte(ca))
		cfg.Resolver, cfg.AllowLoopbackForTests = loopback{}, true
	}
	client, err := webhooks.NewClient(cfg)
	if err != nil {
		return sender{}
	}
	return sender{key, client}
}

func (s sender) secret(id ids.ID, revision int) string {
	h := hmac.New(sha256.New, s.key)
	h.Write([]byte(id.String() + ":" + strconv.Itoa(revision)))
	return "whsec_" + hex.EncodeToString(h.Sum(nil))
}

func (s sender) post(c *core.C, h Webhook, id ids.ID, body string) (webhooks.Response, error) {
	at := strconv.FormatInt(c.Now().Unix(), 10)
	sign := func(revision int) string {
		k := hmac.New(sha256.New, []byte(s.secret(h.ID, revision)))
		k.Write([]byte(id.String() + "." + at + "." + body))
		return "v1=" + hex.EncodeToString(k.Sum(nil))
	}
	signature := sign(h.SecretRevision)
	if h.PreviousUntil != nil && c.Now().Before(*h.PreviousUntil) {
		signature += "," + sign(h.SecretRevision-1)
	}
	head := http.Header{}
	head.Set("CF-Webhook-Id", id.String())
	head.Set("CF-Webhook-Timestamp", at)
	head.Set("CF-Webhook-Version", Version)
	head.Set("CF-Webhook-Signature", signature)
	return s.client.Post(c, h.URL, head, []byte(body))
}

// Webhook is a callback address of an institution.
type Webhook struct {
	core.Base
	URL            string     `json:"url"`
	PortfolioIDs   []ids.ID   `json:"portfolio_ids"`
	Kinds          []string   `json:"kinds"`
	SecretRevision int        `json:"secret_revision"`
	PreviousUntil  *time.Time `json:"previous_until"`
	VerifiedAt     *time.Time `json:"verified_at"`
	CreatedBy      ids.ID     `json:"created_by"`
	Reason         string     `json:"reason"`
}

// WebhookSecret shows a signing secret to the person who asked for it.
type WebhookSecret struct {
	Webhook
	Secret string `json:"secret"`
}

// WebhookInput adds a callback address.
type WebhookInput struct {
	URL          string   `json:"url" schema:"required,min=12,max=500"`
	PortfolioIDs []ids.ID `json:"portfolio_ids" schema:"required,items=100"`
	Kinds        []string `json:"kinds" schema:"required,enum=row.assigned|row.accepted|row.delivered|row.completed|row.ended|row.unallocated|batch.finished,items=10"`
}

// Delivery is one callback and its attempts.
type Delivery struct {
	core.Base
	WebhookID     ids.ID     `json:"webhook_id"`
	EventID       ids.ID     `json:"event_id"`
	Kind          string     `json:"kind"`
	Payload       string     `json:"payload"`
	Attempts      int        `json:"attempts"`
	NextAttemptAt time.Time  `json:"next_attempt_at"`
	LastStatus    int        `json:"last_status"`
	LastError     string     `json:"last_error"`
	DeliveredAt   *time.Time `json:"delivered_at"`
	ReplayOf      *ids.ID    `json:"replay_of"`
}

func (m *Module) enabled() error {
	if m.hooks.client == nil {
		return core.Unavailable("Webhook delivery")
	}
	return nil
}

func (m *Module) createHook(c *core.C, in WebhookInput) (WebhookSecret, error) {
	if err := m.enabled(); err != nil {
		return WebhookSecret{}, err
	}
	if _, err := webhooks.CheckURL(in.URL); err != nil {
		return WebhookSecret{}, core.Bad("UNSAFE_ADDRESS", "Use a public https address.")
	}
	h := Webhook{Base: c.New("UNVERIFIED"), URL: in.URL, PortfolioIDs: in.PortfolioIDs, Kinds: in.Kinds, SecretRevision: 1, CreatedBy: c.P.Account}
	err := c.InTx(func() (err error) {
		if err = proprietor(c); err != nil {
			return err
		}
		if err = portfolios(c, in.PortfolioIDs); err != nil {
			return err
		}
		h, err = core.Insert(c, "webhooks", h)
		c.Audit("webhook.created", "webhook", h.ID, map[string]any{"kinds": h.Kinds, "portfolio_ids": h.PortfolioIDs})
		return err
	})
	return WebhookSecret{h, m.hooks.secret(h.ID, 1)}, err
}

func (m *Module) rotateHook(c *core.C, _ core.None) (WebhookSecret, error) {
	if err := m.enabled(); err != nil {
		return WebhookSecret{}, err
	}
	var h Webhook
	err := c.InTx(func() (err error) {
		if err = proprietor(c); err != nil {
			return err
		}
		if h, err = core.Lock[Webhook](c, "webhooks", "webhook", c.ID("id")); err != nil {
			return err
		}
		if h.State == "REVOKED" {
			return core.Refuse("WEBHOOK_REVOKED", "Create a new webhook.")
		}
		if h, err = core.Update[Webhook](c, "webhooks", h.ID, h.Version, core.Set{"secret_revision": h.SecretRevision + 1, "previous_until": c.Now().Add(overlap)}); err != nil {
			return err
		}
		c.Audit("webhook.rotated", "webhook", h.ID, map[string]any{"revision": h.SecretRevision})
		return nil
	})
	return WebhookSecret{h, m.hooks.secret(h.ID, h.SecretRevision)}, err
}

// verifyHook proves that the address belongs to somebody who holds the
// secret's side of the contract: it must return the challenge.
func (m *Module) verifyHook(c *core.C, _ core.None) (Webhook, error) {
	if err := m.enabled(); err != nil {
		return Webhook{}, err
	}
	if err := proprietor(c); err != nil {
		return Webhook{}, err
	}
	h, err := core.Own[Webhook](c, "webhooks", "webhook", c.ID("id"))
	if err != nil {
		return h, err
	}
	if h.State != "UNVERIFIED" {
		return h, core.Refuse("WEBHOOK_"+h.State, "The webhook is not waiting for verification.")
	}
	challenge := security.RandomToken(24)
	body, _ := json.Marshal(map[string]any{"type": "webhook.verification", "version": Version, "challenge": challenge}) // plain values always encode
	res, err := m.hooks.post(c, h, ids.New(), string(body))
	if err != nil {
		return h, core.Bad("CALLBACK_FAILED", "The address did not answer: %s.", webhooks.ClassOf(err))
	}
	if res.Status/100 != 2 || !strings.Contains(string(res.Body), challenge) {
		return h, core.Bad("CALLBACK_NOT_VERIFIED", "The address did not return the challenge.")
	}
	err = c.InTx(func() (err error) {
		h, err = core.Transition[Webhook](c, "webhooks", h.Base, "ACTIVE", core.Set{"verified_at": c.Now()})
		c.Audit("webhook.verified", "webhook", h.ID, nil)
		return err
	})
	return h, err
}

func revokeHook(c *core.C, in engagements.Reason) (Webhook, error) {
	h, err := core.Lock[Webhook](c, "webhooks", "webhook", c.ID("id"))
	if err != nil {
		return h, err
	}
	if !chief(c) {
		return h, core.Denied("PROPRIETOR_ONLY", "The organisation's representative manages integrations.")
	}
	if h, err = core.Transition[Webhook](c, "webhooks", h.Base, "REVOKED", core.Set{"reason": in.Reason}); err != nil {
		return h, err
	}
	c.Audit("webhook.revoked", "webhook", h.ID, map[string]any{"reason": in.Reason})
	_, err = c.Exec(`UPDATE webhook_deliveries SET state='CANCELLED',version=version+1,updated_at=now() WHERE webhook_id=$1 AND state='PENDING'`, h.ID)
	return h, err
}

func listDeliveries(c *core.C) (core.Page[Delivery], error) {
	h, err := core.Own[Webhook](c, "webhooks", "webhook", c.ID("id"))
	if err != nil {
		return core.Page[Delivery]{}, err
	}
	if err = proprietor(c); err != nil {
		return core.Page[Delivery]{}, err
	}
	return core.List[Delivery](c, "webhook_deliveries", "webhook_id=$1", h.ID)
}

// replay sends an event again under a new delivery. The event keeps its id,
// so the receiver can see that it is not new.
func replay(c *core.C, _ core.None) (Delivery, error) {
	d, err := core.Lock[Delivery](c, "webhook_deliveries", "delivery", c.ID("id"))
	if err != nil {
		return d, err
	}
	if err = proprietor(c); err != nil {
		return d, err
	}
	h, err := core.Own[Webhook](c, "webhooks", "webhook", d.WebhookID)
	if err != nil {
		return d, err
	}
	if h.State != "ACTIVE" || d.State == "PENDING" {
		return d, core.Refuse("NOT_REPLAYABLE", "Only a finished delivery of an active webhook can be sent again.")
	}
	n := Delivery{Base: c.New("PENDING"), WebhookID: d.WebhookID, EventID: d.EventID, Kind: d.Kind, Payload: d.Payload, NextAttemptAt: c.Now(), ReplayOf: &d.ID}
	c.Audit("webhook.replayed", "webhook_delivery", n.ID, map[string]any{"replay_of": d.ID})
	return core.Insert(c, "webhook_deliveries", n)
}

// enqueue stores one event for every webhook that wants it.
func enqueue(c *core.C, workspace, portfolio ids.ID, kind string, data map[string]any) error {
	list, err := core.All[key](c, `webhooks WHERE workspace_id=$1 AND state='ACTIVE' AND $2=ANY(portfolio_ids) AND $3=ANY(kinds) LIMIT 50`, workspace, portfolio, kind)
	if err != nil || len(list) == 0 {
		return err
	}
	event := ids.New()
	body, err := json.Marshal(map[string]any{"id": event, "type": kind, "version": Version, "created_at": c.Now().UTC(), "portfolio_id": portfolio, "data": data})
	if err != nil {
		return err
	}
	for _, h := range list {
		if _, err = core.Insert(c, "webhook_deliveries", Delivery{Base: core.Base{ID: ids.New(), WorkspaceID: workspace, State: "PENDING"}, WebhookID: h.ID, EventID: event, Kind: kind, Payload: string(body), NextAttemptAt: c.Now()}); err != nil {
			return err
		}
	}
	return nil
}

var backoff = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour}

// Deliver sends due callbacks. A delivery is claimed before it is sent, so a
// crash can repeat it but never lose it; the event id shows the repetition.
func (m *Module) Deliver(c *core.C) error {
	if m.enabled() != nil {
		return nil
	}
	end := c.Now().Add(time.Minute)
	for c.Now().Before(end) {
		var d Delivery
		var h Webhook
		err := c.InTx(func() error {
			list, err := core.All[Delivery](c, `webhook_deliveries WHERE state='PENDING' AND next_attempt_at<=$1 ORDER BY next_attempt_at LIMIT 1 FOR UPDATE SKIP LOCKED`, c.Now())
			if err != nil || len(list) == 0 {
				return err
			}
			d = list[0]
			if h, err = core.One[Webhook](c, "webhook", `webhooks WHERE id=$1`, d.WebhookID); err != nil {
				return err
			}
			ok, err := c.Exists(standing, d.WorkspaceID, c.Now())
			if err != nil {
				return err
			}
			if h.State != "ACTIVE" || !ok {
				d, err = core.Transition[Delivery](c, "webhook_deliveries", d.Base, "CANCELLED", core.Set{"last_error": "NOT_AUTHORISED"})
				return err
			}
			d, err = core.Update[Delivery](c, "webhook_deliveries", d.ID, d.Version, core.Set{"attempts": d.Attempts + 1, "next_attempt_at": c.Now().Add(2 * time.Minute)})
			return err
		})
		if err != nil || d.ID.IsZero() {
			return err
		}
		if d.State != "PENDING" {
			continue
		}
		res, fail := m.hooks.post(c, h, d.ID, d.Payload)
		if err = c.InTx(func() error { return settle(c, d, res.Status, fail) }); err != nil {
			return err
		}
	}
	return nil
}

func settle(c *core.C, d Delivery, status int, fail error) error {
	now, err := core.One[Delivery](c, "delivery", `webhook_deliveries WHERE id=$1 FOR UPDATE`, d.ID)
	if err != nil || now.State != "PENDING" { // revoked while it was on its way
		return err
	}
	set := core.Set{"last_status": status, "last_error": ""}
	if fail == nil && status/100 == 2 {
		set["delivered_at"] = c.Now()
		_, err = core.Transition[Delivery](c, "webhook_deliveries", now.Base, "DELIVERED", set)
		return err
	}
	if set["last_error"] = "HTTP_" + strconv.Itoa(status); fail != nil {
		set["last_error"] = webhooks.ClassOf(fail)
	}
	if now.Attempts > len(backoff) {
		_, err = core.Transition[Delivery](c, "webhook_deliveries", now.Base, "DEAD", set)
		return err
	}
	set["next_attempt_at"] = c.Now().Add(backoff[now.Attempts-1])
	_, err = core.Update[Delivery](c, "webhook_deliveries", now.ID, now.Version, set)
	return err
}
