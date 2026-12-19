package customer

import (
	"context"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type appointmentReceipt struct {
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

// Notification owns registered push endpoints and policy. Never deliver to
// account email or accept a destination from the service booking.
func (s *svc) sendAppointment(ctx context.Context, t appointmentTask) error {
	template, category := "marketplace.visit_status", "TRANSACTIONAL"
	switch t.Kind {
	case "RECALLED":
		template = "marketplace.product_recall"
	case "DUE":
		template, category = "marketplace.visit_due", "ACTIVITY"
	case "MISSED", "SUSPENDED":
		template = "marketplace.visit_missed"
	case "ASSIGNED", "REPLACED", "RELEASED":
		template = "marketplace.visit_team"
	}
	ref := "visit:" + t.Event.String()
	if t.Kind == "RECALLED" {
		ref = "recall:" + t.Event.String()
	}
	req := httpx.Request{Method: "POST", Path: "/internal/v1/notifications", IdempotencyKey: ref, Body: map[string]any{
		"recipient":    map[string]any{"recipient_domain": platform.DomainMarketplace, "recipient_id": *t.Buyer},
		"template_key": template, "channels": []string{"PUSH"}, "variables": map[string]string{}, "caller_reference": ref}}
	if t.Notification != nil {
		req = httpx.Request{Method: "GET", Path: "/internal/v1/notifications/" + t.Notification.String()}
	}
	var out struct{ Data appointmentReceipt }
	if err := s.deps.Notifications.Do(ctx, req, &out); err != nil {
		return nil
	}
	d := out.Data
	if d.ID.ValidateV7() != nil || t.Notification != nil && *t.Notification != d.ID || d.Ref != ref || d.Caller != string(platform.MarketplaceService) ||
		d.Template != template || d.Category != category || d.Critical || d.Recipient.Domain != string(platform.DomainMarketplace) || d.Recipient.ID != *t.Buyer {
		return nil
	}
	if len(d.Suppressed) > 0 {
		if t.Notification != nil || len(d.Deliveries) != 0 || len(d.Suppressed) != 1 || d.Suppressed[0].Channel != "PUSH" || d.Suppressed[0].Reason == "" {
			return nil
		}
		return s.appointmentDecision(ctx, t, "SUPPRESSED", &d.ID)
	}
	if len(d.Deliveries) == 0 {
		return nil
	}
	sent, failed := 0, 0
	for _, delivery := range d.Deliveries {
		if delivery.Channel != "PUSH" {
			return nil
		}
		switch delivery.Status {
		case "SENT":
			sent++
		case "FAILED_FINAL":
			failed++
		case "QUEUED", "RETRY_SCHEDULED", "DISPATCHING":
		default:
			return nil
		}
	}
	if t.Notification == nil || sent+failed != len(d.Deliveries) {
		return s.appointmentDecision(ctx, t, "ACCEPTED", &d.ID)
	}
	state := "PARTIAL"
	if failed == 0 {
		state = "SENT"
	} else if sent == 0 {
		state = "FAILED_FINAL"
	}
	return s.appointmentDecision(ctx, t, state, &d.ID)
}
