package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"strings"
	"testing"
	"time"
)

func exerciseOccurrenceChange(t *testing.T, k *domaintest.Kit, owner, buyer, series ids.ID) {
	t.Helper()
	var id, slot ids.ID
	var start time.Time
	var prior string
	var version int64
	if e := k.RT.Pool.QueryRow(t.Context(), `SELECT b.id,t.id,t.starts_at,b.digest,b.version FROM artisan_service_bookings b
 JOIN artisan_service_slots t ON t.id=b.slot_id WHERE b.contract_id=$1 AND b.id<>$1 AND b.state='CONFIRMED' AND b.visit_state='SCHEDULED' ORDER BY t.starts_at LIMIT 1`, series).Scan(&id, &slot, &start, &prior, &version); e != nil {
		t.Fatal(e)
	}
	path := "occurrences/" + id.String() + "/"
	propose := func(actor ids.ID, at time.Time, want int) string {
		t.Helper()
		r := k.Actor(actor, "POST", "/artisan/"+path+"reschedule", ids.New().String(), domainkit.VisitInput{Version: version, Start: &at, Detail: "Move this visit four hours later"})
		if r.Status != want {
			t.Fatalf("proposal %d want %d %s", r.Status, want, r.Raw)
		}
		if want != 200 {
			return ""
		}
		version++
		var hash string
		if e := k.RT.Pool.QueryRow(t.Context(), "SELECT digest FROM artisan_return_visits WHERE booking_id=$1 AND state='PENDING' AND reschedule", id).Scan(&hash); e != nil {
			t.Fatal(e)
		}
		visible := quotedServiceCall(t, k, buyer, "contracts/"+series.String()+"/occurrences", "", nil, 200)
		if !strings.Contains(string(visible.Raw), hash) {
			t.Fatal("proposed appointment hidden")
		}
		return hash
	}
	decide := func(who ids.ID, op, digest string, want int) {
		t.Helper()
		body := domainkit.BuyerVisit{Buyer: who, VisitInput: domainkit.VisitInput{Detail: "Customer decision", Digest: digest, Version: version}}
		key := ids.New().String()
		quotedServiceCall(t, k, who, path+op, key, body, want)
		if want == 200 {
			quotedServiceCall(t, k, who, path+op, key, body, want)
			version++
		}
	}
	decide(buyer, "report-missed", "", 409)
	proposed := start.Add(4 * time.Hour)
	propose(k.Account("other-requested-visit@example.test"), proposed, 404)
	propose(owner, start, 409)
	old := propose(owner, proposed, 200)
	decide(ids.New(), "reschedule", old, 404)
	decide(buyer, "decline-reschedule", old, 200)
	approved := propose(owner, proposed, 200)
	decide(buyer, "reschedule", old, 409)
	decide(buyer, "reschedule", approved, 200)
	var ok bool
	if e := k.RT.Pool.QueryRow(t.Context(), `SELECT b.digest=$2 AND b.contract_id=$3 AND b.version=$4 AND t.starts_at=$5
 AND old.closed_at IS NOT NULL AND old.id<>t.id AND t.ends_at-t.starts_at=old.ends_at-old.starts_at
 AND t.worker_id=old.worker_id AND t.service_id=old.service_id AND t.service_version=old.service_version
 AND (SELECT count(*) FROM artisan_service_bookings WHERE contract_id=$3)=3
 FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_service_slots old ON old.id=$6 WHERE b.id=$1`, id, prior, series, version, proposed, slot).Scan(&ok); e != nil || !ok {
		t.Fatal("approved move changed price, capacity or scope", e)
	}
}
