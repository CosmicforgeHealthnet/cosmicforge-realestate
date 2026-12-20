package integration

import (
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func (h *businessHarness) join(u, owner *businessUser, caps []string) ids.ID {
	h.t.Helper()
	org := owner.registered.OrganisationID
	var role ids.ID
	if err := h.db.Pool.QueryRow(h.t.Context(), `SELECT role_id FROM staff_memberships WHERE organisation_id=$1 AND account_id=$2`, org, owner.registered.AccountID).Scan(&role); err != nil {
		h.t.Fatal(err)
	}
	member := ids.New()
	if _, err := h.db.Pool.Exec(h.t.Context(), `INSERT INTO staff_memberships(id,organisation_id,account_id,role_id,status,effective_at,scope_id) VALUES($1,$2,$3,$4,'ACTIVE',now(),$2)`, member, org, u.registered.AccountID, role); err != nil {
		h.t.Fatal(err)
	}
	for _, cap := range caps {
		if _, err := h.db.Pool.Exec(h.t.Context(), `INSERT INTO staff_scope_grants(id,organisation_id,membership_id,capability,scope_kind,scope_id,inherit,effective_at) VALUES($1,$2,$3,$4,'COMPANY',$2,true,now())`, ids.New(), org, member, cap); err != nil {
			h.t.Fatal(err)
		}
	}
	status, raw := h.call(u, "POST", "/auth/organisation", map[string]any{"organisation_id": org}, nil)
	if status != 200 {
		h.t.Fatalf("select %d %s", status, raw)
	}
	var selected struct {
		Data struct {
			Token string `json:"access_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &selected); err != nil {
		h.t.Fatal(err)
	}
	u.tokens.AccessToken = selected.Data.Token
	u.registered.OrganisationID = org
	return member
}
