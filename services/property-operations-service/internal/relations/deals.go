package relations

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Deal names one record of a customer.
type Deal struct {
	Source string `json:"source_domain"`
	Kind   string `json:"kind"`
	Record ids.ID `json:"record_id"`
}

type foundDeal struct {
	Property ids.ID
	Title    string
	State    string
}

var errNoDeal = apperrors.NotFound("RECORD_NOT_FOUND", "There is no such record with an owner or a company.")

func deal(ctx context.Context, q database.Querier, customer ids.ID, in Deal) (foundDeal, error) {
	var out foundDeal
	err := q.QueryRow(ctx, `SELECT property_id,left(coalesce(title,''),300),state FROM property_operations.deal_customer_records($1) WHERE source_domain=$2 AND kind=$3 AND id=$4 AND property_id IS NOT NULL`, customer, in.Source, in.Kind, in.Record).Scan(&out.Property, &out.Title, &out.State)
	if errors.Is(err, pgx.ErrNoRows) {
		err = errNoDeal
	}
	return out, err
}

// Step is one part of a purchase that the holder recorded.
type Step struct {
	Part      string     `json:"part"`
	ID        ids.ID     `json:"id"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	State     string     `json:"state"`
	StartsAt  *time.Time `json:"starts_at"`
	DueAt     *time.Time `json:"due_at"`
	Promised  *time.Time `json:"promised_at"`
	Amount    *int64     `json:"amount_minor"`
	Currency  *string    `json:"currency"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// Delay compares what was promised when the unit was allocated with what the
// holder expects now. Nothing here is a forecast of the platform.
type Delay struct {
	Promised *time.Time `json:"promised_at"`
	Expected *time.Time `json:"expected_at"`
	Days     int        `json:"late_days"`
}

// DealFile is a document that the holder shared for one deal.
type DealFile struct {
	ID        ids.ID     `json:"id"`
	Deal      Deal       `json:"deal" db:"-"`
	Source    string     `json:"-"`
	Kind      string     `json:"-"`
	Record    ids.ID     `json:"-"`
	Property  ids.ID     `json:"property_id"`
	Media     ids.ID     `json:"-"`
	Category  string     `json:"category"`
	Title     string     `json:"title"`
	ExpiresAt time.Time  `json:"expires_at"`
	Withdrawn *time.Time `json:"withdrawn_at"`
	Reads     int64      `json:"reads"`
	LastRead  *time.Time `json:"last_read_at"`
	CreatedAt time.Time  `json:"created_at"`
}

// Progress is what a customer follows about one deal.
type Progress struct {
	Steps []Step     `json:"steps"`
	Delay Delay      `json:"delay"`
	Files []DealFile `json:"files"`
	Room  *ids.ID    `json:"owner_data_room_id"`
}

var settled = []string{"CERTIFIED", "CONFIRMED", "SATISFIED", "WAIVED", "RESOLVED", "IMPLEMENTED"}

func lateness(steps []Step, now time.Time) (d Delay) {
	open := false
	for i := range steps {
		s := &steps[i]
		if s.Promised != nil && (d.Promised == nil || s.Promised.After(*d.Promised)) {
			d.Promised = s.Promised
		}
		if s.Part != "CONSTRUCTION" && s.Part != "CLOSING" {
			continue
		}
		if s.DueAt != nil && (d.Expected == nil || s.DueAt.After(*d.Expected)) {
			d.Expected = s.DueAt
		}
		open = open || !slices.Contains(settled, s.State)
	}
	if d.Promised == nil {
		return d
	}
	expected := *d.Promised
	if d.Expected != nil {
		expected = *d.Expected
	}
	if open && now.After(expected) {
		expected = now
	}
	day := func(t time.Time) time.Time { return t.UTC().Truncate(24 * time.Hour) }
	d.Days = max(0, int(day(expected).Sub(day(*d.Promised)).Hours()/24))
	return d
}

const dealFileFields = `f.id,f.source_domain,f.kind,f.record_id,f.property_id,f.media_id,f.category,f.title,f.expires_at,f.withdrawn_at,(SELECT count(*) FROM property_operations.deal_file_reads r WHERE r.file_id=f.id),(SELECT max(r.read_at) FROM property_operations.deal_file_reads r WHERE r.file_id=f.id),f.created_at`

func dealFiles(ctx context.Context, q database.Querier, where string, args ...any) ([]DealFile, error) {
	list, err := all[DealFile](ctx, q, `SELECT `+dealFileFields+` FROM property_operations.deal_files f WHERE `+where+` ORDER BY f.id DESC LIMIT 200`, args...)
	for i := range list {
		list[i].Deal = Deal{list[i].Source, list[i].Kind, list[i].Record}
	}
	return list, err
}

// DealProgress is one deal as its customer follows it.
func DealProgress(ctx context.Context, q database.Querier, customer ids.ID, in Deal, now time.Time) (Progress, error) {
	var out Progress
	_, err := deal(ctx, q, customer, in)
	if err == nil {
		out.Steps, err = all[Step](ctx, q, `SELECT * FROM property_operations.deal_steps($1,$2,$3) ORDER BY part,due_at NULLS LAST,id LIMIT 200`, in.Source, in.Kind, in.Record)
	}
	if err == nil {
		out.Files, err = dealFiles(ctx, q, `f.customer_id=$1 AND f.source_domain=$2 AND f.kind=$3 AND f.record_id=$4 AND f.withdrawn_at IS NULL AND f.expires_at>$5`, customer, in.Source, in.Kind, in.Record, now)
	}
	if err == nil && in.Source == "individual-owner" && in.Kind == "sale" {
		err = q.QueryRow(ctx, `SELECT (SELECT room FROM property_operations.owner_room($1,$2) LIMIT 1)`, customer, in.Record).Scan(&out.Room)
	}
	out.Delay = lateness(out.Steps, now)
	return out, err
}

// ReadDealFile lets the customer open a shared file, and keeps that they did.
func ReadDealFile(ctx context.Context, tx pgx.Tx, customer, id ids.ID, now time.Time) (ids.ID, error) {
	list, err := dealFiles(ctx, tx, `f.id=$1 AND f.customer_id=$2 AND f.withdrawn_at IS NULL AND f.expires_at>$3 AND EXISTS (SELECT FROM property_operations.deal_customer_records($2) d WHERE d.source_domain=f.source_domain AND d.kind=f.kind AND d.id=f.record_id)`, id, customer, now)
	if err == nil && len(list) == 0 {
		err = apperrors.NotFound("FILE_NOT_FOUND", "There is no such file, or it is no longer shared.")
	}
	if err != nil {
		return ids.Nil, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO property_operations.deal_file_reads(id,file_id,read_at) VALUES($1,$2,$3)`, ids.New(), id, now)
	return list[0].Media, err
}

// DealFileInput shares a file with the customer of one deal.
type DealFileInput struct {
	Kind      string    `json:"kind"`
	Record    ids.ID    `json:"record_id"`
	Property  ids.ID    `json:"property_id"`
	Media     ids.ID    `json:"media_id"`
	Category  string    `json:"category"`
	Title     string    `json:"title"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Domain is the side of Property Operations that the party speaks for.
func (p Party) Domain() string {
	if p.Org.IsZero() {
		return "individual-owner"
	}
	return "business-operations"
}

// heldDeal finds the customer of a deal at a place that the party holds.
func heldDeal(ctx context.Context, q database.Querier, p Party, kind string, record, property ids.ID) (ids.ID, error) {
	var customer ids.ID
	err := q.QueryRow(ctx, `SELECT c.customer FROM property_operations.deal_customer($1,$2,$3) c WHERE EXISTS (SELECT FROM property_operations.deal_customer_records(c.customer) d WHERE d.source_domain=$1 AND d.kind=$2 AND d.id=$3 AND d.property_id=$4)
 AND EXISTS (SELECT FROM property_operations.place_holder($1,$4) h WHERE h.account_id=$5 OR h.organisation_id=$6) LIMIT 1`, p.Domain(), kind, record, property, p.Account, p.Org).Scan(&customer)
	if errors.Is(err, pgx.ErrNoRows) {
		err = errNoDeal
	}
	return customer, err
}

// ShareDealFile adds a document to a deal.
func ShareDealFile(ctx context.Context, tx pgx.Tx, p Party, in DealFileInput, now time.Time) (DealFile, ids.ID, error) {
	in.Title = strings.TrimSpace(in.Title)
	if !slices.Contains([]string{"TITLE", "SURVEY", "PLANNING", "VALUATION", "INSPECTION", "TAX", "LEGAL", "FINANCIAL", "SPECIFICATION", "PROGRESS", "OTHER"}, in.Category) || len(in.Title) < 3 || len(in.Title) > 200 {
		return DealFile{}, ids.Nil, apperrors.InvalidRequest("Name the category and a title of 3 to 200 characters.")
	}
	if !in.ExpiresAt.After(now) || in.ExpiresAt.After(now.AddDate(1, 0, 0)) {
		return DealFile{}, ids.Nil, apperrors.InvalidRequest("A file is shared until a date within one year.")
	}
	customer, err := heldDeal(ctx, tx, p, in.Kind, in.Record, in.Property)
	if err != nil {
		return DealFile{}, ids.Nil, err
	}
	id := ids.New()
	_, err = tx.Exec(ctx, `INSERT INTO property_operations.deal_files(id,source_domain,kind,record_id,property_id,customer_id,media_id,category,title,expires_at,shared_by,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		id, p.Domain(), in.Kind, in.Record, in.Property, customer, in.Media, in.Category, in.Title, in.ExpiresAt, p.Actor, now)
	if database.IsUniqueViolation(err, "deal_files_once") {
		err = apperrors.Conflict("ALREADY_SHARED", "This file is already shared with this customer.")
	}
	if err != nil {
		return DealFile{}, ids.Nil, err
	}
	list, err := dealFiles(ctx, tx, `f.id=$1`, id)
	if err != nil {
		return DealFile{}, ids.Nil, err
	}
	return list[0], customer, nil
}

const heldHere = `EXISTS (SELECT FROM property_operations.place_holder(%s.source_domain,%s.property_id) h WHERE h.account_id=$1 OR h.organisation_id=$2)`

func heldAt(alias string) string { return strings.ReplaceAll(heldHere, "%s", alias) }

// BuildingFile is a paper of a finished building that came with the place.
type BuildingFile struct {
	Source          string
	Property, Media ids.ID
}

// FindBuildingFile finds a paper that the passport lists for whoever holds
// the place today. The buyer agreed to hand over the documents; a former
// holder and a holder without that consent find nothing.
func FindBuildingFile(ctx context.Context, q database.Querier, p Party, id ids.ID) (BuildingFile, error) {
	f := BuildingFile{Source: string(p.Domain())}
	var media *ids.ID
	err := q.QueryRow(ctx, `SELECT a.held_property,f.media_id FROM property_operations.customer_project_files f JOIN property_operations.customer_projects p ON p.id=f.project_id JOIN property_operations.acquisitions a ON a.id=p.acquisition_id
 WHERE f.id=$3 AND f.state='LIVE' AND f.kind IN ('SURVEY','DESIGN','STRUCTURAL','APPROVAL','SOIL','ENVIRONMENT','CERTIFICATE','WARRANTY','MANUAL') AND p.state='COMPLETED' AND a.held_origin=CASE $4 WHEN 'individual-owner' THEN 'OWNER' ELSE 'BUSINESS' END
 AND EXISTS (SELECT FROM property_operations.place_holder($4,a.held_property) h WHERE h.account_id=$1 OR h.organisation_id=$2)
 AND EXISTS (SELECT FROM property_operations.property_claims c JOIN property_operations.acquisition_consents k ON k.id=c.consent_id WHERE c.acquisition_id=a.id AND c.state='ATTACHED' AND k.documents)`, p.Account, p.Org, id, f.Source).Scan(&f.Property, &media)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return f, apperrors.NotFound("FILE_NOT_FOUND", "There is no such file.")
	case err != nil:
		return f, err
	case media == nil:
		return f, apperrors.Conflict("SIGNED_REPORT", "This is a signed professional report. Open it among the passport's components.")
	}
	f.Media = *media
	return f, nil
}

// SharedDealFiles are the files that a holder shared about a property, with
// how often and when they were read.
func SharedDealFiles(ctx context.Context, q database.Querier, p Party, property ids.ID) ([]DealFile, error) {
	return dealFiles(ctx, q, heldAt("f")+` AND f.property_id=$3`, p.Account, p.Org, property)
}

// SharedDealFile is one of them.
func SharedDealFile(ctx context.Context, q database.Querier, p Party, id ids.ID) (DealFile, error) {
	list, err := dealFiles(ctx, q, heldAt("f")+` AND f.id=$3`, p.Account, p.Org, id)
	if err == nil && len(list) == 0 {
		err = apperrors.NotFound("FILE_NOT_FOUND", "There is no such file.")
	}
	if err != nil {
		return DealFile{}, err
	}
	return list[0], nil
}

// WithdrawDealFile ends the sharing of a file.
func WithdrawDealFile(ctx context.Context, tx pgx.Tx, p Party, id ids.ID, now time.Time) (DealFile, ids.ID, error) {
	var customer ids.ID
	err := tx.QueryRow(ctx, `UPDATE property_operations.deal_files f SET withdrawn_at=$4 WHERE `+heldAt("f")+` AND f.id=$3 AND f.withdrawn_at IS NULL RETURNING f.customer_id`, p.Account, p.Org, id, now).Scan(&customer)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("FILE_NOT_FOUND", "There is no such shared file.")
	}
	if err != nil {
		return DealFile{}, ids.Nil, err
	}
	out, err := SharedDealFile(ctx, tx, p, id)
	return out, customer, err
}

// ---------------------------------------------------------------- remedies

// Remedy is what a customer asks for when a promise is not kept.
type Remedy struct {
	ID        ids.ID          `json:"id"`
	Source    string          `json:"source_domain"`
	Kind      string          `json:"kind"`
	Record    ids.ID          `json:"record_id"`
	Property  ids.ID          `json:"property_id"`
	Title     string          `json:"title"`
	Reason    string          `json:"reason"`
	Wanted    string          `json:"wanted"`
	Statement string          `json:"statement"`
	Facts     json.RawMessage `json:"facts"`
	// Qualifies says whether the recorded facts show the reason. Without
	// them the holder can still agree.
	Qualifies bool          `json:"facts_support_it"`
	State     string        `json:"state"`
	Answer    string        `json:"answer"`
	Amount    *int64        `json:"amount_minor"`
	Currency  *string       `json:"currency"`
	DueOn     *time.Time    `json:"due_on"`
	Reference string        `json:"reference"`
	AnswerBy  time.Time     `json:"answer_by"`
	Version   int64         `json:"version"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
	History   []RemedyEvent `json:"history" db:"-"`
}

// RemedyEvent is one step of a remedy.
type RemedyEvent struct {
	By     string    `json:"by"`
	Action string    `json:"action"`
	Note   string    `json:"note"`
	At     time.Time `json:"at"`
}

const remedyFields = `v.id,v.source_domain,v.kind,v.record_id,v.property_id,v.title,v.reason,v.wanted,v.statement,v.facts,v.qualifies,v.state,v.answer,v.amount_minor,v.currency,v.due_on::timestamptz,v.reference,v.answer_by,v.version,v.created_at,v.updated_at`

func remedies(ctx context.Context, q database.Querier, where string, args ...any) ([]Remedy, error) {
	list, err := all[Remedy](ctx, q, `SELECT `+remedyFields+` FROM property_operations.remedies v WHERE `+where+` ORDER BY v.id DESC LIMIT 200`, args...)
	for i := range list {
		if err == nil {
			list[i].History, err = all[RemedyEvent](ctx, q, `SELECT actor_role,action,note,created_at FROM property_operations.remedy_events WHERE remedy_id=$1 ORDER BY id`, list[i].ID)
		}
	}
	return list, err
}

// Remedies are those of a customer, or those of a property that a holder has.
func Remedies(ctx context.Context, q database.Querier, p Party, property ids.ID) ([]Remedy, error) {
	if p.Side == Customer {
		return remedies(ctx, q, `v.customer_id=$1`, p.Actor)
	}
	return remedies(ctx, q, heldAt("v")+` AND v.property_id=$3`, p.Account, p.Org, property)
}

// FindRemedy is one of them.
func FindRemedy(ctx context.Context, q database.Querier, p Party, id ids.ID) (Remedy, error) {
	var list []Remedy
	var err error
	if p.Side == Customer {
		list, err = remedies(ctx, q, `v.customer_id=$1 AND v.id=$2`, p.Actor, id)
	} else {
		list, err = remedies(ctx, q, heldAt("v")+` AND v.id=$3`, p.Account, p.Org, id)
	}
	if err == nil && len(list) == 0 {
		err = apperrors.NotFound("REMEDY_NOT_FOUND", "There is no such request.")
	}
	if err != nil {
		return Remedy{}, err
	}
	return list[0], nil
}

func remedyEvent(ctx context.Context, tx pgx.Tx, id ids.ID, p Party, action, note string, now time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO property_operations.remedy_events(id,remedy_id,actor_role,actor_id,action,note,created_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, ids.New(), id, p.Side, p.Actor, action, note, now)
	return err
}

// RemedyInput asks for a remedy.
type RemedyInput struct {
	Deal
	Reason    string `json:"reason"`
	Wanted    string `json:"wanted"`
	Statement string `json:"statement"`
}

// graceDays is how late a completion may be before the facts alone support a
// remedy. What was agreed in the contract stands apart from it.
const graceDays = 30

// AskRemedy freezes the facts and asks the holder, who has 14 days.
func AskRemedy(ctx context.Context, tx pgx.Tx, p Party, in RemedyInput, now time.Time) (Remedy, error) {
	in.Statement = strings.TrimSpace(in.Statement)
	if !slices.Contains([]string{"DELAY", "VARIATION", "CANCELLATION", "UNMET_CONDITION"}, in.Reason) || !slices.Contains([]string{"REFUND", "COMPENSATION", "NEW_DATE", "OTHER_UNIT", "REPAIR", "CANCEL_WITH_REFUND"}, in.Wanted) || len(in.Statement) < 10 || len(in.Statement) > 2000 {
		return Remedy{}, apperrors.InvalidRequest("Name the reason and what you want, and explain it in 10 to 2000 characters.")
	}
	d, err := deal(ctx, tx, p.Actor, in.Deal)
	if err != nil {
		return Remedy{}, err
	}
	if !slices.Contains([]string{"sale", "sale_transaction", "land_transaction", "development_allocation", "tenancy", "shortlet"}, in.Kind) {
		return Remedy{}, apperrors.Conflict("NO_REMEDY", "A remedy belongs to a purchase, a reserved unit, a lease or a stay.")
	}
	progress, err := DealProgress(ctx, tx, p.Actor, in.Deal, now)
	if err != nil {
		return Remedy{}, err
	}
	variations, unmet := 0, 0
	for _, s := range progress.Steps {
		if s.Part == "VARIATION" {
			variations++
		}
		if s.Part == "CONDITION" && s.State == "ISSUE_FOUND" || s.State == "FAILED" || s.State == "REJECTED" {
			unmet++
		}
	}
	ended := slices.Contains([]string{"CANCELLED", "RELEASED", "FALLEN_THROUGH", "FAILED", "WITHDRAWN"}, d.State)
	qualifies := in.Reason == "DELAY" && progress.Delay.Days > graceDays || in.Reason == "VARIATION" && variations > 0 || in.Reason == "UNMET_CONDITION" && unmet > 0 || in.Reason == "CANCELLATION" && ended
	facts, err := json.Marshal(map[string]any{"record_state": d.State, "delay": progress.Delay, "grace_days": graceDays, "approved_variations": variations, "unmet_conditions": unmet, "recorded_at": now.UTC()})
	if err != nil {
		return Remedy{}, err
	}
	id := ids.New()
	_, err = tx.Exec(ctx, `INSERT INTO property_operations.remedies(id,source_domain,kind,record_id,property_id,customer_id,title,reason,wanted,statement,facts,qualifies,answer_by,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$14)`,
		id, in.Source, in.Kind, in.Record, d.Property, p.Actor, d.Title, in.Reason, in.Wanted, in.Statement, facts, qualifies, now.AddDate(0, 0, 14), now)
	if database.IsUniqueViolation(err, "remedies_open") {
		err = apperrors.Conflict("ALREADY_OPEN", "You already asked for a remedy for this reason.")
	}
	if err == nil {
		err = remedyEvent(ctx, tx, id, p, "ASKED", in.Statement, now)
	}
	if err != nil {
		return Remedy{}, err
	}
	return FindRemedy(ctx, tx, p, id)
}

// RemedyStep is what either side does next.
type RemedyStep struct {
	Version   int64  `json:"version"`
	Action    string `json:"action"`
	Note      string `json:"note"`
	Amount    *int64 `json:"amount_minor"`
	Currency  string `json:"currency"`
	DueOn     string `json:"due_on"`
	Reference string `json:"reference"`
}

// remedyMoves are the allowed steps: from which states, and to which.
var remedyMoves = map[string]struct {
	from []string
	to   string
}{
	"HOLDER OFFER":      {[]string{"ASKED", "OFFERED"}, "OFFERED"},
	"HOLDER REFUSE":     {[]string{"ASKED", "OFFERED"}, "REFUSED"},
	"CUSTOMER ACCEPT":   {[]string{"OFFERED"}, "ACCEPTED"},
	"HOLDER DONE":       {[]string{"ACCEPTED"}, "DONE"},
	"CUSTOMER CONFIRM":  {[]string{"DONE"}, "CONFIRMED"},
	"CUSTOMER WITHDRAW": {[]string{"ASKED", "OFFERED", "REFUSED"}, "WITHDRAWN"},
	// A platform case follows in Marketplace. A silent holder can be passed
	// over once the time to answer is over.
	"CUSTOMER ESCALATE": {[]string{"ASKED", "OFFERED", "REFUSED", "ACCEPTED", "DONE"}, "ESCALATED"},
}

// StepRemedy moves a remedy on.
func StepRemedy(ctx context.Context, tx pgx.Tx, p Party, id ids.ID, in RemedyStep, now time.Time) (Remedy, ids.ID, error) {
	in.Note, in.Reference = strings.TrimSpace(in.Note), strings.TrimSpace(in.Reference)
	move, ok := remedyMoves[p.Side+" "+in.Action]
	if !ok || len(in.Note) > 2000 || len(in.Reference) > 200 {
		return Remedy{}, ids.Nil, apperrors.InvalidRequest("Choose a step that this side can take.")
	}
	if _, err := tx.Exec(ctx, `SELECT FROM property_operations.remedies WHERE id=$1 FOR UPDATE`, id); err != nil {
		return Remedy{}, ids.Nil, err
	}
	v, err := FindRemedy(ctx, tx, p, id)
	if err != nil {
		return Remedy{}, ids.Nil, err
	}
	if v.Version != in.Version {
		return Remedy{}, ids.Nil, apperrors.Conflict("REMEDY_CHANGED", "Read the request again.")
	}
	if !slices.Contains(move.from, v.State) || in.Action == "ESCALATE" && v.State == "ASKED" && now.Before(v.AnswerBy) {
		return Remedy{}, ids.Nil, apperrors.Conflict("STEP_NOT_POSSIBLE", "This cannot be done with the request now.")
	}
	amount, currency, due, reference := v.Amount, v.Currency, v.DueOn, v.Reference
	answer := v.Answer
	switch in.Action {
	case "OFFER":
		amount, currency, due = in.Amount, nil, nil
		if in.Amount != nil {
			currency = &in.Currency
		}
		money := slices.Contains([]string{"REFUND", "COMPENSATION", "CANCEL_WITH_REFUND"}, v.Wanted)
		if in.Amount != nil && (*in.Amount < 1 || len(in.Currency) != 3) || in.Amount == nil && in.DueOn == "" && money {
			return Remedy{}, ids.Nil, apperrors.InvalidRequest("Offer an amount with its currency, or a date.")
		}
		if in.DueOn != "" {
			day, e := time.Parse(time.DateOnly, in.DueOn)
			if e != nil || day.Before(now.AddDate(0, 0, -1)) {
				return Remedy{}, ids.Nil, apperrors.InvalidRequest("Name a date that is not over.")
			}
			due = &day
		}
		fallthrough
	case "REFUSE":
		if len(in.Note) < 10 {
			return Remedy{}, ids.Nil, apperrors.InvalidRequest("Explain it in at least 10 characters.")
		}
		answer = in.Note
	case "DONE":
		if len(in.Reference) < 3 {
			return Remedy{}, ids.Nil, apperrors.InvalidRequest("Name the refund or the document that shows it.")
		}
		reference = in.Reference
	}
	var customer ids.ID
	if err = tx.QueryRow(ctx, `UPDATE property_operations.remedies SET state=$2,answer=$3,amount_minor=$4,currency=$5,due_on=$6::timestamptz::date,reference=$7,updated_at=$8,version=version+1 WHERE id=$1 RETURNING customer_id`, id, move.to, answer, amount, currency, due, reference, now).Scan(&customer); err != nil {
		return Remedy{}, ids.Nil, err
	}
	if err = remedyEvent(ctx, tx, id, p, in.Action, in.Note, now); err != nil {
		return Remedy{}, ids.Nil, err
	}
	out, err := FindRemedy(ctx, tx, p, id)
	return out, customer, err
}

// Slot is a time that the owner opened for visits.
type Slot struct {
	ID       ids.ID    `json:"id"`
	Mode     string    `json:"mode"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Left     int       `json:"places_left"`
}

// Slots are the open times of a published listing.
func Slots(ctx context.Context, q database.Querier, listing ids.ID) ([]Slot, error) {
	return all[Slot](ctx, q, `SELECT * FROM property_operations.open_slots($1)`, listing)
}
