package e2e

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Exercise company reporting, departure and consent on the independently
// reviewed dual-role workspace while both approvals are still current.
func (j *providerJourney) exerciseStaffContact(employee *providerJourney) {
	t := j.t
	t.Helper()
	workspace := providerPrefix + "/workspaces/" + j.workspace
	reports := map[string]any{"label": "Operations reports", "permissions": []string{"VENDOR_REPORTS", "ARTISAN_REPORTS", "COMBINED_REPORTS"}}
	j.request(j.owner, "POST", workspace+"/staff-roles", reports, 403)
	j.stepUp()
	role := j.request(j.owner, "POST", workspace+"/staff-roles", reports, 201)
	invite := map[string]any{"email": employee.email, "template_id": role["id"], "permissions": []string{"PAYOUT"}}
	j.request(j.owner, "POST", workspace+"/invitations", invite, 409)
	delete(invite, "permissions")
	member := j.request(j.owner, "POST", workspace+"/invitations", invite, 201)["id"].(string)
	j.request(employee.owner, "POST", providerPrefix+"/invitations/"+member+"/accept", map[string]int{"version": 1}, 200)
	route := providerPrefix + "/memberships/" + member
	dashboard := providerPrefix + "/dashboard?view=ALL&workspace_id=" + j.workspace
	j.request(employee.owner, "GET", route+"?view=ALL", nil, 200)
	j.request(employee.owner, "GET", dashboard, nil, 200)
	j.request(employee.owner, "GET", workspace+"/staff-roles", nil, 404)
	j.request(j.owner, "POST", providerPrefix+"/staff-roles/"+role["id"].(string)+"/retire", nil, 200)
	j.request(employee.owner, "GET", dashboard, nil, 200)
	contact := providerPrefix + "/vendor/customers"
	input := map[string]any{"workspace_id": j.workspace, "purpose": "PURCHASE_SUPPORT", "evidence_ref": ids.New(), "retain_until": time.Now().UTC().AddDate(0, 1, 0), "details": map[string]string{"label": "Counter customer", "channel": "EMAIL", "email": employee.email}}
	j.request(employee.owner, "POST", contact, input, 404)
	id := j.request(j.owner, "POST", contact, input, 201)["id"].(string)
	path := contact + "/" + id
	j.request(employee.owner, "GET", path, nil, 404)
	j.request(j.owner, "GET", providerPrefix+"/artisan/customers/"+id, nil, 404)
	j.request(j.owner, "POST", path+"/notes", map[string]any{"version": 1, "detail": "Please retain the invoice copy"}, 200)
	j.request(j.owner, "POST", path+"/notes", map[string]any{"version": 1, "detail": "Replaced note"}, 409)
	for _, source := range []string{"", "&source=PLATFORM"} {
		response := j.request(j.owner, "GET", contact+"?workspace_id="+j.workspace+source, nil, 200)
		raw, _ := json.Marshal(response)
		if strings.Contains(string(raw), employee.email) || strings.Contains(string(raw), id) != (source == "") {
			t.Fatal("walk-in identity leaked or linked by email")
		}
	}
	j.request(j.owner, "POST", path+"/consent", map[string]any{"version": 2, "decision": "REVOKED", "evidence_ref": ids.New()}, 200)
	j.request(j.owner, "GET", path, nil, 404)
	supplier := providerPrefix + "/vendor/suppliers"
	body := map[string]any{"workspace_id": j.workspace, "label": "Direct supplier", "reference": "SUPPLIER-1"}
	j.request(employee.owner, "POST", supplier, body, 404)
	j.request(j.owner, "POST", supplier, body, 201)
	j.request(j.owner, "POST", supplier, body, 409)
	j.request(j.owner, "POST", route+"/revoke", map[string]any{"version": 2, "reason": "Company handover"}, 200)
	j.request(employee.owner, "GET", dashboard, nil, 403)
	j.request(employee.owner, "GET", route+"?view=ALL", nil, 404)
	j.request(employee.owner, "GET", providerPrefix+"/workspaces/"+employee.workspace, nil, 200)
}
