package integration

import (
	"strings"
	"testing"
	"time"

	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	businessEvents "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/notification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func (h *businessHarness) deliveredCode(method, binding ids.ID, purpose string) (string, events.Envelope, notification.SendRequest) {
	h.t.Helper()
	var codeID ids.ID
	if err := h.db.Pool.QueryRow(h.t.Context(), `SELECT id FROM business_mfa_one_time_codes WHERE method_id=$1 AND binding_id=$2 AND purpose=$3 AND consumed_at IS NULL ORDER BY created_at DESC,id DESC LIMIT 1`, method, binding, purpose).Scan(&codeID); err != nil {
		h.t.Fatal(err)
	}
	rows, err := h.db.Pool.Query(h.t.Context(), `SELECT event_id,event_type,producer,aggregate_type,aggregate_id,payload,occurred_at FROM outbox_events WHERE event_type=$1 ORDER BY occurred_at DESC`, businessEvents.NotificationRequested)
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var e events.Envelope
		if err := rows.Scan(&e.EventID, &e.EventType, &e.Producer, &e.AggregateType, &e.AggregateID, &e.Payload, &e.OccurredAt); err != nil {
			h.t.Fatal(err)
		}
		request, err := businessEvents.OpenNotification(h.service.Sealer, e)
		if err != nil {
			h.t.Fatal(err)
		}
		if request.CallerReference == "business-mfa:"+codeID.String() {
			return request.Variables["code"], e, request
		}
	}
	h.t.Fatal("protected Notification challenge was not queued")
	return "", events.Envelope{}, notification.SendRequest{}
}

// A company sign-in whose second factor was a delivered code proves it once
// when its holder joins it to their identity. Delivery, expiry, replay and
// attempt limits are what they were.
func TestBusinessEmailSMSMFAEnrolmentLoginStepUpRecoveryAndExpiry(t *testing.T) {
	for _, kind := range []string{"EMAIL", "SMS"} {
		t.Run(kind, func(t *testing.T) {
			h := newBusinessHTTP(t, nil)
			u := h.user()
			account := u.registered.AccountID
			contact := u.email
			if kind == "SMS" {
				contact = "+2348000000000"
			}
			// No company factor can be enrolled any more.
			if status, _ := h.call(u, "POST", "/auth/mfa/enrol", map[string]any{"kind": kind, "phone": contact}, nil); status != 410 {
				t.Fatalf("enrol %d", status)
			}
			method := earlierFactor(t, h.service, h.db.Pool, account, kind, []byte(contact), "aaaa-1111")
			begin := func() (*businessauth.FactorChallenge, ids.ID) {
				t.Helper()
				c, err := h.service.BeginFactor(t.Context(), account)
				if err != nil || c == nil || c.Kind != kind || !c.Queued {
					t.Fatalf("challenge not queued: %+v %v", c, err)
				}
				var binding ids.ID
				if err := h.db.Pool.QueryRow(t.Context(), `SELECT id FROM business_mfa_challenges WHERE account_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1`, account).Scan(&binding); err != nil {
					t.Fatal(err)
				}
				return c, binding
			}
			first, firstBinding := begin()
			firstCode, event, request := h.deliveredCode(method, firstBinding, "LOGIN")
			if len(firstCode) != 8 || request.TemplateKey != notification.TemplateVerificationCode || request.Channels[0] != kind {
				t.Fatal("wrong Notification delivery contract")
			}
			if strings.Contains(string(event.Payload), firstCode) || strings.Contains(string(event.Payload), contact) {
				t.Fatal("MFA challenge was stored in plaintext")
			}
			provider := &businessNotificationFake{down: true}
			worker := workers.Notifications{Pool: h.db.Pool, Sealer: h.service.Sealer, Sender: provider}
			if err := worker.Handle(t.Context(), events.Delivery{Envelope: event}); err == nil {
				t.Fatal("provider outage was hidden")
			}
			provider.mu.Lock()
			provider.down = false
			provider.mu.Unlock()
			if err := worker.Handle(t.Context(), events.Delivery{Envelope: event}); err != nil {
				t.Fatal(err)
			}
			second, secondBinding := begin()
			secondCode, secondEvent, _ := h.deliveredCode(method, secondBinding, "LOGIN")
			if firstCode != secondCode {
				if _, err := h.service.CompleteFactor(t.Context(), first.Token, secondCode, false); err == nil {
					t.Fatal("code crossed its challenge")
				}
			}
			if got, err := h.service.CompleteFactor(t.Context(), first.Token, firstCode, false); err != nil || got != account {
				t.Fatal(got, err)
			}
			if _, err := h.service.CompleteFactor(t.Context(), first.Token, firstCode, false); err == nil {
				t.Fatal("challenge replay")
			}
			for i := 0; i < 5; i++ {
				if _, err := h.service.CompleteFactor(t.Context(), second.Token, "invalid", false); err == nil {
					t.Fatal("wrong code accepted")
				}
			}
			if _, err := h.service.CompleteFactor(t.Context(), second.Token, secondCode, false); err == nil {
				t.Fatal("attempt-exhausted challenge accepted")
			}
			third, thirdBinding := begin()
			thirdCode, _, _ := h.deliveredCode(method, thirdBinding, "LOGIN")
			h.service.Now = func() time.Time { return time.Now().Add(6 * time.Minute) }
			if _, err := h.service.CompleteFactor(t.Context(), third.Token, thirdCode, false); err == nil {
				t.Fatal("expired OTP accepted")
			}
			h.service.Now = time.Now
			// A challenge that can no longer succeed is not delivered.
			if err := worker.Handle(t.Context(), events.Delivery{Envelope: secondEvent}); err != nil {
				t.Fatal(err)
			}
			if _, accepted := provider.counts(); accepted != 1 {
				t.Fatal("superseded MFA challenge was delivered")
			}
			fourth, _ := begin()
			if _, err := h.service.CompleteFactor(t.Context(), fourth.Token, "aaaa-1111", true); err != nil {
				t.Fatal(err)
			}
			fifth, _ := begin()
			if _, err := h.service.CompleteFactor(t.Context(), fifth.Token, "aaaa-1111", true); err == nil {
				t.Fatal("recovery replay")
			}
			if _, err := h.service.BeginFactor(t.Context(), account); err == nil {
				t.Fatal("challenges are not limited")
			}
		})
	}
}
