package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestMarketplaceJobTriage(t *testing.T) {
	var buyer ids.ID
	video, request := ids.New(), ids.New()
	var forwarded, shared atomic.Int32
	var wrong, dirty atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in domainkit.BuyerDemand
		if r.Header.Get("Authorization") == "" || r.URL.Path != "/internal/v1/vendor-artisan/job-requests" || r.Method != "POST" || json.NewDecoder(r.Body).Decode(&in) != nil || in.Buyer != buyer || in.Intake == nil || in.Triage != nil || len(in.Intake.Files) != 1 || in.Intake.Files[0] != video || !in.Intake.Consent {
			t.Error("unbound private service request")
			http.Error(w, "invalid", 400)
			return
		}
		forwarded.Add(1)
		summary, err := in.Intake.Summary(in.Buyer, false)
		if err != nil {
			t.Error(err)
			return
		}
		if wrong.Load() {
			summary.Digest = strings.Repeat("a", 64)
		}
		in.Triage = summary
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": domainkit.JobRequest{ID: request, Version: 1, State: "OPEN", Demand: in.JobDemand}})
	}))
	defer provider.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: provider.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer = k.Account("customer-triage@example.test")
	other := k.Account("other-triage@example.test")
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		if c.Caller != platform.MarketplaceService {
			t.Error("wrong media caller")
		}
		ref := domainkit.MediaRef{ID: video, OwnerDomain: "marketplace", OwnerID: buyer, OwnerType: domainkit.TriageOwner, Class: "VIDEO", Status: "READY", ScanStatus: "CLEAN", Classification: "DOMAIN_RESTRICTED"}
		if dirty.Load() {
			ref.ScanStatus = "PENDING"
		}
		switch c.Path {
		case "/internal/v1/media/uploads":
			owner := c.Body["owner"].(map[string]any)
			if c.Method != "POST" || c.Key == "" || owner["owner_id"] != buyer.String() || owner["owner_type"] != domainkit.TriageOwner || owner["owner_domain"] != "marketplace" || c.Body["media_class"] != "VIDEO" || c.Body["access_classification"] != "DOMAIN_RESTRICTED" {
				t.Error("wrong upload binding")
			}
			return 201, map[string]any{"media": ref, "upload": map[string]any{"method": "PUT", "url": "https://storage.example.test/private"}}
		case "/internal/v1/media/" + video.String(), "/internal/v1/media/" + video.String() + "/complete":
			return 200, ref
		case "/internal/v1/media/" + video.String() + "/access-policy":
			grants := c.Body["grants"].([]any)
			if c.Method != "PUT" || len(grants) != 1 || grants[0].(map[string]any)["service"] != string(platform.ArtisanService) || c.Body["access_classification"] != "DOMAIN_RESTRICTED" {
				t.Error("unexpected sharing scope")
			}
			shared.Add(1)
			return 200, c.Body
		default:
			t.Error("unexpected media call", c.Path)
			return 404, nil
		}
	}
	call := func(who ids.ID, method, path, key string, body any, status int) domaintest.Response {
		t.Helper()
		r := k.Actor(who, method, path, key, body)
		if r.Status != status {
			t.Fatalf("expected %d, got %d: %s", status, r.Status, r.Raw)
		}
		return r
	}
	base := "/service-requests"
	uploads := base + "/triage-uploads"
	media := uploads + "/" + video.String()
	call(buyer, "POST", uploads, ids.New().String(), map[string]any{"filename": "fault.mp4", "mime_type": "video/mp4", "size_bytes": 35100, "checksum_sha256": strings.Repeat("a", 64)}, 201)
	call(other, "POST", media+"/complete", ids.New().String(), nil, 404)
	call(buyer, "POST", media+"/complete", ids.New().String(), nil, 200)
	call(buyer, "GET", media, "", nil, 200)
	detail := domainkit.JobTriage{Mode: "REMOTE_FIRST", Payer: "CUSTOMER", Confirmed: true, Safe: true, Model: "Outdoor switch", Serial: "TEST-SERIAL-251", History: "No response", Files: []ids.ID{video}}
	data := map[string]any{"service_id": ids.New(), "service_version": 1, "description": "Repair outdoor switch", "access_requirements": "Ground floor", "region": "NG-LA", "property_type": "RESIDENTIAL", "deadline": time.Now().UTC().Add(time.Hour), "triage": &detail}
	call(buyer, "POST", base, ids.New().String(), data, 400)
	detail.Consent = true
	call(other, "POST", base, ids.New().String(), data, 422)
	dirty.Store(true)
	call(buyer, "POST", base, ids.New().String(), data, 422)
	if shared.Load() != 0 || forwarded.Load() != 0 {
		t.Fatal("unapproved attachment shared")
	}
	dirty.Store(false)
	wrong.Store(true)
	call(buyer, "POST", base, ids.New().String(), data, 409)
	wrong.Store(false)
	key := ids.New().String()
	for range 2 {
		r := call(buyer, "POST", base, key, data, 200)
		if strings.Contains(string(r.Raw), detail.Serial) || strings.Contains(string(r.Raw), video.String()) || !strings.Contains(string(r.Raw), "triage_summary") {
			t.Fatal("private details copied into summary")
		}
	}
	if forwarded.Load() != 2 || shared.Load() != 2 {
		t.Fatal("idempotent submission repeated upstream", forwarded.Load(), shared.Load())
	}
}
