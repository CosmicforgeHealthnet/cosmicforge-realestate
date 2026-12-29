package integration

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/notification-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/notification-service/internal/channels"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/notification-service/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/logging"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// TestEmailReceipts sends through the real adapter to a local stand-in for
// Resend and reports back over the signed route.
func TestEmailReceipts(t *testing.T) {
	h := newHarness(t)
	sent := 0
	mail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		sent++
		_, _ = fmt.Fprintf(w, `{"id":"msg-%d"}`, sent)
	}))
	defer mail.Close()
	key := []byte("a test signing key, 32 bytes long")
	provider, err := channels.NewResend(channels.ResendConfig{BaseURL: mail.URL, APIKey: security.NewSecret("re_test"), From: "no-reply@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	reader, err := channels.NewResendReceipts(security.NewSecret("whsec_" + base64.StdEncoding.EncodeToString(key)))
	if err != nil {
		t.Fatal(err)
	}
	without := h.do(call{method: "POST", path: "/webhooks/v1/resend/events", as: platform.APIGateway, gateway: true, body: map[string]any{}})
	if without.status != 404 {
		t.Fatalf("the route must not exist without a signing secret: %d", without.status)
	}
	h.srv.Close()
	h.app.Close()
	h.app, err = app.Build(context.Background(), h.app.Cfg, logging.Discard(), app.Overrides{Receipts: reader, Now: h.clock.now, Jitter: func(time.Duration) time.Duration { return 0 },
		Senders: channels.Registry{domain.ChannelEmail: channels.Email(provider)}})
	if err != nil {
		t.Fatal(err)
	}
	h.srv = httptest.NewServer(h.app.Router)
	t.Cleanup(func() { h.srv.Close(); h.app.Close() })

	events := 0
	report := func(id, body string, signer []byte, from platform.Service) (int, string) {
		stamp := strconv.FormatInt(h.clock.now().Unix(), 10)
		mac := hmac.New(sha256.New, signer)
		mac.Write([]byte(id + "." + stamp + "." + body))
		req, _ := http.NewRequest("POST", h.srv.URL+"/webhooks/v1/resend/events", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Svix-Id", id)
		req.Header.Set("Svix-Timestamp", stamp)
		req.Header.Set("Svix-Signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
		tok, err := h.signers[from].Token(context.Background(), string(platform.NotificationService))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Service-Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	happened := func(kind, message, extra, want string) {
		t.Helper()
		events++
		body := `{"type":"email.` + kind + `","data":{"email_id":"` + message + `"` + extra + `}}`
		if code, out := report(fmt.Sprintf("evt_%d", events), body, key, platform.APIGateway); code != 200 || out != `{"data":{"status":"`+want+`"}}` {
			t.Fatalf("%s: %d %s", kind, code, out)
		}
	}
	u := newUser()
	send := func(body map[string]any) (notification, string) {
		t.Helper()
		n := h.mustSend(u, body)
		h.dispatch()
		return h.get(n.NotificationID), fmt.Sprintf("msg-%d", sent)
	}
	optional := func() map[string]any {
		b := activity("News", "Something happened")
		b["channels"] = []string{"EMAIL"}
		return b
	}
	state := func(n notification) string { t.Helper(); return h.get(n.NotificationID).Deliveries[0].ReceiptStatus }

	first, id := send(optional())
	if first.Deliveries[0].Status != "SENT" || state(first) != "NONE" {
		t.Fatalf("acceptance is not delivery: %+v", first)
	}
	body := `{"type":"email.delivered","data":{"email_id":"` + id + `"}}`
	if code, _ := report("evt_forged", body, []byte("not the signing key at all"), platform.APIGateway); code != 401 {
		t.Fatalf("forged report: %d", code)
	}
	if code, _ := report("evt_direct", body, key, platform.MarketplaceService); code != 403 {
		t.Fatalf("report that bypassed the gateway: %d", code)
	}
	happened("delivery_delayed", id, "", "APPLIED")
	happened("delivered", id, "", "APPLIED")
	happened("delivery_delayed", id, "", "RECORDED")
	happened("sent", id, "", "IGNORED")
	happened("delivered", "another-environment", "", "IGNORED")
	happened("delivered", "early", `,"tags":{"delivery_id":"`+first.Deliveries[0].DeliveryID.String()+`"}`, "RECORDED")
	if code, out := report("evt_2", body, key, platform.APIGateway); code != 200 || out != `{"data":{"status":"DUPLICATE"}}` {
		t.Fatalf("repeated report: %d %s", code, out)
	}
	if state(first) != "DELIVERED" {
		t.Fatal(state(first))
	}

	// One temporary bounce changes nothing. The second stops optional mail.
	_, id = send(optional())
	happened("bounced", id, `,"bounce":{"type":"Transient"}`, "APPLIED")
	n, id := send(optional())
	if n.suppressed("EMAIL") != "" {
		t.Fatal("one temporary bounce must not suppress")
	}
	waiting := h.mustSend(u, optional())
	happened("bounced", id, `,"bounce":{"type":"Transient"}`, "APPLIED")
	if h.dispatch(); *h.get(waiting.NotificationID).Deliveries[0].LastErrorCode != "ADDRESS_SUPPRESSED" {
		t.Fatal("a waiting optional message was still sent")
	}
	if n, _ = send(optional()); n.suppressed("EMAIL") != "ADDRESS_SUPPRESSED" || len(n.Deliveries) != 0 {
		t.Fatalf("%+v", n)
	}
	// Security mail is always tried. Its delivery shows that the address works.
	n, id = send(alert("EMAIL"))
	if n.Deliveries[0].Status != "SENT" {
		t.Fatalf("%+v", n)
	}
	h.clock.advance(time.Minute)
	happened("delivered", id, "", "APPLIED")
	n, id = send(optional())
	if len(n.Deliveries) != 1 {
		t.Fatalf("not released: %+v", n)
	}
	// A complaint lasts until the person turns email on again.
	happened("complained", id, "", "APPLIED")
	_, critical := send(alert("EMAIL"))
	h.clock.advance(time.Minute)
	happened("delivered", critical, "", "APPLIED")
	if n, _ = send(optional()); n.suppressed("EMAIL") != "ADDRESS_SUPPRESSED" {
		t.Fatalf("%+v", n)
	}
	on := h.do(call{method: "PUT", path: "/api/v1/notifications/preferences", as: platform.APIGateway, gateway: true, actor: u.actor,
		body: map[string]any{"preferences": []map[string]any{{"category": "ACTIVITY", "channel": "EMAIL", "enabled": true}}}})
	if on.status != 200 {
		t.Fatalf("%d %s", on.status, on.body)
	}
	if n, _ = send(optional()); len(n.Deliveries) != 1 {
		t.Fatalf("%+v", n)
	}
	if h.count(`SELECT count(*) FROM audit_events WHERE action IN ('notification.email_suppressed','notification.email_released')`) != 3 {
		t.Fatal("suppression changes are not audited")
	}
	h.clock.advance(40 * 24 * time.Hour)
	if gone, err := h.app.Service.PurgeReceipts(context.Background()); err != nil || gone == 0 || state(first) != "DELIVERED" {
		t.Fatal(gone, err)
	}
}
