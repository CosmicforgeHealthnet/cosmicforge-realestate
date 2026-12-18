package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"testing"
)

func TestProviderActivityTemplates(t *testing.T) {
	h := newHarness(t)
	recipient := ids.New()
	prefs := "/internal/v1/notifications/recipients/artisan/" + recipient.String() + "/preferences"
	if r := h.do(call{method: "PUT", path: prefs, as: platform.ArtisanService, body: map[string]any{"preferences": []map[string]any{{"category": "ACTIVITY", "channel": "EMAIL", "enabled": false}}}}); r.status != 200 {
		t.Fatal(r.status, string(r.body))
	}
	templates := map[string]string{
		"publication": "TRANSACTIONAL", "staff": "ACCOUNT", "rfq": "ACTIVITY", "attendance": "TRANSACTIONAL",
		"role":        "ACCOUNT",
		"stock":       "ACTIVITY",
		"order":       "TRANSACTIONAL",
		"payment":     "TRANSACTIONAL",
		"delivery":    "TRANSACTIONAL",
		"production":  "ACTIVITY",
		"rental":      "TRANSACTIONAL",
		"quote":       "ACTIVITY",
		"job":         "TRANSACTIONAL",
		"recurring":   "ACTIVITY",
		"warranty":    "TRANSACTIONAL",
		"incident":    "SECURITY",
		"dispute":     "TRANSACTIONAL",
		"recall":      "SECURITY",
		"privacy":     "ACCOUNT",
		"security":    "SECURITY",
		"maintenance": "ACTIVITY",
	}
	sent := 0
	var id ids.ID
	var reference string
	for key, category := range templates {
		ref := ids.New().String()
		req := map[string]any{"recipient": map[string]any{"recipient_domain": "artisan", "recipient_id": recipient}, "caller_reference": ref, "channels": []string{"EMAIL", "PUSH"}, "template_key": "artisan.provider_" + key, "variables": map[string]string{}, "destinations": map[string]string{"email": "worker@example.test"}}
		post := func(svc platform.Service) result {
			return h.do(call{method: "POST", path: "/internal/v1/notifications", as: svc, key: ref, body: req})
		}
		if r := post(platform.PaymentService); r.status != 403 {
			t.Fatalf("untrusted producer %d %s", r.status, r.body)
		}
		var first notification
		for range 2 {
			r := post(platform.ArtisanService)
			if r.status != 202 {
				t.Fatal(key, r.status, string(r.body))
			}
			var n notification
			r.data(t, &n)
			if n.Critical != (category == "SECURITY") || n.Category != category || n.suppressed("PUSH") != "NO_ACTIVE_PUSH_ENDPOINT" || n.NotificationID.ValidateV7() != nil || !first.NotificationID.IsZero() && n.NotificationID != first.NotificationID {
				t.Fatal(key, n)
			}
			if category == "ACTIVITY" && n.suppressed("EMAIL") != "PREFERENCE_DISABLED" {
				t.Fatal(n)
			}
			first = n
		}
		if category != "ACTIVITY" {
			sent++
			if key == "warranty" {
				id = first.NotificationID
				reference = ref
			}
		}
	}
	h.dispatch()
	get := func(svc platform.Service) result {
		return h.do(call{method: "GET", path: "/internal/v1/notifications/" + id.String(), as: svc})
	}
	if r := get(platform.MarketplaceService); r.status != 404 {
		t.Fatal(r.status, string(r.body))
	}
	r := get(platform.ArtisanService)
	if r.status != 200 {
		t.Fatal(r.status, string(r.body))
	}
	var d struct {
		notification
		Ref       string `json:"caller_reference"`
		Caller    string `json:"requested_by_service"`
		Template  string `json:"template_key"`
		Recipient struct {
			ID     ids.ID `json:"recipient_id"`
			Domain string `json:"recipient_domain"`
		} `json:"recipient"`
	}
	r.data(t, &d)
	if d.NotificationID != id || d.Caller != string(platform.ArtisanService) || d.Recipient.ID != recipient || d.Recipient.Domain != "artisan" || d.Ref != reference || d.Template != "artisan.provider_warranty" || d.Category != "TRANSACTIONAL" || len(d.Deliveries) != 1 || d.Deliveries[0].Status != "SENT" {
		t.Fatal(string(r.body))
	}

	if got := len(h.email.Sent()); got != sent {
		t.Fatal(got, sent)
	}
}
