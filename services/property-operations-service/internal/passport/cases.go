package passport

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// Case is a doubt about a property that the platform looks into.
type Case struct {
	ID             ids.ID          `json:"id"`
	Source         string          `json:"source_domain"`
	PropertyID     ids.ID          `json:"property_id"`
	ListingID      *ids.ID         `json:"listing_id"`
	Category       string          `json:"category"`
	State          string          `json:"state"`
	Held           bool            `json:"held"`
	OpenedBy       string          `json:"opened_by"`
	ReporterID     *ids.ID         `json:"reporter_id"`
	Statement      string          `json:"statement"`
	Evidence       []ids.ID        `json:"evidence"`
	Detail         json.RawMessage `json:"detail"`
	Notice         string          `json:"notice"`
	Answer         string          `json:"answer"`
	AnswerEvidence []ids.ID        `json:"answer_evidence"`
	DecidedBy      *ids.ID         `json:"decided_by"`
	AppealOf       *ids.ID         `json:"appeal_of"`
	Version        int64           `json:"version"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

const caseFields = `id,source_domain,property_id,listing_id,category,state,held,opened_by,reporter_id,statement,evidence,detail,notice,answer,answer_evidence,decided_by,appeal_of,version,created_at,updated_at`

func cases(ctx context.Context, q database.Querier, where string, args ...any) ([]Case, error) {
	rows, err := q.Query(ctx, `SELECT `+caseFields+` FROM property_operations.risk_cases `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Case])
}

// HolderCase is a case as the holder of the property reads it. It never says
// that a person reported, what they said or whose record matched.
type HolderCase struct {
	ID        ids.ID    `json:"id"`
	Category  string    `json:"category"`
	State     string    `json:"state"`
	Held      bool      `json:"held"`
	Notice    string    `json:"notice"`
	Answer    string    `json:"answer"`
	CanAnswer bool      `json:"can_answer"`
	CanAppeal bool      `json:"can_appeal"`
	Version   int64     `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (c Case) forHolder() HolderCase {
	return HolderCase{c.ID, c.Category, c.State, c.Held, c.Notice, c.Answer, c.State == "HELD", c.State == "CONFIRMED" && c.Held && c.AppealOf == nil, c.Version, c.UpdatedAt}
}

// HolderCases are the cases the platform told the holder about.
func HolderCases(ctx context.Context, q database.Querier, p Property) ([]HolderCase, error) {
	list, err := cases(ctx, q, `WHERE source_domain=$1 AND property_id=$2 AND notice<>'' ORDER BY updated_at DESC,id LIMIT 50`, p.Source, p.ID)
	out := []HolderCase{}
	for _, c := range list {
		out = append(out, c.forHolder())
	}
	return out, err
}

// CaseAnswer is the holder's side of a held or confirmed case.
type CaseAnswer struct {
	Version  int64    `json:"version"`
	Answer   string   `json:"answer"`
	Evidence []ids.ID `json:"evidence"`
}

// AnswerCase answers a hold, or appeals a confirmed case once. The hold
// stays until the platform decides.
func AnswerCase(ctx context.Context, tx pgx.Tx, h Holder, id ids.ID, in CaseAnswer, now time.Time) (HolderCase, error) {
	if len(strings.TrimSpace(in.Answer)) < 10 || len(in.Answer) > 2000 || !validFiles(in.Evidence) {
		return HolderCase{}, apperrors.InvalidRequest("Write an answer of 10 to 2000 characters and attach at most 20 documents.")
	}
	list, err := cases(ctx, tx, `WHERE id=$1 AND source_domain=$2 AND property_id=$3 AND notice<>'' FOR UPDATE`, id, h.Source, h.ID)
	if err != nil {
		return HolderCase{}, err
	}
	if len(list) == 0 {
		return HolderCase{}, apperrors.NotFound("CASE_NOT_FOUND", "This case does not exist.")
	}
	c := list[0]
	if c.Version != in.Version {
		return HolderCase{}, apperrors.Conflict("VERSION_CONFLICT", "The case changed. Read it again.")
	}
	view := c.forHolder()
	if !view.CanAnswer && !view.CanAppeal {
		return view, apperrors.Conflict("INVALID_TRANSITION", "This case cannot be answered now.")
	}
	to, appeal := "ANSWERED", c.AppealOf
	if view.CanAppeal {
		to, appeal = "APPEALED", c.DecidedBy
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.risk_cases SET state=$2,answer=$3,answer_evidence=$4,appeal_of=$5,version=version+1,updated_at=$6 WHERE id=$1`, id, to, in.Answer, append([]ids.ID{}, in.Evidence...), appeal, now); err != nil {
		return view, err
	}
	if err = caseEvent(ctx, tx, id, to, c.State, to, h.Source, h.Actor, "Answered by the holder", now); err != nil {
		return view, err
	}
	c, err = CaseByID(ctx, tx, id)
	return c.forHolder(), err
}

func caseEvent(ctx context.Context, tx pgx.Tx, id ids.ID, action, from, to string, domain platform.Domain, actor ids.ID, reason string, now time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO property_operations.risk_case_events(id,case_id,action,from_state,to_state,actor_domain,actor_id,reason,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, ids.New(), id, action, from, to, domain, actor, reason, now)
	return err
}

// PropertyReport is what a customer tells the platform about a property.
type PropertyReport struct {
	Source     string   `json:"source_domain"`
	PropertyID ids.ID   `json:"property_id"`
	ListingID  *ids.ID  `json:"listing_id"`
	Category   string   `json:"category"`
	Statement  string   `json:"statement"`
	Evidence   []ids.ID `json:"evidence"`
}

var reportCategories = []string{"FALSE_OWNERSHIP", "DUPLICATE_PROPERTY", "FORGED_DOCUMENT", "NOT_AVAILABLE", "MISLEADING_CONTENT", "PRICE_BAIT", "PAYMENT_DIVERSION", "IMPERSONATION", "SAFETY", "OTHER"}

// ReporterCase is all that a reporter learns afterwards.
type ReporterCase struct {
	ID         ids.ID    `json:"id"`
	PropertyID ids.ID    `json:"property_id"`
	ListingID  *ids.ID   `json:"listing_id"`
	Category   string    `json:"category"`
	State      string    `json:"state"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (c Case) forReporter() ReporterCase {
	state := map[string]string{"CLEARED": "CLOSED", "CONFIRMED": "ACTION_TAKEN"}[c.State]
	if state == "" {
		state = "UNDER_REVIEW"
	}
	return ReporterCase{c.ID, c.PropertyID, c.ListingID, c.Category, state, c.CreatedAt, c.UpdatedAt}
}

// FileReport opens a case; a second report by the same person adds to it.
func FileReport(ctx context.Context, tx pgx.Tx, reporter ids.ID, in PropertyReport, now time.Time) (ReporterCase, error) {
	in.Statement = strings.TrimSpace(in.Statement)
	if platform.Domain(in.Source) != platform.DomainIndividualOwner && platform.Domain(in.Source) != platform.DomainBusinessOperations || in.PropertyID.ValidateV7() != nil || reporter.ValidateV7() != nil || !slices.Contains(reportCategories, in.Category) || len(in.Statement) < 10 || len(in.Statement) > 2000 || !validFiles(in.Evidence) {
		return ReporterCase{}, apperrors.InvalidRequest("Name the property and the kind of problem, and describe it in 10 to 2000 characters.")
	}
	var id ids.ID
	if err := tx.QueryRow(ctx, `INSERT INTO property_operations.risk_cases AS c (id,source_domain,property_id,listing_id,category,state,opened_by,reporter_id,statement,evidence,created_at,updated_at) VALUES($1,$2,$3,$4,$5,'OPEN','CUSTOMER',$6,$7,$8,$9,$9)
 ON CONFLICT (source_domain,property_id,reporter_id,category) WHERE reporter_id IS NOT NULL AND state NOT IN ('CLEARED','CONFIRMED') DO UPDATE SET statement=excluded.statement,evidence=excluded.evidence,version=c.version+1,updated_at=excluded.updated_at RETURNING id`,
		ids.New(), in.Source, in.PropertyID, in.ListingID, in.Category, reporter, in.Statement, append([]ids.ID{}, in.Evidence...), now).Scan(&id); err != nil {
		return ReporterCase{}, err
	}
	c, err := CaseByID(ctx, tx, id)
	return c.forReporter(), err
}

// ReporterCases are the reports of one customer.
func ReporterCases(ctx context.Context, q database.Querier, reporter ids.ID) ([]ReporterCase, error) {
	list, err := cases(ctx, q, `WHERE reporter_id=$1 ORDER BY created_at DESC,id LIMIT 100`, reporter)
	out := []ReporterCase{}
	for _, c := range list {
		out = append(out, c.forReporter())
	}
	return out, err
}

// CaseQueue is the platform's list, oldest first.
func CaseQueue(ctx context.Context, q database.Querier, state string, after ids.ID, limit int) ([]Case, error) {
	list, err := cases(ctx, q, `WHERE state=$1 AND ($2::uuid IS NULL OR (created_at,id)>(SELECT created_at,id FROM property_operations.risk_cases WHERE id=$2)) ORDER BY created_at,id LIMIT $3`, state, optional(after), limit)
	return append([]Case{}, list...), err
}

// CaseByID is one case as the platform sees it.
func CaseByID(ctx context.Context, q database.Querier, id ids.ID) (Case, error) {
	list, err := cases(ctx, q, `WHERE id=$1`, id)
	if err != nil {
		return Case{}, err
	}
	if len(list) == 0 {
		return Case{}, apperrors.NotFound("CASE_NOT_FOUND", "This case does not exist.")
	}
	return list[0], nil
}

// CaseDecision is what an administrator decides. notice is the text the
// holder reads and must not name a reporter.
type CaseDecision struct {
	Version  int64  `json:"version"`
	Decision string `json:"decision"`
	Notice   string `json:"notice"`
	Reason   string `json:"reason"`
}

// DecideCase holds the property, clears the doubt, confirms it, or lets the
// property go once the holder put a confirmed problem right. Another
// administrator than the first decides an appeal.
func DecideCase(ctx context.Context, tx pgx.Tx, id, admin ids.ID, in CaseDecision, now time.Time) (Case, error) {
	list, err := cases(ctx, tx, `WHERE id=$1 FOR UPDATE`, id)
	if err != nil {
		return Case{}, err
	}
	if len(list) == 0 {
		return Case{}, apperrors.NotFound("CASE_NOT_FOUND", "This case does not exist.")
	}
	c := list[0]
	to := map[string]string{"HOLD": "HELD", "CLEAR": "CLEARED", "CONFIRM": "CONFIRMED", "RELEASE": "CONFIRMED"}[in.Decision]
	from := map[string][]string{"HELD": {"OPEN"}, "CLEARED": {"OPEN", "HELD", "ANSWERED", "APPEALED"}, "CONFIRMED": {"OPEN", "HELD", "ANSWERED", "APPEALED"}}[to]
	if in.Decision == "RELEASE" { // the holder put it right
		from = []string{"CONFIRMED"}
	}
	if to == "" || len(strings.TrimSpace(in.Reason)) < 5 || len(in.Reason) > 1000 || len(in.Notice) > 1000 || to != "CLEARED" && len(strings.TrimSpace(in.Notice)) < 10 {
		return c, apperrors.InvalidRequest("Decide HOLD, CLEAR, CONFIRM or RELEASE with a reason; a hold or confirmation needs a notice for the holder.")
	}
	if c.Version != in.Version {
		return c, apperrors.Conflict("VERSION_CONFLICT", "The case changed. Read it again.")
	}
	if !slices.Contains(from, c.State) {
		return c, apperrors.Conflict("INVALID_TRANSITION", "This case cannot take that decision now.")
	}
	if c.AppealOf != nil && *c.AppealOf == admin {
		return c, apperrors.Conflict("SEPARATION_OF_DUTIES", "Another administrator must decide this appeal.")
	}
	notice := strings.TrimSpace(in.Notice)
	if notice == "" {
		notice = c.Notice
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.risk_cases SET state=$2,held=$3,notice=$4,decided_by=$5,version=version+1,updated_at=$6 WHERE id=$1`, id, to, to != "CLEARED" && in.Decision != "RELEASE", notice, admin, now); err != nil {
		return c, err
	}
	if in.Decision == "CONFIRM" {
		// A property with a confirmed fraud keeps no clearance.
		if _, err = tx.Exec(ctx, `UPDATE property_operations.legal_reviews SET state='REVOKED',reason='A case about this property was confirmed',decided_by=$3,version=version+1,updated_at=$4 WHERE source_domain=$1 AND property_id=$2 AND state='CLEARED'`, c.Source, c.PropertyID, admin, now); err != nil {
			return c, err
		}
	}
	if err = caseEvent(ctx, tx, id, in.Decision, c.State, to, platform.DomainAdmin, admin, in.Reason, now); err != nil {
		return c, err
	}
	return CaseByID(ctx, tx, id)
}
