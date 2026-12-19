package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestBusinessRepresentativeReplacement(t *testing.T) {
	ctx := t.Context()
	proofs := map[string]map[string]any{}
	var workspace, owner, prior, proof, old ids.ID
	alien := ids.New()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") == "" {
			t.Error("unsigned business evidence read")
			w.WriteHeader(403)
			return
		}
		var data any
		if r.URL.Path == "/internal/v1/verifications/"+proof.String() {
			data = proofs[proof.String()]
		} else if strings.HasPrefix(r.URL.Path, "/internal/v1/media/") {
			id := ids.MustParse(strings.TrimPrefix(r.URL.Path, "/internal/v1/media/"))
			subject := workspace
			if id == alien {
				subject = ids.New()
			}
			data = domainkit.MediaRef{ID: id, OwnerDomain: string(platform.DomainArtisan), OwnerType: "BUSINESS", OwnerID: subject, Class: "VERIFICATION_DOCUMENT", Classification: "DOMAIN_RESTRICTED", Status: "READY"}
		} else {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer source.Close()
	t.Setenv("VERIFICATION_SERVICE_URL", source.URL)
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Cfg.Loader = config.New()
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: source.URL, Audience: string(platform.MediaDocumentService), Tokens: rt.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		rt.Media = c
		return usecases.New(rt)
	})
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = seed.Apply(ctx, k.RT.Pool); err != nil {
		t.Fatal(err)
	}
	booking := seedRentalOperator(t, k, ids.New(), time.Now().UTC().Add(time.Hour), proofs)
	if err = k.RT.Pool.QueryRow(ctx, `SELECT workspace_id,opened_by,id,verification_id,evidence_media_ids[1] FROM provider_workspace_verification_cases WHERE requirement_key='BUSINESS_REGISTRATION'`).Scan(&workspace, &owner, &prior, &proof, &old); err != nil {
		t.Fatal(err)
	}
	proofs[proof.String()]["status"] = "VERIFIED"
	proofs[proof.String()]["expires_at"] = time.Now().UTC().Add(24 * time.Hour)
	session := ids.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at) VALUES($1,$2,now(),now(),now()+interval '1 hour')", session, owner)
	path := "/verification-cases/" + prior.String() + "/representatives"
	docs := []ids.ID{ids.New(), ids.New(), ids.New(), ids.New(), ids.New()}
	types := []string{"BUSINESS_REGISTRATION_DOCUMENT", "REGISTERED_ADDRESS", "BENEFICIAL_OWNERS", "AUTHORIZED_REPRESENTATIVES", "SIGNATORY_AUTHORITY"}
	body := map[string]any{"verification_id": proof, "reason": "New directors and signing authority", "media_ids": docs, "evidence_types": types}
	send := func(key string, want int) domaintest.Response {
		t.Helper()
		res := k.ActorSession(owner, session, "POST", path, key, body)
		if res.Status != want {
			t.Fatalf("representatives %d want %d %s", res.Status, want, res.Raw)
		}
		return res
	}
	send(ids.New().String(), 403)
	exec("UPDATE auth_sessions SET provider_step_up_at=now() WHERE id=$1", session)
	docs[3] = old
	send(ids.New().String(), 422)
	docs[3] = alien
	send(ids.New().String(), 422)
	docs[3] = ids.New()
	types[4] = "BUSINESS_LICENCE"
	send(ids.New().String(), 422)
	types[4] = "SIGNATORY_AUTHORITY"
	key := ids.New().String()
	result := send(key, 201).Data()
	if result["status"] != "DRAFT" || result["id"] != send(key, 201).Data()["id"] || result["verification_id"] != nil {
		t.Fatal("replacement auto-approved or duplicated")
	}
	send(ids.New().String(), 404)
	var intact bool
	err = k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_workspace_verification_cases c JOIN provider_workspace_verification_cases n ON n.id=c.superseded_by
 JOIN provider_eligibility_reviews v ON v.legal_case_id=c.id
 WHERE c.verification_id=$1 AND n.id=$2 AND n.workspace_id=c.workspace_id AND n.subject_id=c.subject_id
 AND n.opened_by=c.opened_by AND v.expires_at<=now() AND n.verification_id IS NULL AND cardinality(n.evidence_types)=5)
 AND EXISTS(SELECT FROM artisan_service_bookings WHERE id=$3 AND state='CONFIRMED')`, proof, result["id"], booking).Scan(&intact)
	if err != nil || !intact {
		t.Fatal("authority changed without maintaining history or scoped expiry", err)
	}
	// A delayed Admin approval cannot extend an already superseded proof.
	exec("UPDATE provider_eligibility_reviews SET expires_at=now()+interval '1 month' WHERE legal_case_id=$1", prior)
	if err = k.RT.Pool.QueryRow(ctx, "SELECT expires_at<=now() FROM provider_eligibility_reviews WHERE legal_case_id=$1", prior).Scan(&intact); err != nil || !intact {
		t.Fatal("late decision reactivated a retired representative", err)
	}
}
