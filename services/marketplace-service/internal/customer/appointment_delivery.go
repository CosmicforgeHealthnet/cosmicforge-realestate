package customer

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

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
	if t.Kind == "CLAIM" {
		template, ref = "marketplace.claim_changed", "claim:"+t.Event.String()
	} else if t.Kind == "RECALLED" {
		ref = "recall:" + t.Event.String()
	}
	state, id := domainkit.PushReceipt(ctx, s.deps.Notifications, platform.MarketplaceService, *t.Buyer, ref, template, category, t.Notification)
	if state == "" {
		return nil
	}
	return s.appointmentDecision(ctx, t, state, id)
}
