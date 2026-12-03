package businesshttp

import (
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// managerRecordKinds are the records a delegated manager may read for its
// property, the table and the delegated capabilities that allow it.
var managerRecordKinds = map[string]struct {
	table string
	caps  []string
}{
	"listings":            {"listings", []string{"content:write", "listings:read"}},
	"viewings":            {"viewings", []string{"leads:write"}},
	"applications":        {"rental_applications", []string{"residential:write"}},
	"tenancies":           {"tenancies", []string{"residential:write"}},
	"maintenance":         {"maintenance_requests", []string{"maintenance:write"}},
	"rent-obligations":    {"rent_obligations", []string{"residential:write"}},
	"deposit-obligations": {"deposit_obligations", []string{"residential:write"}},
	"vendor-quotes":       {"vendor_quote_refs", []string{"maintenance:write"}},
	"work-orders":         {"work_orders", []string{"maintenance:write"}},
	"reservations":        {"reservations", []string{"pms:write", "pms:read", "reservations:write"}},
	"guest-requests":      {"guest_requests", []string{"inbox:reply", "pms:write"}},
	"night-audits":        {"night_audits", []string{"pms:write"}},
	"housekeeping":        {"housekeeping_tasks", []string{"housekeeping:write"}},
}

// internalManagerRecords lets a manager read one kind of record of the
// property its live delegation (path id) covers, live and without a copy in
// property-manager-service (PM-07/PM-08). Rent and deposit obligations carry
// the state Business read back from Payment; nothing is recomputed here.
func (h *Handler) internalManagerRecords(w http.ResponseWriter, r *http.Request) {
	org, e := managerCaller(r)
	id, ie := ids.ParseV7(chi.URLParam(r, "id"))
	account, ae := ids.ParseV7(r.URL.Query().Get("account_id"))
	kind, known := managerRecordKinds[r.URL.Query().Get("kind")]
	if e == nil && (ie != nil || ae != nil || !known) {
		e = apperrors.InvalidRequest("Canonical delegation and account identifiers and a kind (" + strings.Join(recordKindNames(), ", ") + ") are required.")
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	ctx := r.Context()
	a, e := opsGet[OpsRecord](ctx, h.Auth.Service.Pool, "manager_assignment_refs", org, id)
	if e == nil {
		e = partnerOwns(platform.PropertyManagerService, opsDomains["manager_assignment"], a, account)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	caps, _ := attr(&a)["capabilities"].([]any)
	now := h.Auth.Service.Now().UTC()
	switch {
	case a.State != "ACTIVE" && a.State != "EXPIRING" || a.EndsAt == nil || !now.Before(*a.EndsAt):
		e = apperrors.PermissionDenied("The management delegation is " + strings.ToLower(a.State) + " or out of term.")
	case !slices.ContainsFunc(kind.caps, func(c string) bool { return slices.Contains(caps, any(c)) }):
		e = apperrors.PermissionDenied("The delegation does not grant " + strings.Join(kind.caps, " or ") + ".")
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	items, e := commercialJSONRows(ctx, h.Auth.Service.Pool, `SELECT to_jsonb(x)-'created_by'-'last_actor_id' FROM `+kind.table+` x WHERE organisation_id=$1 AND property_id=$2 ORDER BY created_at DESC,id LIMIT 100`, org, a.ScopeID)
	reply(w, r, 200, map[string]any{"items": items, "property_id": a.ScopeID, "delegation_id": a.ID, "read_at": now}, e)
}

func recordKindNames() []string {
	out := make([]string, 0, len(managerRecordKinds))
	for k := range managerRecordKinds {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
