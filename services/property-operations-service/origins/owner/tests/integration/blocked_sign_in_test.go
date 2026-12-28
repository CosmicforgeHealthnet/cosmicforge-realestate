package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
)

// A correct code for an account suspended in the meantime opens nothing and is
// kept in the account's security history.
func TestOwnerBlockedSignInIsRecorded(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	r, _ := h.auth("login", o.device, map[string]any{"email": o.email})
	h.expect(r, 202, "")
	var ch usecases.ChallengeView
	r.data(t, &ch)
	h.app.Service.Wait()
	code := h.notify.lastCode(t, o.email)
	if _, err := h.db.Pool.Exec(t.Context(), `UPDATE owner_accounts SET status='SUSPENDED' WHERE account_id=$1`, o.id); err != nil {
		t.Fatal(err)
	}
	sessions := h.count(`SELECT count(*) FROM auth_sessions WHERE account_id=$1`, o.id)
	r, _ = h.auth("otp/verify", o.device, map[string]any{"challenge_id": ch.ChallengeID, "code": code})
	h.expect(r, 403, "ACCOUNT_UNAVAILABLE")
	if n := h.count(`SELECT count(*) FROM account_security_events WHERE account_id=$1 AND event_type='LOGIN_BLOCKED_ACCOUNT_STATUS'`, o.id); n != 1 {
		t.Fatalf("%d security records of the blocked sign-in", n)
	}
	if n := h.count(`SELECT count(*) FROM auth_sessions WHERE account_id=$1`, o.id); n != sessions {
		t.Fatalf("%d sessions, %d before", n, sessions)
	}
}
