package integration

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestRecurringCrewNotices(t *testing.T) {
	t.Setenv("NOTIFICATION_SERVICE_URL", "")
	exerciseServiceTeam(t, false, true, true)
}

// A crew assignment is permission for one occurrence. Recheck it even if
// transport was offline while the booking and reminder were committed.
func exerciseRecurringNotices(t *testing.T, k *domaintest.Kit, booking string, owner ids.ID, workers []ids.ID, revoke func()) {
	t.Helper()
	ctx := t.Context()
	for range 2 {
		if err := k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var exact bool
	err := k.RT.Pool.QueryRow(ctx, `SELECT count(*)=3 AND count(DISTINCT event_id)=1 AND count(DISTINCT recipient_id)=3
 AND bool_and(template_key='artisan.provider_recurring' AND state='PENDING' AND category='ACTIVITY'
 AND ((recipient_id=$2 AND crew_assignment_id IS NULL) OR (recipient_id IN ($3,$4) AND crew_assignment_id IS NOT NULL)))
 FROM provider_activity_notices WHERE occurrence_booking=$1 AND occurrence_kind='DUE'`, booking, owner, workers[0], workers[1]).Scan(&exact)
	if err != nil || !exact {
		t.Fatal("duplicate reminder or wrong assignment recipients", err)
	}
	// Losing the lead releases the entire crew. Neither worker retains authority.
	revoke()
	// Keep unrelated invitations and onboarding events out of this retry.
	if _, err = k.RT.Pool.Exec(ctx, `UPDATE provider_activity_notices SET next_attempt=now()+interval '1 hour' WHERE state='PENDING' AND occurrence_booking IS NULL`); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("revoked or unconsented activity reached the transport", r.URL.Path)
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer server.Close()
	t.Setenv("NOTIFICATION_SERVICE_URL", server.URL)
	k.RT.Cfg.Loader = config.New()
	worker := usecases.New(k.RT)
	if err = worker.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	err = k.RT.Pool.QueryRow(ctx, `SELECT count(*)=4 AND count(DISTINCT event_id)=1 AND count(DISTINCT recipient_id)=4 AND bool_and(notification_id IS NULL AND next_attempt IS NULL AND
 CASE WHEN recipient_id IN ($2,$3) THEN state='INACTIVE' AND decision='RECIPIENT_UNAVAILABLE'
 ELSE state='SUPPRESSED' AND decision='NO_OPTIONAL_CONSENT' END)
 FROM provider_activity_notices WHERE occurrence_booking=$1 AND occurrence_kind='DUE'`, booking, workers[0], workers[1]).Scan(&exact)
	if err != nil || !exact {
		t.Fatal("crew authority or consent not checked on retry", err)
	}
}
