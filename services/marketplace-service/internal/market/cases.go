package market

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// caseTypes are the categories of each area with their urgency.
var caseTypes = map[string]map[string]string{
	"SAFETY": {"EMERGENCY": "URGENT", "UNSAFE_PROPERTY": "HIGH", "UNSAFE_ACCESS": "HIGH", "PROHIBITED_CAMERA": "URGENT", "HARASSMENT": "URGENT", "DISCRIMINATION": "HIGH", "STAY_SUPPORT": "HIGH", "VIEWING_SUPPORT": "HIGH", "LOST_KEY_OR_CODE": "HIGH"},
	"FRAUD":  {"FALSE_PROPERTY": "HIGH", "FALSE_OWNERSHIP": "HIGH", "HIDDEN_FEE": "NORMAL", "IMPERSONATION": "HIGH", "PAYMENT_DIVERSION": "URGENT", "DUPLICATE_PROPERTY": "NORMAL", "FORGED_DOCUMENT": "HIGH", "NOT_AVAILABLE": "NORMAL", "MISLEADING_CONTENT": "NORMAL", "PRICE_BAIT": "NORMAL"},
	"DISPUTE": {"LISTING": "NORMAL", "IDENTITY": "NORMAL", "OWNERSHIP": "HIGH", "HIDDEN_FEES": "NORMAL", "VIEWING": "NORMAL", "APPLICATION": "NORMAL", "PAYMENT": "HIGH", "DEPOSIT": "HIGH", "CONTRACT": "NORMAL", "PROPERTY_CONDITION": "NORMAL",
		"MAINTENANCE": "NORMAL", "BOOKING": "HIGH", "MANAGER": "NORMAL", "PROFESSIONAL": "NORMAL", "PRIVACY": "HIGH", "HARASSMENT": "URGENT", "FINANCING": "NORMAL", "INSURANCE": "NORMAL"},
	"UTILITY": {"BILL": "NORMAL"},
	"TRUST":   {"CORRECTION": "NORMAL", "VERIFICATION_APPEAL": "NORMAL", "REFERENCE_CHALLENGE": "NORMAL", "SCREENING_REVIEW": "HIGH"},
	"PRIVACY": {"INCIDENT": "URGENT", "ACCESS": "NORMAL", "CORRECTION": "NORMAL", "PORTABILITY": "NORMAL", "DELETION": "NORMAL", "OBJECTION": "NORMAL"},
	"HELP":    {"IDENTITY_DOCUMENTS": "NORMAL", "APPLICATION": "NORMAL", "SIGNATURE": "NORMAL", "PAYMENT": "NORMAL", "ACCESSIBILITY": "HIGH", "LANGUAGE": "NORMAL", "USING_THE_APP": "NORMAL"},
	"ACCOUNT": {"RESTRICTION_APPEAL": "HIGH", "REACTIVATION": "NORMAL"},
}

// originCategories are the reports that Property Operations examines itself,
// because it holds the listing and can suspend it.
var originCategories = map[string]string{
	"FALSE_PROPERTY": "NOT_AVAILABLE", "FALSE_OWNERSHIP": "FALSE_OWNERSHIP", "HIDDEN_FEE": "MISLEADING_CONTENT", "IMPERSONATION": "IMPERSONATION", "PAYMENT_DIVERSION": "PAYMENT_DIVERSION", "DUPLICATE_PROPERTY": "DUPLICATE_PROPERTY", "FORGED_DOCUMENT": "FORGED_DOCUMENT",
	"NOT_AVAILABLE": "NOT_AVAILABLE", "MISLEADING_CONTENT": "MISLEADING_CONTENT", "PRICE_BAIT": "PRICE_BAIT", "UNSAFE_PROPERTY": "SAFETY", "UNSAFE_ACCESS": "SAFETY", "PROHIBITED_CAMERA": "SAFETY",
}

var answerWithin = map[string]time.Duration{"URGENT": time.Hour, "HIGH": 24 * time.Hour, "NORMAL": 72 * time.Hour}

const appealDays = 30

// Case is a matter that a person of the platform decides.
type Case struct {
	ID          ids.ID     `json:"id"`
	Reference   string     `json:"reference"`
	Area        string     `json:"area"`
	Category    string     `json:"category"`
	Priority    string     `json:"priority"`
	State       string     `json:"state"`
	SubjectKind string     `json:"subject_kind"`
	SubjectID   *ids.ID    `json:"subject_id"`
	RecordID    *ids.ID    `json:"record_id"`
	PropertyID  *ids.ID    `json:"property_id"`
	Statement   string     `json:"statement"`
	Outcome     *string    `json:"outcome"`
	Decision    string     `json:"decision"`
	DecidedAt   *time.Time `json:"decided_at"`
	AppealUntil *time.Time `json:"appeal_until"`
	RespondBy   time.Time  `json:"respond_by"`
	Version     int64      `json:"version"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	NextActions []string   `json:"next_actions"`
}

const caseFields = `c.id,c.reference,c.area,c.category,c.priority,c.state,c.subject_kind,c.subject_id,c.record_id,c.property_id,c.statement,c.outcome,c.decision,c.decided_at,c.appeal_until,c.respond_by,c.version,c.created_at,c.updated_at,
 CASE WHEN c.state='INFORMATION_NEEDED' THEN '{ANSWER,WITHDRAW}' WHEN c.state IN ('OPEN','IN_REVIEW') THEN '{ADD_EVIDENCE,WITHDRAW}' WHEN c.state='DECIDED' AND c.appeal_until>now() AND c.appealed_at IS NULL THEN '{APPEAL}' ELSE '{}' END::text[]`

// Entry is a line of a case's history.
type Entry struct {
	Author string    `json:"author"`
	Kind   string    `json:"kind"`
	Body   string    `json:"body"`
	Media  []ids.ID  `json:"media"`
	At     time.Time `json:"at"`
}

// CasePage is a case with its history and what to do meanwhile.
type CasePage struct {
	Case     Case    `json:"case"`
	History  []Entry `json:"history"`
	Guidance string  `json:"guidance"`
}

// CaseInput opens a case.
type CaseInput struct {
	Area       string   `json:"area" schema:"required,enum=SAFETY|FRAUD|DISPUTE"`
	Category   string   `json:"category" schema:"required,max=60"`
	PropertyID *ids.ID  `json:"property_id"`
	RecordID   *ids.ID  `json:"record_id"`
	Statement  string   `json:"statement" schema:"required,min=10,max=4000"`
	Evidence   []ids.ID `json:"evidence" schema:"items=10"`
}

type newCase struct {
	area, category, subject string
	subjectID               *ids.ID
	record, property        *ids.ID
	origin                  *ids.ID
	statement               string
	evidence                []ids.ID
}

func guidance(area, category string) string {
	switch {
	case category == "EMERGENCY":
		return "If somebody is in danger, call 112 now. This report does not replace the emergency services."
	case area == "SAFETY":
		return "Leave if you do not feel safe. Call 112 when somebody is in danger. Do not meet the other person alone again."
	case category == "PAYMENT_DIVERSION":
		return "Do not pay. Payments outside the platform are not protected. If you paid already, call your bank at once and ask to stop the transfer."
	case area == "FRAUD":
		return "Do not pay and do not send documents until this is answered."
	}
	return "You get an answer by the date shown. Keep messages, receipts and photographs."
}

func (s *Service) openCase(ctx context.Context, tx pgx.Tx, account ids.ID, n newCase) (CasePage, error) {
	priority, ok := caseTypes[n.area][n.category]
	if !ok {
		return CasePage{}, bad("category", "This category does not exist for the area.")
	}
	id := ids.New()
	reference := "OW-" + strings.ToUpper(security.SHA256Hex([]byte(id.String()))[:10])
	_, err := tx.Exec(ctx, `INSERT INTO market_cases(id,reference,account_id,area,category,priority,subject_kind,subject_id,record_id,property_id,origin_case,statement,respond_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		id, reference, account, n.area, n.category, priority, n.subject, n.subjectID, n.record, n.property, n.origin, n.statement, s.RT.Now().Add(answerWithin[priority]))
	if database.IsUniqueViolation(err, "market_cases_one_open") {
		return CasePage{}, apperrors.Conflict("CASE_EXISTS", "You already have an open case about this. Add your evidence there.")
	}
	if err == nil {
		err = entry(ctx, tx, id, "CUSTOMER", &account, "REPORT", n.statement, n.evidence, false)
	}
	if err != nil {
		return CasePage{}, err
	}
	return s.casePage(ctx, tx, id, false)
}

func entry(ctx context.Context, tx pgx.Tx, id ids.ID, author string, who *ids.ID, kind, body string, media []ids.ID, internal bool) error {
	_, err := tx.Exec(ctx, `INSERT INTO market_case_entries(id,case_id,author,author_id,kind,body,media,internal) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, ids.New(), id, author, who, kind, body, append([]ids.ID{}, media...), internal)
	return err
}

func (s *Service) caseList(ctx context.Context, q database.Querier, sql string, args ...any) ([]Case, error) {
	rows, err := q.Query(ctx, `SELECT `+caseFields+` FROM market_cases c WHERE `+sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Case])
}

func (s *Service) casePage(ctx context.Context, q database.Querier, id ids.ID, staff bool) (CasePage, error) {
	list, err := s.caseList(ctx, q, `c.id=$1`, id)
	if err != nil {
		return CasePage{}, err
	}
	if len(list) == 0 {
		return CasePage{}, apperrors.NotFound("NOT_FOUND", "This does not exist.")
	}
	out := CasePage{Case: list[0], Guidance: guidance(list[0].Area, list[0].Category)}
	rows, err := q.Query(ctx, `SELECT author,kind,body,media,created_at FROM market_case_entries WHERE case_id=$1 AND ($2 OR NOT internal) ORDER BY id`, id, staff)
	if err != nil {
		return out, err
	}
	out.History, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Entry])
	return out, err
}

// reported is what was sent to Property Operations before the case is kept.
type reported struct{ property, record, origin *ids.ID }

func (s *Service) reportFirst(ctx context.Context, c *Call, in CaseInput, key string) (reported, error) {
	out := reported{property: in.PropertyID, record: in.RecordID}
	if _, ok := caseTypes[in.Area][strings.ToUpper(in.Category)]; !ok {
		return out, bad("category", "This category does not exist for the area.")
	}
	if in.RecordID != nil {
		r, _, err := s.reach(ctx, c.Account, *in.RecordID, "VIEW")
		if err != nil {
			return out, err
		}
		if out.property == nil {
			out.property = r.Property
		}
	}
	if err := s.RT.VerifyEvidence(ctx, c.Account, in.Evidence); err != nil {
		return out, err
	}
	if in.Area == "DISPUTE" && in.RecordID == nil {
		return out, bad("record_id", "Name the viewing, application, booking, lease or purchase that this is about.")
	}
	if out.property == nil {
		return out, nil
	}
	p, err := s.load(ctx, s.RT.Pool, *out.property)
	if err != nil {
		if in.PropertyID != nil {
			return out, err
		}
		out.property = nil
		return out, nil
	}
	category, ok := originCategories[strings.ToUpper(in.Category)]
	if !ok || in.Area == "DISPUTE" || p.PropertyRef == nil {
		return out, nil
	}
	for _, f := range in.Evidence {
		if err := s.RT.ShareMediaWith(ctx, f, evidenceReaders...); err != nil {
			return out, err
		}
	}
	domain := platform.DomainIndividualOwner
	if p.Source == "COMPANY" {
		domain = platform.DomainBusinessOperations
	}
	var made struct {
		ID ids.ID `json:"id"`
	}
	err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, deskPrefix+"/reports", key, map[string]any{"source_domain": domain, "property_id": p.PropertyRef, "listing_id": p.ListingID, "category": category, "statement": in.Statement, "evidence": append([]ids.ID{}, in.Evidence...)}, &made)
	if refused(err) {
		return out, err
	}
	if err != nil {
		// A safety report is kept and shown to staff even when the other side
		// cannot be reached.
		s.RT.Log.Warn("property report not passed on", "code", apperrors.CodeOf(err))
		return out, nil
	}
	out.origin = &made.ID
	return out, nil
}

func (s *Service) report(ctx context.Context, tx pgx.Tx, c *Call, in CaseInput, r reported) (Done[CasePage], error) {
	out, err := s.openCase(ctx, tx, c.Account, newCase{area: in.Area, category: strings.ToUpper(in.Category), record: r.record, property: r.property, origin: r.origin, statement: in.Statement, evidence: in.Evidence})
	if err != nil {
		return Done[CasePage]{}, err
	}
	return done(out, "market.case.opened", "market_case", out.Case.ID, map[string]any{"area": in.Area, "category": out.Case.Category, "priority": out.Case.Priority, "passed_on": r.origin != nil})
}

func (s *Service) listCases(ctx context.Context, c *Call) (Page[Case], error) {
	list, err := s.caseList(ctx, s.RT.Pool, `c.account_id=$1 AND ($2='' OR c.area=$2) ORDER BY c.id DESC LIMIT 100`, c.Account, strings.ToUpper(c.Q("area")))
	return pageOf(list), err
}

func (s *Service) mine(ctx context.Context, q database.Querier, account, id ids.ID, lock string) (Case, error) {
	list, err := s.caseList(ctx, q, `c.id=$1 AND c.account_id=$2`+lock, id, account)
	if err == nil && len(list) == 0 {
		err = apperrors.NotFound("NOT_FOUND", "This does not exist.")
	}
	if err != nil {
		return Case{}, err
	}
	return list[0], nil
}

func (s *Service) readCase(ctx context.Context, c *Call) (CasePage, error) {
	id, err := c.ID("id")
	if err != nil {
		return CasePage{}, err
	}
	if _, err = s.mine(ctx, s.RT.Pool, c.Account, id, ""); err != nil {
		return CasePage{}, err
	}
	return s.casePage(ctx, s.RT.Pool, id, false)
}

// CaseAnswer is what the customer does with a case.
type CaseAnswer struct {
	Action    string   `json:"action" schema:"required,enum=ADD_EVIDENCE|ANSWER|WITHDRAW|APPEAL"`
	Statement string   `json:"statement" schema:"max=4000"`
	Evidence  []ids.ID `json:"evidence" schema:"items=10"`
	Version   int64    `json:"version" schema:"required,min=1"`
}

func (s *Service) answerCase(ctx context.Context, tx pgx.Tx, c *Call, in CaseAnswer, _ None) (Done[CasePage], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[CasePage]{}, err
	}
	x, err := s.mine(ctx, tx, c.Account, id, " FOR UPDATE")
	if err != nil {
		return Done[CasePage]{}, err
	}
	if x.Version != in.Version {
		return Done[CasePage]{}, apperrors.Conflict("VERSION_CONFLICT", "The case changed since you read it. Read it again.")
	}
	if !slices.Contains(x.NextActions, in.Action) {
		return Done[CasePage]{}, apperrors.Conflict("ACTION_NOT_POSSIBLE", "This cannot be done with the case now.")
	}
	if in.Action != "WITHDRAW" && strings.TrimSpace(in.Statement) == "" && len(in.Evidence) == 0 {
		return Done[CasePage]{}, bad("statement", "Write what you want to add.")
	}
	state, kind, by := x.State, "EVIDENCE", x.RespondBy
	switch in.Action {
	case "ANSWER":
		state, kind, by = "IN_REVIEW", "ANSWER", s.RT.Now().Add(answerWithin[x.Priority])
	case "WITHDRAW":
		state, kind = "WITHDRAWN", "WITHDRAWN"
	case "APPEAL":
		state, kind, by = "APPEALED", "APPEAL", s.RT.Now().Add(answerWithin["NORMAL"])
	}
	if _, err = tx.Exec(ctx, `UPDATE market_cases SET state=$2,respond_by=$3,appealed_at=CASE WHEN $2='APPEALED' THEN now() ELSE appealed_at END,assignee_id=CASE WHEN $2='APPEALED' THEN NULL ELSE assignee_id END,version=version+1,updated_at=now() WHERE id=$1`, id, state, by); err != nil {
		return Done[CasePage]{}, err
	}
	if err = entry(ctx, tx, id, "CUSTOMER", &c.Account, kind, in.Statement, in.Evidence, false); err != nil {
		return Done[CasePage]{}, err
	}
	out, err := s.casePage(ctx, tx, id, false)
	if err != nil {
		return Done[CasePage]{}, err
	}
	return done(out, "market.case."+strings.ToLower(in.Action), "market_case", id, nil)
}

// ------------------------------------------------------------------- staff

// StaffCase is a case as staff see it.
type StaffCase struct {
	CasePage
	AccountID  ids.ID  `json:"account_id"`
	AssigneeID *ids.ID `json:"assignee_id"`
	OriginCase *ids.ID `json:"property_operations_case_id"`
}

func staff(c *Call) error {
	if c.Account.IsZero() {
		return apperrors.PermissionDenied("Name the member of staff.")
	}
	return nil
}

func (s *Service) caseQueue(ctx context.Context, c *Call) (Page[Case], error) {
	limit, err := limitOf(c.Q("limit"), 50, 100)
	if err != nil {
		return Page[Case]{}, err
	}
	list, err := s.caseList(ctx, s.RT.Pool, `($1='' AND c.state IN ('OPEN','IN_REVIEW','APPEALED') OR c.state=$1) AND ($2='' OR c.area=$2) ORDER BY CASE c.priority WHEN 'URGENT' THEN 0 WHEN 'HIGH' THEN 1 ELSE 2 END,c.respond_by,c.id LIMIT $3`, strings.ToUpper(c.Q("state")), strings.ToUpper(c.Q("area")), limit)
	return pageOf(list), err
}

func (s *Service) staffCase(ctx context.Context, q database.Querier, id ids.ID) (StaffCase, error) {
	var out StaffCase
	var err error
	if out.CasePage, err = s.casePage(ctx, q, id, true); err != nil {
		return out, err
	}
	return out, q.QueryRow(ctx, `SELECT account_id,assignee_id,origin_case FROM market_cases WHERE id=$1`, id).Scan(&out.AccountID, &out.AssigneeID, &out.OriginCase)
}

func (s *Service) readStaffCase(ctx context.Context, c *Call) (StaffCase, error) {
	id, err := c.ID("id")
	if err != nil {
		return StaffCase{}, err
	}
	return s.staffCase(ctx, s.RT.Pool, id)
}

// CaseWork is what staff do with a case.
type CaseWork struct {
	Action   string `json:"action" schema:"required,enum=TAKE|NOTE|ASK|DECIDE|CLOSE"`
	Outcome  string `json:"outcome" schema:"enum=UPHELD|PARTLY_UPHELD|NOT_UPHELD|COMPLETED|REFUSED"`
	Text     string `json:"text" schema:"max=4000"`
	Version  int64  `json:"version" schema:"required,min=1"`
	Internal bool   `json:"internal"`
}

func (s *Service) workCase(ctx context.Context, tx pgx.Tx, c *Call, in CaseWork) (Done[StaffCase], error) {
	if err := staff(c); err != nil {
		return Done[StaffCase]{}, err
	}
	id, err := c.ID("id")
	if err != nil {
		return Done[StaffCase]{}, err
	}
	var account ids.ID
	var decider, assignee *ids.ID
	var state, area, category, subject string
	var subjectID *ids.ID
	var version int64
	err = tx.QueryRow(ctx, `SELECT account_id,decided_by,assignee_id,state,area,category,subject_kind,subject_id,version FROM market_cases WHERE id=$1 FOR UPDATE`, id).Scan(&account, &decider, &assignee, &state, &area, &category, &subject, &subjectID, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return Done[StaffCase]{}, apperrors.NotFound("NOT_FOUND", "This does not exist.")
	}
	if err != nil {
		return Done[StaffCase]{}, err
	}
	if version != in.Version {
		return Done[StaffCase]{}, apperrors.Conflict("VERSION_CONFLICT", "The case changed since you read it. Read it again.")
	}
	open := slices.Contains([]string{"OPEN", "IN_REVIEW", "INFORMATION_NEEDED", "APPEALED"}, state)
	if !open && in.Action != "NOTE" && (in.Action != "CLOSE" || state != "DECIDED") {
		return Done[StaffCase]{}, apperrors.Conflict("ACTION_NOT_POSSIBLE", "The case is not open.")
	}
	if in.Action != "TAKE" && in.Action != "CLOSE" && len(strings.TrimSpace(in.Text)) < 5 {
		return Done[StaffCase]{}, bad("text", "Write the reason or the question.")
	}
	appeal := decider != nil && state != "DECIDED"
	if appeal && *decider == c.Account && (in.Action == "TAKE" || in.Action == "DECIDE") {
		return Done[StaffCase]{}, apperrors.PermissionDenied("Another member of staff must decide an appeal.")
	}
	kind, next, note := "NOTE", state, in.Internal
	switch in.Action {
	case "TAKE":
		kind, note = "ASSIGNED", true
		if state == "OPEN" {
			next = "IN_REVIEW"
		}
	case "ASK":
		kind, next, note = "QUESTION", "INFORMATION_NEEDED", false
	case "DECIDE":
		if in.Outcome == "" {
			return Done[StaffCase]{}, bad("outcome", "State the outcome.")
		}
		kind, next, note = "DECISION", "DECIDED", false
		if appeal {
			next = "CLOSED"
		}
	case "CLOSE":
		if state != "DECIDED" {
			return Done[StaffCase]{}, apperrors.Conflict("ACTION_NOT_POSSIBLE", "Decide the case first.")
		}
		kind, next, note = "ACTION", "CLOSED", true
	}
	if _, err = tx.Exec(ctx, `UPDATE market_cases SET state=$2,assignee_id=CASE WHEN $3='TAKE' THEN $4 ELSE assignee_id END,answered_at=CASE WHEN $3 IN ('ASK','DECIDE') THEN coalesce(answered_at,now()) ELSE answered_at END,
 outcome=CASE WHEN $3='DECIDE' THEN $5 ELSE outcome END,decision=CASE WHEN $3='DECIDE' THEN $6 ELSE decision END,decided_by=CASE WHEN $3='DECIDE' THEN $4 ELSE decided_by END,decided_at=CASE WHEN $3='DECIDE' THEN now() ELSE decided_at END,
 appeal_until=CASE WHEN $3='DECIDE' AND $2='DECIDED' THEN now()+make_interval(days=>$7) ELSE appeal_until END,version=version+1,updated_at=now() WHERE id=$1`, id, next, in.Action, c.Account, in.Outcome, in.Text, appealDays); err != nil {
		return Done[StaffCase]{}, err
	}
	if err = entry(ctx, tx, id, "STAFF", &c.Account, kind, in.Text, nil, note); err != nil {
		return Done[StaffCase]{}, err
	}
	if in.Action == "DECIDE" {
		if err = s.settled(ctx, tx, account, id, area, category, subject, subjectID, in); err != nil {
			return Done[StaffCase]{}, err
		}
	}
	if in.Action == "ASK" || in.Action == "DECIDE" {
		k := "CASE_DECIDED"
		if in.Action == "ASK" {
			k = "CASE_QUESTION"
		}
		if err = raise(ctx, tx, account, k, "case:"+id.String()+":"+itoa(version), nil, "case", &id, category, map[string]any{"area": area, "outcome": in.Outcome}, true); err != nil {
			return Done[StaffCase]{}, err
		}
	}
	out, err := s.staffCase(ctx, tx, id)
	if err != nil {
		return Done[StaffCase]{}, err
	}
	return done(out, "market.case.staff_"+strings.ToLower(in.Action), "market_case", id, map[string]any{"outcome": in.Outcome, "area": area, "category": category})
}

// settled carries out what a decision means for the customer's own records.
// It never changes a record that another service holds.
func (s *Service) settled(ctx context.Context, tx pgx.Tx, account, id ids.ID, area, category, subject string, subjectID *ids.ID, in CaseWork) error {
	if subjectID == nil {
		return nil
	}
	upheld := in.Outcome == "UPHELD" || in.Outcome == "PARTLY_UPHELD" || in.Outcome == "COMPLETED"
	var err error
	switch {
	case area == "UTILITY":
		_, err = tx.Exec(ctx, `UPDATE market_utility_bills SET state=CASE WHEN $2 THEN 'CORRECTED' ELSE 'OPEN' END,version=version+1 WHERE id=$1 AND state='DISPUTED'`, *subjectID, upheld)
	case area == "TRUST" && subject == "trust_item":
		// Upheld: the challenged item goes, and the customer adds the correct
		// one or asks for a new check. Not upheld: it stands as before.
		_, err = tx.Exec(ctx, `UPDATE market_trust_items SET state=CASE WHEN $3 THEN 'WITHDRAWN' WHEN basis='VERIFIED' AND expires_at>now() THEN 'VERIFIED' WHEN basis='VERIFIED' THEN 'EXPIRED' WHEN reason_code<>'' THEN 'REJECTED' ELSE 'ACTIVE' END,version=version+1,updated_at=now() WHERE id=$1 AND account_id=$2 AND state='CHALLENGED'`, *subjectID, account, upheld)
	}
	return err
}
