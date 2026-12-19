package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"testing"
)

func TestAdminDeadlineTemplate(t *testing.T) {
	h := newHarness(t)
	account := newUser()
	account.actor.ActorDomain = platform.DomainAdmin
	h.registerDevice(account, "admin-device-12345-abcdef")
	ref := "case-alert:" + ids.New().String()
	post := func(svc platform.Service, domain platform.Domain) result {
		body := map[string]any{"recipient": map[string]any{"recipient_domain": domain, "recipient_id": account.id}, "template_key": "admin.provider_escalation", "channels": []string{"PUSH"}, "variables": map[string]string{}, "caller_reference": ref}
		return h.do(call{method: "POST", path: "/internal/v1/notifications", as: svc, key: ids.New().String(), body: body})
	}
	if r := post(platform.PaymentService, platform.DomainAdmin); r.status != 403 {
		t.Fatalf("untrusted producer %d", r.status)
	}
	if r := post(platform.AdminService, platform.DomainMarketplace); r.status != 403 {
		t.Fatalf("foreign recipient %d", r.status)
	}
	r := post(platform.AdminService, platform.DomainAdmin)
	if r.status != 202 {
		t.Fatal(r.status, string(r.body))
	}
	var receipt notification
	r.data(t, &receipt)
	if receipt.Critical || receipt.Category != "TRANSACTIONAL" || len(receipt.Deliveries) != 1 {
		t.Fatal(receipt)
	}
	h.dispatch()
	if sent := len(h.fcm.messages()); sent != 1 {
		t.Fatal("delivery count", sent)
	}
}
