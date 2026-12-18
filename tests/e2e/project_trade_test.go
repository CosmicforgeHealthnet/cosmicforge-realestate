package e2e

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func exerciseProjectTrade(t *testing.T, p *crossEnv, plan domainkit.ProjectSchedule, service, seller, principal, inspector string, upload func(string, string, string) ids.ID) domainkit.ProjectPhoto {
	t.Helper()
	const professional = "/api/v1/professional-services/project-supply"
	const provider = platform.VendorArtisanAPIPrefix + "/artisan"
	pro := func(token, path string, body any, want int) response {
		t.Helper()
		method := "POST"
		if body == nil {
			method = "GET"
		}
		return mustStatus(t, p.as(token, method, professional+path, body), want)
	}
	worker := func(path string, body any, want int) response {
		t.Helper()
		return mustStatus(t, p.as(seller, "POST", provider+path, body), want)
	}
	line := plan.Lines[1]
	now := time.Now().UTC()
	request := domainkit.ProjectRequest{Line: line.ID, Contract: plan.Grant.Contract, Digest: plan.Digest, Listings: []ids.ID{ids.MustParse(service)}, Region: "NG-LA", PropertyType: "RESIDENTIAL", Access: "Ground floor", Deadline: now.Add(22 * time.Hour)}
	pro(inspector, "/work-packages", request, 403)
	task := dataOf[struct {
		ID ids.ID `json:"id"`
	}](t, pro(principal, "/work-packages", request, 201))
	work := "/job-requests/" + task.ID.String()
	worker(work+"/assess", map[string]any{"version": 1, "detail": "Assess repair and mortar requirements"}, 200)
	labour := map[string]any{"kind": "LABOUR", "description": "Masonry work", "quantity": 2, "unit": line.Unit, "unit_minor": 75000}
	estimate := map[string]any{"scope": "Unapproved variation", "warranty_terms": "30 days", "warranty_days": 30, "exclusions": "Painting", "starts_at": now.Add(18 * time.Hour), "time_zone": "Africa/Lagos", "duration_minutes": 120, "valid_until": now.Add(30 * time.Minute), "lines": []any{labour}}
	quote := map[string]any{"version": 2, "estimate": estimate}
	worker(work+"/quotes", quote, 409)
	estimate["scope"] = line.Specification
	job := dataOf[struct{ Quotes []struct{ Digest string } }](t, worker(work+"/quotes", quote, 200))
	if len(job.Quotes) != 1 {
		t.Fatal("missing approved trade terms")
	}
	path := "/" + task.ID.String()
	accept := domainkit.JobDecision{Version: 3, Digest: job.Quotes[0].Digest}
	pro(inspector, path+"/accept", accept, 404)
	slot := dataOf[struct {
		Booking ids.ID `json:"booking_id"`
	}](t, pro(principal, path+"/accept", accept, 200))
	// Advance only the accepted slot clock, following the visit fixture in
	// TestVendorArtisanPublicRouteCompatibility. No approval or evidence is seeded.
	db, e := pgx.Connect(t.Context(), p.dbs[platform.ArtisanService])
	if e != nil {
		t.Fatal(e)
	}
	tag, e := db.Exec(t.Context(), "UPDATE artisan_service_slots SET starts_at=now()-interval '1 minute' WHERE id=(SELECT slot_id FROM artisan_service_bookings WHERE id=$1)", slot.Booking)
	db.Close(t.Context())
	if e != nil || tag.RowsAffected() != 1 {
		t.Fatalf("advance project appointment: %v", e)
	}
	field := "/bookings/" + slot.Booking.String() + "/visit/"
	visit := "/" + slot.Booking.String() + "/visit/"
	arrival := domainkit.VisitInput{Version: 1, Code: "ca251023a82f5497"}
	pro(inspector, visit+"authorize", arrival, 404)
	pro(principal, visit+"authorize", arrival, 200)
	arrival.Version = 2
	worker(field+"check-in", arrival, 200)
	before := upload("project-before.png", "SERVICE_BEFORE", slot.Booking.String())
	worker(field+"start", domainkit.VisitInput{Version: 3, Media: []ids.ID{before}, Detail: "Checked access and site safety"}, 200)
	after := upload("project-after.png", "SERVICE_AFTER", slot.Booking.String())
	worker(field+"submit", domainkit.VisitInput{Version: 4, Media: []ids.ID{after}, Detail: "Repaired garden wall and checked joints"}, 200)
	result := dataOf[struct {
		Visit struct {
			Digest string `json:"report_digest"`
		}
	}](t, pro(inspector, path, nil, 200))
	photo := domainkit.ProjectPhoto{Request: task.ID, Booking: slot.Booking, Digest: result.Visit.Digest, Phase: "AFTER"}
	pro(principal, "/evidence", photo, 404)
	link := dataOf[domainkit.VisitLink](t, pro(inspector, "/evidence", photo, 200))
	if !link.Valid(time.Now().UTC()) {
		t.Fatal("missing inspector evidence link")
	}
	inspection := domainkit.VisitInput{Version: 5, Digest: photo.Digest, Detail: "Inspected the masonry and reviewed completion photographs"}
	pro(principal, visit+"accept", inspection, 404)
	pro(inspector, visit+"accept", inspection, 200)
	return photo
}
