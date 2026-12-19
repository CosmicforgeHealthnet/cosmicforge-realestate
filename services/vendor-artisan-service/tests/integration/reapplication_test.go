package integration

import (
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRejectedEvidenceReapplication(t *testing.T) {
	exerciseEvidenceReplacement(t, false)
}

func TestExpiredEvidenceRenewal(t *testing.T) {
	exerciseEvidenceReplacement(t, true)
}

func exerciseEvidenceReplacement(t *testing.T, renewal bool) {
	outcome, suffix := "REJECTED", "/reapply"
	if renewal {
		outcome, suffix = "EXPIRED", "/renew"
	}
	ctx := t.Context()
	var owner ids.ID
	var captured atomic.Pointer[map[string]any]
	var phase atomic.Int32
	admin, maker, checker := ids.New(), ids.New(), ids.New()
	proof, prior, media, fresh, session := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned upstream read")
		}
		var data any
		switch r.URL.Path {
		case "/internal/v1/cases":
			var b map[string]any
			if json.NewDecoder(r.Body).Decode(&b) != nil || b["source_reference"] != r.Header.Get("Idempotency-Key") || b["kind"] != "HIGH_RISK" {
				t.Error("wrong proof review")
				http.Error(w, "bad", 400)
				return
			}
			captured.Store(&b)
			w.WriteHeader(201)
			return
		case "/internal/v1/cases/by-source":
			body := *captured.Load()
			digest := body["attributes"].(map[string]any)["digest"].(string)
			stage := phase.Load()
			if stage == 1 {
				digest = strings.Repeat("0", 64)
			}
			d := map[string]any{"source_service": "artisan-service", "source_reference": body["source_reference"], "state": "OPEN", "kind": "HIGH_RISK", "attributes": map[string]string{"digest": digest}, "version": 1, "id": admin}
			if stage > 0 {
				d["state"], d["version"], d["outcome"] = "DECIDED", 3, "CLEARED"
				d["proposed_by"], d["decided_by"] = maker, checker
				if stage == 2 {
					d["decided_by"] = maker
				}
			}
			data = d
		case "/internal/v1/verifications/" + proof.String():
			data = map[string]any{"verification_id": proof, "caller_reference": "provider-legal:" + prior.String(), "status": outcome, "verification_type": "IDENTITY", "subject": map[string]any{"subject_type": "USER", "subject_domain": platform.DomainArtisan, "subject_id": owner}}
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
		r := k.ActorSession(owner, session, "POST", path+suffix, key, body)
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r
	}
	send(ids.New().String(), 403)
	exec("UPDATE auth_sessions SET provider_step_up_at=now() WHERE id=$1", session)
	if renewal {
		body["verification_id"] = ids.New()
		send(ids.New().String(), 409)
		body["verification_id"] = proof
		if res := k.Actor(k.Account("other-renewal@example.test"), "POST", path+suffix, ids.New().String(), body); res.Status != 404 {
			t.Fatalf("foreign renewal %d", res.Status)
		}
	} else {
		if res := k.ActorSession(owner, session, "POST", path+"/renew", ids.New().String(), body); res.Status != 409 {
			t.Fatalf("rejected proof must use reapplication: %d", res.Status)
		}
		exec("UPDATE auth_sessions SET provider_step_up_at=NULL WHERE id=$1", session)
		appealKey := ids.New().String()
		challenge := func(key string, want int) map[string]any {
			t.Helper()
			r := k.ActorSession(owner, session, "POST", path+"/appeal", key, map[string]any{"verification_id": proof, "grounds": "Mistaken review of original document"})
			if r.Status != want {
				t.Fatalf("challenge %d want %d %s", r.Status, want, r.Raw)
			}
			return r.Data()
		}
		challenge(ids.New().String(), 403)
		exec("UPDATE auth_sessions SET provider_step_up_at=now() WHERE id=$1", session)
		appeal := challenge(appealKey, 202)
		if appeal["id"] != challenge(appealKey, 202)["id"] {
			t.Fatal("appeal duplicated")
		}
		challenge(ids.New().String(), 409)
		if denied := k.Actor(k.Account("other-evidence@example.test"), "GET", path+"/appeal", "", nil); denied.Status != 404 {
			t.Fatal("appeal visible to another provider")
		}
		for i := range 5 {
			phase.Store(int32(i))
			exec("UPDATE provider_proof_appeals SET next_attempt=now()")
			e := k.App.Sweep(ctx)
			if (e != nil) != (i == 1 || i == 2) {
				t.Fatalf("review phase %d: %v", i, e)
			}
			v := k.Actor(owner, "GET", path+"/appeal", "", nil)
			if v.Status != 200 || (v.Data()["state"] == "OVERTURNED") != (i >= 3) || strings.Contains(string(v.Raw), "Mistaken") {
				t.Fatalf("challenge %s", v.Raw)
			}
		}
		var stripped bool
		if e := k.RT.Pool.QueryRow(ctx, `SELECT grounds IS NULL AND proof_id=$1 AND NOT EXISTS(SELECT FROM provider_role_grants WHERE state='ACTIVE') FROM provider_proof_appeals`, proof).Scan(&stripped); e != nil || !stripped {
			t.Fatal("decision leaked grounds or granted access", e)
		}
	}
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
