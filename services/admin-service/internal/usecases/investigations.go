package usecases

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Investigations hold what staff found out about an account, a listing or a
// payment. They decide nothing about it: a suspension or a hold is its own
// action, with the investigation as its reference.

// Investigation is one matter.
type Investigation struct {
	ID          ids.ID    `json:"id"`
	Service     string    `json:"subject_service"`
	Type        string    `json:"subject_type"`
	Subject     ids.ID    `json:"subject_id"`
	Title       string    `json:"title"`
	Severity    string    `json:"severity"`
	State       string    `json:"state"`
	Outcome     *string   `json:"outcome"`
	OpenedBy    ids.ID    `json:"opened_by"`
	ConcludedBy *ids.ID   `json:"concluded_by"`
	Version     int64     `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Entry is one line of its history.
type Entry struct {
	ID        ids.ID    `json:"id"`
	Kind      string    `json:"kind"`
	Note      string    `json:"note"`
	Evidence  []ids.ID  `json:"evidence_ids"`
	WrittenBy ids.ID    `json:"written_by"`
	CreatedAt time.Time `json:"created_at"`
}

var subjectType = regexp.MustCompile(`^[a-z][a-z_]{2,40}$`)

const investigationSelect = `SELECT id,subject_service,subject_type,subject_id,title,severity,state,outcome,opened_by,concluded_by,version,created_at,updated_at FROM investigations `

func (s *svc) listInvestigations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var subject *ids.ID
	if raw := q.Get("subject_id"); raw != "" {
		id, err := ids.Parse(raw)
		if err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("subject_id must be an identifier."))
			return
		}
		subject = &id
	}
	rows, err := s.rt.Pool.Query(r.Context(), investigationSelect+`WHERE ($1='' OR state=$1) AND ($2='' OR severity=$2) AND ($3::uuid IS NULL OR subject_id=$3) ORDER BY id DESC LIMIT 200`, q.Get("state"), q.Get("severity"), subject)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Investigation])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	private(w, map[string]any{"items": append([]Investigation{}, items...)})
}

func investigation(ctx context.Context, q interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, id ids.ID, lock string) (x Investigation, entries []Entry, err error) {
	rows, err := q.Query(ctx, investigationSelect+`WHERE id=$1`+lock, id)
	if err != nil {
		return x, nil, err
	}
	if x, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Investigation]); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = apperrors.NotFound("INVESTIGATION_NOT_FOUND", "There is no such investigation.")
		}
		return x, nil, err
	}
	if rows, err = q.Query(ctx, `SELECT id,kind,note,evidence_ids,written_by,created_at FROM investigation_entries WHERE investigation_id=$1 ORDER BY id`, id); err != nil {
		return x, nil, err
	}
	entries, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Entry])
	return x, entries, err
}

func (s *svc) getInvestigation(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	x, entries, err := investigation(r.Context(), s.rt.Pool, id, "")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	private(w, map[string]any{"investigation": x, "entries": entries})
}

func validNote(note string, evidence []ids.ID) error {
	if n := len(strings.TrimSpace(note)); n < 5 || n > 5000 || len(evidence) > 50 {
		return apperrors.InvalidRequest("Write a note of 5 to 5000 characters, with at most 50 documents.")
	}
	return nil
}

func (s *svc) entry(ctx context.Context, tx pgx.Tx, id ids.ID, kind, note string, evidence []ids.ID) error {
	_, err := tx.Exec(ctx, `INSERT INTO investigation_entries(id,investigation_id,kind,note,evidence_ids,written_by) VALUES($1,$2,$3,$4,$5,$6)`, ids.New(), id, kind, note, append([]ids.ID{}, evidence...), domainkit.ActorID(ctx))
	return err
}

func (s *svc) investigated(ctx context.Context, tx pgx.Tx, id ids.ID, action string, changes map[string]any) (domainkit.Change, error) {
	x, entries, err := investigation(ctx, tx, id, "")
	return domainkit.Change{Body: map[string]any{"investigation": x, "entries": entries}, Audit: &audit.Event{Action: action, TargetType: "investigation", TargetID: id, Changes: changes}}, err
}

type investigationInput struct {
	Service  platform.Service `json:"subject_service"`
	Type     string           `json:"subject_type"`
	Subject  ids.ID           `json:"subject_id"`
	Title    string           `json:"title"`
	Severity string           `json:"severity"`
	Note     string           `json:"note"`
	Evidence []ids.ID         `json:"evidence_ids"`
}

func (s *svc) openInvestigation(w http.ResponseWriter, r *http.Request) {
	var in investigationInput
	s.rt.CommandWithPre(w, r, "investigation.open", &in, nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !slices.Contains(catalogue.Services, in.Service) || in.Subject.ValidateV7() != nil || !subjectType.MatchString(in.Type) || len(in.Title) < 5 || len(in.Title) > 200 || !slices.Contains([]string{"LOW", "MEDIUM", "HIGH", "CRITICAL"}, in.Severity) {
			return domainkit.Change{}, apperrors.InvalidRequest("Name the service, the kind and id of the subject, a title and LOW, MEDIUM, HIGH or CRITICAL.")
		}
		if err := validNote(in.Note, in.Evidence); err != nil {
			return domainkit.Change{}, err
		}
		id := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO investigations(id,subject_service,subject_type,subject_id,title,severity,state,opened_by) VALUES($1,$2,$3,$4,$5,$6,'OPEN',$7)`, id, in.Service, in.Type, in.Subject, in.Title, in.Severity, domainkit.ActorID(ctx)); err != nil {
			return domainkit.Change{}, err
		}
		if err := s.entry(ctx, tx, id, "OPENED", in.Note, in.Evidence); err != nil {
			return domainkit.Change{}, err
		}
		ch, err := s.investigated(ctx, tx, id, "investigation.opened", map[string]any{"subject_service": string(in.Service), "subject_type": in.Type, "subject_id": in.Subject, "severity": in.Severity})
		ch.Status = http.StatusCreated
		return ch, err
	})
}

type entryInput struct {
	Kind     string   `json:"kind"`
	Note     string   `json:"note"`
	Evidence []ids.ID `json:"evidence_ids"`
}

func (s *svc) openOne(ctx context.Context, tx pgx.Tx, id ids.ID) error {
	x, _, err := investigation(ctx, tx, id, " FOR UPDATE")
	if err == nil && x.State != "OPEN" {
		err = apperrors.Conflict("INVESTIGATION_CONCLUDED", "This investigation is concluded. Open a new one.")
	}
	return err
}

func (s *svc) recordInvestigation(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in entryInput
	s.rt.CommandWithPre(w, r, "investigation.entry:"+id.String(), &in, nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !slices.Contains([]string{"NOTE", "EVIDENCE", "ACTION"}, in.Kind) {
			return domainkit.Change{}, apperrors.InvalidRequest("kind must be NOTE, EVIDENCE or ACTION.")
		}
		if err := validNote(in.Note, in.Evidence); err != nil {
			return domainkit.Change{}, err
		}
		if err := s.openOne(ctx, tx, id); err != nil {
			return domainkit.Change{}, err
		}
		if err := s.entry(ctx, tx, id, in.Kind, in.Note, in.Evidence); err != nil {
			return domainkit.Change{}, err
		}
		return s.investigated(ctx, tx, id, "investigation.recorded", map[string]any{"kind": in.Kind})
	})
}

type conclusionInput struct {
	Outcome  string   `json:"outcome"`
	Note     string   `json:"note"`
	Evidence []ids.ID `json:"evidence_ids"`
}

func (s *svc) concludeInvestigation(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in conclusionInput
	pre := func(ctx context.Context) error {
		if !slices.Contains([]string{"CONFIRMED", "UNFOUNDED", "INCONCLUSIVE"}, in.Outcome) {
			return apperrors.InvalidRequest("outcome must be CONFIRMED, UNFOUNDED or INCONCLUSIVE.")
		}
		if err := validNote(in.Note, in.Evidence); err != nil {
			return err
		}
		return s.stepUp(ctx, r)
	}
	s.rt.CommandWithPre(w, r, "investigation.conclude:"+id.String(), &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if err := s.openOne(ctx, tx, id); err != nil {
			return domainkit.Change{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE investigations SET state='CONCLUDED',outcome=$2,concluded_by=$3,version=version+1,updated_at=now() WHERE id=$1`, id, in.Outcome, domainkit.ActorID(ctx)); err != nil {
			return domainkit.Change{}, err
		}
		if err := s.entry(ctx, tx, id, "CONCLUDED", in.Note, in.Evidence); err != nil {
			return domainkit.Change{}, err
		}
		return s.investigated(ctx, tx, id, "investigation.concluded", map[string]any{"outcome": in.Outcome})
	})
}
