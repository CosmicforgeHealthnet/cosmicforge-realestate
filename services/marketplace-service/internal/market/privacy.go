package market

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/apischema"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// consent records what a person agreed to. The notice is the text they read.
func consent(ctx context.Context, tx pgx.Tx, account ids.ID, purpose, audience, subject string, id *ids.ID, data []string, notice string, until *time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO market_consents(id,account_id,purpose,audience,subject_kind,subject_id,data,notice,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, ids.New(), account, purpose, audience, subject, id, append([]string{}, data...), notice, until)
	return err
}

// Consent is one agreement of a person.
type Consent struct {
	ID          ids.ID     `json:"id"`
	Purpose     string     `json:"purpose"`
	Audience    string     `json:"audience"`
	SubjectKind string     `json:"subject_kind"`
	SubjectID   *ids.ID    `json:"subject_id"`
	Data        []string   `json:"data"`
	Notice      string     `json:"notice"`
	State       string     `json:"state"`
	GivenAt     time.Time  `json:"given_at"`
	ExpiresAt   *time.Time `json:"expires_at"`
	WithdrawnAt *time.Time `json:"withdrawn_at"`
}

func (s *Service) consents(ctx context.Context, c *Call) (Page[Consent], error) {
	list, err := s.consentList(ctx, s.RT.Pool, c.Account, nil)
	return pageOf(list), err
}

func (s *Service) consentList(ctx context.Context, q database.Querier, account ids.ID, id *ids.ID) ([]Consent, error) {
	rows, err := q.Query(ctx, `SELECT id,purpose,audience,subject_kind,subject_id,data,notice,CASE WHEN withdrawn_at IS NOT NULL THEN 'WITHDRAWN' WHEN expires_at<=now() THEN 'EXPIRED' ELSE 'GIVEN' END,given_at,expires_at,withdrawn_at FROM market_consents WHERE account_id=$1 AND ($2::uuid IS NULL OR id=$2) ORDER BY id DESC LIMIT 200`, account, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Consent])
}

func (s *Service) withdrawConsent(ctx context.Context, tx pgx.Tx, c *Call, _ None) (Done[Consent], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[Consent]{}, err
	}
	var subject string
	var target *ids.ID
	err = tx.QueryRow(ctx, `UPDATE market_consents SET withdrawn_at=coalesce(withdrawn_at,now()) WHERE id=$1 AND account_id=$2 RETURNING subject_kind,subject_id`, id, c.Account).Scan(&subject, &target)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("NOT_FOUND", "This does not exist.")
	}
	if err != nil {
		return Done[Consent]{}, err
	}
	if subject == "trust_share" && target != nil {
		if _, err = tx.Exec(ctx, `UPDATE market_trust_shares SET revoked_at=coalesce(revoked_at,now()) WHERE id=$1 AND account_id=$2`, *target, c.Account); err != nil {
			return Done[Consent]{}, err
		}
	}
	list, err := s.consentList(ctx, tx, c.Account, &id)
	if err != nil {
		return Done[Consent]{}, err
	}
	return done(list[0], "market.consent.withdrawn", "consent", id, map[string]any{"purpose": list[0].Purpose})
}

// Notice says which information is used, why and for how long.
type Notice struct {
	Topic   string   `json:"topic"`
	Data    []string `json:"data"`
	Why     string   `json:"why"`
	Readers []string `json:"readers"`
	Kept    string   `json:"kept"`
}

// notices are the privacy explanations of each part (requirement 26.04).
// The periods are the platform's settings and are checked by its lawyers
// before the service opens (docs, external activation register).
var notices = []Notice{
	{"ACCOUNT", []string{"name", "email", "phone"}, "To sign you in, to reach you and to protect the account.", []string{"you", "platform staff who handle your case"}, "While the account is open, then the period that the law requires."},
	{"SEARCH_AND_SAVED_PLACES", []string{"saved places", "searches", "recent views"}, "To show and to alert what you look for. Suggestions use fixed rules. You can switch them off.", []string{"you"}, "Until you delete them; recent views at most 50."},
	{"RENTAL_APPLICATION", []string{"names and roles of the people who move in", "stated income", "evidence you attach"}, "So that the owner or the company can decide whether to let to you, and write the agreement with the right people.", []string{"the owner or the company you apply to", "their appointed manager"}, "While the application or the lease is open, then the period that the law requires."},
	{"IDENTITY_CHECK", []string{"identity document", "photograph"}, "To check that you are who you say you are before a commitment.", []string{"the Verification service and its reviewers"}, "Until the check expires, then the required period. Others only see the result."},
	{"PURCHASE", []string{"name", "offer", "proof of funds", "evidence for conditions"}, "To agree and to complete a sale, and to keep its record.", []string{"the seller and their representatives", "professionals you appoint", "reviewers of the transfer"}, "The required period after completion. The record of the property stays with the property."},
	{"STAY", []string{"names of guests", "dates", "arrival information"}, "To prepare and to give the stay.", []string{"the host or hotel"}, "The required period after departure."},
	{"PAYMENT", []string{"amount", "reference", "result"}, "To collect, to reconcile and to refund. Card details never reach us.", []string{"the Payment service and its provider", "the beneficiary"}, "The period that accounting law requires."},
	{"SAFETY_AND_DISPUTES", []string{"your report", "evidence"}, "To protect people and to decide a dispute.", []string{"platform staff who decide", "the other party when an answer is needed, without your contact"}, "While the case is open, then the required period."},
	{"COMMUNICATION", []string{"messages", "delivery results"}, "To keep the conversation with the matter it belongs to.", []string{"the people in the conversation"}, "As long as the matter it belongs to."},
}

func (s *Service) privacyNotices(ctx context.Context, _ *Call) (Page[Notice], error) {
	return pageOf(notices), nil
}

// PrivacyInput asks for a privacy right.
type PrivacyInput struct {
	Right     string `json:"right" schema:"required,enum=INCIDENT|ACCESS|CORRECTION|PORTABILITY|DELETION|OBJECTION"`
	Statement string `json:"statement" schema:"required,min=10,max=4000"`
}

func (s *Service) privacyRequest(ctx context.Context, tx pgx.Tx, c *Call, in PrivacyInput) (Done[CasePage], error) {
	out, err := s.openCase(ctx, tx, c.Account, newCase{area: "PRIVACY", category: in.Right, subject: "account", subjectID: &c.Account, statement: in.Statement})
	if err != nil {
		return Done[CasePage]{}, err
	}
	return done(out, "market.privacy.requested", "market_case", out.Case.ID, map[string]any{"right": in.Right})
}

// exports lists what a person receives: every table that holds something
// about them, without secrets, other people's data or internal notes.
var exports = []struct{ name, sql string }{
	{"account", `SELECT jsonb_build_object('id',id,'email',email,'phone',phone,'display_name',display_name,'status',status,'created_at',created_at) FROM domain_accounts WHERE id=$1`},
	{"preferences", `SELECT to_jsonb(x)-'account_id' FROM market_preferences x WHERE account_id=$1`},
	{"saved_places", `SELECT jsonb_build_object('property_id',x.property_id,'title',p.title,'note',x.note,'created_at',x.created_at) FROM market_saved_properties x JOIN market_properties p ON p.id=x.property_id WHERE x.account_id=$1`},
	{"saved_searches", `SELECT jsonb_build_object('name',name,'filters',filters,'alerts',alerts,'created_at',created_at) FROM market_saved_searches WHERE account_id=$1`},
	{"recent", `SELECT jsonb_build_object('kind',kind,'property_id',property_id,'filters',filters,'seen_at',seen_at) FROM market_recent WHERE account_id=$1`},
	{"transactions", `SELECT jsonb_build_object('id',id,'family',family,'state',state,'title',title,'starts_at',starts_at,'ends_at',ends_at,'amount_minor',amount_minor,'currency',currency,'created_at',created_at,'changed_at',changed_at) FROM market_records WHERE account_id=$1`},
	{"applications", `SELECT jsonb_build_object('id',id,'property_id',property_id,'state',state,'content',content,'submitted_at',submitted_at) FROM market_applications WHERE account_id=$1 AND state<>'DISCARDED'`},
	{"stays", `SELECT jsonb_build_object('id',id,'date_from',date_from,'date_to',date_to,'amount_minor',amount_minor,'currency',currency,'state',state,'created_at',created_at) FROM checkouts WHERE account_id=$1`},
	{"trust_items", `SELECT jsonb_build_object('id',id,'kind',kind,'title',title,'issuer',issuer,'facts',facts,'basis',basis,'state',state,'decision_basis',decision_basis,'expires_at',expires_at,'referee_name',referee_name,'referee_answer',referee_answer) FROM market_trust_items WHERE account_id=$1`},
	{"trust_shares", `SELECT jsonb_build_object('id',id,'recipient',recipient,'purpose',purpose,'expires_at',expires_at,'revoked_at',revoked_at) FROM market_trust_shares WHERE account_id=$1`},
	{"consents", `SELECT to_jsonb(x)-'account_id' FROM market_consents x WHERE account_id=$1`},
	{"cases", `SELECT jsonb_build_object('reference',reference,'area',area,'category',category,'state',state,'statement',statement,'outcome',outcome,'decision',decision,'created_at',created_at) FROM market_cases WHERE account_id=$1`},
	{"groups", `SELECT jsonb_build_object('name',c.name,'kind',c.kind,'role',m.role,'state',m.state,'joined_at',m.joined_at) FROM market_circle_members m JOIN market_circles c ON c.id=m.circle_id WHERE m.account_id=$1`},
	{"group_messages", `SELECT jsonb_build_object('body',body,'created_at',created_at) FROM market_circle_messages WHERE author_id=$1`},
	{"utilities", `SELECT jsonb_build_object('id',id,'kind',kind,'supplier',supplier,'billing',billing,'created_at',created_at) FROM market_utilities WHERE account_id=$1`},
	{"settings", `SELECT to_jsonb(x)-'account_id' FROM market_settings x WHERE account_id=$1`},
	{"deposit_protections", `SELECT to_jsonb(x)-'account_id' FROM market_deposit_keepers x WHERE account_id=$1`},
	{"safety_shares", `SELECT to_jsonb(x)-'account_id'-'token_hash' FROM market_safety_shares x WHERE account_id=$1`},
	{"partner_requests", `SELECT jsonb_build_object('id',r.id,'product',p.title,'amount_minor',r.amount_minor,'months',r.months,'scopes',r.scopes,'consent_version',r.consent_version,'consent_at',r.consent_at,'consent_ended_at',r.consent_ended_at,'state',r.state,'created_at',r.created_at) FROM market_partner_requests r JOIN market_partner_products p ON p.id=r.product_id WHERE r.account_id=$1`},
	{"rewards", `SELECT jsonb_build_object('points',points,'kind',kind,'note',note,'created_at',created_at) FROM market_reward_entries WHERE account_id=$1`},
	{"alerts", `SELECT jsonb_build_object('kind',kind,'title',title,'created_at',created_at,'read_at',read_at) FROM market_alerts WHERE account_id=$1`},
}

// Export is a person's own information in a form that other software reads.
type Export struct {
	Format string                       `json:"format"`
	MadeAt time.Time                    `json:"made_at"`
	Data   map[string][]json.RawMessage `json:"data"`
	Others string                       `json:"held_elsewhere"`
}

const exportRows = 5000

func (s *Service) export(ctx context.Context, c *Call) (Export, error) {
	out := Export{Format: "ownesto-marketplace-export/1", MadeAt: s.RT.Now().UTC(), Data: map[string][]json.RawMessage{}, Others: "Agreements, payments and documents are held by the services that made them. Open them through your transactions, or ask by a privacy request."}
	for _, x := range exports {
		rows, err := s.RT.Pool.Query(ctx, `SELECT * FROM (`+x.sql+`) x LIMIT $2`, c.Account, exportRows)
		if err != nil {
			return out, err
		}
		list, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
		if err != nil {
			return out, err
		}
		out.Data[x.name] = append([]json.RawMessage{}, list...)
	}
	_, err := s.RT.Audit.Record(ctx, s.RT.Pool, audit.Event{Action: "market.privacy.exported", TargetType: "account", TargetID: c.Account})
	return out, err
}

// ---------------------------------------------------------------- closure

// Obligation is something that is still open.
type Obligation struct {
	Kind     string  `json:"kind"`
	Count    int64   `json:"count"`
	RecordID *ids.ID `json:"example_record_id"`
	Blocks   bool    `json:"blocks_closure"`
	Do       string  `json:"what_to_do"`
}

// ClosurePage says what stands between a person and the end of the account.
type ClosurePage struct {
	State       string       `json:"state"`
	CanClose    bool         `json:"can_close"`
	Obligations []Obligation `json:"obligations"`
	ClosesAt    *time.Time   `json:"closes_at"`
	Kept        []string     `json:"what_is_kept"`
	Export      string       `json:"export"`
	Version     int64        `json:"version"`
}

const closureDays = 30

var kept = []string{"Receipts, agreements and records of completed transactions, for the period that the law requires.", "Open disputes until they are decided.", "Your Ownesto ID, as used. It is never given to anybody else.", "The record of a property stays with the property."}

func (s *Service) obligations(ctx context.Context, q database.Querier, account ids.ID) ([]Obligation, error) {
	rows, err := q.Query(ctx, `WITH r AS (SELECT * FROM market_records WHERE account_id=$1 AND ended_access_at IS NULL AND NOT state=ANY(`+closed+`))
 SELECT * FROM (
 SELECT CASE WHEN family IN ('INQUIRY','VIEWING','APPLICATION','RENTAL_OFFER','PURCHASE_OFFER','LETTER_OF_INTENT') THEN 'OPEN_REQUESTS' WHEN family IN ('TENANCY','AGREEMENT','COMMERCIAL_LEASE','DEPOSIT','MOVE_IN','MOVE_OUT','RENEWAL','NOTICE','RENT','ACCESS') THEN 'AGREEMENTS' WHEN family IN ('PURCHASE','LAND','RESERVATION','CONDITION','MILESTONE','DEFECT') THEN 'PURCHASES' WHEN family IN ('STAY','STAY_EXTENSION') THEN 'STAYS' ELSE 'DISPUTES_AND_REPAIRS' END AS kind,
  count(*) AS n,(array_agg(id ORDER BY changed_at DESC))[1] AS example FROM r GROUP BY 1
 UNION ALL SELECT 'STAYS_BOOKED',count(*),NULL FROM checkouts WHERE account_id=$1 AND state IN ('HELD','PAYMENT_PENDING','CONFIRMED') HAVING count(*)>0
 UNION ALL SELECT 'PAYMENTS_IN_PROGRESS',count(*),NULL FROM commerce_collections p JOIN commerce_checkouts k ON k.id=p.checkout_id WHERE k.account_id=$1 AND k.state='HELD' HAVING count(*)>0
 UNION ALL SELECT 'CASES',count(*),NULL FROM market_cases WHERE account_id=$1 AND state IN ('OPEN','IN_REVIEW','INFORMATION_NEEDED','APPEALED') AND area IN ('DISPUTE','SAFETY','FRAUD','UTILITY') HAVING count(*)>0
 UNION ALL SELECT 'SHARED_COSTS',count(*),NULL FROM market_expense_shares h JOIN market_circle_members m ON m.id=h.member_id JOIN market_expenses e ON e.id=h.expense_id WHERE m.account_id=$1 AND h.settled_minor<h.amount_minor AND NOT EXISTS (SELECT 1 FROM market_expenses x WHERE x.corrects_id=e.id) HAVING count(*)>0
 UNION ALL SELECT 'GROUPS_YOU_MANAGE',count(*),NULL FROM market_circle_members m JOIN market_circles c ON c.id=m.circle_id AND c.closed_at IS NULL WHERE m.account_id=$1 AND m.state='ACTIVE' AND m.role='ORGANISER' AND EXISTS (SELECT 1 FROM market_circle_members o WHERE o.circle_id=c.id AND o.state='ACTIVE' AND o.account_id<>$1) HAVING count(*)>0
 ) z ORDER BY 1`, account)
	if err != nil {
		return nil, err
	}
	out := []Obligation{}
	todo := map[string]string{"OPEN_REQUESTS": "Withdraw or cancel them under your transactions.", "AGREEMENTS": "Give notice and complete the move-out and the deposit first.", "PURCHASES": "Complete the purchase, or withdraw as its terms allow.", "STAYS": "Finish or cancel the stay.", "STAYS_BOOKED": "Finish or cancel the stay.",
		"PAYMENTS_IN_PROGRESS": "Wait for the result of the payment or of the refund.", "CASES": "Wait for the decision, or withdraw the case.", "SHARED_COSTS": "Settle your part with the group. This does not stop the closure.", "GROUPS_YOU_MANAGE": "Give MANAGE to somebody else, or close the group.", "DISPUTES_AND_REPAIRS": "Wait until the dispute or the repair is finished."}
	for rows.Next() {
		var o Obligation
		if err = rows.Scan(&o.Kind, &o.Count, &o.RecordID); err != nil {
			return nil, err
		}
		o.Blocks, o.Do = o.Kind != "SHARED_COSTS", todo[o.Kind]
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Service) closurePage(ctx context.Context, q database.Querier, account ids.ID) (ClosurePage, error) {
	out := ClosurePage{State: "NONE", Kept: kept, Export: "/privacy/export"}
	err := q.QueryRow(ctx, `SELECT state,closes_at,version FROM market_closures WHERE account_id=$1 ORDER BY id DESC LIMIT 1`, account).Scan(&out.State, &out.ClosesAt, &out.Version)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	if out.State == "CANCELLED" {
		out.State, out.ClosesAt = "NONE", nil
	}
	if out.Obligations, err = s.obligations(ctx, q, account); err != nil {
		return out, err
	}
	out.CanClose = !slices.ContainsFunc(out.Obligations, func(o Obligation) bool { return o.Blocks })
	return out, nil
}

func (s *Service) readClosure(ctx context.Context, c *Call) (ClosurePage, error) {
	if _, err := s.fresh(ctx, c.Account, true); err != nil {
		return ClosurePage{}, err
	}
	return s.closurePage(ctx, s.RT.Pool, c.Account)
}

// ClosureInput asks to close the account.
type ClosureInput struct {
	Confirm string `json:"confirm" schema:"required,enum=CLOSE_MY_ACCOUNT"`
	Reason  string `json:"reason" schema:"max=1000"`
}

// closureReady reads every open matter again before a closure is accepted.
func (s *Service) closureReady(ctx context.Context, c *Call, _ ClosureInput, _ string) (None, error) {
	if err := s.confirmed(ctx, c); err != nil {
		return None{}, err
	}
	current, err := s.fresh(ctx, c.Account, true)
	if err == nil && !current {
		err = apperrors.Unavailable("Your open agreements cannot be checked now. Try again later.")
	}
	return None{}, err
}

func (s *Service) requestClosure(ctx context.Context, tx pgx.Tx, c *Call, in ClosureInput, _ None) (Done[ClosurePage], error) {
	page, err := s.closurePage(ctx, tx, c.Account)
	if err != nil {
		return Done[ClosurePage]{}, err
	}
	if page.State == "WAITING" {
		return Done[ClosurePage]{}, apperrors.Conflict("CLOSURE_EXISTS", "The account is closing already.")
	}
	if !page.CanClose {
		return Done[ClosurePage]{}, apperrors.Conflict("OBLIGATIONS_OPEN", "Something is still open. The list shows what to do first.")
	}
	id, at := ids.New(), s.RT.Now().UTC().AddDate(0, 0, closureDays)
	if _, err = tx.Exec(ctx, `INSERT INTO market_closures(id,account_id,state,reason,checklist,closes_at) VALUES($1,$2,'WAITING',$3,$4,$5)`, id, c.Account, in.Reason, page.Obligations, at); err != nil {
		return Done[ClosurePage]{}, err
	}
	// What only looks for places stops at once; it can be started again.
	if _, err = tx.Exec(ctx, `UPDATE market_saved_searches SET alerts='{}' WHERE account_id=$1`, c.Account); err != nil {
		return Done[ClosurePage]{}, err
	}
	if err = raise(ctx, tx, c.Account, "ACCOUNT_CLOSING", "closure:"+id.String(), nil, "closure", &id, "", map[string]any{"closes_at": at}, true); err != nil {
		return Done[ClosurePage]{}, err
	}
	if page, err = s.closurePage(ctx, tx, c.Account); err != nil {
		return Done[ClosurePage]{}, err
	}
	return done(page, "market.account.closure_requested", "account", c.Account, map[string]any{"closes_at": at})
}

func (s *Service) cancelClosure(ctx context.Context, tx pgx.Tx, c *Call, _ None) (Done[ClosurePage], error) {
	tag, err := tx.Exec(ctx, `UPDATE market_closures SET state='CANCELLED',version=version+1,updated_at=now() WHERE account_id=$1 AND state IN ('WAITING','BLOCKED')`, c.Account)
	if err == nil && tag.RowsAffected() == 0 {
		err = apperrors.Conflict("ACTION_NOT_POSSIBLE", "The account is not closing.")
	}
	if err != nil {
		return Done[ClosurePage]{}, err
	}
	out, err := s.closurePage(ctx, tx, c.Account)
	if err != nil {
		return Done[ClosurePage]{}, err
	}
	return done(out, "market.account.closure_cancelled", "account", c.Account, nil)
}

// SweepClosures ends accounts whose time has come and that owe nothing. An
// account with a new obligation waits and its holder is told.
func (s *Service) SweepClosures(ctx context.Context) error {
	rows, err := s.RT.Pool.Query(ctx, `SELECT id,account_id FROM market_closures WHERE state='WAITING' AND closes_at<=now() ORDER BY closes_at LIMIT 20`)
	if err != nil {
		return err
	}
	type due struct{ ID, Account ids.ID }
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[due])
	if err != nil {
		return err
	}
	for _, x := range list {
		if current, err := s.fresh(ctx, x.Account, true); err != nil || !current {
			continue // tried again by the next sweep
		}
		if err = inTx(ctx, s, func(ctx context.Context, tx pgx.Tx) error { return s.closeAccount(ctx, tx, x.ID, x.Account) }); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) closeAccount(ctx context.Context, tx pgx.Tx, id, account ids.ID) error {
	var state string
	if err := tx.QueryRow(ctx, `SELECT state FROM market_closures WHERE id=$1 FOR UPDATE`, id).Scan(&state); err != nil || state != "WAITING" {
		return err
	}
	open, err := s.obligations(ctx, tx, account)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(open, func(o Obligation) bool { return o.Blocks }) {
		if _, err = tx.Exec(ctx, `UPDATE market_closures SET state='BLOCKED',checklist=$2,closes_at=NULL,version=version+1,updated_at=now() WHERE id=$1`, id, open); err != nil {
			return err
		}
		return raise(ctx, tx, account, "CLOSURE_BLOCKED", "closure:"+id.String()+":blocked", nil, "closure", &id, "", map[string]any{"open": len(open)}, true)
	}
	// What served only search and convenience is deleted. What proves a
	// transaction, a consent or a decision stays for its period.
	for _, sql := range []string{
		`DELETE FROM market_recent WHERE account_id=$1`, `DELETE FROM market_preferences WHERE account_id=$1`, `DELETE FROM market_settings WHERE account_id=$1`, `DELETE FROM market_safety_shares WHERE account_id=$1`, `DELETE FROM market_referral_codes WHERE account_id=$1`, `DELETE FROM market_saved_properties WHERE account_id=$1`, `DELETE FROM market_saved_searches WHERE account_id=$1`,
		`UPDATE market_applications SET state='DISCARDED',content='{}' WHERE account_id=$1 AND state='DRAFT'`,
		`UPDATE market_trust_shares SET revoked_at=coalesce(revoked_at,now()) WHERE account_id=$1`,
		`UPDATE market_trust_items SET state='WITHDRAWN',facts='{}',referee_answer='',referee_token=NULL WHERE account_id=$1 AND state NOT IN ('WITHDRAWN','CHALLENGED')`,
		`UPDATE market_consents SET withdrawn_at=coalesce(withdrawn_at,now()) WHERE account_id=$1`,
		`UPDATE market_circle_members SET state='LEFT',ended_at=now(),ended_reason='ACCOUNT_CLOSED' WHERE account_id=$1 AND state='ACTIVE'`,
		`DELETE FROM market_circle_records WHERE shared_by=$1`,
		`UPDATE auth_sessions SET revoked_at=now(),revoke_reason='ACCOUNT_CLOSED' WHERE account_id=$1 AND revoked_at IS NULL`,
		`UPDATE domain_accounts SET status='CLOSED',version=version+1,updated_at=now() WHERE id=$1 AND status='ACTIVE'`,
	} {
		if _, err = tx.Exec(ctx, sql, account); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE market_closures SET state='CLOSED',closed_at=now(),version=version+1,updated_at=now() WHERE id=$1`, id); err != nil {
		return err
	}
	_, err = s.RT.Audit.Record(ctx, tx, audit.Event{Action: "market.account.closed", TargetType: "account", TargetID: account, Metadata: map[string]any{"closure_id": id}})
	return err
}

// confirmed asks for a recent proof of who is there.
func (s *Service) confirmed(ctx context.Context, c *Call) error {
	if s.RT.Links == nil || s.RT.Links.Accounts == nil {
		return nil
	}
	at, _, ok, err := s.RT.Links.Accounts.Confirmed(ctx, c.Account, domainkit.ActorSession(ctx))
	if err != nil {
		return err
	}
	if !ok || s.RT.Now().Sub(at) > 15*time.Minute {
		return apperrors.New(403, "STEP_UP_REQUIRED", "Confirm it is you before this action.")
	}
	return nil
}

// AppealInput asks for a review of a restricted account, without signing in.
type AppealInput struct {
	Email     string `json:"email" schema:"required,max=254"`
	Statement string `json:"statement" schema:"required,min=10,max=4000"`
}

// appealRestriction always answers the same: it does not say whether an
// account exists or is restricted. Staff reply to the confirmed address.
func (s *Service) appealRestriction(ctx context.Context, tx pgx.Tx, in AppealInput) error {
	var account ids.ID
	var state string
	err := tx.QueryRow(ctx, `SELECT id,status FROM domain_accounts WHERE email=lower($1) AND email_verified_at IS NOT NULL AND status<>'ACTIVE'`, strings.TrimSpace(in.Email)).Scan(&account, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var recent bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM market_cases WHERE account_id=$1 AND area='ACCOUNT' AND (state NOT IN ('CLOSED','WITHDRAWN','DECIDED') OR created_at>now()-interval '7 days'))`, account).Scan(&recent); err != nil || recent {
		return err
	}
	category := "RESTRICTION_APPEAL"
	if state == "CLOSED" {
		category = "REACTIVATION"
	}
	_, err = s.openCase(ctx, tx, account, newCase{area: "ACCOUNT", category: category, subject: "account", subjectID: &account, statement: in.Statement})
	return err
}

func (s *Service) appealAccount(w http.ResponseWriter, r *http.Request) {
	var in AppealInput
	err := httpx.DecodeJSON(w, r, &in, 8<<10)
	if err == nil {
		err = apischema.Validate(in)
	}
	if err == nil {
		err = inTx(r.Context(), s, func(ctx context.Context, tx pgx.Tx) error { return s.appealRestriction(ctx, tx, in) })
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	private(w)
	domainkit.Data(w, http.StatusAccepted, map[string]any{"message": "If this address has a restricted account, staff will answer to it."})
}
