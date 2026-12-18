package integration

import (
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRejectedEvidenceReapplication(t *testing.T) {
	ctx := t.Context()
	var owner ids.ID
	proof, prior, media, fresh, session := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned upstream read")
		}
		var data any
		switch r.URL.Path {
		case "/internal/v1/verifications/" + proof.String():
			data = map[string]any{"verification_id": proof, "caller_reference": "provider-legal:" + prior.String(), "status": "REJECTED", "verification_type": "IDENTITY", "subject": map[string]any{"subject_type": "USER", "subject_domain": platform.DomainArtisan, "subject_id": owner}}
		case "/internal/v1/media/" + fresh.String():
			data = domainkit.MediaRef{ID: fresh, OwnerDomain: string(platform.DomainArtisan), OwnerType: "USER", OwnerID: owner, Class: "VERIFICATION_DOCUMENT", Classification: "DOMAIN_RESTRICTED", Status: "READY"}
		default:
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
	owner = k.Account("evidence-retry@example.test")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", owner)
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at) VALUES($1,$2,now(),now(),now()+interval '1 hour')", session, owner)
	draft := k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": "INDIVIDUAL", "roles": []string{"ARTISAN"}})
	if draft.Status != 201 {
		t.Fatal(string(draft.Raw))
	}
	workspace := draft.Data()["workspace_id"]
	exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'IDENTITY',$3,$3,$4,ARRAY[$5]::uuid[])`, prior, workspace, owner, proof, media)
	path := "/verification-cases/" + prior.String()
	body := map[string]any{"verification_id": proof, "reason": "New image of document", "media_ids": []ids.ID{fresh}}
	send := func(key string, want int) domaintest.Response {
		t.Helper()
		r := k.ActorSession(owner, session, "POST", path+"/reapply", key, body)
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r
	}
	send(ids.New().String(), 403)
	exec("UPDATE auth_sessions SET provider_step_up_at=now() WHERE id=$1", session)
	body["media_ids"] = []ids.ID{media}
	send(ids.New().String(), 422)
	body["media_ids"] = []ids.ID{fresh}
	key := ids.New().String()
	accepted := send(key, 201)
	next := accepted.Data()["id"]
	if next == prior.String() || accepted.Data()["status"] != "DRAFT" || next != send(key, 201).Data()["id"] {
		t.Fatal("replacement draft mismatch")
	}
	send(ids.New().String(), 404)
	var intact bool
	e := k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_workspace_verification_cases old JOIN provider_workspace_verification_cases n ON old.superseded_by=n.id WHERE old.id=$1 AND n.id=$2 AND n.verification_id IS NULL AND old.verification_id=$3 AND old.evidence_media_ids=ARRAY[$4]::uuid[] AND n.evidence_media_ids=ARRAY[$5]::uuid[])`, prior, next, proof, media, fresh).Scan(&intact)
	if e != nil || !intact {
		t.Fatalf("lost prior decision %v", e)
	}
}
