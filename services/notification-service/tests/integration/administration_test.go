package integration

import (
	"net/http"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// A named administrator can send a failed message again and retire a template
// version; nobody else can, and neither can stop or repeat live messages.
func TestAdministrationOfMessages(t *testing.T) {
	h := newHarness(t)
	admin := &serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	act := func(as platform.Service, d *serviceauth.Delegation, path string, reason string, status int) {
		t.Helper()
		if r := h.do(call{method: "POST", path: "/internal/v1/notifications/" + path, as: as, actor: d, body: map[string]any{"reason": reason}, key: ids.New().String()}); r.status != status {
			t.Fatalf("%s as %s: %d, want %d: %s", path, as, r.status, status, r.body)
		}
	}
	const reason = "Provider outage is over"

	notification, delivery, template := ids.New(), ids.New(), ids.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO notification_requests(notification_id,recipient_domain,recipient_id,template_id,template_key,template_version,locale,category,critical,requested_by_service,suppressed,expires_at,created_at)
 SELECT $1,'marketplace',$2,template_id,template_key,version,locale,category,false,'marketplace-service','{}',now()+interval '1 hour',now() FROM notification_templates WHERE template_key='activity.generic_update' AND locale='en'`, notification, ids.New())
	exec(`INSERT INTO notification_deliveries(delivery_id,notification_id,channel,provider,destination,status,attempts,max_attempts,next_attempt_at,subject,body,failed_at,expires_at,created_at,updated_at)
 VALUES($1,$2,'EMAIL','SMTP','a@example.test','FAILED_FINAL',4,4,now(),'Hello','Text',now(),now()+interval '1 hour',now(),now())`, delivery, notification)
	retry := "deliveries/" + delivery.String() + "/retry"
	act(platform.MarketplaceService, admin, retry, reason, http.StatusForbidden)
	act(platform.AdminService, nil, retry, reason, http.StatusForbidden)
	act(platform.AdminService, admin, retry, "", http.StatusBadRequest)
	act(platform.AdminService, admin, "deliveries/"+ids.New().String()+"/retry", reason, http.StatusNotFound)
	act(platform.AdminService, admin, retry, reason, http.StatusOK)
	act(platform.AdminService, admin, retry, reason, http.StatusConflict)
	var status string
	var left int
	if err := h.db.Pool.QueryRow(t.Context(), "SELECT status,max_attempts-attempts FROM notification_deliveries WHERE delivery_id=$1", delivery).Scan(&status, &left); err != nil || status != "QUEUED" || left != 1 {
		t.Fatal(status, left, err)
	}
	exec("UPDATE notification_deliveries SET status='FAILED_FINAL' WHERE delivery_id=$1", delivery)
	h.clock.advance(100 * 365 * 24 * time.Hour)
	act(platform.AdminService, admin, retry, reason, http.StatusConflict)

	var first ids.ID
	if err := h.db.Pool.QueryRow(t.Context(), "SELECT template_id FROM notification_templates WHERE template_key='activity.generic_update' AND locale='en' ORDER BY version DESC LIMIT 1").Scan(&first); err != nil {
		t.Fatal(err)
	}
	act(platform.AdminService, admin, "templates/"+first.String()+"/retire", reason, http.StatusConflict)
	exec(`INSERT INTO notification_templates(template_id,template_key,version,locale,category,channels,required_variables,push_title,push_body,email_subject,email_text,email_html,sms_text,ttl_seconds,status,created_by_service,created_at)
 SELECT $2,template_key,version+1,locale,category,channels,required_variables,push_title,push_body,email_subject,email_text,email_html,sms_text,ttl_seconds,'ACTIVE',created_by_service,now() FROM notification_templates WHERE template_id=$1`, first, template)
	act(platform.MarketplaceService, admin, "templates/"+template.String()+"/retire", reason, http.StatusForbidden)
	act(platform.AdminService, admin, "templates/"+template.String()+"/retire", reason, http.StatusOK)
	act(platform.AdminService, admin, "templates/"+template.String()+"/retire", reason, http.StatusConflict)
	act(platform.AdminService, admin, "templates/"+first.String()+"/retire", reason, http.StatusConflict)
	var trail int
	if err := h.db.Pool.QueryRow(t.Context(), "SELECT count(*) FROM audit_events WHERE actor_id=$1 AND action IN ('notification.delivery_retried','notification.template_retired')", admin.ActorID).Scan(&trail); err != nil || trail != 2 {
		t.Fatal(trail, err)
	}
}
