package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Verify both boundaries independently. A guest command retry must not enqueue
// a second dispatch. Retrying the Owner worker after Notification accepted the
// request must return the original receipt without another delivery.
func (p *platformEnv) verifyOwnerBookingNotification(t *testing.T, owner ids.ID, checkIn string) {
	t.Helper()
	const template = "owner.booking_requested"
	const endpoint = "/internal/v1/notifications"
	const sender = platform.IndividualOwnerService
	testkit.Eventually(t, 30*time.Second, func() bool {
		return p.ownerCount(`SELECT count(*) FROM notification_dispatches WHERE account_id=$1 AND template_key=$2 AND status='ACCEPTED'`, owner, template) == 1
	}, "booking notification was not accepted once")
	var dispatch, notice, address string
	var vars map[string]string
	var channels []string
	// Accepted dispatches erase their destinations. Join only this disposable
	// host's verified address to reconstruct the identical signed retry.
	err := p.ownerDB.Pool.QueryRow(context.Background(), `SELECT d.dispatch_id::text,d.notification_id::text,d.variables,d.channels,a.email
        FROM notification_dispatches d JOIN owner_accounts a USING(account_id)
        WHERE d.account_id=$1 AND d.template_key=$2 AND a.email_verified_at IS NOT NULL AND d.destination_email IS NULL`, owner, template).
		Scan(&dispatch, &notice, &vars, &channels, &address)
	if err != nil || vars["check_in"] != checkIn || vars["listing_title"] == "" || strings.Join(channels, ",") != "PUSH,EMAIL" {
		t.Fatal("booking dispatch did not preserve the host, channels and stay")
	}
	reference := "owner-dispatch:" + dispatch
	retry := p.asService(sender, platform.NotificationService, "POST", endpoint, map[string]any{
		"recipient":    map[string]any{"recipient_domain": platform.DomainIndividualOwner, "recipient_id": owner},
		"template_key": template, "channels": channels, "variables": vars,
		"destinations": map[string]string{"email": address}, "caller_reference": reference,
	}, "owner-dispatch-"+dispatch)
	if retry.status != 202 || retry.header.Get("Idempotent-Replayed") != "true" || dataMap(t, retry, 202)["notification_id"] != notice {
		t.Fatalf("Owner notification retry did not replay the same receipt (HTTP %d)", retry.status)
	}
	path := endpoint + "/" + notice
	mustStatus(t, p.asService(platform.BusinessOperationsService, platform.NotificationService, "GET", path, nil, ""), 404)
	testkit.Eventually(t, 30*time.Second, func() bool {
		receipt := dataMap(t, p.asService(sender, platform.NotificationService, "GET", path, nil, ""), 200)
		recipient, _ := receipt["recipient"].(map[string]any)
		if receipt["notification_id"] != notice || receipt["requested_by_service"] != string(sender) || receipt["caller_reference"] != reference ||
			receipt["template_key"] != template || recipient["recipient_domain"] != string(platform.DomainIndividualOwner) || recipient["recipient_id"] != owner.String() {
			t.Fatal("booking receipt crossed its original sender, dispatch or recipient scope")
		}
		deliveries, _ := receipt["deliveries"].([]any)
		if len(deliveries) != 1 {
			t.Fatal("expected only the verified host email without an enrolled device")
		}
		delivery, _ := deliveries[0].(map[string]any)
		return delivery["channel"] == "EMAIL" && delivery["status"] == "SENT" && delivery["attempts"] == 1.0
	}, "host notification did not reach local email capture in a single attempt")
	if p.ownerCount(`SELECT count(*) FROM notification_dispatches WHERE template_key=$1`, template) != 1 ||
		p.localEmailCount(t, address, "was requested from "+checkIn) != 1 {
		t.Fatal("booking replay did not yield one dispatch and one captured host email")
	}
}

// Both transports are local to the test process. Empty address counts all
// recipients to detect unintended copies. Never log addresses or messages.
func (p *platformEnv) localEmailCount(t *testing.T, address, fragment string) int {
	t.Helper()
	n := 0
	if p.smtp != nil {
		p.smtp.mu.Lock()
		defer p.smtp.mu.Unlock()
		for destination, messages := range p.smtp.history {
			if address != "" && address != destination {
				continue
			}
			for _, body := range messages {
				if strings.Contains(body, fragment) {
					n++
				}
			}
		}
		return n
	}
	f, err := os.Open(p.captureFile)
	if err != nil {
		t.Fatal("could not open local notification capture")
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var m map[string]string
		if json.Unmarshal(sc.Bytes(), &m) == nil && (address == "" || m["destination"] == address) && strings.Contains(m["body"], fragment) {
			n++
		}
	}
	if sc.Err() != nil {
		t.Fatal("could not inspect local notification capture")
	}
	return n
}
