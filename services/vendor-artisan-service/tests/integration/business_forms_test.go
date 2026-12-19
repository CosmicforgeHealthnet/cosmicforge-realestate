package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestDeclaredBusinessForms(t *testing.T) {
	type body = map[string]any
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App { return usecases.NewWithVerification(rt, nil) })
	ctx := t.Context()
	owner, other := k.Account("forms-owner@example.test"), k.Account("unrelated@example.test")
	if _, e := k.RT.Pool.Exec(ctx, "UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", owner); e != nil {
		t.Fatal(e)
	}
	check := func(r domaintest.Response, want int) body {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		if want >= 400 {
			return nil
		}
		return r.Data()
	}
	command := func(method, path string, in body, want int) body {
		t.Helper()
		return check(k.Actor(owner, method, path, ids.New().String(), in), want)
	}
	for _, tc := range []struct {
		form, country, registry string
		extra                   []string
	}{
		{"SOLE_PROPRIETORSHIP", "NG", "CAC", []string{"PROPRIETOR_IDENTITY"}},
		{"PARTNERSHIP", "NG", "CAC", []string{"PARTNERSHIP_AGREEMENT"}},
		{"COMPANY", "GH", "LOCAL", []string{"JURISDICTION_AUTHORITY"}},
		{"OTHER", "NG", "CAC", []string{"CONSTITUTION_DOCUMENT", "JURISDICTION_AUTHORITY"}},
	} {
		t.Run(tc.form, func(t *testing.T) {
			draft := command("POST", "/workspaces", body{"legal_type": "BUSINESS", "roles": []string{"VENDOR", "ARTISAN"}}, 201)
			wid := draft["workspace_id"].(string)
			root := "/workspaces/" + wid
			check(k.Actor(other, "GET", root, "", nil), 404)
			current := check(k.Actor(owner, "GET", root, "", nil), 200)
			in := body{"expected_version": current["version"], "legal_name": "Example supplier", "registration_country": tc.country, "registration_registry": tc.registry, "registration_number": "AB-123", "business_form": "UNKNOWN"}
			command("PATCH", root, in, 400)
			in["business_form"] = tc.form
			ready := command("PATCH", root, in, 200)
			types := append([]string{"BUSINESS_REGISTRATION_DOCUMENT", "REGISTERED_ADDRESS", "BENEFICIAL_OWNERS", "AUTHORIZED_REPRESENTATIVES", "SIGNATORY_AUTHORITY"}, tc.extra...)
			if ready["business_form"] != tc.form || len(ready["required_evidence"].([]any)) != len(types) {
				t.Fatal(ready)
			}
			var media []ids.ID
			for range types {
				media = append(media, ids.New())
			}
			source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.Header.Get("Authorization") == "" {
					http.NotFound(w, r)
					return
				}
				id := ids.MustParse(strings.TrimPrefix(r.URL.Path, "/internal/v1/media/"))
				asset := domainkit.MediaRef{ID: id, OwnerDomain: string(platform.DomainArtisan), OwnerType: "BUSINESS", OwnerID: ids.MustParse(wid), Class: "VERIFICATION_DOCUMENT", Classification: "DOMAIN_RESTRICTED", Status: "READY"}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(body{"data": asset})
			}))
			defer source.Close()
			client, e := httpx.NewClient(httpx.ClientConfig{BaseURL: source.URL, Audience: string(platform.MediaDocumentService), Tokens: k.RT.Cfg.Identity.Signer})
			if e != nil {
				t.Fatal(e)
			}
			k.RT.Media = client
			path := root + "/verification-cases"
			evidence := body{"requirement_key": "BUSINESS_REGISTRATION", "media_ids": media[:5]}
			command("POST", path, evidence, 422)
			evidence["evidence_types"] = types[:5]
			command("POST", path, evidence, 422)
			evidence["media_ids"], evidence["evidence_types"] = media, types
			command("POST", path, evidence, 201)
			in["expected_version"], in["business_form"] = ready["version"], "COMPANY"
			command("PATCH", root, in, 409)
			if _, e := k.RT.Pool.Exec(ctx, "UPDATE provider_workspaces SET business_form=NULL WHERE id=$1", wid); e == nil || !strings.Contains(e.Error(), "legal form bound") {
				t.Fatal("form was not protected", e)
			}
		})
	}
}
