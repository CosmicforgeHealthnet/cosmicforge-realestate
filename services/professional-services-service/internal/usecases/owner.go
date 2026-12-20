package usecases

// Owner engagements. The Individual Owner service publishes its
// professional appointments as owner.professional_appointment.updated.v1
// naming the professional by professional_ref (this service's professional
// profile id, or the account id). This file keeps the professional's
// projection and lets the professional quote, decline, start or submit the
// signed report. Updates go to the owner through the transactional outbox
// as professional.engagement.updated.v1 carrying exactly the owner's
// ProviderAppointmentUpdate fields plus appointment_id and the same
// professional_ref; the owner re-authorizes and re-validates every one. A
// licence reference is only ever this service's Verification Service
// credential, never a value typed by the professional.

import (
	"context"
	"encoding/json"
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

// OwnerConsumer is the durable consumer of owner appointment events.
const OwnerConsumer = "professional-services-service-owner-engagements"

// OwnerEvents are the consumed Individual Owner event types.
var OwnerEvents = []string{"owner.professional_appointment.updated.v1"}

// OwnerHandler exposes the owner engagement projection with the producer
// and type checks applied by the worker (worker and tests).
func OwnerHandler(rt *domainkit.Runtime) domainkit.Handler {
	return domainkit.UpstreamHandler(platform.IndividualOwnerService, OwnerEvents, (&svc{rt: rt}).onOwner)
}

var ownerAppointmentStatuses = []string{"REQUESTED", "QUOTING", "APPOINTED", "IN_PROGRESS", "REPORT_SUBMITTED", "ACCEPTED", "DISPUTED", "CANCELLED"}

var dateOnly = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// ownerAppointment is the consumed owner AppointmentEvent.
type ownerAppointment struct {
	AppointmentID      ids.ID  `json:"appointment_id"`
	ProfessionalRef    ids.ID  `json:"professional_ref"`
	PropertyID         *ids.ID `json:"property_id"`
	SaleID             *ids.ID `json:"sale_id"`
	Purpose            string  `json:"purpose"`
	Scope              string  `json:"scope"`
	Status             string  `json:"status"`
	DataRoomGrantID    *ids.ID `json:"data_room_grant_id"`
	DueBy              *string `json:"due_by"`
	AppointmentVersion int64   `json:"appointment_version"`
}

// professionalFor resolves a professional_ref (profile id or account id) to
// an account of this service.
func professionalFor(ctx context.Context, tx pgx.Tx, ref ids.ID) (ids.ID, string, []string, error) {
	var account ids.ID
	var status string
	var roles []string
	err := tx.QueryRow(ctx, `SELECT a.id,a.status,a.roles FROM domain_accounts a LEFT JOIN professional_profiles p ON p.account_id=a.id WHERE a.id=$1 OR p.id=$1 LIMIT 1`, ref).Scan(&account, &status, &roles)
	return account, status, roles, err
}

// onOwner projects an owner appointment; versions at or below the projected
// one are stale (duplicate or out of order) and change nothing.
func (s *svc) onOwner(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
	if e.AggregateType != "professional_appointment" {
		return events.Permanent(errors.New("unexpected aggregate type " + e.AggregateType))
	}
	var a ownerAppointment
	if err := e.DecodePayload(&a); err != nil {
		return events.Permanent(err)
	}
	if a.AppointmentID.IsZero() || a.ProfessionalRef.IsZero() || a.AppointmentVersion <= 0 || !slices.Contains(ownerAppointmentStatuses, a.Status) || a.Purpose == "" ||
		(a.PropertyID == nil) == (a.SaleID == nil) || a.DueBy != nil && !dateOnly.MatchString(*a.DueBy) {
		return events.Permanent(errors.New("invalid owner appointment payload"))
	}
	var id, ref ids.ID
	var version int64
	err := tx.QueryRow(ctx, `SELECT id,professional_ref,owner_version FROM owner_engagements WHERE owner_appointment_id=$1 FOR UPDATE`, a.AppointmentID).Scan(&id, &ref, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		account, status, roles, err := professionalFor(ctx, tx, a.ProfessionalRef)
		if errors.Is(err, pgx.ErrNoRows) {
			return events.Permanent(errors.New("owner appointment names an unknown professional"))
		}
		if err != nil {
			return err
		}
		if status != "ACTIVE" || !slices.Contains(roles, Role) {
			return events.Permanent(errors.New("owner appointment names an inactive or non-professional account"))
		}
		_, err = tx.Exec(ctx, `INSERT INTO owner_engagements(id,owner_appointment_id,professional_account_id,professional_ref,property_id,sale_id,purpose,scope,status,data_room_grant_id,due_by,owner_version)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::text::date,$12)`,
			ids.New(), a.AppointmentID, account, a.ProfessionalRef, a.PropertyID, a.SaleID, a.Purpose, a.Scope, a.Status, a.DataRoomGrantID, a.DueBy, a.AppointmentVersion)
		return err
	}
	if err != nil {
		return err
	}
	if ref != a.ProfessionalRef {
		return events.Permanent(errors.New("owner appointment changed its professional"))
	}
	if a.AppointmentVersion <= version {
		return nil
	}
	_, err = tx.Exec(ctx, `UPDATE owner_engagements SET property_id=$2,sale_id=$3,purpose=$4,scope=$5,status=$6,data_room_grant_id=$7,due_by=$8::text::date,owner_version=$9,updated_at=now() WHERE id=$1`,
		id, a.PropertyID, a.SaleID, a.Purpose, a.Scope, a.Status, a.DataRoomGrantID, a.DueBy, a.AppointmentVersion)
	return err
}

// OwnerEngagement is the professional's view of an owner appointment.
type OwnerEngagement struct {
	ID                 ids.ID    `json:"id"`
	OwnerAppointmentID ids.ID    `json:"owner_appointment_id"`
	ProfessionalRef    ids.ID    `json:"professional_ref"`
	PropertyID         *ids.ID   `json:"property_id"`
	SaleID             *ids.ID   `json:"sale_id"`
	Purpose            string    `json:"purpose"`
	Scope              string    `json:"scope"`
	Status             string    `json:"status"`
	DataRoomGrantID    *ids.ID   `json:"data_room_grant_id"`
	DueBy              *string   `json:"due_by"`
	AllowedUpdates     []string  `json:"allowed_updates"`
	OwnerVersion       int64     `json:"owner_version"`
	CreatedAt          time.Time `json:"created_at"`
}

const ownerEngagementColumns = `id,owner_appointment_id,professional_ref,property_id,sale_id,purpose,scope,status,data_room_grant_id,due_by::text,owner_version,created_at`

// allowedUpdates mirrors the owner's provider-update state rules.
func allowedUpdates(status string) []string {
	out := []string{}
	if status == "REQUESTED" || status == "QUOTING" {
		out = append(out, "QUOTE")
	}
	if status == "REQUESTED" || status == "QUOTING" || status == "APPOINTED" {
		out = append(out, "DECLINE")
	}
	if status == "APPOINTED" {
		out = append(out, "START")
	}
	if status == "IN_PROGRESS" {
		out = append(out, "REPORT")
	}
	return out
}

func scanOwnerEngagement(row pgx.Row) (OwnerEngagement, error) {
	var g OwnerEngagement
	err := row.Scan(&g.ID, &g.OwnerAppointmentID, &g.ProfessionalRef, &g.PropertyID, &g.SaleID, &g.Purpose, &g.Scope, &g.Status, &g.DataRoomGrantID, &g.DueBy, &g.OwnerVersion, &g.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return g, apperrors.NotFound("OWNER_ENGAGEMENT_NOT_FOUND", "Owner engagement not found.")
	}
	g.AllowedUpdates = allowedUpdates(g.Status)
	return g, err
}

func (s *svc) ownedEngagement(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id ids.ID, lock bool) (OwnerEngagement, error) {
	query := `SELECT ` + ownerEngagementColumns + ` FROM owner_engagements WHERE id=$1 AND professional_account_id=$2`
	if lock {
		query += ` FOR UPDATE`
	}
	return scanOwnerEngagement(q.QueryRow(ctx, query, id, domainkit.ActorID(ctx)))
}

func (s *svc) listOwnerEngagements(w http.ResponseWriter, r *http.Request) {
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT `+ownerEngagementColumns+` FROM owner_engagements WHERE professional_account_id=$1 ORDER BY created_at DESC LIMIT 200`, domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []OwnerEngagement{}
	for rows.Next() {
		g, err := scanOwnerEngagement(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, g)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

// OwnerEngagementUpdate is an update the professional sent to the owner.
type OwnerEngagementUpdate struct {
	ID        ids.ID          `json:"id"`
	Type      string          `json:"type"`
	Body      json.RawMessage `json:"body"`
	CreatedAt time.Time       `json:"created_at"`
}

func (s *svc) getOwnerEngagement(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	var g OwnerEngagement
	if err == nil {
		g, err = s.ownedEngagement(r.Context(), s.rt.Pool, id, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT id,update_type,body,created_at FROM owner_engagement_updates WHERE engagement_id=$1 ORDER BY created_at,id`, g.ID)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	ups := []OwnerEngagementUpdate{}
	for rows.Next() {
		var u OwnerEngagementUpdate
		if err = rows.Scan(&u.ID, &u.Type, &u.Body, &u.CreatedAt); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		ups = append(ups, u)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"engagement": g, "updates": ups})
}

var findingCategory = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,39}$`)

type ownerFinding struct {
	Ref      string  `json:"ref"`
	Category string  `json:"category"`
	Severity string  `json:"severity"`
	Summary  string  `json:"summary"`
	MediaID  *ids.ID `json:"media_id,omitempty"`
}

type ownerUpdateInput struct {
	Type             string         `json:"type"`
	QuoteAmountMinor int64          `json:"quote_amount_minor"`
	QuoteValidUntil  *time.Time     `json:"quote_valid_until"`
	ConflictDeclared bool           `json:"conflict_declared"`
	ConflictNote     *string        `json:"conflict_note"`
	ReportMediaID    *ids.ID        `json:"report_media_id"`
	ReportSigned     bool           `json:"report_signed"`
	Findings         []ownerFinding `json:"findings"`
}

func (in ownerUpdateInput) validate(now time.Time) error {
	switch {
	case !slices.Contains([]string{"QUOTE", "DECLINE", "START", "REPORT"}, in.Type):
		return apperrors.InvalidRequest("type must be QUOTE, DECLINE, START or REPORT.")
	case in.QuoteAmountMinor < 0, in.ConflictNote != nil && len(*in.ConflictNote) > 1000, len(in.Findings) > 100:
		return apperrors.InvalidRequest("quote_amount_minor must be positive; conflict_note at most 1000 characters; at most 100 findings.")
	case in.Type == "QUOTE" && in.QuoteAmountMinor == 0:
		return apperrors.InvalidRequest("quote_amount_minor is required.")
	case in.Type == "QUOTE" && in.QuoteValidUntil != nil && !in.QuoteValidUntil.After(now):
		return apperrors.InvalidRequest("quote_valid_until must be in the future.")
	case in.Type == "REPORT" && (in.ReportMediaID == nil || in.ReportMediaID.ValidateV7() != nil || !in.ReportSigned):
		return apperrors.New(http.StatusPreconditionFailed, "SIGNED_REPORT_REQUIRED", "Submit the signed report document.")
	case in.Type != "REPORT" && (in.ReportMediaID != nil || len(in.Findings) > 0):
		return apperrors.InvalidRequest("A report document and findings belong to a REPORT update.")
	case in.Type != "QUOTE" && (in.QuoteAmountMinor != 0 || in.QuoteValidUntil != nil || in.ConflictDeclared || in.ConflictNote != nil):
		return apperrors.InvalidRequest("Quote fields belong to a QUOTE update.")
	}
	for _, f := range in.Findings {
		if f.Ref == "" || len(f.Ref) > 128 || !findingCategory.MatchString(f.Category) || !slices.Contains([]string{"INFO", "LOW", "MEDIUM", "HIGH", "BLOCKING"}, f.Severity) ||
			strings.TrimSpace(f.Summary) == "" || len(f.Summary) > 2000 || f.MediaID != nil && f.MediaID.ValidateV7() != nil {
			return apperrors.InvalidRequest("Each finding needs a ref, a category, a severity (INFO..BLOCKING) and a summary.")
		}
	}
	return nil
}

// sendOwnerUpdate sends the professional's update to the owner.
func (s *svc) sendOwnerUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in ownerUpdateInput
	var licence string
	pre := func(ctx context.Context) error {
		if err := in.validate(s.rt.Now()); err != nil {
			return err
		}
		if in.Type != "QUOTE" && in.Type != "REPORT" {
			return nil
		}
		ref, err := s.verified(ctx, domainkit.ActorID(ctx))
		var ae *apperrors.Error
		switch {
		case err == nil:
			licence = ref
		case in.Type == "REPORT":
			return err // a signed report needs a current credential
		case errors.As(err, &ae):
			// A quote without a confirmed licence is allowed; the owner then
			// cannot appoint until one is confirmed.
		default:
			return err
		}
		if in.Type == "REPORT" {
			// Bound uploads are checked before opening the command transaction.
			// The transaction rechecks ownership and state under the row lock.
			g, err := s.ownedEngagement(ctx, s.rt.Pool, id, false)
			if err != nil {
				return err
			}
			if !slices.Contains(g.AllowedUpdates, in.Type) {
				if g.Status == "CANCELLED" {
					return apperrors.Conflict("ENGAGEMENT_CANCELLED", "The owner appointment was cancelled.")
				}
				return apperrors.Conflict("INVALID_TRANSITION", "REPORT is not allowed while the owner appointment is "+g.Status+".")
			}
			_, err = s.reportFiles(ctx, domainkit.ActorID(ctx), in)
			return err
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "owner_engagement.update", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		g, err := s.ownedEngagement(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if !slices.Contains(g.AllowedUpdates, in.Type) {
			if g.Status == "CANCELLED" {
				return domainkit.Change{}, apperrors.Conflict("ENGAGEMENT_CANCELLED", "The owner appointment was cancelled.")
			}
			return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", in.Type+" is not allowed while the owner appointment is "+g.Status+".")
		}
		uid := ids.New()
		ext := uid.String()
		// Exactly the owner's ProviderAppointmentUpdate (+ appointment_id,
		// professional_ref); external_ref is this update.
		payload := map[string]any{"appointment_id": g.OwnerAppointmentID, "professional_ref": g.ProfessionalRef, "type": in.Type, "external_ref": ext}
		switch in.Type {
		case "QUOTE":
			payload["quote_amount_minor"] = in.QuoteAmountMinor
			if in.QuoteValidUntil != nil {
				payload["quote_valid_until"] = in.QuoteValidUntil.UTC()
			}
			if licence != "" {
				payload["licence_ref"] = licence
			}
			if in.ConflictDeclared {
				payload["conflict_declared"] = true
			}
			if in.ConflictNote != nil {
				payload["conflict_note"] = *in.ConflictNote
			}
		case "REPORT":
			payload["report_media_id"], payload["report_signed"] = *in.ReportMediaID, true
			payload["report_proof_version"] = 1
			if len(in.Findings) > 0 {
				payload["findings"] = in.Findings
			}
		}
		body, _ := json.Marshal(payload)
		var at time.Time
		if err = tx.QueryRow(ctx, `INSERT INTO owner_engagement_updates(id,engagement_id,update_type,body,created_by) VALUES($1,$2,$3,$4,$5) RETURNING created_at`,
			uid, g.ID, in.Type, body, domainkit.ActorID(ctx)).Scan(&at); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := s.rt.Event(ctx, "professional.engagement.updated.v1", "owner_engagement", g.ID, payload)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: OwnerEngagementUpdate{ID: uid, Type: in.Type, Body: body, CreatedAt: at}, Events: []events.Envelope{ev},
			Audit: &audit.Event{Action: "owner_engagement." + strings.ToLower(in.Type), TargetType: "owner_engagement", TargetID: g.ID, Metadata: map[string]any{"update_id": uid, "owner_appointment_id": g.OwnerAppointmentID}}}, nil
	})
}
