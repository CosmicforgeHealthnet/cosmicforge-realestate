package domainkit

import (
	"context"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type pushReceipt struct {
	ID        ids.ID `json:"notification_id"`
	Ref       string `json:"caller_reference"`
	Template  string `json:"template_key"`
	Category  string `json:"category"`
	Caller    string `json:"requested_by_service"`
	Critical  bool   `json:"critical"`
	Recipient struct {
		Domain string `json:"recipient_domain"`
		ID     ids.ID `json:"recipient_id"`
	} `json:"recipient"`
	Deliveries []struct{ Channel, Status string } `json:"deliveries"`
	Suppressed []struct{ Channel, Reason string } `json:"suppressed"`
}

// PushReceipt sends a stable push command or polls its existing request.
// It returns an empty status on an outage or an unbound receipt. Only the
// caller owns authorization, deadlines and bounded retries.
func PushReceipt(ctx context.Context, client *httpx.Client, issuer platform.Service, account ids.ID, ref, template, category string, prior *ids.ID) (string, *ids.ID) {
	domain, ok := platform.DomainForService(issuer)
	if !ok || client == nil || account.ValidateV7() != nil || ref == "" || template == "" || category == "" || prior != nil && prior.ValidateV7() != nil {
		return "", nil
	}
	req := httpx.Request{Method: "POST", Path: "/internal/v1/notifications", IdempotencyKey: ref, Body: map[string]any{
		"recipient":    map[string]any{"recipient_domain": domain, "recipient_id": account},
		"template_key": template, "channels": []string{"PUSH"}, "variables": map[string]string{}, "caller_reference": ref}}
	if prior != nil {
		req = httpx.Request{Method: "GET", Path: "/internal/v1/notifications/" + prior.String()}
	}
	var out struct{ Data pushReceipt }
	if err := client.Do(ctx, req, &out); err != nil {
		return "", nil
	}
	d := out.Data
	if d.ID.ValidateV7() != nil || prior != nil && *prior != d.ID || d.Ref != ref || d.Caller != string(issuer) ||
		d.Template != template || d.Category != category || d.Critical || d.Recipient.Domain != string(domain) || d.Recipient.ID != account {
		return "", nil
	}
	if len(d.Suppressed) > 0 {
		if prior != nil || len(d.Deliveries) != 0 || len(d.Suppressed) != 1 || d.Suppressed[0].Channel != "PUSH" || d.Suppressed[0].Reason == "" {
			return "", nil
		}
		return "SUPPRESSED", &d.ID
	}
	if len(d.Deliveries) == 0 {
		return "", nil
	}
	sent, failed := 0, 0
	for _, delivery := range d.Deliveries {
		if delivery.Channel != "PUSH" {
			return "", nil
		}
		switch delivery.Status {
		case "SENT":
			sent++
		case "FAILED_FINAL":
			failed++
		case "QUEUED", "RETRY_SCHEDULED", "DISPATCHING":
		default:
			return "", nil
		}
	}
	if prior == nil || sent+failed != len(d.Deliveries) {
		return "ACCEPTED", &d.ID
	}
	state := "PARTIAL"
	if failed == 0 {
		state = "SENT"
	} else if sent == 0 {
		state = "FAILED_FINAL"
	}
	return state, &d.ID
}
