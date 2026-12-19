package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"testing"
)

func TestMarketplaceVisitAndRecallTemplates(t *testing.T) {
	h := newHarness(t)
	customer := newUser()
	customer.actor.ActorDomain = platform.DomainMarketplace
	h.registerDevice(customer, "market-device-12345-abcdef")
	prefs := "/internal/v1/notifications/recipients/marketplace/" + customer.id.String() + "/preferences"
	if r := h.do(call{method: "PUT", path: prefs, as: platform.MarketplaceService, body: map[string]any{"preferences": []map[string]any{{"category": "ACTIVITY", "channel": "PUSH", "enabled": false}}}}); r.status != 200 {
		t.Fatal(r.status, string(r.body))
	}
	for _, name := range []string{"visit_due", "visit_status", "visit_missed", "visit_team", "product_recall", "provider_restriction"} {
		ref := ids.New().String()
		req := map[string]any{"recipient": map[string]any{"recipient_domain": "marketplace", "recipient_id": customer.id}, "template_key": "marketplace." + name, "channels": []string{"PUSH"}, "variables": map[string]string{}, "caller_reference": ref}
		post := func(svc platform.Service) result {
			return h.do(call{method: "POST", path: "/internal/v1/notifications", as: svc, key: ref, body: req})
		}
		if r := post(platform.PaymentService); r.status != 403 {
			t.Fatalf("invalid issuer %d", r.status)
		}
		var id ids.ID
		for range 2 {
			r := post(platform.MarketplaceService)
			if r.status != 202 {
				t.Fatal(r.status, string(r.body))
			}
			var receipt notification
			r.data(t, &receipt)
			if receipt.NotificationID.ValidateV7() != nil || (!id.IsZero() && id != receipt.NotificationID) || receipt.Critical {
				t.Fatal("unbound receipt", receipt)
			}
			id = receipt.NotificationID
			if name == "visit_due" {
				if receipt.Category != "ACTIVITY" || receipt.suppressed("PUSH") != "PREFERENCE_DISABLED" {
					t.Fatal("preference bypass", receipt)
				}
			} else if receipt.Category != "TRANSACTIONAL" || len(receipt.Deliveries) != 1 {
				t.Fatal("wrong delivery", receipt)
			}
		}
	}
	h.dispatch()
	if sent := len(h.fcm.messages()); sent != 5 {
		t.Fatalf("sent %d pushes", sent)
	}
}
