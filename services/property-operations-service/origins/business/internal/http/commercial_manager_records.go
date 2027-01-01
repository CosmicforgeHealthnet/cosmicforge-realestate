package businesshttp

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	pages "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/pagination"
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
	"physical-rooms":      {"", []string{"housekeeping:write"}},
	"assignment-options":  {"", []string{"pms:write"}},
	"reservations":        {"reservations", []string{"pms:write", "pms:read", "reservations:write"}},
	"guest-requests":      {"guest_requests", []string{"inbox:reply", "pms:write"}},
	"night-audits":        {"night_audits", []string{"pms:write"}},
	"housekeeping":        {"housekeeping_tasks", []string{"housekeeping:write"}},
}

type managerPosition struct {
	ID      ids.ID    `json:"id"`
	Created time.Time `json:"created_at"`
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
	case a.State != "ACTIVE" && a.State != "EXPIRING" || a.StartsAt != nil && now.Before(*a.StartsAt) || a.EndsAt == nil || !now.Before(*a.EndsAt):
		e = apperrors.PermissionDenied("The management delegation is " + strings.ToLower(a.State) + " or out of term.")
	case !slices.ContainsFunc(kind.caps, func(c string) bool { return slices.Contains(caps, any(c)) }):
		e = apperrors.PermissionDenied("The delegation does not grant " + strings.Join(kind.caps, " or ") + ".")
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var work ids.ID
	if q := r.URL.Query(); q.Has("work_order_id") {
		id, err := ids.ParseV7(q.Get("work_order_id"))
		if err != nil || len(q["work_order_id"]) != 1 || q.Get("kind") != "vendor-quotes" {
			reply(w, r, 0, nil, apperrors.InvalidRequest("Choose a work order for vendor quotes."))
			return
		}
		work = id
	}
	if r.URL.Query().Get("kind") == "supply-handovers" {
		h.managerSupplyHandovers(w, r, org, id, account, a.ScopeID)
		return
	}
	var page pages.Page
	var items []json.RawMessage
	switch r.URL.Query().Get("kind") {
	case "physical-rooms":
		items, e = commercialJSONRows(ctx, h.Auth.Service.Pool, managerRoomsSQL, org, a.ScopeID)
	case "assignment-options":
		reservation, err := ids.ParseV7(r.URL.Query().Get("reservation_id"))
		if err != nil {
			reply(w, r, 0, nil, apperrors.InvalidRequest("Choose a reservation."))
			return
		}
		items, e = commercialJSONRows(ctx, h.Auth.Service.Pool, managerRoomOptionsSQL, org, a.ScopeID, reservation)
	default:
		var pos managerPosition
		q := r.URL.Query()
		limit, err := pages.Limit(q.Get("limit"), 100, 100)
		if err != nil {
			reply(w, r, 0, nil, err)
			return
		}
		has, err := pages.Decode(q.Get("cursor"), &pos)
		if err != nil || has && (pos.ID == ids.Nil || pos.Created.IsZero()) {
			reply(w, r, 0, nil, apperrors.InvalidRequest("Choose a valid page of property records."))
			return
		}
		projection := "to_jsonb(x)-'created_by'-'last_actor_id'"
		// These views deliberately omit guest identities, source references,
		// ledger entries, corporate terms and raw audit snapshots.
		switch q.Get("kind") {
		case "housekeeping", "rent-obligations", "deposit-obligations":
			// A manager needs the task or obligation and its parent reference.
			// Keep arbitrary attributes, evidence, account and payment references private.
			projection = `jsonb_build_object('id',x.id,'property_id',x.property_id,'subject_id',x.subject_id,
                'kind',x.kind,'state',x.state,'title',x.title,'version',x.version,'starts_at',x.starts_at,
                'ends_at',x.ends_at,'closed_at',x.closed_at,'created_at',x.created_at,'updated_at',x.updated_at)`
			if q.Get("kind") != "housekeeping" {
				projection += ` || jsonb_build_object('amount_minor',x.amount_minor,'currency',x.currency)`
			}
		case "reservations":
			projection = managerStay
			if slices.Contains(caps, any("pms:read")) {
				projection += managerOpenFolios
			}
		case "guest-requests":
			projection = managerGuestRequest
		case "night-audits":
			projection = managerAudit
		}
		args := []any{org, a.ScopeID, has, pos.Created, pos.ID, limit + 1}
		scope := ""
		if work != ids.Nil {
			scope = " AND x.parent_id=$7"
			args = append(args, work)
		}
		items, e = commercialJSONRows(ctx, h.Auth.Service.Pool, `SELECT `+projection+` FROM `+kind.table+` x WHERE organisation_id=$1 AND property_id=$2`+scope+`
 AND (NOT $3::boolean OR created_at<$4 OR (created_at=$4 AND id>$5))
 ORDER BY created_at DESC,id LIMIT $6`, args...)
		if e == nil && len(items) > limit {
			var last managerPosition
			if err = json.Unmarshal(items[limit-1], &last); err != nil || last.Created.IsZero() || last.ID == ids.Nil {
				reply(w, r, 0, nil, apperrors.Unavailable("Cannot page the current records."))
				return
			}
			next, err := pages.Encode(last)
			if err != nil {
				reply(w, r, 0, nil, err)
				return
			}
			page = pages.Page{HasMore: true, NextCursor: &next}
			items = items[:limit]
		}
	}
	reply(w, r, 200, map[string]any{"items": items, "page": page, "property_id": a.ScopeID, "delegation_id": a.ID, "read_at": now}, e)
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

// These projections contain only operational identifiers and physical room
// metadata. Assignment still revalidates the full stay, risk and financial gates.
const managerRoomsSQL = `SELECT jsonb_build_object('id',n.id,'room_id',n.id,'name',n.name,'room_code',n.code,'record','PHYSICAL_ROOM',
 'version',coalesce(s.version,0),'state',coalesce(s.state,'UNSET')) FROM inventory_nodes n
 LEFT JOIN room_status_current s ON s.organisation_id=n.organisation_id AND s.property_id=$2 AND s.room_id=n.id
 WHERE n.organisation_id=$1 AND n.kind IN ('ROOM','UNIT') AND n.state='ACTIVE'
 AND business_graph_property(n.organisation_id,n.id)=$2 AND coalesce((n.attributes->>'capacity')::integer,0)>0
 ORDER BY n.code,n.id LIMIT 100`

const managerRoomOptionsSQL = `SELECT jsonb_build_object('id',n.id,'room_id',n.id,'name',n.name,'room_code',n.code,'record','ASSIGNMENT_OPTION',
 'room_status_version',s.version,'state',s.state,'reservation_id',r.id,'reservation_version',r.version,'reservation_room_id',rr.id,
 'slot',slot.no,'date_from',rr.date_from,'date_to',rr.date_to)
 FROM reservations r JOIN reservation_rooms rr ON rr.organisation_id=r.organisation_id AND rr.property_id=r.property_id AND rr.reservation_id=r.id
 CROSS JOIN LATERAL generate_series(1,rr.quantity) slot(no)
 JOIN inventory_pool_members m ON m.organisation_id=rr.organisation_id AND m.pool_id=rr.pool_id
 JOIN inventory_nodes n ON n.organisation_id=m.organisation_id AND n.id=m.node_id AND n.version=m.node_version
 JOIN room_status_current s ON s.organisation_id=n.organisation_id AND s.room_id=n.id AND s.property_id=rr.property_id
 WHERE r.organisation_id=$1 AND r.property_id=$2 AND r.id=$3 AND r.state IN ('CONFIRMED','CHECKED_IN') AND r.allocation_state='ACTIVE'
 AND rr.state='ACTIVE' AND ` + stayExtensionLineExcluded + `
 AND n.state='ACTIVE' AND n.kind IN ('ROOM','UNIT') AND business_graph_property(n.organisation_id,n.id)=$2
 AND s.state IN ('VACANT_CLEAN','INSPECTED') AND (n.attributes->>'capacity')::integer>=rr.adults+rr.children
 AND NOT EXISTS(SELECT 1 FROM room_assignment_days d WHERE d.organisation_id=$1 AND d.room_id=n.id AND d.day>=rr.date_from AND d.day<rr.date_to AND d.released_at IS NULL)
 AND NOT EXISTS(SELECT 1 FROM room_assignments a WHERE a.organisation_id=$1 AND a.reservation_room_id=rr.id AND a.slot=slot.no AND a.state IN ('ASSIGNED','OCCUPIED'))
 ORDER BY rr.date_from,rr.id,slot.no,n.code,n.id LIMIT 100`

const managerStay = `jsonb_build_object('id',x.id,'state',x.state,'version',x.version,'created_at',x.created_at,
 'date_from',x.date_from,'date_to',x.date_to,'source',x.source,
 'active_stays',coalesce((SELECT jsonb_agg(jsonb_build_object('stay_id',s.id,'room',n.name) ORDER BY s.id)
 FROM stay_records s JOIN room_assignments a ON a.id=s.assignment_id AND a.organisation_id=s.organisation_id AND a.property_id=s.property_id
 JOIN inventory_nodes n ON n.id=a.room_id AND n.organisation_id=a.organisation_id
 WHERE s.reservation_id=x.id AND s.organisation_id=x.organisation_id AND s.property_id=x.property_id AND s.state='ACTIVE'),'[]'::jsonb))`

const managerOpenFolios = ` || jsonb_build_object('open_folios',coalesce((SELECT jsonb_agg(jsonb_build_object('id',f.id,'stay_id',f.stay_id,'currency',f.currency) ORDER BY f.id)
 FROM folios f WHERE f.reservation_id=x.id AND f.organisation_id=x.organisation_id AND f.property_id=x.property_id AND f.state='OPEN'),'[]'::jsonb))`

const managerGuestRequest = `jsonb_build_object('id',x.id,'kind',x.kind,'version',x.version,'request',x.reason,'state',x.state,'created_at',x.created_at,
 'reservation_id',(SELECT s.reservation_id FROM stay_records s WHERE s.id=x.stay_id AND s.organisation_id=x.organisation_id AND s.property_id=x.property_id))`

const managerAudit = `jsonb_build_object('id',x.id,'state',x.state,'created_at',x.created_at,'snapshot_digest',x.snapshot_digest,
 'business_date',(SELECT d.day FROM hospitality_business_days d WHERE d.id=x.business_day_id AND d.property_id=x.property_id AND d.organisation_id=x.organisation_id),
 'can_request_close',x.state='READY' AND EXISTS(SELECT 1 FROM hospitality_business_days d WHERE d.id=x.business_day_id AND d.property_id=x.property_id AND d.organisation_id=x.organisation_id AND d.state='OPEN')
 AND NOT EXISTS(SELECT 1 FROM night_audits a WHERE a.business_day_id=x.business_day_id AND a.property_id=x.property_id AND a.organisation_id=x.organisation_id AND (a.created_at,a.id)>(x.created_at,x.id)),
 'exceptions',coalesce((SELECT jsonb_agg(jsonb_build_object('code',e.code,'quantity',e.quantity) ORDER BY e.code)
 FROM night_audit_exceptions e WHERE e.audit_id=x.id AND e.organisation_id=x.organisation_id AND e.property_id=x.property_id),'[]'::jsonb))`
