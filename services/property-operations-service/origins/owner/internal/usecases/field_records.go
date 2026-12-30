package usecases

// PM-08 owner records (spec §11-12; S11-04, S12-01, S12-02): maintenance
// change orders (a manager approves within its per-job limit and monthly
// cap, otherwise the owner decides; the accepted quote is never rewritten),
// a manager's quote recommendation, and property observations — land and
// commercial inspections, issue reports and owner-approved fit-out requests.
// An observation is a report: it never establishes title, boundary or lease
// state (verification and qualified professionals stay authoritative).

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/schema"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// ---- change orders ----

// ChangeOrderInput proposes extra work on an assigned job.
type ChangeOrderInput struct {
	AmountMinor      int64    `json:"amount_minor" v:"required,min=1"`
	Currency         string   `json:"currency" v:"required,pattern=[A-Z]{3}"`
	Reason           string   `json:"reason" v:"required,min=3,max=1000"`
	EvidenceMediaIDs []ids.ID `json:"evidence_media_ids,omitempty" v:"max=20"`
}

// ChangeOrderView is a change order and its decision.
type ChangeOrderView struct {
	ID          ids.ID     `json:"id"`
	RequestID   ids.ID     `json:"request_id"`
	JobID       ids.ID     `json:"job_id"`
	AmountMinor int64      `json:"amount_minor"`
	Currency    string     `json:"currency"`
	Reason      string     `json:"reason"`
	Status      string     `json:"status"`
	ProposedVia string     `json:"proposed_via"`
	DecidedVia  *string    `json:"decided_via"`
	DecidedAt   *time.Time `json:"decided_at"`
	LimitMinor  *int64     `json:"limit_minor" doc:"The manager limit it was approved within, if a manager approved it"`
	Version     int64      `json:"version"`
	CreatedAt   time.Time  `json:"created_at"`
}

// ChangeOrderDecision is the owner's decision (If-Match version).
type ChangeOrderDecision struct {
	Decision string  `json:"decision" v:"required,enum=APPROVE|REJECT"`
	Note     *string `json:"note,omitempty" v:"max=1000"`
}

const changeOrderCols = `id,request_id,job_id,amount_minor,currency,reason,status,proposed_via,decided_via,decided_at,limit_minor,version,created_at`

func scanChangeOrder(row pgx.Row) (ChangeOrderView, error) {
	var v ChangeOrderView
	err := row.Scan(&v.ID, &v.RequestID, &v.JobID, &v.AmountMinor, &v.Currency, &v.Reason, &v.Status, &v.ProposedVia, &v.DecidedVia, &v.DecidedAt, &v.LimitMinor, &v.Version, &v.CreatedAt)
	if isNoRows(err) {
		return v, notFound("change_order")
	}
	return v, err
}

type changeJob struct {
	id       ids.ID
	status   string
	amount   int64
	currency string
	paying   bool
}

func (s *Service) lockChangeJob(ctx context.Context, tx pgx.Tx, request ids.ID) (changeJob, error) {
	var j changeJob
	err := tx.QueryRow(ctx, `SELECT id,status,amount_minor,currency,payment_intent_ref IS NOT NULL FROM maintenance_jobs WHERE request_id=$1 ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, request).
		Scan(&j.id, &j.status, &j.amount, &j.currency, &j.paying)
	if isNoRows(err) {
		return j, conflict("NO_JOB", "A change order needs an assigned job.")
	}
	switch {
	case err != nil:
	case j.status != "ASSIGNED" && j.status != "IN_PROGRESS":
		err = apperrors.InvalidStateTransition(j.status, "CHANGE_ORDER")
	case j.paying:
		err = conflict("CHANGE_ORDER_AFTER_PAYMENT", "The job's payment has started; agree further work as a new request.")
	}
	return j, err
}

// managerWithinLimit reports whether a manager may approve raising the job
// to total (per-job limit and the monthly cap, serialised on the assignment).
func (s *Service) managerWithinLimit(ctx context.Context, tx pgx.Tx, assignment ids.ID, currency string, total, increase int64) (bool, int64, error) {
	perm, err := s.q.LatestManagerPermission(ctx, tx, assignment)
	if err != nil {
		return false, 0, err
	}
	if perm.Currency != currency || total > perm.SpendLimitMinor {
		return false, perm.SpendLimitMinor, nil
	}
	if perm.PeriodLimitMinor != nil {
		if _, err := tx.Exec(ctx, `SELECT id FROM manager_assignments WHERE id=$1 FOR UPDATE`, assignment); err != nil {
			return false, 0, err
		}
		var used int64
		if err := tx.QueryRow(ctx, managedMonthlySpend, assignment, currency, s.now()).Scan(&used); err != nil {
			return false, 0, err
		}
		if used+increase > *perm.PeriodLimitMinor {
			return false, perm.SpendLimitMinor, nil
		}
	}
	return true, perm.SpendLimitMinor, nil
}

// applyChangeOrder raises the job by an approved change order and records
// the approval (it counts toward a manager's monthly cap).
func (s *Service) applyChangeOrder(ctx context.Context, tx pgx.Tx, m db.MaintenanceRequest, j changeJob, co ChangeOrderView, via string, approver ids.ID, assignment *ids.ID, limit *int64) error {
	now := s.now()
	if _, err := tx.Exec(ctx, `UPDATE maintenance_jobs SET amount_minor=amount_minor+$2,version=version+1,updated_at=$3 WHERE id=$1`, j.id, co.AmountMinor, now); err != nil {
		return err
	}
	note := "Change order " + co.ID.String() + ": " + co.Reason
	return s.q.InsertMaintenanceApproval(ctx, tx, db.InsertMaintenanceApprovalParams{ID: ids.New(), RequestID: m.ID, Decision: "APPROVED", AmountMinor: &co.AmountMinor,
		Currency: co.Currency, ApprovedVia: via, ApproverRef: approver, AssignmentID: assignment, LimitMinor: limit, Note: &note, CreatedAt: now})
}

func approvalVia(subj authz.Subject, d authz.Decision) (string, ids.ID, *ids.ID) {
	via, who := "OWNER", accountOf(subj)
	if d.Via != nil {
		switch d.Via.Role {
		case authz.RoleManager:
			ref := d.Via.ReferenceID
			return "MANAGER", subj.ActorID, &ref
		case authz.RoleCoOwner:
			via = "CO_OWNER"
		}
	}
	return via, who, nil
}

// ProposeChangeOrder records extra work on the job. An owner's change order
// applies at once; a manager's applies at once only within its limits,
// otherwise it waits for the owner (PROPOSED).
func (s *Service) ProposeChangeOrder(ctx context.Context, subj authz.Subject, request ids.ID, in ChangeOrderInput) (ChangeOrderView, error) {
	if err := schema.Validate(in); err != nil {
		return ChangeOrderView{}, err
	}
	var out ChangeOrderView
	err := s.InTx(ctx, func(ctx context.Context) error {
		m, d, err := s.maintenanceFor(ctx, subj, request, authz.Do(authz.CapMaintenanceApprove))
		if err != nil {
			return err
		}
		tx, now := mustTx(ctx), s.now()
		j, err := s.lockChangeJob(ctx, tx, request)
		if err != nil {
			return err
		}
		if in.Currency != j.currency {
			return apperrors.InvalidRequest("The change order must be in the job's currency (" + j.currency + ").")
		}
		via, who, assignment := approvalVia(subj, d)
		status := "APPROVED"
		var limit *int64
		if via == "MANAGER" {
			ok, l, err := s.managerWithinLimit(ctx, tx, *assignment, in.Currency, j.amount+in.AmountMinor, in.AmountMinor)
			if err != nil {
				return err
			}
			if !ok {
				status = "PROPOSED"
			} else {
				limit = &l
			}
		}
		evidence := in.EvidenceMediaIDs
		if evidence == nil {
			evidence = []ids.ID{}
		}
		id := ids.New()
		var decidedVia *string
		var decidedAt *time.Time
		if status == "APPROVED" {
			decidedVia, decidedAt = &via, &now
		}
		if _, err = tx.Exec(ctx, `INSERT INTO maintenance_change_orders(id,request_id,job_id,amount_minor,currency,reason,evidence_media_ids,status,proposed_via,proposer_ref,assignment_id,decided_via,decided_by,decided_at,limit_minor,created_at,updated_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$16)`, id, request, j.id, in.AmountMinor, in.Currency, strings.TrimSpace(in.Reason), evidence, status, via, who, assignment,
			decidedVia, nilIfApproved(status, who), decidedAt, limit, now); err != nil {
			return err
		}
		if out, err = scanChangeOrder(tx.QueryRow(ctx, `SELECT `+changeOrderCols+` FROM maintenance_change_orders WHERE id=$1`, id)); err != nil {
			return err
		}
		if status == "APPROVED" {
			if err = s.applyChangeOrder(ctx, tx, m, j, out, via, who, assignment, limit); err != nil {
				return err
			}
		}
		return s.record(ctx, "maintenance.change_order_"+strings.ToLower(status), AggMaintenance, request, map[string]any{"change_order_id": id, "amount_minor": in.AmountMinor, "currency": in.Currency, "via": via}, nil)
	})
	return out, err
}

func nilIfApproved(status string, who ids.ID) *ids.ID {
	if status != "APPROVED" {
		return nil
	}
	return &who
}

// DecideChangeOrder is the owner's decision on a PROPOSED change order.
func (s *Service) DecideChangeOrder(ctx context.Context, subj authz.Subject, request, id ids.ID, expected int64, in ChangeOrderDecision) (ChangeOrderView, error) {
	if err := schema.Validate(in); err != nil {
		return ChangeOrderView{}, err
	}
	var out ChangeOrderView
	err := s.InTx(ctx, func(ctx context.Context) error {
		m, d, err := s.maintenanceFor(ctx, subj, request, authz.Do(authz.CapMaintenanceApprove))
		if err != nil {
			return err
		}
		via, who, _ := approvalVia(subj, d)
		if via == "MANAGER" {
			return apperrors.PermissionDenied("A change order above the manager's limits is decided by the owner.")
		}
		tx, now := mustTx(ctx), s.now()
		co, err := scanChangeOrder(tx.QueryRow(ctx, `SELECT `+changeOrderCols+` FROM maintenance_change_orders WHERE id=$1 AND request_id=$2 FOR UPDATE`, id, request))
		if err != nil {
			return err
		}
		if co.Version != expected {
			return conflict("VERSION_CONFLICT", "The change order changed; reload.")
		}
		if co.Status != "PROPOSED" {
			return apperrors.InvalidStateTransition(co.Status, in.Decision)
		}
		status := map[string]string{"APPROVE": "APPROVED", "REJECT": "REJECTED"}[in.Decision]
		if status == "APPROVED" {
			j, err := s.lockChangeJob(ctx, tx, request)
			if err != nil {
				return err
			}
			if j.id != co.JobID {
				return conflict("JOB_CHANGED", "The job changed since the change order was proposed.")
			}
			if err = s.applyChangeOrder(ctx, tx, m, j, co, via, who, nil, nil); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE maintenance_change_orders SET status=$2,decided_via=$3,decided_by=$4,decided_at=$5,version=version+1,updated_at=$5 WHERE id=$1`, id, status, via, who, now); err != nil {
			return err
		}
		if out, err = scanChangeOrder(tx.QueryRow(ctx, `SELECT `+changeOrderCols+` FROM maintenance_change_orders WHERE id=$1`, id)); err != nil {
			return err
		}
		return s.record(ctx, "maintenance.change_order_"+strings.ToLower(status), AggMaintenance, request, map[string]any{"change_order_id": id}, nil)
	})
	return out, err
}

// ListChangeOrders lists a request's change orders.
func (s *Service) ListChangeOrders(ctx context.Context, subj authz.Subject, request ids.ID) ([]ChangeOrderView, error) {
	if _, _, err := s.maintenanceFor(ctx, subj, request, authz.Read(authz.CapMaintenanceReq)); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+changeOrderCols+` FROM maintenance_change_orders WHERE request_id=$1 ORDER BY created_at,id`, request)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChangeOrderView{}
	for rows.Next() {
		v, err := scanChangeOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// RecommendQuote records a manager's recommendation of one submitted quote
// (advice for the owner; approval stays a separate decision).
func (s *Service) RecommendQuote(ctx context.Context, subj authz.Subject, request, quote ids.ID, note string) (map[string]any, error) {
	var out map[string]any
	err := s.InTx(ctx, func(ctx context.Context) error {
		if _, _, err := s.maintenanceFor(ctx, subj, request, authz.Do(authz.CapMaintenanceReq)); err != nil {
			return err
		}
		tx := mustTx(ctx)
		q, err := s.q.GetMaintenanceQuote(ctx, tx, db.GetMaintenanceQuoteParams{ID: quote, RequestID: request})
		if isNoRows(err) {
			return notFound("maintenance_quote")
		}
		if err != nil {
			return err
		}
		if q.Status != "SUBMITTED" || (q.ValidUntil != nil && !q.ValidUntil.After(s.now())) {
			return conflict("QUOTE_NOT_AVAILABLE", "Only a current submitted quote can be recommended.")
		}
		out = map[string]any{"quote_id": quote, "amount_minor": q.AmountMinor, "currency": q.Currency, "note": strings.TrimSpace(note), "recommended_by": subj.ActorID, "recommended_at": s.now().UTC()}
		raw, _ := json.Marshal(out)
		if _, err = tx.Exec(ctx, `UPDATE maintenance_requests SET manager_recommendation=$2 WHERE id=$1`, request, raw); err != nil {
			return err
		}
		return s.record(ctx, "maintenance.quote_recommended", AggMaintenance, request, map[string]any{"quote_id": quote}, nil)
	})
	return out, err
}

// ---- property observations ----

var categoryRE = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,39}$`)

// ObservationInput is a land/commercial inspection, issue report or
// fit-out request.
type ObservationInput struct {
	Kind             string         `json:"kind" v:"required,enum=LAND_INSPECTION|LAND_ISSUE|COMMERCIAL_INSPECTION|FIT_OUT_REQUEST"`
	Category         string         `json:"category" v:"required,max=40"`
	Summary          string         `json:"summary" v:"required,min=3,max=4000"`
	UnitID           *ids.ID        `json:"unit_id,omitempty"`
	Details          map[string]any `json:"details,omitempty"`
	EvidenceMediaIDs []ids.ID       `json:"evidence_media_ids,omitempty" v:"max=20"`
}

// ObservationView is an observation as recorded.
type ObservationView struct {
	ID               ids.ID          `json:"id"`
	PropertyID       ids.ID          `json:"property_id"`
	UnitID           *ids.ID         `json:"unit_id"`
	Kind             string          `json:"kind"`
	Category         string          `json:"category"`
	Summary          string          `json:"summary"`
	Details          json.RawMessage `json:"details"`
	EvidenceMediaIDs []ids.ID        `json:"evidence_media_ids"`
	ReportedVia      string          `json:"reported_via"`
	Status           string          `json:"status"`
	Version          int64           `json:"version"`
	CreatedAt        time.Time       `json:"created_at"`
	// Note: an observation is a report, not a title, boundary or lease finding.
	Note string `json:"note"`
}

// ObservationStatusInput moves an observation (owner).
type ObservationStatusInput struct {
	Status string `json:"status" v:"required,enum=ACKNOWLEDGED|CLOSED"`
}

const observationCols = `id,property_id,unit_id,kind,category,summary,details,evidence_media_ids,reported_via,status,version,created_at`

const observationNote = "A report by the reporter named; it does not establish title, boundary or lease terms."

func scanObservation(row pgx.Row) (ObservationView, error) {
	var v ObservationView
	err := row.Scan(&v.ID, &v.PropertyID, &v.UnitID, &v.Kind, &v.Category, &v.Summary, &v.Details, &v.EvidenceMediaIDs, &v.ReportedVia, &v.Status, &v.Version, &v.CreatedAt)
	if isNoRows(err) {
		return v, notFound("observation")
	}
	v.Note = observationNote
	return v, err
}

// RecordObservation records an observation on a property. A FIT_OUT_REQUEST
// is recorded APPROVED only through an owner-approved delegated command
// (approved); the lease itself is not changed.
func (s *Service) RecordObservation(ctx context.Context, subj authz.Subject, property ids.ID, in ObservationInput, approved bool) (ObservationView, error) {
	if err := schema.Validate(in); err != nil {
		return ObservationView{}, err
	}
	if !categoryRE.MatchString(in.Category) {
		return ObservationView{}, apperrors.InvalidRequest("category must be an upper-case code, e.g. ENCROACHMENT.")
	}
	if in.Kind == "FIT_OUT_REQUEST" && !approved {
		return ObservationView{}, apperrors.InvalidRequest("A fit-out request is recorded through the owner-approved COMMERCIAL_FIT_OUT command.")
	}
	action := authz.Read(authz.CapPropertyView)
	if in.Kind == "FIT_OUT_REQUEST" {
		action = authz.Do(authz.CapPropertyEdit)
	}
	var out ObservationView
	err := s.InTx(ctx, func(ctx context.Context) error {
		d, err := s.authorize(ctx, subj, action, property)
		if err != nil {
			return err
		}
		tx, now := mustTx(ctx), s.now()
		if in.UnitID != nil {
			var ok bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM property_units WHERE id=$1 AND property_id=$2)`, *in.UnitID, property).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return notFound("unit")
			}
		}
		via, who, assignment := approvalVia(subj, d)
		details, _ := json.Marshal(in.Details)
		if in.Details == nil {
			details = []byte("{}")
		}
		evidence := in.EvidenceMediaIDs
		if evidence == nil {
			evidence = []ids.ID{}
		}
		status := "OPEN"
		if in.Kind == "FIT_OUT_REQUEST" {
			status = "APPROVED"
		}
		id := ids.New()
		if _, err = tx.Exec(ctx, `INSERT INTO property_observations(id,property_id,unit_id,kind,category,summary,details,evidence_media_ids,reported_via,reporter_ref,assignment_id,status,created_at,updated_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$13)`, id, property, in.UnitID, in.Kind, in.Category, strings.TrimSpace(in.Summary), details, evidence, via, who, assignment, status, now); err != nil {
			return err
		}
		if out, err = scanObservation(tx.QueryRow(ctx, `SELECT `+observationCols+` FROM property_observations WHERE id=$1`, id)); err != nil {
			return err
		}
		return s.record(ctx, "property.observation_recorded", AggProperty, property, map[string]any{"observation_id": id, "kind": in.Kind, "category": in.Category, "via": via}, nil)
	})
	return out, err
}

// ListObservations lists a property's observations, newest first.
func (s *Service) ListObservations(ctx context.Context, subj authz.Subject, property ids.ID, kind string) ([]ObservationView, error) {
	if _, err := s.authorize(ctx, subj, authz.Read(authz.CapPropertyView), property); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+observationCols+` FROM property_observations WHERE property_id=$1 AND ($2='' OR kind=$2) ORDER BY created_at DESC,id DESC LIMIT 200`, property, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ObservationView{}
	for rows.Next() {
		v, err := scanObservation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SetObservationStatus acknowledges or closes an observation (owner).
func (s *Service) SetObservationStatus(ctx context.Context, subj authz.Subject, property, id ids.ID, expected int64, in ObservationStatusInput) (ObservationView, error) {
	if err := schema.Validate(in); err != nil {
		return ObservationView{}, err
	}
	var out ObservationView
	err := s.InTx(ctx, func(ctx context.Context) error {
		d, err := s.authorize(ctx, subj, authz.Do(authz.CapPropertyEdit), property)
		if err != nil {
			return err
		}
		if via, _, _ := approvalVia(subj, d); via == "MANAGER" {
			return apperrors.PermissionDenied("The owner acknowledges or closes observations.")
		}
		tx := mustTx(ctx)
		cur, err := scanObservation(tx.QueryRow(ctx, `SELECT `+observationCols+` FROM property_observations WHERE id=$1 AND property_id=$2 FOR UPDATE`, id, property))
		if err != nil {
			return err
		}
		if cur.Version != expected {
			return conflict("VERSION_CONFLICT", "The observation changed; reload.")
		}
		if cur.Status == "CLOSED" || cur.Status == "APPROVED" || cur.Status == in.Status {
			return apperrors.InvalidStateTransition(cur.Status, in.Status)
		}
		if _, err = tx.Exec(ctx, `UPDATE property_observations SET status=$2,version=version+1,updated_at=$3 WHERE id=$1`, id, in.Status, s.now()); err != nil {
			return err
		}
		out, err = scanObservation(tx.QueryRow(ctx, `SELECT `+observationCols+` FROM property_observations WHERE id=$1`, id))
		return err
	})
	return out, err
}

// dispatchFieldwork handles the PM-08 delegated actions (owner policy on the
// manager, per handler).
func (s *Service) dispatchFieldwork(ctx context.Context, subj authz.Subject, in DelegatedCommandInput, a db.ManagerAssignment) (any, bool, error) {
	p := in.Payload
	text := func(k string) string { v, _ := p[k].(string); return v }
	switch in.Action {
	case "MAINTENANCE_QUOTE_RECOMMEND":
		request, err := payloadID(p, "request_id")
		if err != nil {
			return nil, true, err
		}
		quote, err := payloadID(p, "quote_id")
		if err != nil {
			return nil, true, err
		}
		out, err := s.RecommendQuote(ctx, subj, request, quote, text("note"))
		return out, true, err
	case "MAINTENANCE_ASSIGN":
		// Assigning a provider is approving that provider's submitted quote,
		// under the same limits as MAINTENANCE_APPROVE.
		request, err := payloadID(p, "request_id")
		if err != nil {
			return nil, true, err
		}
		provider, err := payloadID(p, "provider_id")
		if err != nil {
			return nil, true, err
		}
		m, err := s.GetMaintenance(ctx, subj, request)
		if err != nil {
			return nil, true, err
		}
		var selected *ids.ID
		if _, ok := p["quote_id"]; ok {
			quote, e := payloadID(p, "quote_id")
			if e != nil {
				return nil, true, e
			}
			selected = &quote
		}
		var matched *ids.ID
		for _, q := range m.Quotes {
			if q.ProviderRef == nil || *q.ProviderRef != provider || q.Status != "SUBMITTED" || (selected != nil && *selected != q.ID) {
				continue
			}
			if matched != nil {
				return nil, true, conflict("QUOTE_SELECTION_REQUIRED", "Select the specific quote to assign.")
			}
			id := q.ID
			matched = &id
		}
		if matched == nil {
			return nil, true, conflict("NO_PROVIDER_QUOTE", "The selected quote is unavailable for this provider.")
		}
		v := ApprovalInput{Decision: "APPROVE", QuoteID: matched, PaymentCollection: text("payment_collection")}
		if v.PaymentCollection == "" {
			v.PaymentCollection = "PLATFORM"
		}
		if note := text("note"); note != "" {
			v.Note = &note
		}
		out, err := s.approveQuotedCommand(ctx, subj, request, v, a.ID, p)
		return out, true, err
	case "MAINTENANCE_CHANGE_ORDER":
		request, err := payloadID(p, "request_id")
		if err != nil {
			return nil, true, err
		}
		var v ChangeOrderInput
		if err = decodePayload(p, &v); err != nil {
			return nil, true, err
		}
		out, err := s.ProposeChangeOrder(ctx, subj, request, v)
		return out, true, err
	case "LAND_INSPECT", "LAND_ISSUE_REPORT", "COMMERCIAL_INSPECT", "COMMERCIAL_FIT_OUT":
		v := ObservationInput{EvidenceMediaIDs: nil}
		if err := decodePayload(p, &v); err != nil {
			return nil, true, err
		}
		switch in.Action {
		case "LAND_INSPECT":
			v.Kind, v.Category = "LAND_INSPECTION", "ROUTINE_CHECK"
			v.Summary = text("observations")
		case "LAND_ISSUE_REPORT":
			v.Kind, v.Category, v.Summary = "LAND_ISSUE", text("issue_type"), text("description")
		case "COMMERCIAL_INSPECT":
			v.Kind, v.Category = "COMMERCIAL_INSPECTION", "UNIT_INSPECTION"
			v.Summary = text("observations")
			if v.Summary == "" {
				v.Summary = "Commercial unit inspection"
			}
		case "COMMERCIAL_FIT_OUT":
			v.Kind, v.Category, v.Summary = "FIT_OUT_REQUEST", "FIT_OUT", text("scope")
		}
		if raw, ok := p["evidence_refs"].([]any); ok && len(v.EvidenceMediaIDs) == 0 {
			for _, x := range raw {
				id, err := ids.ParseV7(fmt.Sprint(x))
				if err != nil {
					return nil, true, apperrors.InvalidRequest("payload.evidence_refs must be Media ids.")
				}
				v.EvidenceMediaIDs = append(v.EvidenceMediaIDs, id)
			}
		}
		out, err := s.RecordObservation(ctx, subj, a.PropertyID, v, in.Action == "COMMERCIAL_FIT_OUT")
		return out, true, err
	case "INSURANCE_INCIDENT":
		// A claim under the owner's policy; the manager's evidence (verified
		// by property-manager-service with Media and shared) is checked again.
		var v InsuranceClaimInput
		if err := decodePayload(p, &v); err != nil {
			return nil, true, err
		}
		if v.IncidentDate == "" && len(text("occurred_at")) >= 10 {
			v.IncidentDate = text("occurred_at")[:10]
		}
		if raw, ok := p["evidence_refs"].([]any); ok && len(v.EvidenceMediaIDs) == 0 {
			for _, x := range raw {
				id, err := ids.ParseV7(fmt.Sprint(x))
				if err != nil {
					return nil, true, apperrors.InvalidRequest("payload.evidence_refs must be Media ids.")
				}
				v.EvidenceMediaIDs = append(v.EvidenceMediaIDs, id)
			}
		}
		ev, err := s.checkActorMedia(ctx, Evidence{checked: map[ids.ID]media.Media{}}, platform.DomainPropertyManager, subj.ActorID, v.EvidenceMediaIDs, []string{"IMAGE", "VIDEO", "DOCUMENT"})
		if err != nil {
			return nil, true, err
		}
		out, err := s.FileInsuranceClaim(ctx, subj, v, ev)
		return out, true, err
	case "ACCESS_KEY_TRANSFER":
		// The owner approved this exact transfer (consumed by the command);
		// custody itself is the manager's key register in PM.
		key, err := payloadID(p, "key_id")
		if err != nil {
			return nil, true, err
		}
		to := text("to")
		if to == "" {
			return nil, true, apperrors.InvalidRequest("payload.to (the receiving party reference) is required.")
		}
		if err = s.InTx(ctx, func(ctx context.Context) error {
			return s.record(ctx, "access.key_transfer_approved", AggProperty, a.PropertyID, map[string]any{"key_id": key, "to": to, "manager": subj.ActorID}, nil)
		}); err != nil {
			return nil, true, err
		}
		return map[string]any{"key_id": key, "to": to, "state": "APPROVED_BY_OWNER", "note": "Custody moves in the manager's key register; the owner's approval is recorded here."}, true, nil
	case "PROFESSIONAL_REQUEST":
		var v AppointmentInput
		if err := decodePayload(p, &v); err != nil {
			return nil, true, err
		}
		pid := a.PropertyID
		if v.SaleID == nil {
			v.PropertyID = &pid
		}
		out, err := s.CreateAppointment(ctx, subj, v)
		return out, true, err
	case "PROFESSIONAL_DATA_ROOM_GRANT", "PROFESSIONAL_DATA_ROOM_REVOKE":
		action := "GRANT_DATA_ROOM"
		if in.Action == "PROFESSIONAL_DATA_ROOM_REVOKE" {
			action = "REVOKE_DATA_ROOM"
		}
		id, err := payloadID(p, "appointment_id")
		if err != nil {
			return nil, true, err
		}
		ver, ok := p["version"].(float64)
		if !ok || ver < 1 {
			return nil, true, apperrors.InvalidRequest("payload.version (the appointment's current version) is required.")
		}
		var v AppointmentCommand
		if err = decodePayload(p, &v); err != nil {
			return nil, true, err
		}
		if action == "GRANT_DATA_ROOM" && (len(v.Categories) == 0 || v.ExpiresInDays < 1 || v.ExpiresInDays > 30) {
			return nil, true, apperrors.InvalidRequest("Choose document categories and a duration between 1 and 30 days.")
		}
		v.Action = action
		out, err := s.ActOnAppointment(ctx, subj, id, int64(ver), v)
		return out, true, err
	}
	return nil, false, nil
}

// Both delegated paths hold the request and assignment locks. Older clients
// omit price confirmation. If supplied, both fields must match the source.
func (s *Service) approveQuotedCommand(ctx context.Context, subj authz.Subject, request ids.ID, v ApprovalInput, assignment ids.ID, payload map[string]any) (MaintenanceView, error) {
	_, hasAmount := payload["amount_minor"]
	_, hasCurrency := payload["currency"]
	if v.Decision == "APPROVE" && v.QuoteID != nil && (hasAmount || hasCurrency) {
		var terms struct {
			Amount   *int64 `json:"amount_minor"`
			Currency string `json:"currency"`
		}
		if err := decodePayload(payload, &terms); err != nil {
			return MaintenanceView{}, err
		}
		q, err := s.q.GetMaintenanceQuote(ctx, mustTx(ctx), db.GetMaintenanceQuoteParams{ID: *v.QuoteID, RequestID: request})
		if isNoRows(err) {
			return MaintenanceView{}, notFound("maintenance_quote")
		}
		if err != nil {
			return MaintenanceView{}, err
		}
		if terms.Amount == nil || *terms.Amount != q.AmountMinor || terms.Currency != q.Currency {
			return MaintenanceView{}, conflict("QUOTE_TERMS_CHANGED", "Review the current quote amount and currency before approving.")
		}
	}
	return s.approveMaintenance(ctx, subj, request, v, &assignment)
}
