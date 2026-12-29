package usecases

// Owner work. The Individual Owner service publishes platform-sourced
// maintenance requests (maintenance.request.created/updated.v1). A request
// that is quoting with no assigned provider is open to every artisan, as the
// owner contract describes ("artisans discover the request through
// artisan-service"); once the owner approves a quote the request names the
// provider (provider_ref = this service's artisan account id) and the job,
// and only that artisan may record job events. Warranty claims arrive
// already routed to the original provider. Quotes and job records go to the
// owner through the transactional outbox (artisan.quote.submitted.v1,
// artisan.job.event_recorded.v1) with exactly the owner's provider input
// fields; the owner re-authorizes and re-validates every one.

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// OwnerConsumer is the durable consumer of owner maintenance events.
const OwnerConsumer = "artisan-service-owner-work"

// OwnerEvents are the consumed Individual Owner event types.
var OwnerEvents = []string{"maintenance.request.created.v1", "maintenance.request.updated.v1"}

// OwnerHandler exposes the owner work projection with the producer and type
// checks applied by the worker (worker and tests).
func OwnerHandler(rt *domainkit.Runtime) domainkit.Handler {
	return domainkit.UpstreamHandler(platform.IndividualOwnerService, OwnerEvents, (&svc{rt: rt}).onOwner)
}

var ownerRequestStatuses = []string{"OPEN", "TRIAGED", "QUOTING", "APPROVAL_PENDING", "APPROVED", "ASSIGNED", "IN_PROGRESS", "COMPLETION_REVIEW", "COMPLETED", "REWORK", "CANCELLED", "DISPUTED"}

// ownerMaintenance is the consumed owner MaintenanceEvent.
type ownerMaintenance struct {
	RequestID           ids.ID  `json:"request_id"`
	PropertyID          ids.ID  `json:"property_id"`
	UnitID              *ids.ID `json:"unit_id"`
	Category            string  `json:"category"`
	Priority            string  `json:"priority"`
	Title               string  `json:"title"`
	Description         string  `json:"description"`
	Status              string  `json:"status"`
	Sourcing            *string `json:"sourcing"`
	City                string  `json:"city"`
	StateRegion         string  `json:"state_region"`
	CountryCode         string  `json:"country_code"`
	JobID               *ids.ID `json:"job_id"`
	SelectedQuoteID     *ids.ID `json:"selected_quote_id"`
	ProviderRef         *ids.ID `json:"provider_ref"`
	WarrantyOfRequestID *ids.ID `json:"warranty_of_request_id"`
	RequestVersion      int64   `json:"request_version"`
}

// onOwner projects an owner maintenance request; versions at or below the
// projected one are stale (duplicate or out of order) and change nothing.
func (s *svc) onOwner(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
	if e.AggregateType != "maintenance_request" {
		return events.Permanent(errors.New("unexpected aggregate type " + e.AggregateType))
	}
	var m ownerMaintenance
	if err := e.DecodePayload(&m); err != nil {
		return events.Permanent(err)
	}
	if m.RequestID.IsZero() || m.PropertyID.IsZero() || m.RequestVersion <= 0 || !slices.Contains(ownerRequestStatuses, m.Status) || m.Title == "" || m.Category == "" {
		return events.Permanent(errors.New("invalid owner maintenance payload"))
	}
	var id ids.ID
	var version int64
	err := tx.QueryRow(ctx, `SELECT id,owner_version FROM owner_work_requests WHERE owner_request_id=$1 FOR UPDATE`, m.RequestID).Scan(&id, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		_, err = tx.Exec(ctx, `INSERT INTO owner_work_requests(id,owner_request_id,property_id,unit_id,category,priority,title,description,status,sourcing,city,state_region,country_code,job_id,selected_quote_id,provider_ref,warranty_of_request_id,owner_version)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)`,
			ids.New(), m.RequestID, m.PropertyID, m.UnitID, m.Category, m.Priority, m.Title, m.Description, m.Status, m.Sourcing, m.City, m.StateRegion, m.CountryCode,
			m.JobID, m.SelectedQuoteID, m.ProviderRef, m.WarrantyOfRequestID, m.RequestVersion)
		return err
	}
	if err != nil || m.RequestVersion <= version {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE owner_work_requests SET unit_id=$2,category=$3,priority=$4,title=$5,description=$6,status=$7,sourcing=$8,city=$9,state_region=$10,country_code=$11,
		job_id=$12,selected_quote_id=$13,provider_ref=$14,warranty_of_request_id=$15,owner_version=$16,updated_at=now() WHERE id=$1`,
		id, m.UnitID, m.Category, m.Priority, m.Title, m.Description, m.Status, m.Sourcing, m.City, m.StateRegion, m.CountryCode, m.JobID, m.SelectedQuoteID, m.ProviderRef,
		m.WarrantyOfRequestID, m.RequestVersion)
	return err
}

// OwnerQuote is the artisan's quote on an owner request.
type OwnerQuote struct {
	ID                  ids.ID     `json:"id"`
	ProviderDisplayName string     `json:"provider_display_name"`
	Scope               string     `json:"scope"`
	AmountMinor         int64      `json:"amount_minor"`
	Currency            string     `json:"currency"`
	EarliestStartAt     *time.Time `json:"earliest_start_at"`
	ValidUntil          *time.Time `json:"valid_until"`
	WarrantyDays        int        `json:"warranty_days"`
	EvidenceMediaIDs    []ids.ID   `json:"evidence_media_ids"`
	Selected            bool       `json:"selected"`
	CreatedAt           time.Time  `json:"created_at"`
}

// OwnerJobEvent is a job record the artisan sent to the owner.
type OwnerJobEvent struct {
	ID               ids.ID     `json:"id"`
	EventID          string     `json:"event_id"`
	EventType        string     `json:"event_type"`
	Note             *string    `json:"note"`
	EvidenceMediaIDs []ids.ID   `json:"evidence_media_ids"`
	AmountMinor      *int64     `json:"amount_minor"`
	OccurredAt       *time.Time `json:"occurred_at"`
	CreatedAt        time.Time  `json:"created_at"`
}

// OwnerWorkRequest is an artisan's view of an owner maintenance request. The
// job and provider are shown only to the assigned artisan.
type OwnerWorkRequest struct {
	ID                ids.ID      `json:"id"`
	OwnerRequestID    ids.ID      `json:"owner_request_id"`
	PropertyID        ids.ID      `json:"property_id"`
	UnitID            *ids.ID     `json:"unit_id"`
	Category          string      `json:"category"`
	Priority          string      `json:"priority"`
	Title             string      `json:"title"`
	Description       string      `json:"description"`
	Status            string      `json:"status"`
	City              string      `json:"city"`
	StateRegion       string      `json:"state_region"`
	CountryCode       string      `json:"country_code"`
	WarrantyOfRequest *ids.ID     `json:"warranty_of_request_id"`
	AssignedToMe      bool        `json:"assigned_to_me"`
	AssignedElsewhere bool        `json:"assigned_elsewhere"`
	JobID             *ids.ID     `json:"job_id"`
	AcceptingQuotes   bool        `json:"accepting_quotes"`
	MyQuote           *OwnerQuote `json:"my_quote"`
	OwnerVersion      int64       `json:"owner_version"`
	CreatedAt         time.Time   `json:"created_at"`

	sourcing        *string
	providerRef     *ids.ID
	selectedQuoteID *ids.ID
}

const ownerWorkColumns = `id,owner_request_id,property_id,unit_id,category,priority,title,description,status,sourcing,city,state_region,country_code,job_id,selected_quote_id,provider_ref,warranty_of_request_id,owner_version,created_at`

// visibleTo is the artisan visibility predicate ($2 = artisan account).
// Open requests are only shown to someone who may take them.
const visibleTo = `(provider_ref=$2 OR (` + mayTakeWork + ` AND provider_ref IS NULL AND sourcing='PLATFORM' AND status IN ('QUOTING','APPROVAL_PENDING')) OR EXISTS (SELECT 1 FROM owner_work_quotes q WHERE q.work_request_id=owner_work_requests.id AND q.artisan_account_id=$2))`

type querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (s *svc) scanOwnerWork(ctx context.Context, q querier, row pgx.Row, artisan ids.ID) (OwnerWorkRequest, error) {
	var w OwnerWorkRequest
	var job *ids.ID
	err := row.Scan(&w.ID, &w.OwnerRequestID, &w.PropertyID, &w.UnitID, &w.Category, &w.Priority, &w.Title, &w.Description, &w.Status, &w.sourcing, &w.City, &w.StateRegion,
		&w.CountryCode, &job, &w.selectedQuoteID, &w.providerRef, &w.WarrantyOfRequest, &w.OwnerVersion, &w.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return w, apperrors.NotFound("OWNER_WORK_REQUEST_NOT_FOUND", "Owner work request not found.")
	}
	if err != nil {
		return w, err
	}
	w.AssignedToMe = w.providerRef != nil && *w.providerRef == artisan
	w.AssignedElsewhere = w.providerRef != nil && !w.AssignedToMe
	if w.AssignedToMe {
		w.JobID = job
	}
	if w.MyQuote, err = s.myQuote(ctx, q, w.ID, artisan); err != nil {
		return w, err
	}
	if w.MyQuote != nil && w.selectedQuoteID != nil && w.AssignedToMe {
		w.MyQuote.Selected = true
	}
	w.AcceptingQuotes = w.MyQuote == nil && deref(w.sourcing) == "PLATFORM" && (w.providerRef == nil || w.AssignedToMe) && (w.Status == "QUOTING" || w.Status == "APPROVAL_PENDING")
	return w, nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (s *svc) myQuote(ctx context.Context, q querier, request, artisan ids.ID) (*OwnerQuote, error) {
	var o OwnerQuote
	err := q.QueryRow(ctx, `SELECT id,provider_display_name,scope,amount_minor,currency,earliest_start_at,valid_until,warranty_days,evidence_media_ids,created_at FROM owner_work_quotes WHERE work_request_id=$1 AND artisan_account_id=$2`, request, artisan).
		Scan(&o.ID, &o.ProviderDisplayName, &o.Scope, &o.AmountMinor, &o.Currency, &o.EarliestStartAt, &o.ValidUntil, &o.WarrantyDays, &o.EvidenceMediaIDs, &o.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &o, err
}

func (s *svc) visibleOwnerWork(ctx context.Context, q querier, id ids.ID, lock bool) (OwnerWorkRequest, error) {
	artisan := domainkit.ActorID(ctx)
	query := `SELECT ` + ownerWorkColumns + ` FROM owner_work_requests WHERE id=$1 AND ` + visibleTo
	if lock {
		query += ` FOR UPDATE`
	}
	return s.scanOwnerWork(ctx, q, q.QueryRow(ctx, query, id, artisan), artisan)
}

func (s *svc) listOwnerWork(w http.ResponseWriter, r *http.Request) {
	artisan := domainkit.ActorID(r.Context())
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT id FROM owner_work_requests WHERE ($1='' OR status=$1) AND `+visibleTo+` ORDER BY created_at DESC LIMIT 200`, r.URL.Query().Get("status"), artisan)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	out := []OwnerWorkRequest{}
	for _, id := range list {
		v, err := s.visibleOwnerWork(r.Context(), s.rt.Pool, id, false)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, v)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

func (s *svc) getOwnerWork(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	var wr OwnerWorkRequest
	if err == nil {
		wr, err = s.visibleOwnerWork(r.Context(), s.rt.Pool, id, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	events := []OwnerJobEvent{}
	if wr.AssignedToMe {
		rows, err := s.rt.Pool.Query(r.Context(), `SELECT id,event_type,note,evidence_media_ids,amount_minor,occurred_at,created_at FROM owner_job_events WHERE work_request_id=$1 AND artisan_account_id=$2 ORDER BY created_at,id`, wr.ID, domainkit.ActorID(r.Context()))
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var e OwnerJobEvent
			if err = rows.Scan(&e.ID, &e.EventType, &e.Note, &e.EvidenceMediaIDs, &e.AmountMinor, &e.OccurredAt, &e.CreatedAt); err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			e.EventID = e.ID.String()
			events = append(events, e)
		}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"work_request": wr, "job_events": events})
}

func (s *svc) getOwnerWorkPayment(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	work, err := s.visibleOwnerWork(ctx, s.rt.Pool, id, false)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if !work.AssignedToMe || work.JobID == nil {
		domainkit.Fail(w, r, apperrors.NotFound("OWNER_WORK_PAYMENT_NOT_FOUND", "No payment record was found for this assignment."))
		return
	}
	var view domainkit.OwnerMaintenancePayment
	if err := s.rt.CallOwner(ctx, domainkit.ActorID(ctx), http.MethodGet,
		"/maintenance-jobs/"+work.JobID.String()+"/provider-payment", "", nil, &view); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if view.JobID != *work.JobID || view.RequestID != work.OwnerRequestID {
		domainkit.Fail(w, r, apperrors.Unavailable("The Owner response did not match this work assignment."))
		return
	}
	domainkit.Data(w, http.StatusOK, view)
}

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

type ownerQuoteInput struct {
	ProviderDisplayName string     `json:"provider_display_name"`
	Scope               string     `json:"scope"`
	AmountMinor         int64      `json:"amount_minor"`
	Currency            string     `json:"currency"`
	EarliestStartAt     *time.Time `json:"earliest_start_at"`
	ValidUntil          *time.Time `json:"valid_until"`
	WarrantyDays        int        `json:"warranty_days"`
	EvidenceMediaIDs    []ids.ID   `json:"evidence_media_ids"`
}

// submitOwnerQuote quotes on an open owner request (one quote per artisan).
func (s *svc) submitOwnerQuote(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in ownerQuoteInput
	s.rt.Command(w, r, "owner_work.quote", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		acc, _ := domainkit.AccountFrom(ctx)
		in.Scope, in.ProviderDisplayName = strings.TrimSpace(in.Scope), strings.TrimSpace(in.ProviderDisplayName)
		if in.ProviderDisplayName == "" {
			in.ProviderDisplayName = acc.DisplayName
		}
		now := s.rt.Now()
		switch {
		case in.Scope == "" || len(in.Scope) > 4000 || len(in.ProviderDisplayName) > 120 || in.AmountMinor <= 0 || !currencyCode.MatchString(in.Currency):
			return domainkit.Change{}, apperrors.InvalidRequest("A scope (at most 4000 characters), a positive amount_minor and an ISO currency are required.")
		case in.WarrantyDays < 0 || in.WarrantyDays > 3650 || len(in.EvidenceMediaIDs) > 10:
			return domainkit.Change{}, apperrors.InvalidRequest("warranty_days must be within 0..3650 and at most 10 evidence files are allowed.")
		case in.ValidUntil != nil && !in.ValidUntil.After(now):
			return domainkit.Change{}, apperrors.InvalidRequest("valid_until must be in the future.")
		}
		for _, m := range in.EvidenceMediaIDs {
			if m.ValidateV7() != nil {
				return domainkit.Change{}, apperrors.InvalidRequest("Evidence must be Media references.")
			}
		}
		wr, err := s.visibleOwnerWork(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = takesWork(ctx, tx); err != nil {
			return domainkit.Change{}, err
		}
		switch {
		case wr.MyQuote != nil:
			return domainkit.Change{}, apperrors.Conflict("QUOTE_ALREADY_SUBMITTED", "You already quoted on this request.")
		case wr.AssignedElsewhere:
			return domainkit.Change{}, apperrors.Conflict("ASSIGNED_TO_ANOTHER_PROVIDER", "The owner assigned this request to another provider.")
		case wr.Status == "CANCELLED":
			return domainkit.Change{}, apperrors.Conflict("REQUEST_CANCELLED", "The owner cancelled this request.")
		case !wr.AcceptingQuotes:
			return domainkit.Change{}, apperrors.Conflict("QUOTES_NOT_OPEN", "The request is not accepting quotes.")
		}
		if in.EvidenceMediaIDs == nil {
			in.EvidenceMediaIDs = []ids.ID{}
		}
		qid := ids.New()
		q := OwnerQuote{ID: qid, ProviderDisplayName: in.ProviderDisplayName, Scope: in.Scope, AmountMinor: in.AmountMinor, Currency: in.Currency, EarliestStartAt: in.EarliestStartAt,
			ValidUntil: in.ValidUntil, WarrantyDays: in.WarrantyDays, EvidenceMediaIDs: in.EvidenceMediaIDs}
		if err = tx.QueryRow(ctx, `INSERT INTO owner_work_quotes(id,work_request_id,artisan_account_id,provider_display_name,scope,amount_minor,currency,earliest_start_at,valid_until,warranty_days,evidence_media_ids)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING created_at`, qid, wr.ID, acc.ID, q.ProviderDisplayName, q.Scope, q.AmountMinor, q.Currency, q.EarliestStartAt, q.ValidUntil,
			q.WarrantyDays, q.EvidenceMediaIDs).Scan(&q.CreatedAt); err != nil {
			return domainkit.Change{}, err
		}
		// Exactly the owner's ProviderQuoteInput (external_quote_ref = this quote).
		payload := map[string]any{"request_id": wr.OwnerRequestID, "provider_ref": acc.ID, "external_quote_ref": qid.String(), "provider_display_name": q.ProviderDisplayName,
			"scope": q.Scope, "amount_minor": q.AmountMinor, "currency": q.Currency}
		if q.EarliestStartAt != nil {
			payload["earliest_start_at"] = q.EarliestStartAt.UTC()
		}
		if q.ValidUntil != nil {
			payload["valid_until"] = q.ValidUntil.UTC()
		}
		if q.WarrantyDays > 0 {
			payload["warranty_days"] = q.WarrantyDays
		}
		if len(q.EvidenceMediaIDs) > 0 {
			payload["evidence_media_ids"] = q.EvidenceMediaIDs
		}
		ev, err := s.rt.Event(ctx, "artisan.quote.submitted.v1", "owner_work_request", wr.ID, payload)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: q, Events: []events.Envelope{ev},
			Audit: &audit.Event{Action: "owner_work.quote_submitted", TargetType: "owner_work_request", TargetID: wr.ID, Metadata: map[string]any{"quote_id": qid, "amount_minor": q.AmountMinor, "owner_request_id": wr.OwnerRequestID}}}, nil
	})
}

var jobEventTypes = []string{"ATTENDED", "PROGRESS", "COMPLETION_SUBMITTED", "INVOICE", "PAYMENT_ACKNOWLEDGED", "WITHDRAWN"}

type ownerJobEventInput struct {
	EventType        string     `json:"event_type"`
	Note             *string    `json:"note"`
	EvidenceMediaIDs []ids.ID   `json:"evidence_media_ids"`
	AmountMinor      *int64     `json:"amount_minor"`
	OccurredAt       *time.Time `json:"occurred_at"`
	ExternalJobRef   *string    `json:"external_job_ref"`
}

// recordOwnerJobEvent records a job event on a job the owner assigned to
// this artisan (event_id = the local record id, unique per record).
func (s *svc) recordOwnerJobEvent(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in ownerJobEventInput
	s.rt.Command(w, r, "owner_work.job_event", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		switch {
		case !slices.Contains(jobEventTypes, in.EventType):
			return domainkit.Change{}, apperrors.InvalidRequest("event_type must be one of " + strings.Join(jobEventTypes, ", ") + ".")
		case in.Note != nil && len(*in.Note) > 2000, len(in.EvidenceMediaIDs) > 20, in.ExternalJobRef != nil && len(*in.ExternalJobRef) > 128:
			return domainkit.Change{}, apperrors.InvalidRequest("note (2000), evidence (20 files) or external_job_ref (128) is too long.")
		case in.AmountMinor != nil && *in.AmountMinor <= 0:
			return domainkit.Change{}, apperrors.InvalidRequest("amount_minor must be positive.")
		case in.EventType == "INVOICE" && in.AmountMinor == nil:
			return domainkit.Change{}, apperrors.InvalidRequest("amount_minor is required for an invoice.")
		case in.EventType == "COMPLETION_SUBMITTED" && len(in.EvidenceMediaIDs) == 0:
			return domainkit.Change{}, apperrors.New(http.StatusPreconditionFailed, "EVIDENCE_REQUIRED", "Completion needs photo evidence.")
		case in.OccurredAt != nil && in.OccurredAt.After(s.rt.Now().Add(5*time.Minute)):
			return domainkit.Change{}, apperrors.InvalidRequest("occurred_at cannot be in the future.")
		}
		for _, m := range in.EvidenceMediaIDs {
			if m.ValidateV7() != nil {
				return domainkit.Change{}, apperrors.InvalidRequest("Evidence must be Media references.")
			}
		}
		wr, err := s.visibleOwnerWork(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		switch {
		case !wr.AssignedToMe || wr.JobID == nil:
			return domainkit.Change{}, apperrors.PermissionDenied("The owner has not assigned this job to you.")
		case wr.Status == "CANCELLED":
			return domainkit.Change{}, apperrors.Conflict("JOB_CANCELLED", "The owner cancelled this request.")
		case in.EventType == "WITHDRAWN" && (wr.Status == "COMPLETION_REVIEW" || wr.Status == "COMPLETED"):
			return domainkit.Change{}, apperrors.Conflict("JOB_COMPLETED", "Completed work cannot be withdrawn.")
		}
		if in.EvidenceMediaIDs == nil {
			in.EvidenceMediaIDs = []ids.ID{}
		}
		// The owner checks each photo at Media: only the artisan's own scanned
		// files are cited, and each is shared with individual-owner-service
		// (a service grant; the file stays private to everyone else).
		if err = s.rt.VerifyEvidence(ctx, domainkit.ActorID(ctx), in.EvidenceMediaIDs); err != nil {
			return domainkit.Change{}, err
		}
		for _, m := range in.EvidenceMediaIDs {
			if err = s.rt.ShareMediaWith(ctx, m, platform.IndividualOwnerService); err != nil {
				return domainkit.Change{}, err
			}
		}
		actor, eid := domainkit.ActorID(ctx), ids.New()
		e := OwnerJobEvent{ID: eid, EventID: eid.String(), EventType: in.EventType, Note: in.Note, EvidenceMediaIDs: in.EvidenceMediaIDs, AmountMinor: in.AmountMinor, OccurredAt: in.OccurredAt}
		if err = tx.QueryRow(ctx, `INSERT INTO owner_job_events(id,work_request_id,job_id,artisan_account_id,event_type,note,evidence_media_ids,amount_minor,occurred_at,external_job_ref)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING created_at`, eid, wr.ID, *wr.JobID, actor, in.EventType, in.Note, in.EvidenceMediaIDs, in.AmountMinor, in.OccurredAt, in.ExternalJobRef).Scan(&e.CreatedAt); err != nil {
			return domainkit.Change{}, err
		}
		// Exactly the owner's JobEventInput.
		payload := map[string]any{"job_id": *wr.JobID, "provider_ref": actor, "event_id": e.EventID, "event_type": in.EventType}
		if in.Note != nil {
			payload["note"] = *in.Note
		}
		if len(in.EvidenceMediaIDs) > 0 {
			payload["evidence_media_ids"] = in.EvidenceMediaIDs
		}
		if in.AmountMinor != nil {
			payload["amount_minor"] = *in.AmountMinor
		}
		if in.OccurredAt != nil {
			payload["occurred_at"] = in.OccurredAt.UTC()
		}
		if in.ExternalJobRef != nil {
			payload["external_job_ref"] = *in.ExternalJobRef
		}
		ev, err := s.rt.Event(ctx, "artisan.job.event_recorded.v1", "owner_work_request", wr.ID, payload)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: e, Events: []events.Envelope{ev},
			Audit: &audit.Event{Action: "owner_work.job_event_recorded", TargetType: "owner_work_request", TargetID: wr.ID, Metadata: map[string]any{"event_id": e.EventID, "event_type": in.EventType, "job_id": *wr.JobID}}}, nil
	})
}
