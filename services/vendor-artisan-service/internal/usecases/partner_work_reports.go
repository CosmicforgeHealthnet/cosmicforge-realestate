package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func (s *svc) workMedia(ctx context.Context, stage string, media ids.ID) error {
	f, err := s.rt.MediaMetadata(ctx, media)
	if err != nil {
		return err
	}
	if f.ID != media || f.OwnerDomain != "artisan" || f.OwnerType != "USER" || f.OwnerID != domainkit.ActorID(ctx) ||
		(f.Classification != "PRIVATE" && f.Classification != "DOMAIN_RESTRICTED") ||
		(f.Class != "IMAGE" && f.Class != "VIDEO" && !(stage == "DURING" && f.Class == "DOCUMENT")) {
		return apperrors.Unprocessable("EVIDENCE_NOT_FOUND", "Use private work evidence that belongs to this account.")
	}
	if f.Status != "READY" || f.ScanStatus != "CLEAN" {
		return apperrors.Conflict("EVIDENCE_NOT_READY", "Scanned and ready work evidence is required.")
	}
	return nil
}

// The signed producer returns the complete assignment record on both the
// transition and GET. Its action-level replay can return a record committed
// with different evidence or terms, so check the contents in both paths.
type workReport struct {
	ID, Work, Actor ids.ID
	Operation, Hash string
	Evidence        []ids.ID
	Days            int
	Sent            time.Time
}
type assignmentReceipt struct {
	Domain string `json:"domain"`
	Record struct {
		domainkit.BusinessOps
		ClosedAt   *time.Time `json:"closed_at"`
		LastAction string     `json:"last_action"`
		Evidence   []ids.ID   `json:"evidence_refs"`
		Attributes struct {
			Service  string `json:"reported_by_service"`
			Account  ids.ID `json:"reported_by_account"`
			Days     *int   `json:"warranty_days"`
			Warranty string `json:"warranty_reference"`
		} `json:"attributes"`
	} `json:"record"`
}

func (s *svc) assignmentMatches(w WorkRequest, r workReport, ack assignmentReceipt) bool {
	a := actions[r.Operation]
	rec := ack.Record
	if ack.Domain != "provider_assignment" || rec.ID != w.BusinessAssignmentID || rec.ParentID == nil || *rec.ParentID != w.WorkOrderID ||
		rec.PropertyID == nil || *rec.PropertyID != w.PropertyID || rec.CounterpartyReference != s.rt.PartnerReference(r.Actor) ||
		rec.Version <= 0 || rec.State != a.to || rec.LastAction != a.business || rec.Attributes.Service != string(s.rt.Cfg.Service) || rec.Attributes.Account != r.Actor {
		return false
	}
	if r.Operation == "ACCEPT" && rec.ExternalReference != "artisan-work-request:"+w.ID.String() {
		return false
	}
	// Business appends new evidence after the existing assignment history.
	if len(rec.Evidence) < len(r.Evidence) || !slices.Equal(rec.Evidence[len(rec.Evidence)-len(r.Evidence):], r.Evidence) {
		return false
	}
	if r.Operation == "COMPLETE" && (rec.ClosedAt == nil || rec.ClosedAt.IsZero() || rec.Attributes.Days == nil || *rec.Attributes.Days != r.Days || r.Days > 0 && rec.Attributes.Warranty != "artisan-warranty:"+w.ID.String()) {
		return false
	}
	return true
}

const reportFields = `id,work_request_id,actor_id,operation,request_hash,evidence_refs,warranty_days,requested_at`

func readWorkReport(row pgx.Row) (workReport, error) {
	var r workReport
	err := row.Scan(&r.ID, &r.Work, &r.Actor, &r.Operation, &r.Hash, &r.Evidence, &r.Days, &r.Sent)
	return r, err
}

func (s *svc) freezeWorkReport(ctx context.Context, w WorkRequest, op string, in actionInput, files []ids.ID) (workReport, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return workReport{}, err
	}
	hash := security.SHA256Hex(raw)
	if files == nil {
		files = []ids.ID{}
	}
	var report workReport

	err = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		current, err := s.ownedWork(ctx, tx, w.ID, true)
		if err != nil {
			return err
		}
		if current.State != w.State {
			return apperrors.Conflict("INVALID_TRANSITION", "The assignment has changed.")
		}
		report, err = readWorkReport(tx.QueryRow(ctx, `SELECT `+reportFields+` FROM artisan_partner_work_reports WHERE work_request_id=$1 AND operation=$2 AND resolved_at IS NULL`, w.ID, op))
		if err == nil {
			if report.Hash != hash || report.Actor != domainkit.ActorID(ctx) {
				return apperrors.Conflict("REPORT_PENDING", "Retry the original assignment report while Business confirms its outcome.")
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if in.Version > 0 && in.Version != current.Version {
			return apperrors.Conflict("VERSION_CONFLICT", "The work request version has changed.")
		}
		report, err = readWorkReport(tx.QueryRow(ctx, `INSERT INTO artisan_partner_work_reports(id,work_request_id,actor_id,operation,request_hash,evidence_refs,warranty_days)
VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING `+reportFields, ids.New(), w.ID, domainkit.ActorID(ctx), op, hash, files, in.WarrantyDays))
		return err
	})
	return report, err
}

func reportPath(w WorkRequest) string {
	return "/partner-records/provider_assignment/" + w.BusinessAssignmentID.String()
}
func (s *svc) sendWorkReport(ctx context.Context, w WorkRequest, r workReport, body map[string]any) (assignmentReceipt, error) {
	var ack assignmentReceipt
	body["account_id"] = r.Actor
	if len(r.Evidence) > 0 {
		body["evidence_refs"] = r.Evidence
	}
	key := "artisan:" + w.ID.String() + ":" + actions[r.Operation].business
	err := s.rt.CallBusiness(ctx, w.OrganisationID, http.MethodPost, reportPath(w)+"/transitions", key, body, &ack)
	if err != nil {
		var app *apperrors.Error
		if errors.As(err, &app) && slices.Contains([]int{400, 403, 404, 409, 422}, app.Status) {
			// A definite authority rejection permits a corrected submission.
			_, removeErr := s.rt.Pool.Exec(ctx, `DELETE FROM artisan_partner_work_reports WHERE id=$1 AND resolved_at IS NULL`, r.ID)
			if removeErr != nil {
				return ack, removeErr
			}
		}
		return ack, err
	}
	if !s.assignmentMatches(w, r, ack) {
		return ack, apperrors.Unavailable("Business has not confirmed the exact assignment report.")
	}
	return ack, nil
}
func (s *svc) applyWorkReport(ctx context.Context, tx pgx.Tx, r workReport, ack assignmentReceipt) (domainkit.Change, error) {
	w, err := scanWork(tx.QueryRow(ctx, `SELECT `+workColumns+` FROM work_requests WHERE id=$1 AND artisan_account_id=$2 FOR UPDATE`, r.Work, r.Actor))
	if err != nil {
		return domainkit.Change{}, err
	}
	a := actions[r.Operation]
	if !s.assignmentMatches(w, r, ack) {
		return domainkit.Change{}, apperrors.Conflict("ASSIGNMENT_MISMATCH", "Business assignment confirmation mismatch.")
	}

	tag, err := tx.Exec(ctx, `UPDATE artisan_partner_work_reports SET source_version=$2,resolved_at=now() WHERE id=$1 AND resolved_at IS NULL`, r.ID, ack.Record.Version)
	if err != nil {
		return domainkit.Change{}, err
	}
	if tag.RowsAffected() == 0 {
		if w.State == a.to {
			return domainkit.Change{Body: w}, nil
		}
		return domainkit.Change{}, apperrors.Conflict("REPORT_CHANGED", "Assignment report has changed.")
	}
	if !slices.Contains(a.from, w.State) {
		return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "Business assignment is no longer active.")
	}
	w, err = scanWork(tx.QueryRow(ctx, `UPDATE work_requests SET state=$2,business_state=$2,business_version=$3,
 warranty_days=CASE WHEN $2='COMPLETED' THEN $4 ELSE warranty_days END,version=version+1,updated_at=now()
 WHERE id=$1 AND business_version<=$3 RETURNING `+workColumns, w.ID, a.to, ack.Record.Version, r.Days))
	if err != nil {
		return domainkit.Change{}, err
	}
	if r.Operation == "COMPLETE" && r.Days > 0 {
		if _, err = tx.Exec(ctx, `INSERT INTO warranties(id,work_request_id,artisan_account_id,reference,days,starts_at,expires_at,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,'ACTIVE')`, ids.New(), w.ID, r.Actor, "artisan-warranty:"+w.ID.String(), r.Days, *ack.Record.ClosedAt, ack.Record.ClosedAt.AddDate(0, 0, r.Days)); err != nil {
			return domainkit.Change{}, err
		}
	}
	ev, err := s.rt.Event(ctx, "artisan.work_request.updated.v1", "work_request", w.ID, map[string]any{"work_request_id": w.ID, "business_assignment_id": w.BusinessAssignmentID, "organisation_id": w.OrganisationID, "state": w.State, "action": r.Operation, "version": w.Version})
	if err != nil {
		return domainkit.Change{}, err
	}

	return domainkit.Change{Body: w, Audit: &audit.Event{Action: "work_request." + strings.ToLower(r.Operation), TargetType: "work_request", TargetID: w.ID, Changes: map[string]any{"state": w.State}, Metadata: map[string]any{"business_assignment_id": w.BusinessAssignmentID, "business_action": a.business, "provider_account_id": r.Actor, "source_version": ack.Record.Version}}, Events: []events.Envelope{ev}}, nil
}

func (s *svc) reconcileWorkReports(ctx context.Context) error {
	rows, err := s.rt.Pool.Query(ctx, `UPDATE artisan_partner_work_reports SET check_at=now()+interval '1 minute'
 WHERE id IN (SELECT id FROM artisan_partner_work_reports WHERE resolved_at IS NULL AND check_at<=now() ORDER BY check_at,id LIMIT 10 FOR UPDATE SKIP LOCKED)
 RETURNING `+reportFields)
	if err != nil {
		return err
	}
	var batch []workReport
	for rows.Next() {
		r, e := readWorkReport(rows)
		if e != nil {
			rows.Close()
			return e
		}
		batch = append(batch, r)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, report := range batch {
		if e := s.checkWorkReport(ctx, report); e != nil {
			err = errors.Join(err, e)
		}
	}
	return err
}

func (s *svc) checkWorkReport(ctx context.Context, r workReport) error {
	w, err := scanWork(s.rt.Pool.QueryRow(ctx, `SELECT `+workColumns+` FROM work_requests WHERE id=$1 AND artisan_account_id=$2`, r.Work, r.Actor))
	if err != nil {
		return err
	}
	if !slices.Contains(actions[r.Operation].from, w.State) {
		_, err = s.rt.Pool.Exec(ctx, `UPDATE artisan_partner_work_reports SET resolved_at=now() WHERE id=$1 AND resolved_at IS NULL`, r.ID)
		return err
	}
	var ack assignmentReceipt
	if err = s.rt.CallBusiness(ctx, w.OrganisationID, http.MethodGet, reportPath(w)+"?account_id="+r.Actor.String(), "", nil, &ack); err != nil {
		return err
	}
	if !s.assignmentMatches(w, r, ack) {
		if ack.Record.State == w.BusinessState && ack.Record.ID == w.BusinessAssignmentID && ack.Record.CounterpartyReference == s.rt.PartnerReference(r.Actor) && ack.Record.LastAction != actions[r.Operation].business && s.rt.Now().Sub(r.Sent) > 5*time.Minute {
			// A request that never reached Business can be corrected once signed
			// readback confirms the source is still in the pre-transition state.
			_, err = s.rt.Pool.Exec(ctx, `DELETE FROM artisan_partner_work_reports WHERE id=$1 AND resolved_at IS NULL`, r.ID)
			return err
		}
		return apperrors.Unavailable("Waiting for matching Business assignment readback.")
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		c, e := s.applyWorkReport(ctx, tx, r, ack)
		if e != nil {
			return e
		}
		return s.rt.Commit(ctx, tx, c)
	})
}
