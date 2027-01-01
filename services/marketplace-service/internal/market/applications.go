package market

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Applicant is one person of an application. The other side sees the name
// and what the applicant states here, no contact and no document number.
type Applicant struct {
	Role         string  `json:"role" schema:"required,enum=PRIMARY|CO_APPLICANT|GUARANTOR|OCCUPANT"`
	Name         string  `json:"display_name" schema:"required,min=2,max=200"`
	Relationship string  `json:"relationship,omitempty" schema:"enum=SELF|SPOUSE_PARTNER|FAMILY|FLATMATE|EMPLOYER|GUARANTOR|OTHER"`
	Employment   string  `json:"employment_status,omitempty" schema:"enum=EMPLOYED|SELF_EMPLOYED|STUDENT|RETIRED|UNEMPLOYED|OTHER"`
	IncomeMinor  *int64  `json:"declared_monthly_income_minor" schema:"min=0"`
	Currency     string  `json:"income_currency,omitempty" schema:"format=currency"`
	Account      *ids.ID `json:"account_id"`
}

// Proof is a document that backs an application. Alternative evidence is for
// people without payslips or an earlier landlord.
type Proof struct {
	MediaID ids.ID `json:"media_id" schema:"required"`
	Type    string `json:"evidence_type" schema:"required,enum=PROOF_OF_INCOME|EMPLOYMENT_LETTER|BANK_STATEMENT|ID_DOCUMENT|REFERENCE_LETTER|GUARANTOR_FORM|PREVIOUS_LANDLORD_REFERENCE|OTHER_ALTERNATIVE_EVIDENCE"`
}

// ApplicationContent is what the customer writes.
type ApplicationContent struct {
	MoveIn     string      `json:"desired_move_in" schema:"format=date"`
	TermMonths int         `json:"term_months" schema:"max=1200"`
	Occupants  int         `json:"occupants" schema:"max=100"`
	Pets       *bool       `json:"has_pets"`
	Tenancy    string      `json:"tenancy_type" schema:"enum=RESIDENTIAL_LONG_TERM|STUDENT|CORPORATE_HOUSING"`
	Statement  string      `json:"statement" schema:"max=2000"`
	Applicants []Applicant `json:"applicants" schema:"items=10"`
	Evidence   []Proof     `json:"evidence" schema:"items=10"`
}

// ApplicationInput starts or changes a draft.
type ApplicationInput struct {
	PropertyID ids.ID             `json:"property_id"`
	Version    int64              `json:"version"`
	Content    ApplicationContent `json:"content" schema:"required"`
}

// Application is a draft or what was sent.
type Application struct {
	ID          ids.ID             `json:"id"`
	PropertyID  ids.ID             `json:"property_id"`
	State       string             `json:"state"`
	Content     ApplicationContent `json:"content"`
	RecordID    *ids.ID            `json:"record_id"`
	SubmittedAt *time.Time         `json:"submitted_at"`
	Version     int64              `json:"version"`
	CreatedAt   time.Time          `json:"created_at"`
	UpdatedAt   time.Time          `json:"updated_at"`
}

const applicationFields = `id,property_id,state,content,record_id,submitted_at,version,created_at,updated_at`

// ApplicationPage is an application with what is missing and, once sent, how
// it stands.
type ApplicationPage struct {
	Application Application `json:"application"`
	Missing     []string    `json:"missing"`
	Record      *Record     `json:"record"`
	Property    *Card       `json:"property"`
	Screening   []string    `json:"what_the_other_side_checks"`
}

// screening says why information is asked for (requirement 26.08).
var screening = []string{
	"Your names and roles, to write the agreement with the right people.",
	"Income or alternative evidence, to see that the rent can be paid. Other evidence is accepted when there are no payslips.",
	"References, if you add them, to confirm an earlier tenancy.",
	"A person decides. You can correct what is wrong, add evidence and appeal a refusal.",
}

func (a Application) missing() []string {
	out := []string{}
	c := a.Content
	primary := 0
	for _, p := range c.Applicants {
		if p.Role == "PRIMARY" {
			primary++
		}
	}
	for _, x := range []struct {
		ok   bool
		name string
	}{{c.MoveIn != "", "desired_move_in"}, {c.TermMonths > 0, "term_months"}, {c.Occupants > 0, "occupants"}, {primary == 1, "one primary applicant"}} {
		if !x.ok {
			out = append(out, x.name)
		}
	}
	return out
}

func (s *Service) checkApplicants(ctx context.Context, tx pgx.Tx, c *Call, in *ApplicationContent) error {
	for i := range in.Applicants {
		p := &in.Applicants[i]
		if p.IncomeMinor != nil && p.Currency == "" {
			return bad("income_currency", "State the currency of the income.")
		}
		if p.Role == "PRIMARY" {
			p.Account = &c.Account
			continue
		}
		if p.Account != nil {
			// Only somebody who joined the customer's household, or accepted to
			// be a guarantor, may be named with an account.
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM market_circle_members m JOIN market_circles h ON h.id=m.circle_id JOIN market_circle_members me ON me.circle_id=h.id AND me.account_id=$1 AND me.state='ACTIVE' WHERE m.account_id=$2 AND m.state='ACTIVE' AND h.closed_at IS NULL)`, c.Account, *p.Account).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return apperrors.Unprocessable("PERSON_NOT_CONFIRMED", "Invite this person first. They must accept before you can name their account.")
			}
		}
	}
	return nil
}

func (s *Service) saveApplication(ctx context.Context, tx pgx.Tx, c *Call, in ApplicationInput) (Done[Application], error) {
	p, err := s.load(ctx, tx, in.PropertyID)
	if err != nil {
		return Done[Application]{}, err
	}
	if !p.AvailableToSign || p.Deal != "RENT" {
		return Done[Application]{}, apperrors.Conflict("REQUEST_NOT_POSSIBLE", "This place does not take rental applications.")
	}
	if err = s.checkApplicants(ctx, tx, c, &in.Content); err != nil {
		return Done[Application]{}, err
	}
	rows, err := tx.Query(ctx, `INSERT INTO market_applications(id,account_id,property_id,content) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING RETURNING `+applicationFields, ids.New(), c.Account, in.PropertyID, in.Content)
	if err != nil {
		return Done[Application]{}, err
	}
	a, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Application])
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.Conflict("DRAFT_EXISTS", "You already have a draft for this place.")
	}
	if err != nil {
		return Done[Application]{}, err
	}
	return done(a, "market.application.started", "market_application", a.ID, nil)
}

func (s *Service) changeApplication(ctx context.Context, tx pgx.Tx, c *Call, in ApplicationInput) (Done[Application], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[Application]{}, err
	}
	if err = s.checkApplicants(ctx, tx, c, &in.Content); err != nil {
		return Done[Application]{}, err
	}
	rows, err := tx.Query(ctx, `UPDATE market_applications SET content=$3,version=version+1,updated_at=now() WHERE id=$1 AND account_id=$2 AND state='DRAFT' AND version=$4 RETURNING `+applicationFields, id, c.Account, in.Content, in.Version)
	if err != nil {
		return Done[Application]{}, err
	}
	a, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Application])
	if errors.Is(err, pgx.ErrNoRows) {
		err = s.missing(ctx, tx, "market_applications", id)
	}
	if err != nil {
		return Done[Application]{}, err
	}
	return done(a, "market.application.changed", "market_application", id, nil)
}

func (s *Service) discardApplication(ctx context.Context, tx pgx.Tx, c *Call, _ None) (Done[Removed], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[Removed]{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE market_applications SET state='DISCARDED',content='{}',version=version+1,updated_at=now() WHERE id=$1 AND account_id=$2 AND state='DRAFT'`, id, c.Account)
	if err == nil && tag.RowsAffected() == 0 {
		err = apperrors.NotFound("NOT_FOUND", "There is no such draft. Withdraw an application that was sent.")
	}
	if err != nil {
		return Done[Removed]{}, err
	}
	return done(Removed{true}, "market.application.discarded", "market_application", id, nil)
}

// Removed confirms that something is gone.
type Removed struct {
	Removed bool `json:"removed"`
}

func (s *Service) application(ctx context.Context, account, id ids.ID) (Application, error) {
	rows, err := s.RT.Pool.Query(ctx, `SELECT `+applicationFields+` FROM market_applications WHERE id=$1 AND account_id=$2 AND state<>'DISCARDED'`, id, account)
	if err != nil {
		return Application{}, err
	}
	a, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Application])
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("NOT_FOUND", "This does not exist.")
	}
	return a, err
}

func (s *Service) readApplication(ctx context.Context, c *Call) (ApplicationPage, error) {
	out := ApplicationPage{Missing: []string{}, Screening: screening}
	id, err := c.ID("id")
	if err != nil {
		return out, err
	}
	if out.Application, err = s.application(ctx, c.Account, id); err != nil {
		return out, err
	}
	return s.applicationPage(ctx, c.Account, out)
}

func (s *Service) applicationPage(ctx context.Context, account ids.ID, out ApplicationPage) (ApplicationPage, error) {
	if out.Application.State == "DRAFT" {
		out.Missing = out.Application.missing()
	}
	if id := out.Application.RecordID; id != nil {
		if _, err := s.fresh(ctx, account, false); err != nil {
			return out, err
		}
		list, err := s.records(ctx, s.RT.Pool, `r.id=$1 AND r.account_id=$2`, *id, account)
		if err != nil {
			return out, err
		}
		if len(list) == 1 {
			out.Record = &list[0]
		}
	}
	list, err := cards(ctx, s.RT.Pool, `SELECT `+cardFields+` FROM market_properties p WHERE p.id=$1`, out.Application.PropertyID)
	if len(list) == 1 {
		out.Property = &list[0]
	}
	return out, err
}

func (s *Service) listApplications(ctx context.Context, c *Call) (Page[Application], error) {
	rows, err := s.RT.Pool.Query(ctx, `SELECT `+applicationFields+` FROM market_applications WHERE account_id=$1 AND state<>'DISCARDED' ORDER BY id DESC LIMIT 100`, c.Account)
	if err != nil {
		return Page[Application]{}, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Application])
	return pageOf(list), err
}

// SubmitInput confirms that the customer read what they send and to whom.
type SubmitInput struct {
	Version         int64 `json:"version" schema:"required,min=1"`
	PropertyVersion int64 `json:"property_version" schema:"required,min=1"`
	Consent         bool  `json:"consent"`
}

func (s *Service) submitApplication(ctx context.Context, c *Call, in SubmitInput, key string) (Record, error) {
	id, err := c.ID("id")
	if err != nil {
		return Record{}, err
	}
	a, err := s.application(ctx, c.Account, id)
	if err != nil {
		return Record{}, err
	}
	if !in.Consent {
		return Record{}, apperrors.Unprocessable("CONSENT_REQUIRED", "Agree that the other side may read this application to decide about it.")
	}
	if a.State != "DRAFT" || a.Version != in.Version {
		return Record{}, apperrors.Conflict("VERSION_CONFLICT", "The application changed or was sent already. Read it again.")
	}
	if gaps := a.missing(); len(gaps) > 0 {
		return Record{}, apperrors.Unprocessable("APPLICATION_INCOMPLETE", "Complete the application before you send it.").WithDetails(apperrors.Detail{Field: gaps[0], Code: "REQUIRED", Message: "Still missing."})
	}
	p, err := s.offered(ctx, a.PropertyID, in.PropertyVersion, "RENT")
	if err != nil {
		return Record{}, err
	}
	files := []ids.ID{}
	for _, e := range a.Content.Evidence {
		files = append(files, e.MediaID)
	}
	if err = s.lend(ctx, c.Account, files); err != nil {
		return Record{}, err
	}
	x := a.Content
	// The keys come from the draft, not from the request: a second attempt
	// after a lost answer finds the application that the first one made.
	base := remoteKey(c.Account, "application", a.ID.String(), itoa(a.Version))
	if p.Source == "COMPANY" {
		kind := x.Tenancy
		if kind == "" {
			kind = "RESIDENTIAL_LONG_TERM"
		}
		people := []map[string]any{}
		for _, q := range x.Applicants {
			people = append(people, compactBody(map[string]any{"role": q.Role, "display_name": q.Name, "relationship": q.Relationship, "employment_status": q.Employment, "declared_monthly_income_minor": q.IncomeMinor, "income_currency": q.Currency}))
		}
		return s.answer(ctx, c.Account, p, base, map[string]any{"kind": "APPLICATION", "option": kind, "statement": x.Statement, "evidence": files,
			"terms": map[string]any{"desired_move_in": x.MoveIn, "term_months": x.TermMonths, "occupants": x.Occupants, "has_pets": x.Pets, "applicants": people, "evidence_types": x.Evidence}})
	}
	people := []map[string]any{}
	for _, q := range x.Applicants {
		people = append(people, compactBody(map[string]any{"role": q.Role, "display_name": q.Name, "relationship": q.Relationship, "employment_status": q.Employment, "declared_monthly_income_minor": q.IncomeMinor, "income_currency": q.Currency, "customer_ref_id": q.Account}))
	}
	body := map[string]any{"listing_id": p.ListingID, "consent": true, "desired_move_in": x.MoveIn, "term_months": x.TermMonths, "occupants": x.Occupants, "participants": people}
	if x.Pets != nil {
		body["has_pets"] = *x.Pets
	}
	r, err := s.request(ctx, c.Account, "/applications", base, body)
	if err != nil {
		return r, err
	}
	for i, e := range x.Evidence {
		if err = s.call(ctx, c.Account, ids.Nil, "POST", personalPrefix+"/applications/"+r.SourceID.String()+"/evidence", remoteKey(c.Account, base, "evidence", itoa(int64(i))), map[string]any{"media_id": e.MediaID, "evidence_type": e.Type}, nil); err != nil {
			return r, err
		}
	}
	return r, nil
}

func (s *Service) submitted(ctx context.Context, tx pgx.Tx, c *Call, in SubmitInput, r Record) (Done[ApplicationPage], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[ApplicationPage]{}, err
	}
	rows, err := tx.Query(ctx, `UPDATE market_applications SET state='SUBMITTED',submitted_at=now(),record_id=$3,offer_version=$4,version=version+1,updated_at=now() WHERE id=$1 AND account_id=$2 AND state='DRAFT' RETURNING `+applicationFields, id, c.Account, r.ID, in.PropertyVersion)
	if err != nil {
		return Done[ApplicationPage]{}, err
	}
	a, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Application])
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.Conflict("VERSION_CONFLICT", "The application was sent already.")
	}
	if err != nil {
		return Done[ApplicationPage]{}, err
	}
	return done(ApplicationPage{Application: a, Missing: []string{}, Record: &r, Screening: screening}, "market.application.submitted", "market_application", id, map[string]any{"source": r.Source, "files": len(a.Content.Evidence)})
}
