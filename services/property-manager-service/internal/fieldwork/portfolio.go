package fieldwork

import (
	"context"
	"encoding/json"
	"errors"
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
const portfolioSQL = `WITH firms_of AS (SELECT s.id AS membership_id,s.firm_id,r.all_mandates FROM staff_memberships s JOIN firm_roles r ON r.id=s.role_id WHERE s.account_id=$1 AND s.state='ACTIVE' AND s.effective_from<=now() AND (s.effective_to IS NULL OR s.effective_to>now()) AND EXISTS(SELECT 1 FROM manager_firms mf WHERE mf.id=s.firm_id AND mf.state='ACTIVE')),
p AS (
 SELECT 'OWNER' AS src,m.id,m.owner_assignment_id AS assignment_id,NULL::uuid AS organisation_id,m.property_id,m.owner_status AS state,m.owner_version AS sv,m.capabilities,m.ends_at,m.agreement_id,m.firm_id,
   greatest(m.updated_at,coalesce(m.last_verified_at,m.updated_at)) AS synced,(m.owner_status IN ('ACTIVE','EXPIRING') AND m.starts_at<=now() AND m.ends_at>now()) AS live,m.manager_account_id
 FROM owner_mandates m
 UNION ALL
 SELECT 'BUSINESS',m.id,m.business_assignment_id,m.organisation_id,m.property_id,m.business_state,m.business_version,m.capabilities,m.ends_at,m.agreement_id,m.firm_id,
   greatest(m.updated_at,coalesce(m.last_verified_at,m.updated_at)),(m.state='ACTIVE' AND m.business_state IN ('ACTIVE','EXPIRING') AND (m.ends_at IS NULL OR m.ends_at>now())),m.manager_account_id
 FROM mandates m)
SELECT p.src,p.id,p.assignment_id,p.organisation_id,p.property_id,p.state,p.sv,p.capabilities,p.ends_at,p.agreement_id,p.firm_id,p.synced,p.live,
 (SELECT count(*) FROM field_tasks t WHERE t.mandate_source=p.src AND t.mandate_id=p.id AND t.state NOT IN ('COMPLETED','CANCELLED'))
FROM p WHERE (p.manager_account_id=$1 AND p.firm_id IS NULL)
 OR p.firm_id IN (SELECT firm_id FROM firms_of WHERE all_mandates)
 OR EXISTS(SELECT 1 FROM staff_scope_grants g JOIN firms_of f ON f.membership_id=g.membership_id WHERE g.mandate_source=p.src AND g.mandate_id=p.id AND g.state='ACTIVE'
   AND g.effective_from<=now() AND (g.effective_to IS NULL OR g.effective_to>now()))`

func (m *Module) loadPortfolio(ctx context.Context, actor ids.ID) ([]PortfolioItem, error) {
	rows, err := m.rt.Pool.Query(ctx, portfolioSQL+` ORDER BY p.synced DESC,p.src,p.id`, actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PortfolioItem{}
	now := m.rt.Now()
	for rows.Next() {
		var it PortfolioItem
		var live bool
		if err = rows.Scan(&it.MandateSource, &it.MandateID, &it.SourceAssignmentID, &it.OrganisationID, &it.PropertyID, &it.SourceState, &it.SourceVersion, &it.Capabilities,
			&it.EndsAt, &it.AgreementID, &it.FirmID, &it.LastSyncedAt, &live, &it.OpenTasks); err != nil {
			return nil, err
		}
		switch {
		case !live:
			it.Freshness = "NOT_LIVE"
		case now.Sub(it.LastSyncedAt) > FreshFor:
			it.Freshness = "STALE"
		default:
			it.Freshness = "FRESH"
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func pageBounds(q url.Values) (int, int, error) {
	limit, offset := 500, 0
	for key, dst := range map[string]*int{"limit": &limit, "offset": &offset} {
		if q.Has(key) {
			n, err := strconv.Atoi(q.Get(key))
			if err != nil || n < 0 || n > 10000000 || key == "limit" && (n < 1 || n > 500) {
				return 0, 0, apperrors.InvalidRequest("Use a limit of 1–500 and a nonnegative offset.")
			}
			*dst = n
		}
	}
	return limit, offset, nil
}

func (m *Module) portfolio(w http.ResponseWriter, r *http.Request) {
	items, err := m.loadPortfolio(r.Context(), domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	q := r.URL.Query()
	limit, offset, err := pageBounds(q)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	out := []PortfolioItem{}
	for _, it := range items {
		if s := q.Get("source"); s != "" && s != it.MandateSource {
			continue
		}
		if s := q.Get("property_id"); s != "" && s != it.PropertyID.String() {
			continue
		}
		if s := q.Get("state"); s != "" && s != it.SourceState {
			continue
		}
		if f := q.Get("firm_id"); f != "" && (it.FirmID == nil || it.FirmID.String() != f) {
			continue
		}
		if value := q.Get("freshness"); value != "" && it.Freshness != value {
			continue
		}
		out = append(out, it)
	}
	end := min(len(out), offset+limit)
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out[min(offset, end):end], "fresh_for_seconds": int(FreshFor.Seconds()), "total": len(out), "has_more": end < len(out)})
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
		Allowed bool   `json:"allowed"`
		State   string `json:"state"`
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
	// A source can attest the assignment state while denying this particular
	// capability. Freshness never grants that capability.
	verified := md.Live && (live.State == "ACTIVE" || live.State == "EXPIRING")
	if verified {
		table := map[string]string{"OWNER": "owner_mandates", "BUSINESS": "mandates"}[source]
		if _, err = m.rt.Pool.Exec(ctx, `UPDATE `+table+` SET last_verified_at=now(),version=version+1,updated_at=updated_at WHERE id=$1`, id); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"mandate_source": source, "mandate_id": id, "verified": verified, "capability_allowed": live.Allowed, "source_state": live.State, "verified_at": m.rt.Now()})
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
	items, err := m.loadPortfolio(ctx, actor)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	visible := taskVisibility
	byState := map[string]int{}
	rows, err := m.rt.Pool.Query(ctx, `SELECT t.state,count(*) FROM field_tasks t WHERE `+visible+` GROUP BY t.state`, actor)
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
	if err = m.rt.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM field_tasks t WHERE `+visible+` AND t.due_at<now() AND t.state NOT IN ('COMPLETED','CANCELLED')),
		(SELECT count(*) FROM source_approval_refs WHERE actor_account_id=$1 AND state IN ('REQUESTED','PENDING')),
		(SELECT count(*) FROM delegated_commands WHERE actor_account_id=$1 AND state='UNKNOWN_PENDING_READBACK'),
		(SELECT count(*) FROM reconciliation_tasks WHERE actor_id=$1 AND state='OPEN')`, actor).Scan(&overdue, &pendingApprovals, &unknownCommands, &openReconciliation); err != nil {
		domainkit.Fail(w, r, err)
		return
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
	calendar := []calendarItem{}
	rows, err = m.rt.Pool.Query(ctx, `SELECT t.id,t.title,t.kind,t.state,t.assignee_id,t.scheduled_start,t.duration_minutes,t.timezone,t.due_at FROM field_tasks t WHERE `+visible+`
		AND t.scheduled_start>=$2 AND t.scheduled_start<$3 AND t.state NOT IN ('CANCELLED') ORDER BY t.scheduled_start LIMIT 500`, actor, from, to)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	for rows.Next() {
		var c calendarItem
		if err = rows.Scan(&c.TaskID, &c.Title, &c.Kind, &c.State, &c.AssigneeID, &c.ScheduledStart, &c.DurationMinutes, &c.Timezone, &c.DueAt); err != nil {
			rows.Close()
			domainkit.Fail(w, r, err)
			return
		}
		calendar = append(calendar, c)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows.Close()
	workload := map[string]int{}
	rows, err = m.rt.Pool.Query(ctx, `SELECT t.assignee_id::text,count(*) FROM field_tasks t WHERE `+visible+` AND t.assignee_id IS NOT NULL AND t.state NOT IN ('COMPLETED','CANCELLED') GROUP BY t.assignee_id`, actor)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	for rows.Next() {
		var a string
		var n int
		if err = rows.Scan(&a, &n); err != nil {
			rows.Close()
			domainkit.Fail(w, r, err)
			return
		}
		workload[a] = n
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
	fresh, stale, notLive := 0, 0, 0
	for i, it := range items {
		switch it.Freshness {
		case "FRESH":
			fresh++
		case "STALE":
			stale++
		default:
			notLive++
		}
		if i >= 50 {
			continue
		}
		ma := mandateActions{MandateSource: it.MandateSource, MandateID: it.MandateID, Freshness: it.Freshness, Actions: []QuickAction{}}
		for _, a := range commands.Registry {
			capability := a.SourceCapability(it.MandateSource)
			if capability == "" {
				continue // the source category cannot delegate it at all
			}
			qa := QuickAction{Action: a.Key, Reason: "OK"}
			switch {
			case it.Freshness == "NOT_LIVE":
				qa.Reason = "MANDATE_NOT_LIVE"
			case !slices.Contains(it.Capabilities, capability):
				qa.Reason = "CAPABILITY_NOT_GRANTED"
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
		"window":          map[string]any{"from": from, "to": to},
		"mandates":        map[string]any{"total": len(items), "fresh": fresh, "stale": stale, "not_live": notLive},
		"tasks":           map[string]any{"by_state": byState, "overdue": overdue},
		"approvals":       map[string]any{"pending": pendingApprovals},
		"commands":        map[string]any{"unknown_outcome": unknownCommands},
		"reconciliation":  map[string]any{"open": openReconciliation},
		"calendar":        calendar,
		"workload":        workload,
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
	var rc Receipt
	var recon *ids.ID
	err := m.rt.Pool.QueryRow(ctx, `SELECT r.client_op_id,r.outcome,r.reason_code,r.result,(SELECT c.id FROM reconciliation_tasks c WHERE c.receipt_id=r.id) FROM offline_operation_receipts r WHERE r.actor_id=$1 AND r.client_op_id=$2`,
		actor, op.ClientOpID).Scan(&rc.ClientOpID, &rc.Outcome, &rc.ReasonCode, &rc.Result, &recon)
	if err == nil {
		rc.ReconciliationID = recon
		return rc, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Receipt{}, err
	}
	rc = Receipt{ClientOpID: op.ClientOpID, Outcome: "APPLIED"}
	if !slices.Contains(offlineOps, op.Op) {
		code := "HIGH_RISK_REQUIRES_LIVE"
		rc.Outcome, rc.ReasonCode = "REJECTED", &code
		_, err = m.rt.Pool.Exec(ctx, `INSERT INTO offline_operation_receipts(id,actor_id,client_op_id,device_id,op,task_id,expected_version,recorded_at,outcome,reason_code) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'REJECTED',$9)`,
			ids.New(), actor, op.ClientOpID, nullStr(device), op.Op, op.TaskID, op.ExpectedVersion, op.RecordedAt, code)
		return rc, err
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
		if _, err = tx.Exec(ctx, `INSERT INTO offline_operation_receipts(id,actor_id,client_op_id,device_id,op,task_id,expected_version,recorded_at,outcome) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'APPLIED')`,
			receiptID, actor, op.ClientOpID, nullStr(device), op.Op, op.TaskID, op.ExpectedVersion, op.RecordedAt); err != nil {
			return err
		}
		return m.rt.Commit(ctx, tx, domainkit.Change{Events: evs, Audit: &audit.Event{Action: "fieldwork.offline_applied", TargetType: "field_task", TargetID: op.TaskID, Metadata: map[string]any{"op": op.Op, "client_op_id": op.ClientOpID}}})
	})
	if applyErr == nil {
		return rc, nil
	}
	var ae *apperrors.Error
	if !errors.As(applyErr, &ae) || ae.Status >= 500 {
		return Receipt{}, applyErr
	}
	// Not applied: kept for the person to reconcile online.
	code := ae.Code
	reconID := ids.New()
	payload, _ := json.Marshal(op)
	var task *ids.ID
	if err = m.rt.Pool.QueryRow(ctx, `SELECT id FROM field_tasks WHERE id=$1`, op.TaskID).Scan(new(ids.ID)); err == nil {
		task = &op.TaskID
	}
	if err = database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO offline_operation_receipts(id,actor_id,client_op_id,device_id,op,task_id,expected_version,recorded_at,outcome,reason_code) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'RECONCILIATION_REQUIRED',$9)`,
			receiptID, actor, op.ClientOpID, nullStr(device), op.Op, op.TaskID, op.ExpectedVersion, op.RecordedAt, code); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO reconciliation_tasks(id,receipt_id,actor_id,task_id,reason_code,payload) VALUES($1,$2,$3,$4,$5,$6)`, reconID, receiptID, actor, task, code, payload)
		return err
	}); err != nil {
		return Receipt{}, err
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
	state := r.URL.Query().Get("state")
	rows, err := m.rt.Pool.Query(ctx, `SELECT jsonb_build_object('id',id,'task_id',task_id,'reason_code',reason_code,'payload',payload,'state',state,'resolution',resolution,'created_at',created_at,'resolved_at',resolved_at)
		FROM reconciliation_tasks WHERE actor_id=$1 AND ($2='' OR state=$2) ORDER BY created_at DESC LIMIT 200`, domainkit.ActorID(ctx), state)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, raw)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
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
