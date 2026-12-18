package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func TestMarketplaceJobClarifications(t *testing.T) {
	id, question := ids.New(), ids.New()
	var forwarded atomic.Int32
	var substituted atomic.Bool
	answer := domainkit.JobClarification{Version: 8, Question: &question, Topic: "MATERIALS", Detail: "Supplier delivers separately"}
	ref := domainkit.JobClarificationRecord{JobClarification: answer, ID: ids.New(), Request: id, Kind: "ANSWER", Author: "BUYER", At: time.Now().UTC()}
	ref.Version++
	base := "/internal/v1/vendor-artisan/job-requests/" + id.String()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned command")
		}
		w.Header().Set("Content-Type", "application/json")
		record := ref
		if substituted.Load() {
			record.Request = ids.New()
		}
		var data any
		switch r.Method {
		case "POST":
			forwarded.Add(1)
			var in domainkit.JobClarification
			if e := json.NewDecoder(r.Body).Decode(&in); e != nil || r.Header.Get("Idempotency-Key") == "" || r.URL.Path != base+"/clarify" || in.Version != 8 || in.Question == nil || *in.Question != question {
				t.Error("wrong signed scope", e)
			}
			data = record
		case "GET":
			if r.URL.Path != base+"/clarifications" {
				t.Error("wrong path", r.URL.Path)
			}
			data = map[string]any{"items": []domainkit.JobClarificationRecord{record}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer upstream.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: upstream.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer := k.Account("clarification@example.test")
	path := "/service-requests/" + id.String()
	send := func(key string, want int) {
		t.Helper()
		if r := k.Actor(buyer, "POST", path+"/clarify", key, answer); r.Status != want {
			t.Fatalf("expected %d got %d: %s", want, r.Status, r.Raw)
		}
	}
	read := func(want int) {
		t.Helper()
		if r := k.Actor(buyer, "GET", path+"/clarifications", "", nil); r.Status != want || want == 200 && len(r.Items()) != 1 {
			t.Fatalf("expected %d got %d: %s", want, r.Status, r.Raw)
		}
	}
	key := ids.New().String()
	send(key, 200)
	send(key, 200)
	if forwarded.Load() != 1 {
		t.Fatal("answer replayed upstream")
	}
	read(200)
	substituted.Store(true)
	send(ids.New().String(), 409)
	read(409)
}
