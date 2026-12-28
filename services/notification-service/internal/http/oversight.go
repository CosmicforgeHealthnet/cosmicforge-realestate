package http

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight"

// The lists this service offers to platform administration. Each names its
// exact columns: evidence, tokens, secrets and free text stay here.
var views = []oversight.View{
	{Name: "notifications", Title: "Notifications asked for", From: "notification_requests", Key: "notification_id",
		Columns: []string{"notification_id AS id", "recipient_domain", "recipient_id", "template_key", "template_version", "locale", "category", "critical", "requested_by_service", "expires_at", "created_at"},
		Filters: map[string]string{"recipient_domain": "recipient_domain", "recipient_id": "recipient_id", "template_key": "template_key", "category": "category", "requested_by_service": "requested_by_service"},
		State:   "category", Time: "created_at"},
	{Name: "notification-deliveries", Title: "Notifications sent, waiting and failed", From: "notification_deliveries d JOIN notification_requests n USING(notification_id)", Key: "d.delivery_id",
		Columns: []string{"d.delivery_id AS id", "d.notification_id", "n.template_key", "n.recipient_domain", "n.recipient_id", "d.channel", "d.provider", "d.status", "d.attempts", "d.max_attempts", "d.last_error_code", "d.receipt_status", "d.sent_at", "d.failed_at", "d.created_at"},
		Filters: map[string]string{"status": "d.status", "channel": "d.channel", "template_key": "n.template_key", "recipient_id": "n.recipient_id", "notification_id": "d.notification_id"},
		State:   "d.status", Time: "d.created_at"},
	{Name: "notification-templates", Title: "Message templates", From: "notification_templates", Key: "template_id",
		Columns: []string{"template_id AS id", "template_key", "version", "locale", "category", "channels", "status", "created_at"},
		Filters: map[string]string{"template_key": "template_key", "locale": "locale", "category": "category", "status": "status"},
		State:   "status", Time: "created_at"},
	oversight.Trail(),
	oversight.Deliveries(),
}
