package integration

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type companyVerification struct {
	id              ids.ID
	status, request atomic.Value
	docs            atomic.Int32
}

func newCompanyVerification() *companyVerification {
	f := &companyVerification{id: ids.New()}
	f.status.Store("PENDING")
	return f
}
func (f *companyVerification) handle(t *testing.T, w http.ResponseWriter, r *http.Request) bool {
	t.Helper()
	const prefix = "/internal/v1/verifications"
	path := prefix + "/" + f.id.String()
	if r.URL.Path != prefix && !strings.HasPrefix(r.URL.Path, path) {
		return false
	}
	if r.Header.Get("Authorization") == "" {
		t.Error("unsigned business verification")
	}
	out := map[string]any{"verification_id": f.id}
	if r.Method == "POST" {
		if !strings.HasPrefix(r.Header.Get("Idempotency-Key"), "professional-company:") {
			t.Error("missing deterministic company key")
		}
		switch r.URL.Path {
		case prefix:
			var req map[string]any
			if e := json.NewDecoder(r.Body).Decode(&req); e != nil || req["verification_type"] != "BUSINESS" {
				t.Error("wrong corporate proof type", e)
			}
			f.request.Store(req)
		case path + "/evidence":
			var doc map[string]any
			if e := json.NewDecoder(r.Body).Decode(&doc); e != nil || doc["evidence_type"] != "BUSINESS_REGISTRATION_DOCUMENT" && doc["evidence_type"] != "SIGNATORY_AUTHORITY" {
				t.Error("wrong authority evidence", e)
			}
			f.docs.Add(1)
		case path + "/submit", path + "/process":
			if f.docs.Load() != 2 {
				t.Error("missing evidence")
			}
		default:
			t.Error("unexpected company operation")
		}
	} else {
		req := f.request.Load().(map[string]any)
		out["subject"], out["caller_reference"], out["verification_type"] = req["subject"], req["caller_reference"], req["verification_type"]
		out["status"], out["expires_at"] = f.status.Load(), time.Now().UTC().Add(time.Hour)
		if out["status"] == "SUBSTITUTED" {
			out["status"], out["caller_reference"] = "VERIFIED", "different"
		}
		if out["status"] == "STALE" {
			out["status"], out["expires_at"] = "VERIFIED", time.Now().UTC().Add(-time.Hour)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
	return true
}
func companyExpect(t *testing.T, r domaintest.Response, want int) map[string]any {
	t.Helper()
	if r.Status != want {
		t.Fatalf("expected %d, received %d %s", want, r.Status, r.Raw)
	}
	if want >= 400 {
		return nil
	}
	return r.Data()
}
func (f *companyVerification) enrol(t *testing.T, k *domaintest.Kit, actor, other ids.ID) ids.ID {
	t.Helper()
	registration, signatory, foreign := ids.New(), ids.New(), ids.New()
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		id := strings.TrimPrefix(c.Path, "/internal/v1/media/")
		owner := actor
		if id == foreign.String() {
			owner = other
		}
		return 200, map[string]any{"media_id": id, "owner_domain": "professional-services", "owner_type": "USER", "owner_id": owner, "media_class": "VERIFICATION_DOCUMENT", "access_classification": "DOMAIN_RESTRICTED", "status": "READY", "scan_status": "CLEAN"}
	}
	body := map[string]any{"registered_name": "Site Construction Ltd", "registration_media_id": registration, "signatory_media_id": foreign}
	post := func(who ids.ID, path string, in any, want int) map[string]any {
		t.Helper()
		r := k.Actor(who, "POST", "/contractor-companies"+path, ids.New().String(), in)
		if r.Status != want {
			t.Fatalf("company submission=%v expected %d, received %d", path != "", want, r.Status)
		}
		return companyExpect(t, r, want)
	}
	post(actor, "", body, 403)
	body["signatory_media_id"] = signatory
	post(other, "", body, 403)
	created := post(actor, "", body, 201)
	post(actor, "", body, 409)
	id := ids.MustParse(created["id"].(string))
	path := "/" + id.String() + "/submit"
	post(actor, path, map[string]any{"digest": "wrong"}, 409)
	post(actor, path, map[string]any{"digest": created["digest"]}, 202)
	read := func(who ids.ID, want int) map[string]any {
		t.Helper()
		r := k.Actor(who, "GET", "/contractor-companies/"+id.String(), "", nil)
		if strings.Contains(string(r.Raw), registration.String()) || strings.Contains(string(r.Raw), signatory.String()) {
			t.Fatal("private evidence in company readback")
		}
		return companyExpect(t, r, want)
	}
	read(other, 403)
	if read(actor, 200)["state"] != "PENDING" {
		t.Fatal("pending identity activated")
	}
	f.status.Store("SUBSTITUTED")
	read(actor, 403)
	f.status.Store("STALE")
	if read(actor, 200)["state"] != "EXPIRED" {
		t.Fatal("stale company")
	}
	return id
}

func (f *companyVerification) tender(t *testing.T, k *domaintest.Kit, actor, other ids.ID, g domainkit.ProjectGrant, current *atomic.Value) {
	t.Helper()
	call := func(who ids.ID, method, path string, want int) map[string]any {
		t.Helper()
		var body any
		key := ""
		if method == "POST" {
			grant := current.Load().(domainkit.ProjectGrant)
			body = map[string]any{"source_domain": grant.Source, "grant_id": grant.ID, "digest": grant.Digest}
			key = ids.New().String()
		}
		r := k.Actor(who, method, path, key, body)
		if r.Status != want {
			t.Fatalf("tender %s %s expected %d, received %d", method, strings.Split(path, "/")[1], want, r.Status)
		}
		return companyExpect(t, r, want)
	}
	const base = "/construction-tenders"
	path := base + "/" + g.Contract.String()
	call(actor, "POST", base, 403)
	f.status.Store("VERIFIED")
	call(actor, "POST", "/project-contracts", 409)
	call(other, "POST", base, 403)
	original := g
	g.Contract, g.ID = ids.New(), ids.New()
	g.Digest = g.ComputeDigest()
	current.Store(g)
	call(actor, "POST", base, 201)
	declined := base + "/" + g.Contract.String()
	call(actor, "POST", declined+"/decline", 200)
	call(actor, "POST", declined+"/accept", 409)
	call(actor, "POST", "/project-contracts", 409)
	// A fresh grant is required after a refusal.
	current.Store(original)
	call(actor, "POST", base, 201)
	call(other, "GET", path, 403)
	if call(actor, "GET", path, 200)["state"] != "OPEN" {
		t.Fatal("missing invitation")
	}
	f.status.Store("REVOKED")
	call(actor, "POST", path+"/accept", 403)
	f.status.Store("VERIFIED")
	call(actor, "POST", path+"/accept", 201)
	call(actor, "POST", path+"/decline", 409)
	if call(actor, "GET", path, 200)["state"] != "ACCEPTED" {
		t.Fatal("missing contract")
	}
}
