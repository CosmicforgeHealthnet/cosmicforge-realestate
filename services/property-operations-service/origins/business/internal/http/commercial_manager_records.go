package businesshttp

import (
	"net/http"
	"slices"
	"strings"
	"time"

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
	"supply-handovers":    {"", []string{"maintenance:write"}},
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
	if r.URL.Query().Get("kind") == "supply-handovers" {
		h.managerSupplyHandovers(w, r, org, id, account, a.ScopeID)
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

// verifiedRevenueSQL sums only payment-verified revenue of the agreement's
// bound properties in [from, to): stays whose collection Business verified
// with payment-service (departure in the period), or rent obligations Business
// settled after its Payment readback (settled in the period). Pending,
// failed, disputed or unverified amounts never count.
var verifiedRevenueSQL = map[string]string{
	"SETTLED_BOOKING_REVENUE": `SELECT coalesce(sum(r.amount_minor),0)::bigint, coalesce(max(r.currency),'') FROM reservations r
		WHERE r.organisation_id=$1 AND r.property_id = ANY($2) AND r.financial_state='VERIFIED' AND r.state IN ('CONFIRMED','CHECKED_IN','CHECKED_OUT','COMPLETED')
		AND r.date_to >= $3::date AND r.date_to < $4::date`,
	"VERIFIED_COLLECTED_RENT": `SELECT coalesce(sum(o.amount_minor),0)::bigint, coalesce(max(o.currency),'') FROM rent_obligations o
		WHERE o.organisation_id=$1 AND o.property_id = ANY($2) AND o.state='SETTLED' AND o.kind='RENT' AND o.closed_at >= $3::date AND o.closed_at < $4::date`,
}

// internalManagerVerifiedRevenue gives property-manager-service the
// payment-verified revenue of one manager agreement's properties for a
// percentage fee basis (PM-11). Only the organisation of the agreement is
// read; amounts are never estimated.
func (h *Handler) internalManagerVerifiedRevenue(w http.ResponseWriter, r *http.Request) {
	org, e := managerCaller(r)
	agreement, ie := ids.ParseV7(chi.URLParam(r, "id"))
	q := r.URL.Query()
	sqlText, known := verifiedRevenueSQL[q.Get("basis")]
	from, fe := time.Parse(time.DateOnly, q.Get("from"))
	to, te := time.Parse(time.DateOnly, q.Get("to"))
	if e == nil && (ie != nil || !known || fe != nil || te != nil || !to.After(from)) {
		e = apperrors.InvalidRequest("A canonical agreement id, a basis (SETTLED_BOOKING_REVENUE or VERIFIED_COLLECTED_RENT) and a from < to date range are required.")
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	ctx := r.Context()
	var properties []ids.ID
	rows, e := h.Auth.Service.Pool.Query(ctx, `SELECT DISTINCT property_id FROM manager_agreement_links WHERE organisation_id=$1 AND pm_agreement_id=$2`, org, agreement)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	for rows.Next() {
		var id ids.ID
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			reply(w, r, 0, nil, e)
			return
		}
		properties = append(properties, id)
	}
	rows.Close()
	if len(properties) == 0 {
		reply(w, r, 0, nil, apperrors.NotFound("RESOURCE_NOT_FOUND", "No agreement of this organisation with that id."))
		return
	}
	var total int64
	var currency string
	if e = h.Auth.Service.Pool.QueryRow(ctx, sqlText, org, properties, from, to).Scan(&total, &currency); e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	reply(w, r, 200, map[string]any{"agreement_id": agreement, "basis": q.Get("basis"), "from": q.Get("from"), "to": q.Get("to"), "verified_minor": total,
		"currency": currency, "property_ids": properties, "read_at": h.Auth.Service.Now().UTC()}, nil)
}
