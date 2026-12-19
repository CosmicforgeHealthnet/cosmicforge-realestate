package integration

import (
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestResidentVisitComplaints(t *testing.T) {
	ctx := t.Context()
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = seed.Apply(ctx, k.RT.Pool); err != nil {
		t.Fatal(err)
	}
	tenant, guest, other, order, request, lease, stay := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	booking := seedRentalOperator(t, k, request, time.Now().UTC().Add(-time.Hour), map[string]map[string]any{})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec(`INSERT INTO artisan_job_requests(id,buyer_ref,service_id,service_version,demand,state,booking_id)
 SELECT $1,$1,id,1,'{}','ACCEPTED',$2 FROM artisan_services`, request, booking)
	exec(`INSERT INTO managed_supply_requests(id,command_id,mandate_source,assignment_id,actor_id,approval_id,digest,action,workspace_id,job_id,snapshot,state,direct_order)
 SELECT $1,$2,'OWNER',$2,$3,$4,repeat('a',64),'SUPPLY_SERVICE',workspace_id,$1,'{}','REQUESTED',true FROM artisan_services`, request, order, ids.New(), ids.New())
	var variant atomic.Value
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		q, _ := url.ParseQuery(c.Query)
		who, id, role := tenant, lease, "TENANT"
		if c.Actor == guest {
			who, id, role = guest, stay, "GUEST"
		}
		if c.Caller != platform.ArtisanService || c.Method != "GET" || c.Path != domainkit.OwnerPrefix+"/resident-visits/"+id.String()+"/authority" || q.Get("relationship") != role {
			t.Error("wrong proof request", c)
		}
		grant := domainkit.ResidentAuthority{Actor: who, Occupancy: id, Relationship: role, Version: 2, Start: time.Now().UTC().Add(-2 * time.Hour), Until: time.Now().UTC(), Orders: []domainkit.ResidentOrder{{Command: order, Digest: strings.Repeat("a", 64)}}}
		switch variant.Load() {
		case "DIGEST":
			grant.Orders[0].Digest = strings.Repeat("b", 64)
		case "EXPIRED":
			grant.Until = grant.Start.Add(time.Minute)
		case "WRONG":
			grant.Occupancy = ids.New()
		case "OUTAGE":
			return 503, nil
		}
		return 200, grant
	}
	call := func(who ids.ID, data any, want int) domaintest.Response {
		t.Helper()
		path := "/vendor-artisan/resident-visits/" + lease.String() + "?relationship=TENANT"
		if who == guest {
			path = "/vendor-artisan/resident-visits/" + stay.String() + "?relationship=GUEST"
		}
		method, key := "GET", ""
		if data != nil {
			method, key = "POST", ids.New().String()
		}
		r := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: who}, method, path, key, data)
		if r.Status != want {
			t.Fatalf("expected %d, received %d %s", want, r.Status, r.Raw)
		}
		return r
	}
	if len(call(tenant, nil, 200).Items()) != 0 {
		t.Fatal("unobserved visit exposed")
	}
	exec("UPDATE artisan_service_bookings SET visit_state='CHECKED_IN',version=2 WHERE id=$1", booking)
	exec(`INSERT INTO artisan_visit_history(booking_id,version,state,action,detail,actor_domain,actor_ref) VALUES($1,2,'CHECKED_IN','check-in','Private access','artisan',$2)`, booking, ids.New())
	report := domainkit.ResidentComplaint{Command: order, Version: 2, Reason: "UNSAFE_WORK", Detail: "Unsafe machinery", Evidence: []ids.ID{ids.New()}}
	call(other, nil, 404)
	call(other, report, 404)
	for _, v := range []string{"DIGEST", "EXPIRED", "WRONG", "OUTAGE"} {
		variant.Store(v)
		want := 404
		if v == "OUTAGE" {
			want = 503
		}
		call(tenant, report, want)
	}
	variant.Store("VALID")
	report.Version = 1
	call(tenant, report, 409)
	report.Version = 2
	first := call(tenant, report, 202).Data()["id"].(string)
	call(tenant, report, 409)
	second := call(guest, report, 202).Data()["id"].(string)
	for actor, want := range map[ids.ID]string{tenant: first, guest: second} {
		r := call(actor, nil, 200)
		if len(r.Items()) != 1 {
			t.Fatal(string(r.Raw))
		}
		rows := r.Items()[0].(map[string]any)["complaints"].([]any)
		if len(rows) != 1 || rows[0].(map[string]any)["id"] != want {
			t.Fatal(rows)
		}
		for _, private := range []string{booking.String(), request.String(), report.Detail, tenant.String(), guest.String(), report.Evidence[0].String(), "Private access"} {
			if strings.Contains(string(r.Raw), private) {
				t.Fatal("resident scope leak", private)
			}
		}
	}
	parent := ids.MustParse(first)
	appeal := domainkit.ResidentComplaint{Command: order, Version: 2, Appeal: &parent, Detail: "Review the previously submitted evidence"}
	call(tenant, appeal, 404)
	exec(`UPDATE provider_feedback_cases SET admin_case=$2,decision='CLEARED',proposed_by=$3,decided_by=$4,decided_at=now() WHERE feedback_id=$1`, parent, ids.New(), ids.New(), ids.New())
	call(guest, appeal, 404)
	call(tenant, appeal, 202)
	call(tenant, appeal, 404)
	var correct bool
	if err = k.RT.Pool.QueryRow(ctx, `SELECT count(*)=2 AND bool_and(provenance->>'severity'='URGENT' AND provenance->>'author_role' IN ('TENANT','GUEST')) FROM provider_feedback WHERE kind='REPORT'`).Scan(&correct); err != nil || !correct {
		t.Fatal("complaint provenance", err)
	}

	review := domainkit.ResidentFeedbackCommand{ResidentComplaint: domainkit.ResidentComplaint{Command: order, Version: 2, Detail: "Report was accurate", PublicReview: &domainkit.ResidentReview{Independent: true, Dimensions: map[string]int{"quality": 5, "cleanliness": 4}}}}
	call(tenant, review, 400)
	own := security.SHA256Hex([]byte("tenant@example.test"))
	review.EmailHash = own
	call(tenant, review, 404)
	exec("UPDATE artisan_service_bookings SET visit_state='COMPLETED',version=4,report_digest=repeat('a',64) WHERE id=$1", booking)
	review.Version = 4
	// A state alone does not establish an accepted completion report.
	call(tenant, review, 404)
	exec(`INSERT INTO artisan_visit_history(booking_id,version,state,action,detail,actor_domain,actor_ref,digest)
 VALUES($1,3,'SUBMITTED','submit','Work completed','artisan',$2,repeat('a',64)),
 ($1,4,'COMPLETED','accept','Accepted','owner',$3,repeat('a',64))`, booking, ids.New(), ids.New())
	review.Detail = "Please call 123456789 for details"
	call(tenant, review, 400)
	review.Detail = "Report was accurate"
	review.PublicReview.Independent = false
	call(tenant, review, 400)
	review.PublicReview.Independent = true
	review.PublicReview.Dimensions["cleanliness"] = 6
	call(tenant, review, 400)
	review.PublicReview.Dimensions["cleanliness"] = 4
	review.EmailHash = security.SHA256Hex([]byte("qualified-operator@example.test"))
	call(tenant, review, 403)
	review.EmailHash = own
	variant.Store("DIGEST")
	call(tenant, review, 404)
	variant.Store("VALID")
	entry := ids.MustParse(call(tenant, review, 202).Data()["id"].(string))
	review.EmailHash = security.SHA256Hex([]byte("guest@example.test"))
	call(guest, review, 409)
	if err = k.RT.Pool.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(provenance->>'author_role'='TENANT' AND provenance->>'independent_unpaid'='true' AND NOT provenance ? 'resident_scope' AND provenance::text NOT LIKE '%'||$1::text||'%') FROM provider_feedback WHERE kind='REVIEW'`, own).Scan(&correct); err != nil || !correct {
		t.Fatal("wrong review proof", err)
	}
	exec(`UPDATE provider_feedback_cases SET admin_case=$2,decision='REMOVE',proposed_by=$3,decided_by=$4,decided_at=now() WHERE feedback_id=$1`, entry, ids.New(), ids.New(), ids.New())
	appeal.Version, appeal.Appeal = 4, &entry
	call(guest, appeal, 404)
	call(tenant, appeal, 202)
	call(tenant, appeal, 404)
	got := call(tenant, nil, 200).Items()[0].(map[string]any)
	reviews, ok := got["reviews"].([]any)
	if !ok || len(reviews) != 2 || len(got["complaints"].([]any)) != 2 || reviews[1].(map[string]any)["id"] != entry.String() || reviews[0].(map[string]any)["kind"] != "APPEAL" {
		t.Fatal("mixed review history", got)
	}
	if got := call(guest, nil, 200).Items()[0].(map[string]any); got["reviews"] != nil {
		t.Fatal("leaked resident review", got)
	}
}
