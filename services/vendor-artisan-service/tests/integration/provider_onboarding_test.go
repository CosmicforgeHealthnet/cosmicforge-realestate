package integration

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestProviderOnboardingCreatesSixIsolatedDraftPaths(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	other := k.Account("other-provider@example.test")
	for i, roles := range [][]string{{"VENDOR"}, {"ARTISAN"}, {"VENDOR", "ARTISAN"}} {
		account := k.Account(fmt.Sprintf("provider-path-%d@example.test", i))
		body := map[string]any{"legal_type": "INDIVIDUAL", "roles": roles}
		// An account from before sign-in codes has no confirmed address.
		if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE domain_accounts SET email_verified_at=NULL WHERE id=$1`, account); err != nil {
			t.Fatal(err)
		}
		if r := k.Actor(account, http.MethodPost, "/onboarding", "unverified", body); r.Status != http.StatusForbidden {
			t.Fatalf("unverified email received status %d", r.Status)
		}
		if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE domain_accounts SET email_verified_at=now(),roles='{}' WHERE id=$1`, account); err != nil {
			t.Fatal(err)
		}
		options := k.Actor(account, "GET", "/onboarding/options", "", nil)
		if options.Status != 200 || len(options.Data()["paths"].([]any)) != 6 || len(options.Data()["roles"].([]any)) != 2 {
			t.Fatal("expected six paths and only two roles")
		}
		if r := k.Actor(account, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": "BUSINESS", "roles": []string{"BOTH"}}); r.Status != 400 {
			t.Fatalf("third role: %d", r.Status)
		}
		for _, legalType := range []string{"INDIVIDUAL", "BUSINESS"} {
			body["legal_type"] = legalType
			created := k.Actor(account, http.MethodPost, "/onboarding", ids.New().String(), body)
			if created.Status != http.StatusCreated || created.Data()["legal_type"] != legalType || created.Data()["state"] != "DRAFT" {
				t.Fatalf("create draft: %d %s", created.Status, created.Raw)
			}
			flow, _ := created.Data()["id"].(string)
			resumed := k.Actor(account, http.MethodPost, "/onboarding", ids.New().String(), body)
			if resumed.Status != http.StatusOK || resumed.Data()["id"] != flow || len(resumed.Data()["roles"].([]any)) != len(roles) {
				t.Fatalf("resume changed the draft: %d %s", resumed.Status, resumed.Raw)
			}
			if r := k.Actor(other, http.MethodGet, "/onboarding/"+flow, "", nil); r.Status != http.StatusNotFound {
				t.Fatalf("another account could access the draft: %d", r.Status)
			}
			if roles[0] == "VENDOR" {
				path := "/onboarding/" + flow + "/role-details/VENDOR"
				input := map[string]any{"expected_version": 1, "details": map[string]any{
					"categories": []string{"vendor/building-materials-construction-supplies/cement-concrete-aggregates"}, "merchant_models": []string{"RETAIL"},
				}}
				vendor := input["details"].(map[string]any)
				vendor["listing_modes"] = []string{"BOOKING"}
				if r := k.Actor(account, "PUT", path, ids.New().String(), input); r.Status != 400 {
					t.Fatalf("invalid mode %d", r.Status)
				}
				vendor["listing_modes"] = []string{"WHOLESALE"}
				vendor["availability"] = []string{"EVENINGS"}
				if r := k.Actor(account, "PUT", path, ids.New().String(), input); r.Status != 400 {
					t.Fatalf("wrong role availability %d", r.Status)
				}
				delete(vendor, "availability")
				if r := k.Actor(account, http.MethodPut, path, ids.New().String(), input); r.Status != http.StatusOK {
					t.Fatalf("save Vendor application details: %d %s", r.Status, r.Raw)
				}
				if r := k.Actor(account, http.MethodPut, path, ids.New().String(), input); r.Status != http.StatusConflict {
					t.Fatalf("stale role draft version was accepted: %d", r.Status)
				}
				input["expected_version"] = 2
				input["details"] = map[string]any{"categories": []string{"artisan/building-construction-trades/masonry-bricklaying"}}
				if r := k.Actor(account, http.MethodPut, path, ids.New().String(), input); r.Status != http.StatusBadRequest {
					t.Fatalf("cross-role category returned %d", r.Status)
				}
			}
			if slices.Contains(roles, "ARTISAN") {
				if r := k.Actor(account, http.MethodPost, "/onboarding/"+flow+"/submit", ids.New().String(), nil); r.Status != http.StatusUnprocessableEntity {
					t.Fatalf("submission with an unfinished role returned %d", r.Status)
				}
				input := map[string]any{"expected_version": 1, "details": map[string]any{
					"categories": []string{"artisan/building-construction-trades/masonry-bricklaying"}, "regions": []string{"NG-LA"}, "listing_modes": []string{"BOOKING"}, "availability": []string{"BY_APPOINTMENT"},
				}}
				if r := k.Actor(account, http.MethodPut, "/onboarding/"+flow+"/role-details/ARTISAN", ids.New().String(), input); r.Status != http.StatusOK {
					t.Fatalf("save Artisan application details: %d %s", r.Status, r.Raw)
				}
			}
			submitted := k.Actor(account, http.MethodPost, "/onboarding/"+flow+"/submit", ids.New().String(), nil)
			if submitted.Status != http.StatusAccepted || submitted.Data()["state"] != "SUBMITTED" {
				t.Fatalf("submit returned %d %s", submitted.Status, submitted.Raw)
			}
			for role, app := range submitted.Data()["applications"].(map[string]any) {
				if app.(map[string]any)["state"] != "EVIDENCE_REQUIRED" {
					t.Fatalf("role %s bypassed evidence", role)
				}
			}
			if replay := k.Actor(account, "POST", "/onboarding/"+flow+"/submit", ids.New().String(), nil); replay.Status != 202 || !reflect.DeepEqual(replay.Data(), submitted.Data()) {
				t.Fatalf("replayed submit changed application: %s", replay.Raw)
			}
			var events int
			if err := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND event_type='artisan.role.application_submitted.v1'`, flow).Scan(&events); err != nil || events != len(roles) {
				t.Fatalf("submission events %d %v", events, err)
			}
			checklist := "/onboarding/" + flow + "/requirements"
			if r := k.Actor(other, "GET", checklist, "", nil); r.Status != 404 {
				t.Fatalf("foreign checklist: %d", r.Status)
			}
			r := k.Actor(account, "GET", checklist, "", nil)
			if r.Status != 200 {
				t.Fatalf("checklist: %s", r.Raw)
			}
			actions := r.Data()["next_actions"].([]any)
			if len(actions) != 1 || actions[0] != "SAVE_LEGAL_DETAILS" {
				t.Fatalf("incorrect next actions %v", actions)
			}
			requirements := r.Data()["items"].([]any)
			common := "IDENTITY"
			if legalType == "BUSINESS" {
				common = "BUSINESS_REGISTRATION"
			}
			if len(requirements) != 1+len(roles) || requirements[0].(map[string]any)["requirement_key"] != common {
				t.Fatalf("wrong common proof: %v", requirements)
			}
			for index, raw := range requirements {
				it := raw.(map[string]any)
				if index > 0 && len(it["schema_versions"].([]any)) == 0 {
					t.Fatal("missing category schema versions")
				}
				if it["state"] != "MISSING" || index > 0 && (it["requirement_key"] != "CATEGORY_ELIGIBILITY" || !slices.Contains(roles, it["role"].(string))) {
					t.Fatalf("incorrect proof: %v", it)
				}
			}
			workspaceID := created.Data()["workspace_id"].(string)
			if len(roles) == 1 {
				verifyAdditionalRole(t, k, account, other, flow, workspaceID, roles[0], submitted.Data())
			}
			selectPath := "/workspaces/" + workspaceID + "/select"
			if r := k.Actor(other, http.MethodPost, selectPath, ids.New().String(), nil); r.Status != http.StatusNotFound {
				t.Fatalf("another account could select workspace: %d", r.Status)
			}
			if r := k.Actor(account, http.MethodPost, selectPath, ids.New().String(), nil); r.Status != http.StatusOK {
				t.Fatalf("workspace selection: %d %s", r.Status, r.Raw)
			}
			me := k.Actor(account, http.MethodGet, "/me", "", nil)
			caps := k.Actor(account, "GET", "/capabilities?workspace_id="+workspaceID, "", nil)
			if caps.Status != 200 || len(caps.Items()) != 2 || !reflect.DeepEqual(me.Data()["role_grants"], caps.Data()["items"]) {
				t.Fatalf("workspace grants mismatch: %s vs %s", me.Raw, caps.Raw)
			}
			if current, ok := me.Data()["active_workspace"].(map[string]any); !ok || current["workspace_id"] != workspaceID {
				t.Fatalf("selected workspace was not read back: %d %s", me.Status, me.Raw)
			}
		}
		if r := k.Actor(account, http.MethodGet, "/work-requests", "", nil); r.Status != http.StatusForbidden {
			t.Fatalf("a draft granted access to legacy Artisan work: %d", r.Status)
		}
	}
}

func verifyAdditionalRole(t *testing.T, k *domaintest.Kit, account, other ids.ID, flow, workspaceID, firstRole string, submitted map[string]any) {
	t.Helper()
	role := "ARTISAN"
	details := map[string]any{"categories": []string{"artisan/building-construction-trades/masonry-bricklaying"}, "regions": []string{"NG-LA"}}
	if firstRole == role {
		role = "VENDOR"
		details = map[string]any{"categories": []string{"vendor/building-materials-construction-supplies/cement-concrete-aggregates"}, "merchant_models": []string{"RETAIL"}}
	}
	input := map[string]any{"workspace_id": workspaceID, "role": role}
	if r := k.Actor(other, http.MethodPost, "/roles/applications", ids.New().String(), input); r.Status != http.StatusNotFound {
		t.Fatalf("another account could add a role: %d %s", r.Status, r.Raw)
	}
	added := k.Actor(account, http.MethodPost, "/roles/applications", ids.New().String(), input)
	if added.Status != http.StatusCreated || added.Data()["workspace_id"] != workspaceID {
		t.Fatalf("add role: %d %s", added.Status, added.Raw)
	}
	if r := k.Actor(account, http.MethodPost, "/onboarding/"+flow+"/submit", ids.New().String(), nil); r.Status != http.StatusUnprocessableEntity {
		t.Fatalf("an incomplete additional application was accepted: %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(account, http.MethodPut, "/onboarding/"+flow+"/role-details/"+role, ids.New().String(), map[string]any{
		"expected_version": 1, "details": details,
	}); r.Status != http.StatusOK {
		t.Fatalf("save additional details: %d %s", r.Status, r.Raw)
	}
	final := k.Actor(account, http.MethodPost, "/onboarding/"+flow+"/submit", ids.New().String(), nil)
	if final.Status != http.StatusAccepted {
		t.Fatalf("submit additional role: %d %s", final.Status, final.Raw)
	}
	applications := final.Data()["applications"].(map[string]any)
	if applications[role].(map[string]any)["state"] != "EVIDENCE_REQUIRED" ||
		!reflect.DeepEqual(applications[firstRole], submitted["applications"].(map[string]any)[firstRole]) {
		t.Fatalf("additional submission changed an existing application: %s", final.Raw)
	}
	replayed := k.Actor(account, http.MethodPost, "/roles/applications", ids.New().String(), input)
	if replayed.Status != http.StatusOK || !reflect.DeepEqual(replayed.Data(), final.Data()) {
		t.Fatalf("repeated request changed the applications: %d %s", replayed.Status, replayed.Raw)
	}
}

func TestProviderWorkspaceRegistrationDraftIsPrivate(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	makeBusiness := func(email string) (ids.ID, string) {
		t.Helper()
		account := k.Account(email)
		if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1`, account); err != nil {
			t.Fatal(err)
		}
		flow := k.Actor(account, http.MethodPost, "/onboarding", ids.New().String(), map[string]any{"legal_type": "BUSINESS", "roles": []string{"VENDOR"}})
		if flow.Status != http.StatusCreated {
			t.Fatalf("business draft: %d %s", flow.Status, flow.Raw)
		}
		return account, "/workspaces/" + flow.Data()["workspace_id"].(string)
	}
	owner, workspace := makeBusiness("business-one@example.test")
	other, duplicate := makeBusiness("business-two@example.test")
	input := map[string]any{"expected_version": 1, "legal_name": "Test Supplies Limited", "registration_country": "ng", "registration_registry": "cac", "registration_number": "rc-test-001"}
	result := k.Actor(owner, http.MethodPatch, workspace, ids.New().String(), input)
	if result.Status != http.StatusOK || result.Data()["registration_number"] != "RC-TEST-001" || result.Data()["version"] != float64(2) {
		t.Fatalf("registered business: %d %s", result.Status, result.Raw)
	}
	if r := k.Actor(other, http.MethodPatch, duplicate, ids.New().String(), input); r.Status != http.StatusOK {
		t.Fatalf("an unverified registration blocked another applicant: %d", r.Status)
	}
	if r := k.Actor(other, http.MethodGet, workspace, "", nil); r.Status != http.StatusNotFound {
		t.Fatalf("another account could read legal details: %d %s", r.Status, r.Raw)
	}
	company := map[string]any{"legal_type": "BUSINESS", "roles": []string{"ARTISAN"}}
	key := ids.New().String()
	separate := k.Actor(owner, http.MethodPost, "/workspaces", key, company)
	if separate.Status != http.StatusCreated {
		t.Fatalf("create second company: %d %s", separate.Status, separate.Raw)
	}
	separateWorkspace := "/workspaces/" + separate.Data()["workspace_id"].(string)
	if separateWorkspace == workspace || separate.Data()["legal_name"] != nil {
		t.Fatalf("second company inherited the other company's identity: %s", separate.Raw)
	}
	if r := k.Actor(owner, http.MethodPost, "/workspaces", key, company); r.Status != http.StatusCreated || r.Data()["workspace_id"] != separate.Data()["workspace_id"] {
		t.Fatalf("retry created another workspace: %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(owner, http.MethodGet, workspace+"/onboarding", "", nil); r.Status != http.StatusOK || r.Data()["legal_name"] != input["legal_name"] {
		t.Fatalf("existing company changed: %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(other, http.MethodGet, separateWorkspace+"/onboarding", "", nil); r.Status != http.StatusNotFound {
		t.Fatalf("second company visible to another account: %d %s", r.Status, r.Raw)
	}
}
