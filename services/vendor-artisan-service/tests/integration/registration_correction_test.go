package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestConflictingRegistrationCorrection(t *testing.T) {
	type body = map[string]any
	ctx := t.Context()
	existing, workspace, prior, proof, review, maker, checker := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	var mode, ref atomic.Value
	mode.Store("pending")
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned request")
		}
		var data any
		switch {
		case r.URL.Path == "/internal/v1/verifications/"+proof.String():
			data = body{"verification_id": proof, "caller_reference": "provider-legal:" + prior.String(), "status": "VERIFIED", "expires_at": time.Now().UTC().Add(time.Hour), "verification_type": "BUSINESS", "subject": body{"subject_domain": platform.DomainArtisan, "subject_type": "BUSINESS", "subject_id": workspace}}
		case strings.HasPrefix(r.URL.Path, "/internal/v1/media/"):
			id := ids.MustParse(strings.TrimPrefix(r.URL.Path, "/internal/v1/media/"))
			data = domainkit.MediaRef{ID: id, OwnerDomain: string(platform.DomainArtisan), OwnerType: "BUSINESS", OwnerID: workspace, Class: "VERIFICATION_DOCUMENT", Classification: "DOMAIN_RESTRICTED", Status: "READY"}
		case r.URL.Path == "/internal/v1/cases":
			var request body
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}
			b, _ := json.Marshal(request)
			if strings.Contains(string(b), "CORRECT-2") || strings.Contains(string(b), existing.String()) || strings.Contains(string(b), "media_ids") {
				t.Error("company details exposed")
			}
			key := r.Header.Get("Idempotency-Key")
			if request["source_reference"] != key || ref.Load() != nil && ref.Load() != key {
				t.Error("unstable review key")
			}
			ref.Store(key)
			data = body{"id": review}
		case r.URL.Path == "/internal/v1/cases/by-source":
			key := r.URL.Query().Get("reference")
			digest := strings.TrimPrefix(key, "registry-correction:")
			if mode.Load() == "foreign" {
				digest = "mismatched"
			}
			decision := body{"source_service": platform.ArtisanService, "source_reference": key, "id": review, "kind": "HIGH_RISK", "state": "DECIDED", "outcome": "CLEARED", "version": 4, "proposed_by": maker, "decided_by": checker, "attributes": body{"proposal_digest": digest, "workspace_id": workspace, "legal_verification_id": proof}}
			switch mode.Load() {
			case "pending":
				decision["state"] = "OPEN"
			case "self":
				decision["decided_by"] = maker
			case "refused":
				decision["outcome"] = "RESTRICT"
			}
			data = decision
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body{"data": data})
	}))
	defer source.Close()
	t.Setenv("VERIFICATION_SERVICE_URL", source.URL)
	t.Setenv("ADMIN_SERVICE_URL", source.URL)
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Cfg.Loader = config.New()
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: source.URL, Audience: string(platform.MediaDocumentService), Tokens: rt.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		rt.Media = c
		return usecases.New(rt)
	})
	exec := func(query string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, query, args...); e != nil {
			t.Fatal(e)
		}
	}
	seed := func(actor, w, local, upstream ids.ID) {
		exec(`INSERT INTO provider_workspaces(id,legal_type,created_by,legal_name,registration_country,registration_registry,registration_number) VALUES($1,'BUSINESS',$2,'Depot','NG','CAC','ORIGINAL-1')`, w, actor)
		exec("INSERT INTO provider_workspace_memberships(workspace_id,account_id,membership) VALUES($1,$2,'OWNER')", w, actor)
		exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'BUSINESS_REGISTRATION',$2,$3,$4,ARRAY[$5]::uuid[])`, local, w, actor, upstream, ids.New())
	}
	owner, session, incumbentProof := k.Account("applicant@example.test"), ids.New(), ids.New()
	seed(k.Account("incumbent@example.test"), existing, ids.New(), incumbentProof)
	seed(owner, workspace, prior, proof)
	exec("INSERT INTO provider_verified_business_registrations(country,registry,registration_no,workspace_id,verification_id) VALUES('NG','CAC','ORIGINAL-1',$1,$2)", existing, incumbentProof)
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at) VALUES($1,$2,now(),now(),now()+interval '1 hour')", session, owner)
	path := "/verification-cases/" + prior.String() + "/registration-correction"
	in := body{"expected_version": 1, "verification_id": proof, "registration_number": "CORRECT-2", "media_ids": []ids.ID{ids.New(), ids.New(), ids.New(), ids.New(), ids.New()}, "evidence_types": []string{"BUSINESS_REGISTRATION_DOCUMENT", "REGISTERED_ADDRESS", "BENEFICIAL_OWNERS", "AUTHORIZED_REPRESENTATIVES", "SIGNATORY_AUTHORITY"}}
	send := func(key string, want int) body {
		t.Helper()
		res := k.ActorSession(owner, session, "POST", path, key, in)
		if res.Status != want {
			t.Fatalf("expected %d, got %d %s", want, res.Status, res.Raw)
		}
		if want >= 400 {
			return nil
		}
		return res.Data()
	}
	send(ids.New().String(), 403)
	if ref.Load() != nil {
		t.Fatal("unverified session reached Admin")
	}
	exec("UPDATE auth_sessions SET provider_step_up_at=now() WHERE id=$1", session)
	if send(ids.New().String(), 200)["status"] != "UNDER_REVIEW" {
		t.Fatal("expected review")
	}
	for _, invalid := range []string{"foreign", "self"} {
		mode.Store(invalid)
		send(ids.New().String(), 403)
	}
	mode.Store("refused")
	if send(ids.New().String(), 200)["status"] != "RESTRICT" {
		t.Fatal("expected refusal")
	}
	mode.Store("approved")
	key := ids.New().String()
	draft := send(key, 200)
	if draft["status"] != "DRAFT" || draft["verification_id"] != nil || send(key, 200)["id"] != draft["id"] {
		t.Fatal("incorrect fresh verification", draft)
	}
	send(ids.New().String(), 404)
	var ok bool
	e := k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_registration_corrections a
 JOIN provider_workspace_verification_cases c ON c.id=a.replacement_case JOIN provider_workspaces w ON w.id=c.workspace_id
 WHERE a.previous_case=$1 AND c.verification_id IS NULL AND w.registration_number='CORRECT-2' AND w.id=$2)
 AND (SELECT count(*)=1 FROM provider_verified_business_registrations)
 AND EXISTS(SELECT FROM provider_verified_business_registrations WHERE workspace_id=$3 AND registration_no='ORIGINAL-1')`, prior, workspace, existing).Scan(&ok)
	if e != nil || !ok {
		t.Fatal("registration ownership changed", e)
	}
}
