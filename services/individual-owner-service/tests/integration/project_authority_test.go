package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestOwnerProjectAuthority(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	other := h.register(true)
	h.secure(o)
	h.verifyIdentity(o)
	p := h.createProperty(o, "3 Project Court")
	h.verifyProperty(o, p.ID)
	body := map[string]any{"property_id": p.ID, "contractor_account_id": ids.New(), "inspector_account_id": ids.New(), "scope": "Install irrigation and drainage", "currency": "NGN", "budget_minor": 100000, "expires_at": h.clock.now().Add(48 * time.Hour)}
	r := h.post(o, "/project-authorizations", body)
	h.expect(r, 201, "")
	var pending domainkit.ProjectGrant
	r.data(t, &pending)
	path := "/project-authorizations/" + pending.ID.String()
	signed := func(svc platform.Service, suffix string) result {
		return h.do(call{method: "GET", path: internal + path + suffix, as: svc})
	}
	h.expect(h.get(other, path), 404, "")
	h.expect(signed(platform.ArtisanService, ""), 403, "")
	h.expect(signed(platform.ProfessionalServicesService, ""), 409, "")
	decision := map[string]any{"version": pending.Version, "digest": pending.Digest}
	r = h.post(o, path+"/approve", decision)
	h.expect(r, 200, "")
	h.expect(h.post(o, path+"/approve", decision), 409, "")
	var grant domainkit.ProjectGrant
	r = signed(platform.ProfessionalServicesService, "")
	h.expect(r, 200, "")
	r.data(t, &grant)
	if !grant.Valid(h.clock.now()) || grant.Property != p.ID || grant.Project != pending.Project || h.count("SELECT count(*) FROM owner_project_commitments WHERE grant_id=$1", grant.ID) != 1 {
		t.Fatal("grant or commitment")
	}
	schedule := domainkit.ProjectSchedule{Grant: grant, Version: 1, Lines: []domainkit.ProjectLine{{ID: ids.New(), Type: ids.New(), Kind: "MATERIAL", Unit: "BAG", Quantity: "10", Ceiling: 100000, Specification: "Cement"}}}
	schedule.Digest = schedule.ComputeDigest()
	review := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/internal/v1/professionals/project-contracts/"+grant.Contract.String()+"/schedule" || r.Header.Get("Authorization") == "" {
			t.Error("wrong signed review path")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": schedule})
	}))
	defer review.Close()
	var err error
	h.app.Service.Projects, err = httpx.NewClient(httpx.ClientConfig{BaseURL: review.URL, Tokens: h.app.Cfg.Identity.Signer, Audience: string(platform.ProfessionalServicesService)})
	if err != nil {
		t.Fatal(err)
	}
	suffix := "/schedule?digest=" + schedule.Digest
	h.expect(signed(platform.ProfessionalServicesService, suffix), 409, "")
	h.expect(h.get(o, path+"/schedule"), 200, "")
	h.expect(h.post(o, path+"/schedule", map[string]any{"version": 1, "digest": grant.Digest}), 409, "")
	h.expect(h.post(o, path+"/schedule", map[string]any{"version": 1, "digest": schedule.Digest}), 200, "")
	h.expect(signed(platform.ProfessionalServicesService, suffix), 200, "")
	h.expect(signed(platform.ProfessionalServicesService, "/schedule?digest=bad"), 409, "")
	h.expect(h.post(o, path+"/revoke", map[string]any{"version": grant.Version, "digest": grant.Digest, "reason": "Scope withdrawn"}), 200, "")
	h.expect(signed(platform.ProfessionalServicesService, ""), 409, "")
	h.expect(signed(platform.ProfessionalServicesService, suffix), 409, "")
}
