package e2e

import (
	"net/url"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func verifyScopedRestrictionAppeal(t *testing.T, p *crossEnv, organisation, provider ids.ID, original, restriction, reviewer, supervisor string, mfa *bizUser) {
	t.Helper()
	const internal = "/internal/v1"
	type appeal struct {
		ID           ids.ID `json:"id"`
		Organisation ids.ID `json:"organisation_id"`
		Parent       ids.ID `json:"parent_case_id"`
		Subject      ids.ID `json:"subject_account_id"`
		Outcome      string `json:"outcome"`
	}
	path := internal + "/cases/" + original + "/appeals"
	body := map[string]string{
		"appellant_reference": "artisan-service:account:" + provider.String(),
		"grounds":             "Independent report attributes the disputed damage to an unrelated incident",
	}
	key := ids.New().String()
	submit := func(company ids.ID) response {
		return p.signedCall(platform.BusinessOperationsService, platform.AdminService, serviceauth.Delegation{OrganizationID: company}, "POST", path, body, key)
	}
	out := dataOf[appeal](t, mustStatus(t, submit(organisation), 201))
	if out.ID.IsZero() || out.Organisation != organisation || out.Parent.String() != original || out.Subject != provider {
		t.Fatal("appeal changed the source organisation, case or exact account")
	}
	if replay := dataOf[appeal](t, mustStatus(t, submit(organisation), 201)); replay != out {
		t.Fatal("same appeal receipt changed on replay")
	}
	if r := mustStatus(t, submit(ids.New()), 403); strings.Contains(string(r.body), out.ID.String()) {
		t.Fatal("different company read the appeal receipt")
	}
	casePath := "/cases/" + out.ID.String()
	const base = "/api/v1/admin"
	mustStatus(t, p.as(reviewer, "POST", base+casePath+"/claim", map[string]any{}), 200)
	mustStatus(t, p.as(reviewer, "POST", base+casePath+"/propose", map[string]any{
		"outcome": "OVERTURNED", "rationale": "The original account restriction no longer has matching evidence",
	}), 200)
	decision := map[string]string{"rationale": "A distinct supervisor approved the appeal on independent evidence"}
	mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", casePath+"/decide", decision, mfa.code(t), ids.New().String()), 200)
	readback := internal + "/cases/by-source?kind=APPEAL&reference=" + url.QueryEscape("appeal:"+original)
	confirmed := dataOf[appeal](t, mustStatus(t, p.signedCall(platform.BusinessOperationsService, platform.AdminService,
		serviceauth.Delegation{OrganizationID: organisation}, "GET", readback, nil, ""), 200))
	if confirmed.ID != out.ID || confirmed.Organisation != organisation || confirmed.Subject != provider || confirmed.Outcome != "OVERTURNED" {
		t.Fatal("appeal outcome did not preserve the exact scope")
	}
	history := dataOf[struct {
		Items []struct {
			ID      string `json:"id"`
			CaseID  string `json:"case_id"`
			Account ids.ID `json:"subject_account_id"`
		} `json:"items"`
	}](t, mustStatus(t, p.as(supervisor, "GET", base+"/restrictions?state=LIFTED", nil), 200))
	for _, item := range history.Items {
		if item.ID == restriction && item.CaseID == original && item.Account == provider {
			return
		}
	}
	t.Fatal("appeal did not lift the exact original account restriction")
}
