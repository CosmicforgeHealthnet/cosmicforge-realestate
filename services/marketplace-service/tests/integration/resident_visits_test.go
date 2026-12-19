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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func TestMarketplaceResidentComplaints(t *testing.T) {
	id, command, report, file := ids.New(), ids.New(), ids.New(), ids.New()
	path := "/resident-visits/" + id.String()
	var posted atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" || r.URL.Path != "/internal/v1/vendor-artisan"+path || r.URL.Query().Get("relationship") != "GUEST" {
			t.Error("wrong resident authority")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"internal_notes": "Hidden instructions", "items": []domainkit.ResidentVisit{{Command: command, Version: 2, Start: time.Now(), State: "CHECKED_IN", Complaints: []domainkit.SupplyFeedbackItem{}}}}})
			return
		}
		var b domainkit.ResidentFeedbackCommand
		if e := json.NewDecoder(r.Body).Decode(&b); e != nil || b.Command != command || b.Version != 2 || len(r.Header.Get("Idempotency-Key")) != 64 {
			t.Error("wrong authority", b, e)
		}
		kind := "REPORT"
		if b.PublicReview != nil {
			kind = "REVIEW"
			if b.EmailHash != security.SHA256Hex([]byte("resident@example.test")) || b.PublicReview.Dimensions["quality"] != 4 || len(b.Evidence) > 0 || b.Reason != "" {
				t.Error("wrong review", b)
			}
		} else if b.Reason != "UNSAFE_WORK" || len(b.Evidence) != 1 || b.Evidence[0] != file || b.EmailHash != "" {
			t.Error("wrong complaint", b)
		}
		posted.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": domainkit.FeedbackReceipt{ID: report, Kind: kind, State: "PENDING"}})
	}))
	defer provider.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: provider.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer, other := k.Account("resident@example.test"), k.Account("visitor@example.test")
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		return 200, domainkit.MediaRef{ID: file, OwnerDomain: "marketplace", OwnerType: "USER", OwnerID: buyer, Class: "IMAGE", Classification: "PRIVATE", Status: "READY", ScanStatus: "CLEAN"}
	}
	if r := k.Actor(buyer, "GET", path+"?relationship=STAFF", "", nil); r.Status != 400 {
		t.Fatal("invalid authority", r.Status)
	}
	uri := path + "?relationship=GUEST"
	if r := k.Actor(buyer, "GET", uri, "", nil); r.Status != 200 || len(r.Items()) != 1 || strings.Contains(string(r.Raw), "Hidden instructions") {
		t.Fatal(string(r.Raw))
	}
	in := domainkit.ResidentComplaint{Command: command, Version: 2, Detail: "Unsafe lifting", Reason: "UNSAFE_WORK", Evidence: []ids.ID{file}}
	if r := k.Actor(other, "POST", uri, ids.New().String(), in); r.Status != 422 || posted.Load() != 0 {
		t.Fatal("foreign media submitted", string(r.Raw))
	}
	if r := k.Actor(buyer, "POST", uri, ids.New().String(), in); r.Status != 202 || r.Data()["id"] != report.String() || posted.Load() != 1 {
		t.Fatal(string(r.Raw))
	}

	in.PublicReview = &domainkit.ResidentReview{Independent: true, Dimensions: map[string]int{"quality": 4}}
	post := func(v any, want, n int) {
		t.Helper()
		r := k.Actor(buyer, "POST", uri, ids.New().String(), v)
		if r.Status != want || int(posted.Load()) != n || strings.Contains(string(r.Raw), security.SHA256Hex([]byte("resident@example.test"))) {
			t.Fatal("incorrect or unsafe response", string(r.Raw))
		}
	}
	post(in, 400, 1)
	in.Reason, in.Evidence, in.Detail = "", nil, "Timely work"
	post(domainkit.ResidentFeedbackCommand{ResidentComplaint: in, EmailHash: strings.Repeat("a", 64)}, 400, 1)
	post(in, 202, 2)
}
