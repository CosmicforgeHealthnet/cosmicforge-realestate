package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func (h *businessHarness) grant(u *businessUser, capability string) {
	h.t.Helper()
	if _, err := h.db.Pool.Exec(h.t.Context(), `INSERT INTO staff_scope_grants(id,organisation_id,membership_id,capability,scope_kind,scope_id,inherit,effective_at) SELECT $1,m.organisation_id,m.id,$3,'COMPANY',m.organisation_id,true,now() FROM staff_memberships m WHERE m.account_id=$2 AND m.organisation_id<>(SELECT organisation_id FROM staff_memberships WHERE account_id=$2 AND kind='OWNER' LIMIT 1)`, ids.New(), u.registered.AccountID, capability); err != nil {
		h.t.Fatal(err)
	}
}
