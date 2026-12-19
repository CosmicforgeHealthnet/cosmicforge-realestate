package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func exerciseManagedVisit(t *testing.T, k *domaintest.Kit, org, request, seller ids.ID) {
	t.Helper()
	var booking, workspace ids.ID
	if e := k.RT.Pool.QueryRow(t.Context(), "SELECT j.booking_id,p.workspace_id FROM managed_supply_requests p JOIN artisan_job_requests j ON j.id=p.job_id WHERE p.id=$1", request).Scan(&booking, &workspace); e != nil {
		t.Fatal(e)
	}
	path := "/vendor-artisan/managed-supply/" + booking.String() + "/visit"
	actor := serviceauth.Delegation{ActorDomain: platform.DomainBusinessOperations, ActorID: ids.New(), OrganizationID: org}
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("managed visit %d, want %d %s", r.Status, want, r.Raw)
		}
		if want != 200 {
			return nil
		}
		return r.Data()
	}
	check := func() map[string]any {
		return expect(k.ServiceAs(platform.BusinessOperationsService, actor, "GET", path, "", nil), 200)
	}
	wrong := actor
	wrong.OrganizationID = ids.New()
	expect(k.ServiceAs(platform.BusinessOperationsService, wrong, "GET", path, "", nil), 404)
	expect(k.Service(platform.BusinessOperationsService, org, "GET", path, "", nil), 404)
	expect(k.ServiceAs(platform.IndividualOwnerService, serviceauth.Delegation{ActorDomain: platform.DomainIndividualOwner, ActorID: ids.New()}, "GET", path, "", nil), 404)
	if check()["state"] != "SCHEDULED" {
		t.Fatal("missing scheduled service")
	}
	if _, e := k.RT.Pool.Exec(t.Context(), "UPDATE artisan_service_slots SET starts_at=now()-interval '1 minute',ends_at=now()+interval '10 minutes' WHERE id=(SELECT slot_id FROM artisan_service_bookings WHERE id=$1)", booking); e != nil {
		t.Fatal(e)
	}
	issue := func(action string, in domainkit.VisitInput, want int) {
		t.Helper()
		expect(k.ServiceAs(platform.BusinessOperationsService, actor, "POST", path+"/"+action, ids.New().String(), domainkit.BuyerVisit{Buyer: request, VisitInput: in}), want)
	}
	visit := func(action string, in domainkit.VisitInput, want int) {
		t.Helper()
		expect(k.Actor(seller, "POST", "/artisan/bookings/"+booking.String()+"/visit/"+action, ids.New().String(), in), want)
	}
	collisionActor := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: request}
	refused := func(route string, in any) {
		t.Helper()
		expect(k.ServiceAs(platform.MarketplaceService, collisionActor, "POST", "/vendor-artisan/"+route, ids.New().String(), in), 404)
	}
	refused("complaints", domainkit.IncidentReport{Source: "BOOKING", SourceID: booking, Reason: "QUALITY", Detail: "Unrelated account"})
	refused("risk/report", domainkit.BuyerFeedback{Buyer: request, EmailHash: strings.Repeat("0", 64), FeedbackInput: domainkit.FeedbackInput{Source: "BOOKING", SourceID: booking, Signal: "FALSE_PROGRESS", Detail: "Unrelated account"}})
	refused("communications/contexts", map[string]any{"resource_type": "JOB", "resource_id": booking})
	code := domainkit.VisitInput{Version: 1, Code: "aca543cd8178bb34"}
	expect(k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: request}, "POST", "/vendor-artisan/bookings/"+booking.String()+"/visit/authorize", ids.New().String(), domainkit.BuyerVisit{Buyer: request, VisitInput: code}), 404)
	expect(k.ServiceAs(platform.BusinessOperationsService, actor, "POST", path+"/authorize", ids.New().String(), domainkit.BuyerVisit{Buyer: ids.New(), VisitInput: code}), 404)
	issue("authorize", code, 200)
	issue("revoke", domainkit.VisitInput{Version: 2}, 200)
	code.Version = 3
	visit("check-in", code, 409)
	code.Code = "b22ed7905cd233da"
	issue("authorize", code, 200)
	code.Version = 4
	visit("check-in", code, 200)
	prior := k.RT.Media
	defer func() { k.RT.Media = prior }()
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/internal/v1/media/"), "/download-url")
		if strings.HasSuffix(r.URL.Path, "/download-url") {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"media_id": id, "url": "https://storage.example.test/restricted", "method": "GET", "expires_at": time.Now().UTC().Add(time.Minute)}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": domainkit.MediaRef{ID: ids.MustParse(id), OwnerDomain: "artisan", OwnerType: "USER", OwnerID: seller, Class: "IMAGE", Classification: "DOMAIN_RESTRICTED", Status: "READY", ScanStatus: "CLEAN"}})
	}))
	defer media.Close()
	var e error
	k.RT.Media, e = httpx.NewClient(httpx.ClientConfig{BaseURL: media.URL, Audience: string(platform.MediaDocumentService), Tokens: k.RT.Cfg.Identity.Signer})
	if e != nil {
		t.Fatal(e)
	}
	work := func(action string, version int64, purpose string) {
		t.Helper()
		id := ids.New()
		if _, e := k.RT.Pool.Exec(t.Context(), "INSERT INTO vendor_product_uploads(media_id,workspace_id,created_by,purpose,booking_id) VALUES($1,$2,$3,$4,$5)", id, workspace, seller, purpose, booking); e != nil {
			t.Fatal(e)
		}
		visit(action, domainkit.VisitInput{Version: version, Media: []ids.ID{id}, Detail: "Garden wall repairs"}, 200)
	}
	work("start", 5, "SERVICE_BEFORE")
	work("submit", 6, "SERVICE_AFTER")
	current := check()
	digest := current["report_digest"].(string)
	proof := domainkit.SupplyVisitPhoto{Phase: "AFTER", Digest: digest}
	photo := func(d serviceauth.Delegation, want int) {
		t.Helper()
		expect(k.ServiceAs(platform.BusinessOperationsService, d, "POST", path+"/evidence", ids.New().String(), proof), want)
	}
	expect(k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: request}, "POST", "/vendor-artisan/bookings/"+booking.String()+"/evidence", "", domainkit.VisitPhoto{Version: 7, Index: 0}), 404)
	photo(wrong, 404)
	photo(actor, 200)
	proof.Phase = "BEFORE"
	photo(actor, 200)
	proof.Index = 1
	photo(actor, 404)
	var downloads int
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM artisan_visit_downloads WHERE access_scope='MANAGED' AND booking_id=$1 AND actor_ref=$2 AND report_digest=$3 AND evidence_version=7`, booking, actor.ActorID, digest).Scan(&downloads); err != nil || downloads != 2 {
		t.Fatal("managed visit read history", downloads, err)
	}
	issue("accept", domainkit.VisitInput{Version: 7, Digest: strings.Repeat("a", 64), Detail: "Incorrect report"}, 409)
	issue("rework", domainkit.VisitInput{Version: 7, Digest: digest, Detail: "Finish joint reinforcement"}, 200)
	work("start", 8, "SERVICE_BEFORE")
	work("submit", 9, "SERVICE_AFTER")
	proof.Index = 0
	photo(actor, 404)
	next := check()["report_digest"].(string)
	if next == digest {
		t.Fatal("stale visit evidence")
	}
	issue("accept", domainkit.VisitInput{Version: 10, Digest: next, Detail: "Repaired work inspected"}, 200)
	if check()["state"] != "COMPLETED" {
		t.Fatal("service not completed")
	}
	exerciseManagedFeedback(t, k, actor, path, check())
	var domain string
	if e = k.RT.Pool.QueryRow(t.Context(), "SELECT actor_domain FROM artisan_visit_history WHERE booking_id=$1 AND actor_ref=$2 AND action='accept'", booking, actor.ActorID).Scan(&domain); e != nil || domain != string(platform.DomainBusinessOperations) {
		t.Fatal(domain, e)
	}
}
