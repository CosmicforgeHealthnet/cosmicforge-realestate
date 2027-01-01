package fieldwork

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/commands"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// PortfolioItem is one mandate in the manager's portfolio.
type PortfolioItem struct {
	MandateSource      string     `json:"mandate_source"`
	MandateID          ids.ID     `json:"mandate_id"`
	SourceAssignmentID ids.ID     `json:"source_assignment_id"`
	OrganisationID     *ids.ID    `json:"organisation_id"`
	PropertyID         ids.ID     `json:"property_id"`
	SourceState        string     `json:"source_state"`
	SourceVersion      int64      `json:"source_version"`
	SupplyVersion      int64      `json:"supply_version"`
	Capabilities       []string   `json:"capabilities"`
	EndsAt             *time.Time `json:"ends_at"`
	AgreementID        *ids.ID    `json:"agreement_id"`
	FirmID             *ids.ID    `json:"firm_id"`
	LastSyncedAt       time.Time  `json:"last_synced_at"`
	// Freshness: FRESH (heard from or verified at the source within the
	// freshness window), STALE (refresh before changing work) or NOT_LIVE.
	Freshness string `json:"freshness"`
	OpenTasks int    `json:"open_tasks"`
}

// portfolioSQL lists the mandates the actor works on: named on them, or a
// live member of the holding firm with a firm-wide role or a scope grant.
const portfolioSQL = `WITH firms_of AS (SELECT s.id AS membership_id,s.firm_id,r.all_mandates,r.capabilities FROM staff_memberships s JOIN firm_roles r ON r.id=s.role_id WHERE s.account_id=$1 AND s.state='ACTIVE' AND s.effective_from<=now() AND (s.effective_to IS NULL OR s.effective_to>now()) AND EXISTS(SELECT 1 FROM manager_firms mf WHERE mf.id=s.firm_id AND mf.state='ACTIVE')),
p AS (
 SELECT 'OWNER' AS src,m.id,m.owner_assignment_id AS assignment_id,NULL::uuid AS organisation_id,m.property_id,m.owner_status AS state,m.owner_version AS sv,m.permission_version AS supply_version,m.capabilities,m.ends_at,m.agreement_id,m.firm_id,
   greatest(m.updated_at,coalesce(m.last_verified_at,m.updated_at)) AS synced,(m.owner_status IN ('ACTIVE','EXPIRING') AND m.starts_at<=now() AND m.ends_at>now()) AS live,m.manager_account_id
 FROM owner_mandates m
 UNION ALL
 SELECT 'BUSINESS',m.id,m.business_assignment_id,m.organisation_id,m.property_id,m.business_state,m.business_version,m.business_version,m.capabilities,m.ends_at,m.agreement_id,m.firm_id,
   greatest(m.updated_at,coalesce(m.last_verified_at,m.updated_at)),(m.state='ACTIVE' AND m.business_state IN ('ACTIVE','EXPIRING') AND (m.ends_at IS NULL OR m.ends_at>now())),m.manager_account_id
 FROM mandates m)
 ,visible AS (
 SELECT p.*, CASE WHEN NOT p.live THEN 'NOT_LIVE' WHEN p.synced<$2 THEN 'STALE' ELSE 'FRESH' END AS freshness
 FROM p WHERE (p.manager_account_id=$1 AND p.firm_id IS NULL)
 OR EXISTS(SELECT 1 FROM firms_of f WHERE f.firm_id=p.firm_id AND (f.all_mandates OR
   EXISTS(SELECT 1 FROM staff_scope_grants g WHERE g.membership_id=f.membership_id AND g.mandate_source=p.src AND g.mandate_id=p.id
   AND g.state='ACTIVE' AND g.effective_from<=now() AND (g.effective_to IS NULL OR g.effective_to>now()))))
)`

// Count and page from a single snapshot, even for offsets beyond the last
// record. Only expand task counts and staff permissions on the selected page.
const portfolioPageSQL = portfolioSQL + `, matches AS MATERIALIZED (
 SELECT * FROM visible p WHERE ($3::uuid IS NULL OR p.firm_id=$3)
 AND ($4='' OR p.src=$4) AND ($5::uuid IS NULL OR p.property_id=$5)
 AND ($6='' OR p.state=$6) AND ($7='' OR p.freshness=$7)
 AND ($8='' OR strpos(p.property_id::text,$8)>0 OR strpos(p.id::text,$8)>0)
), page AS (
 SELECT * FROM matches ORDER BY synced DESC,src,id LIMIT $9 OFFSET $10
), details AS (
 SELECT p.src AS mandate_source,p.id AS mandate_id,p.assignment_id AS source_assignment_id,p.organisation_id,p.property_id,
 p.state AS source_state,p.sv AS source_version,p.supply_version,p.capabilities,p.ends_at,p.agreement_id,p.firm_id,p.synced AS last_synced_at,p.freshness,
 CASE WHEN $11 THEN 0 ELSE (SELECT count(*) FROM field_tasks t WHERE t.mandate_source=p.src AND t.mandate_id=p.id
 AND t.state NOT IN ('COMPLETED','CANCELLED') AND ` + taskVisibility + `) END AS open_tasks,
 CASE WHEN $11 AND p.firm_id IS NOT NULL THEN ARRAY(
 SELECT DISTINCT c FROM firms_of f CROSS JOIN LATERAL unnest(f.capabilities) c WHERE f.firm_id=p.firm_id AND
 (f.all_mandates OR EXISTS(SELECT 1 FROM staff_scope_grants g WHERE g.membership_id=f.membership_id AND g.mandate_source=p.src
 AND g.mandate_id=p.id AND g.state='ACTIVE' AND g.effective_from<=now() AND (g.effective_to IS NULL OR g.effective_to>now())
 AND c=ANY(g.capabilities)))) END AS staff
 FROM page p
)
SELECT count(*), count(*) FILTER(WHERE freshness='FRESH'),count(*) FILTER(WHERE freshness='STALE'),
 (SELECT coalesce(jsonb_agg(d ORDER BY d.last_synced_at DESC,d.mandate_source,d.mandate_id),'[]'::jsonb) FROM details d)
 FROM matches`

type visibleMandate struct {
	PortfolioItem
	Staff []string `json:"staff"`
}
type portfolioPage struct {
	Items               []visibleMandate
	Total, Fresh, Stale int
}

func (m *Module) loadPortfolio(ctx context.Context, actor ids.ID, q url.Values, limit, offset int, dashboard bool) (portfolioPage, error) {
	var out portfolioPage
	var filters [2]*ids.ID
	for i, k := range []string{"firm_id", "property_id"} {
		if v := q.Get(k); v != "" {
			id, err := ids.ParseV7(v)
			if err != nil {
				return out, apperrors.InvalidRequest(k + " must be a canonical id.")
			}
			filters[i] = &id
		}
	}
	source := q.Get("source")
	if source != "" && source != "OWNER" && source != "BUSINESS" {
		return out, apperrors.InvalidRequest("Choose OWNER or BUSINESS.")
	}
	search := strings.ToLower(strings.TrimSpace(q.Get("q")))
	if len(search) > 36 {
		return out, apperrors.InvalidRequest("Enter up to 36 characters of a property or mandate reference.")
	}
	err := m.rt.Pool.QueryRow(ctx, portfolioPageSQL, actor, m.rt.Now().Add(-FreshFor), filters[0], source, filters[1], q.Get("state"), q.Get("freshness"), search, limit, offset, dashboard).
		Scan(&out.Total, &out.Fresh, &out.Stale, &out.Items)
	return out, err
}

func pageBounds(q url.Values) (int, int, error) { return api.PageBounds(q, 500) }

func (m *Module) portfolio(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset, err := pageBounds(q)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	page, err := m.loadPortfolio(r.Context(), domainkit.ActorID(r.Context()), q, limit, offset, false)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	out := make([]PortfolioItem, len(page.Items))
	for i, x := range page.Items {
		out[i] = x.PortfolioItem
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out, "fresh_for_seconds": int(FreshFor.Seconds()), "total": page.Total, "has_more": offset+len(out) < page.Total})
}

// refresh verifies a mandate live at its source. A live answer records the
// verification; anything else leaves the projection to the source's events.
func (m *Module) refresh(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "mandate_id")
	source := strings.ToUpper(chi.URLParam(r, "mandate_source"))
	if err != nil || (source != "OWNER" && source != "BUSINESS") {
		domainkit.Fail(w, r, apperrors.InvalidRequest("mandate_source (OWNER or BUSINESS) and a canonical mandate_id are required."))
		return
	}
	ctx := r.Context()
	md, err := commands.ResolveMandate(ctx, m.rt, m.rt.Pool, source, id, firms.CapReport)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var live struct {
		Assignment        ids.ID    `json:"assignment_id"`
		Expires           time.Time `json:"expires_at"`
		PermissionVersion int64     `json:"permission_version"`
		Reason            string    `json:"reason"`
		Allowed           bool      `json:"allowed"`
		State             string    `json:"state"`
	}
	if source == "OWNER" {
		err = m.rt.CallOwner(ctx, md.ManagerAccountID, http.MethodGet, "/manager-authorizations/"+md.AssignmentID.String()+"?property_id="+md.PropertyID.String()+"&capability=property.view", "", nil, &live)
	} else {
		capability := "listings:read"
		if len(md.Capabilities) > 0 {
			capability = md.Capabilities[0]
		}
		err = m.rt.CallBusiness(ctx, *md.OrganisationID, http.MethodGet, "/manager-authorizations/"+md.AssignmentID.String()+"?property_id="+md.PropertyID.String()+"&capability="+url.QueryEscape(capability), "", nil, &live)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	// A reply is evidence about only the named assignment and observed
	// permission revision. Never promote an assignment solely from its state.
	now := m.rt.Now()
	verified := md.Live && live.Assignment == md.AssignmentID && live.Expires.After(now) &&
		(live.State == "ACTIVE" || live.State == "EXPIRING")
	table := "mandates"
	if source == "OWNER" {
		table = "owner_mandates"
		// Owners can delegate a narrow service without property.view. A
		// capability-only denial still attests the version, unlike a revoked,
		// expired or otherwise inactive assignment.
		attested := live.Allowed && live.Reason == "GRANTED" ||
			!live.Allowed && live.Reason == "CAPABILITY_NOT_GRANTED" && !slices.Contains(md.Capabilities, "property.view")
		verified = verified && md.PermissionVersion != nil && live.PermissionVersion == *md.PermissionVersion && attested
	} else {
		verified = verified && len(md.Capabilities) > 0 && live.Allowed
	}
	if verified {
		tag, err := m.rt.Pool.Exec(ctx, `UPDATE `+table+` SET last_verified_at=now(),version=version+1,updated_at=updated_at WHERE id=$1 AND version=$2 AND (ends_at IS NULL OR ends_at>now())`, id, md.ProjectionVersion)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if tag.RowsAffected() != 1 {
			domainkit.Fail(w, r, apperrors.Conflict("MANDATE_STALE", "The assignment changed while checking authority. Reopen the property and check again."))
			return
		}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"mandate_source": source, "mandate_id": id, "verified": verified, "capability_allowed": verified && live.Allowed, "source_state": live.State, "verified_at": m.rt.Now()})
}

// ---- dashboard ----

// QuickAction is an action offered on a mandate with whether it is allowed now.
type QuickAction struct {
	Action  string `json:"action"`
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason"`
}

func (m *Module) dashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor := domainkit.ActorID(ctx)
	now := m.rt.Now()
	from, to := now.Add(-24*time.Hour), now.Add(7*24*time.Hour)
	if s := r.URL.Query().Get("from"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("from must be RFC 3339."))
			return
		}
		from = t
	}
	if s := r.URL.Query().Get("to"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil || !t.After(from) || t.Sub(from) > 92*24*time.Hour {
			domainkit.Fail(w, r, apperrors.InvalidRequest("to must be RFC 3339, after from, within 92 days."))
			return
		}
		to = t
	}
	if !to.After(from) || to.Sub(from) > 92*24*time.Hour {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a calendar window of up to 92 days."))
		return
	}
	firm := r.URL.Query().Get("firm_id")
	page, err := m.loadPortfolio(ctx, actor, url.Values{"firm_id": {firm}}, 50, 0, true)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var firmID *ids.ID
	if firm != "" {
		id, _ := ids.ParseV7(firm)
		firmID = &id
	}
	visible := taskVisibility + ` AND ($2::uuid IS NULL OR (t.manager_owner_type='FIRM' AND t.manager_owner_id=$2))`
	byState := map[string]int{}
	// Sixty complete UTC days support 7, 14 and 30 day comparisons without
	// calling a partial day a decline. One pass over the same visible rows as
	// the task list, independent of the schedule window and its page limit.
	endDay := now.UTC().Truncate(24 * time.Hour)
	beginDay := endDay.AddDate(0, 0, -60)
	type daily struct {
		Day       string `json:"day"`
		Created   int    `json:"created"`
		Completed int    `json:"completed"`
	}
	activity := make([]daily, 60)
	for i := range activity {
		activity[i].Day = beginDay.AddDate(0, 0, i).Format(time.DateOnly)
	}
	history, err := m.rt.Pool.Query(ctx, `SELECT (e.at_time AT TIME ZONE 'UTC')::date - ($3::timestamptz AT TIME ZONE 'UTC')::date AS n,
		count(*) FILTER (WHERE e.created),count(*) FILTER (WHERE NOT e.created)
		FROM field_tasks t CROSS JOIN LATERAL (VALUES (t.created_at,true),(t.completed_at,false)) e(at_time,created)
		WHERE `+visible+` AND (t.created_at>=$3 OR t.completed_at>=$3) AND e.at_time>=$3 AND e.at_time<$4 GROUP BY 1`, actor, firmID, beginDay, endDay)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	for history.Next() {
		var i, created, completed int
		if err = history.Scan(&i, &created, &completed); err != nil {
			history.Close()
			domainkit.Fail(w, r, err)
			return
		}
		activity[i].Created, activity[i].Completed = created, completed
	}
	if err = history.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	rows, err := m.rt.Pool.Query(ctx, `SELECT t.state,count(*) FROM field_tasks t WHERE `+visible+` GROUP BY t.state`, actor, firmID)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	for rows.Next() {
		var s string
		var n int
		if err = rows.Scan(&s, &n); err != nil {
			rows.Close()
			domainkit.Fail(w, r, err)
			return
		}
		byState[s] = n
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows.Close()
	var overdue, pendingApprovals, unknownCommands, openReconciliation int
	if err = m.rt.Pool.QueryRow(ctx, portfolioSQL+` SELECT (SELECT count(*) FROM field_tasks t WHERE `+strings.ReplaceAll(visible, "$2", "$3")+openTasks+` AND t.due_at<now()),
		(SELECT count(*) FROM source_approval_refs a WHERE actor_account_id=$1 AND state IN ('REQUESTED','PENDING')
  AND ($3::uuid IS NULL OR EXISTS (SELECT 1 FROM visible v WHERE v.firm_id=$3 AND v.src=a.mandate_source AND v.id=a.mandate_id))),
		(SELECT count(*) FROM delegated_commands c WHERE actor_account_id=$1 AND state='UNKNOWN_PENDING_READBACK'
  AND ($3 IS NULL OR EXISTS (SELECT 1 FROM visible v WHERE v.firm_id=$3 AND v.src=c.mandate_source AND v.id=c.mandate_id))),
		(SELECT count(*) FROM reconciliation_tasks r WHERE actor_id=$1 AND state='OPEN'
  AND ($3 IS NULL OR EXISTS (SELECT 1 FROM field_tasks t WHERE t.id=r.task_id AND `+strings.ReplaceAll(visible, "$2", "$3")+`)))`, actor, now.Add(-FreshFor), firmID).Scan(&overdue, &pendingApprovals, &unknownCommands, &openReconciliation); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	q := r.URL.Query()
	limit := 500
	if q.Has("calendar_limit") {
		limit, err = strconv.Atoi(q.Get("calendar_limit"))
		if err != nil || limit < 1 || limit > 500 {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a calendar limit from 1 to 500."))
			return
		}
	}
	var after *time.Time
	var taskID ids.ID
	if q.Has("calendar_after") {
		stamp, raw, ok := strings.Cut(q.Get("calendar_after"), "|")
		t, e := time.Parse(time.RFC3339Nano, stamp)
		taskID, err = ids.ParseV7(raw)
		if !ok || e != nil || err != nil || t.Before(from) || !t.Before(to) {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Use the next cursor from this schedule window."))
			return
		}
		after = &t
	}
	zone := q.Get("calendar_zone")
	if zone == "" {
		zone = "UTC"
	}
	if zone != "UTC" {
		var valid bool
		if err = m.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_timezone_names WHERE name=$1)`, zone).Scan(&valid); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if !valid || (!strings.Contains(zone, "/") && zone != "GMT") {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose an IANA calendar time zone."))
			return
		}
	}
	type calendarItem struct {
		TaskID          ids.ID     `json:"task_id"`
		Title           string     `json:"title"`
		Kind            string     `json:"kind"`
		State           string     `json:"state"`
		AssigneeID      *ids.ID    `json:"assignee_id"`
		ScheduledStart  time.Time  `json:"scheduled_start"`
		DurationMinutes *int       `json:"duration_minutes"`
		Timezone        string     `json:"timezone"`
		DueAt           *time.Time `json:"due_at"`
	}
	// Page rows and complete day counts must use the same permission
	// snapshot. The extra row indicates another page without an offset scan.
	var calendar []calendarItem
	var dayCounts map[string]int
	query := `WITH visible_visits AS MATERIALIZED (
        SELECT t.id,t.scheduled_start FROM field_tasks t WHERE ` + visible + `
        AND t.scheduled_start >= $3 AND t.scheduled_start < $4 AND t.state <> 'CANCELLED'
    ), agenda AS (
        SELECT t.id AS task_id,t.title,t.kind,t.state,t.assignee_id,t.scheduled_start,t.duration_minutes,t.timezone,t.due_at
        FROM visible_visits v JOIN field_tasks t ON t.id=v.id
        WHERE $5::timestamptz IS NULL OR (v.scheduled_start,v.id)>($5,$6::uuid)
        ORDER BY v.scheduled_start,v.id LIMIT $7
    ), totals AS (
        SELECT to_char(scheduled_start AT TIME ZONE $8,'YYYY-MM-DD') AS day,count(*) AS visits
        FROM visible_visits GROUP BY 1
    )
    SELECT coalesce((SELECT jsonb_agg(agenda ORDER BY scheduled_start,task_id) FROM agenda),'[]'::jsonb),
           coalesce((SELECT jsonb_object_agg(day,visits) FROM totals),'{}'::jsonb)`
	if err = m.rt.Pool.QueryRow(ctx, query, actor, firmID, from, to, after, taskID, limit+1, zone).Scan(&calendar, &dayCounts); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var next *string
	if len(calendar) > limit {
		calendar = calendar[:limit]
		last := calendar[limit-1]
		cursor := last.ScheduledStart.UTC().Format(time.RFC3339Nano) + "|" + last.TaskID.String()
		next = &cursor
	}
	workload := map[string]int{}
	labels := map[string]string{}
	var unassigned int
	// Resolve names only in an explicitly selected firm, for current members.
	// Count before joining so memberships cannot multiply the totals.
	rows, err = m.rt.Pool.Query(ctx, `WITH work AS (
      SELECT t.assignee_id,count(*) AS n FROM field_tasks t WHERE `+visible+openTasks+` GROUP BY t.assignee_id
    ) SELECT coalesce(work.assignee_id::text,''),work.n,coalesce(a.display_name,'')
      FROM work LEFT JOIN domain_accounts a ON a.id=work.assignee_id AND a.status='ACTIVE'
      AND EXISTS(SELECT 1 FROM staff_memberships s WHERE s.account_id=a.id AND s.firm_id=$2
      AND s.state='ACTIVE' AND s.effective_from<=now() AND (s.effective_to IS NULL OR s.effective_to>now()))`, actor, firmID)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	for rows.Next() {
		var a, label string
		var n int
		if err = rows.Scan(&a, &n, &label); err != nil {
			rows.Close()
			domainkit.Fail(w, r, err)
			return
		}
		if a == "" {
			unassigned = n
			continue
		}
		workload[a] = n
		if label != "" {
			labels[a] = label
		}
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows.Close()
	type mandateActions struct {
		MandateSource string        `json:"mandate_source"`
		MandateID     ids.ID        `json:"mandate_id"`
		Freshness     string        `json:"freshness"`
		Actions       []QuickAction `json:"actions"`
	}
	quick := []mandateActions{}
	for _, it := range page.Items {
		ma := mandateActions{MandateSource: it.MandateSource, MandateID: it.MandateID, Freshness: it.Freshness, Actions: []QuickAction{}}
		for _, a := range commands.Registry {
			capability := a.SourceCapability(it.MandateSource)
			if capability == "" || !a.DirectCommand(it.MandateSource) {
				continue // the source category cannot delegate it at all
			}
			qa := QuickAction{Action: a.Key, Reason: "OK"}
			switch {
			case it.Freshness == "NOT_LIVE":
				qa.Reason = "MANDATE_NOT_LIVE"
			case !slices.Contains(it.Capabilities, capability):
				qa.Reason = "CAPABILITY_NOT_GRANTED"
			case it.FirmID != nil && !slices.Contains(it.Staff, a.FirmCapability):
				qa.Reason = "STAFF_SCOPE_REQUIRED"
			case it.Freshness == "STALE":
				qa.Reason = "MANDATE_STALE"
			case a.Approval == "ALWAYS":
				qa.Allowed, qa.Reason = true, "APPROVAL_REQUIRED"
			case a.MFA:
				qa.Allowed, qa.Reason = true, "STEP_UP_REQUIRED"
			default:
				qa.Allowed = true
			}
			ma.Actions = append(ma.Actions, qa)
		}
		quick = append(quick, ma)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{
		"window":         map[string]any{"from": from, "to": to},
		"mandates":       map[string]any{"total": page.Total, "fresh": page.Fresh, "stale": page.Stale, "not_live": page.Total - page.Fresh - page.Stale},
		"activity":       activity,
		"tasks":          map[string]any{"by_state": byState, "overdue": overdue},
		"approvals":      map[string]any{"pending": pendingApprovals},
		"commands":       map[string]any{"unknown_outcome": unknownCommands},
		"reconciliation": map[string]any{"open": openReconciliation},
		"calendar":       calendar, "calendar_days": dayCounts, "calendar_next": next, "calendar_zone": zone,
		"workload":        workload,
		"workload_labels": labels,
		"unassigned_open": unassigned,
		"quick_actions":   quick,
		"generated_at":    now,
		"freshness_rules": map[string]any{"fresh_for_seconds": int(FreshFor.Seconds()), "stale_blocks_mutations": true},
	})
}

// ---- offline sync ----

// offlineOps are the field operations an offline client may replay. High-
// risk actions (delegated commands, approvals, payments) are never offline:
// they need a live source decision.
var offlineOps = []string{"TASK_START", "TASK_EVIDENCE", "TASK_SUBMIT", "INSPECTION_RESPONSE"}

// OfflineOp is one queued offline operation.
type OfflineOp struct {
	ClientOpID      string          `json:"client_op_id" schema:"required,min=8,max=128"`
	Op              string          `json:"op" schema:"required"`
	TaskID          ids.ID          `json:"task_id" schema:"required"`
	ExpectedVersion *int64          `json:"expected_version,omitempty"`
	RecordedAt      time.Time       `json:"recorded_at" schema:"required"`
	Payload         json.RawMessage `json:"payload,omitempty"`
}

type offlineInput struct {
	DeviceID   string      `json:"device_id,omitempty" schema:"max=128"`
	Operations []OfflineOp `json:"operations" schema:"required,maxItems=100"`
}

// Receipt is the outcome of one offline operation.
type Receipt struct {
	ClientOpID       string          `json:"client_op_id"`
	Outcome          string          `json:"outcome"`
	ReasonCode       *string         `json:"reason_code"`
	ReconciliationID *ids.ID         `json:"reconciliation_id,omitempty"`
	Result           json.RawMessage `json:"result,omitempty"`
}

func (m *Module) offlineSync(w http.ResponseWriter, r *http.Request) {
	var in offlineInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&in); err != nil || len(in.Operations) == 0 || len(in.Operations) > 100 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("1-100 operations are required."))
		return
	}
	ctx := r.Context()
	out := make([]Receipt, 0, len(in.Operations))
	for _, op := range in.Operations {
		rc, err := m.applyOffline(ctx, in.DeviceID, op)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, rc)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"receipts": out})
}

// applyOffline applies one operation exactly once per client operation id.
func (m *Module) applyOffline(ctx context.Context, device string, op OfflineOp) (Receipt, error) {
	actor := domainkit.ActorID(ctx)
	if len(op.ClientOpID) < 8 || len(op.ClientOpID) > 128 {
		return Receipt{}, apperrors.InvalidRequest("client_op_id must be 8-128 characters.")
	}
	if len(device) > 128 || op.TaskID.IsZero() || op.RecordedAt.IsZero() || strings.TrimSpace(op.Op) == "" {
		return Receipt{}, apperrors.InvalidRequest("A task, operation and recording time are required. The device identifier may contain up to 128 characters.")
	}
	// Read the winning receipt before execution and after rollback of
	// concurrent duplicates. A delivery timestamp is not an edit to work.
	lookup := func() (Receipt, error) {
		var rc Receipt
		var same, unbound bool
		err := m.rt.Pool.QueryRow(ctx, `SELECT r.client_op_id,r.outcome,r.reason_code,r.result,c.id,
        r.op=$3 AND r.task_id IS NOT DISTINCT FROM $4::uuid AND r.expected_version IS NOT DISTINCT FROM $5::bigint
        AND (r.payload_digest IS NULL OR r.payload_digest=sha256(convert_to(coalesce($6::jsonb,'null')::text,'UTF8'))),
        r.payload_digest IS NULL AND r.op IN ('TASK_EVIDENCE','INSPECTION_RESPONSE')
        FROM offline_operation_receipts r LEFT JOIN reconciliation_tasks c ON c.receipt_id=r.id
        WHERE r.actor_id=$1 AND r.client_op_id=$2`, actor, op.ClientOpID, op.Op, op.TaskID, op.ExpectedVersion, op.Payload).Scan(
			&rc.ClientOpID, &rc.Outcome, &rc.ReasonCode, &rc.Result, &rc.ReconciliationID, &same, &unbound)
		if err == nil && same && unbound {
			// The old receipt cannot attest that these are the original
			// answers or files. Hold for a live read, never reapply them.
			reason := "CHECK_ORIGINAL_SUBMISSION"
			return Receipt{ClientOpID: op.ClientOpID, Outcome: "REJECTED", ReasonCode: &reason}, nil
		}
		if err == nil && !same {
			reason := "OFFLINE_OPERATION_MISMATCH"
			return Receipt{ClientOpID: op.ClientOpID, Outcome: "REJECTED", ReasonCode: &reason}, nil
		}
		return rc, err
	}
	if saved, err := lookup(); !errors.Is(err, pgx.ErrNoRows) {
		return saved, err
	}
	afterFailure := func(cause error) (Receipt, error) {
		if saved, err := lookup(); !errors.Is(err, pgx.ErrNoRows) {
			return saved, err
		}
		return Receipt{}, cause
	}
	var err error
	rc := Receipt{ClientOpID: op.ClientOpID, Outcome: "APPLIED"}
	if !slices.Contains(offlineOps, op.Op) {
		code := "HIGH_RISK_REQUIRES_LIVE"
		rc.Outcome, rc.ReasonCode = "REJECTED", &code
		_, err = m.rt.Pool.Exec(ctx, `INSERT INTO offline_operation_receipts(id,actor_id,client_op_id,device_id,op,task_id,expected_version,recorded_at,outcome,reason_code,payload_digest) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'REJECTED',$9,sha256(convert_to(coalesce($10::jsonb,'null')::text,'UTF8')))`,
			ids.New(), actor, op.ClientOpID, nullStr(device), op.Op, op.TaskID, op.ExpectedVersion, op.RecordedAt, code, op.Payload)
		if err != nil {
			return afterFailure(err)
		}
		return rc, nil
	}
	receiptID := ids.New()
	applyErr := database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		t, err := m.loadTask(ctx, tx, op.TaskID, true)
		if err != nil {
			return err
		}
		md, err := m.access(ctx, tx, t)
		if err != nil {
			return err
		}
		// Offline work stays unverified until the mandate is live and fresh.
		if err = m.usable(md); err != nil {
			return err
		}
		// Older evidence clients omit a version. When supplied it must
		// still identify the same assignment, even for checklist answers.
		if op.ExpectedVersion != nil && *op.ExpectedVersion != t.Version {
			return apperrors.Conflict("VERSION_STALE", "The task changed while offline.")
		}
		var evs []events.Envelope
		switch op.Op {
		case "TASK_START", "TASK_SUBMIT":
			if op.ExpectedVersion == nil {
				return apperrors.InvalidRequest("expected_version is required for state changes.")
			}
			tr := transition{from: []string{"ASSIGNED", "REWORK"}, to: "IN_PROGRESS", action: "task_started", set: `started_at=coalesce(started_at,$3)`, setArg: op.RecordedAt, offline: true,
				check: func(ctx context.Context, tx pgx.Tx, t *Task, md commands.Mandate) error { return assigneeOnly(ctx, t) }}
			if op.Op == "TASK_SUBMIT" {
				tr = transition{from: []string{"IN_PROGRESS"}, to: "EVIDENCE_SUBMITTED", action: "task_submitted", offline: true, check: func(ctx context.Context, tx pgx.Tx, t *Task, md commands.Mandate) error {
					if err := assigneeOnly(ctx, t); err != nil {
						return err
					}
					return m.readyForReview(ctx, tx, *t)
				}}
			}
			_, ev, err := m.move(ctx, tx, t.ID, *op.ExpectedVersion, tr)
			if err != nil {
				return err
			}
			evs = append(evs, ev)
		case "TASK_EVIDENCE":
			var e evidenceInput
			if err = json.Unmarshal(op.Payload, &e); err != nil {
				return apperrors.InvalidRequest("payload must be an evidence reference.")
			}
			if err = m.attachEvidence(ctx, tx, t, e); err != nil {
				return err
			}
		case "INSPECTION_RESPONSE":
			var resp responseInput
			if err = json.Unmarshal(op.Payload, &resp); err != nil {
				return apperrors.InvalidRequest("payload must be a checklist response.")
			}
			if err = assigneeOnly(ctx, &t); err != nil {
				return err
			}
			if t.State != "IN_PROGRESS" && t.State != "REWORK" {
				return apperrors.Conflict("INVALID_TRANSITION", "The task is "+t.State+".")
			}
			resp.RecordedAt = &op.RecordedAt
			if err = m.saveResponse(ctx, tx, t, resp); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `INSERT INTO offline_operation_receipts(id,actor_id,client_op_id,device_id,op,task_id,expected_version,recorded_at,outcome,payload_digest) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'APPLIED',sha256(convert_to(coalesce($9::jsonb,'null')::text,'UTF8')))`,
			receiptID, actor, op.ClientOpID, nullStr(device), op.Op, op.TaskID, op.ExpectedVersion, op.RecordedAt, op.Payload); err != nil {
			return err
		}
		return m.rt.Commit(ctx, tx, domainkit.Change{Events: evs, Audit: &audit.Event{Action: "fieldwork.offline_applied", TargetType: "field_task", TargetID: op.TaskID, Metadata: map[string]any{"op": op.Op, "client_op_id": op.ClientOpID}}})
	})
	if applyErr == nil {
		return rc, nil
	}
	var ae *apperrors.Error
	if !errors.As(applyErr, &ae) || ae.Status >= 500 {
		return afterFailure(applyErr)
	}
	// Not applied: kept for the person to reconcile online.
	code := ae.Code
	reconID := ids.New()
	payload, _ := json.Marshal(op)
	var task *ids.ID
	if ae.Status != 403 && ae.Status != 404 {
		task = &op.TaskID
	}
	if err = database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO offline_operation_receipts(id,actor_id,client_op_id,device_id,op,task_id,expected_version,recorded_at,outcome,reason_code,payload_digest) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'RECONCILIATION_REQUIRED',$9,sha256(convert_to(coalesce($10::jsonb,'null')::text,'UTF8')))`,
			receiptID, actor, op.ClientOpID, nullStr(device), op.Op, op.TaskID, op.ExpectedVersion, op.RecordedAt, code, op.Payload); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO reconciliation_tasks(id,receipt_id,actor_id,task_id,reason_code,payload) VALUES($1,$2,$3,$4,$5,$6)`, reconID, receiptID, actor, task, code, payload)
		return err
	}); err != nil {
		return afterFailure(err)
	}
	rc.Outcome, rc.ReasonCode, rc.ReconciliationID = "RECONCILIATION_REQUIRED", &code, &reconID
	return rc, nil
}

type resolveInput struct {
	Resolution string `json:"resolution" schema:"required,enum=RESOLVED|DISCARDED"`
	Note       string `json:"note" schema:"required,min=3,max=500"`
}

func (m *Module) listReconciliation(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	state := q.Get("state")
	if q.Has("state") && (len(q["state"]) != 1 || !slices.Contains([]string{"OPEN", "DISCARDED", "RESOLVED"}, state)) {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose an open, resolved or discarded issue."))
		return
	}
	limit, before, lastID, err := api.BeforePage(q, 200)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var firm *ids.ID
	if q.Has("firm_id") {
		v, parseErr := ids.ParseV7(q.Get("firm_id"))
		if parseErr != nil || len(q["firm_id"]) != 1 {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a firm."))
			return
		}
		firm = &v
	}
	// Always retain a personal receipt. Do not send the original submission
	// or a task link when the live task or mandate has left this user's scope.
	rows, err := m.rt.Pool.Query(ctx, portfolioSQL+`
      SELECT r.id,r.created_at,jsonb_build_object('id',r.id,'task_id',CASE WHEN v.freshness='FRESH' THEN t.id END,
        'reason_code',r.reason_code,'operation',rc.op,'recorded_at',rc.recorded_at,
        'payload',CASE WHEN v.freshness='FRESH' THEN r.payload ELSE '{}'::jsonb END,
        'state',r.state,'resolution',r.resolution,'created_at',r.created_at,'resolved_at',r.resolved_at)
      FROM reconciliation_tasks r JOIN offline_operation_receipts rc ON rc.id=r.receipt_id AND rc.actor_id=r.actor_id
      LEFT JOIN field_tasks t ON t.id=r.task_id AND `+taskVisibility+`
      LEFT JOIN visible v ON v.src=t.mandate_source AND v.id=t.mandate_id
      WHERE r.actor_id=$1 AND ($3::uuid IS NULL OR (t.manager_owner_type='FIRM' AND t.manager_owner_id=$3))
        AND ($4='' OR r.state=$4) AND ($5::timestamptz IS NULL OR (r.created_at,r.id)<($5,$6::uuid))
      ORDER BY r.created_at DESC,r.id DESC LIMIT $7`, domainkit.ActorID(ctx), m.rt.Now().Add(-FreshFor), firm, state, before, lastID, limit+1)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []json.RawMessage{}
	var next *string
	var at time.Time
	var id ids.ID
	for rows.Next() {
		if len(out) == limit {
			next = api.BeforeCursor(at, id)
			break
		}
		var raw json.RawMessage
		if err = rows.Scan(&id, &at, &raw); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, raw)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out, "next_cursor": next})
}

func (m *Module) resolveReconciliation(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "reconciliation_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in resolveInput
	m.rt.Command(w, r, "fieldwork.reconciliation.resolve", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		note := strings.TrimSpace(in.Note)
		if (in.Resolution != "RESOLVED" && in.Resolution != "DISCARDED") || len(note) < 3 {
			return domainkit.Change{}, apperrors.InvalidRequest("resolution RESOLVED or DISCARDED and a note are required.")
		}
		tag, err := tx.Exec(ctx, `UPDATE reconciliation_tasks SET state=$3,resolution=$4,resolved_by=$2,resolved_at=now() WHERE id=$1 AND actor_id=$2 AND state='OPEN'`, id, domainkit.ActorID(ctx), in.Resolution, note)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() == 0 {
			return domainkit.Change{}, apperrors.NotFound("RECONCILIATION_NOT_FOUND", "Open reconciliation task not found.")
		}
		return domainkit.Change{Body: map[string]any{"id": id, "state": in.Resolution}, Audit: &audit.Event{Action: "fieldwork.reconciliation_" + strings.ToLower(in.Resolution), TargetType: "reconciliation_task", TargetID: id}}, nil
	})
}
