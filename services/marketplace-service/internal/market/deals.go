package market

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// RecordList is a page of a customer's records.
type RecordList struct {
	Items   []Record         `json:"items"`
	Next    string           `json:"next_cursor"`
	Current bool             `json:"checked_with_source"`
	Counts  map[string]int64 `json:"open_by_family"`
}

func (s *Service) listRecords(ctx context.Context, c *Call) (RecordList, error) {
	out := RecordList{Counts: map[string]int64{}}
	limit, err := limitOf(c.Q("limit"), 50, 100)
	if err != nil {
		return out, err
	}
	family, state := strings.ToUpper(c.Q("family")), strings.ToUpper(c.Q("state"))
	if family != "" && !strings.Contains(", "+familyNames()+",", ", "+family+",") {
		return out, bad("family", "family may be "+familyNames()+".")
	}
	if !slices.Contains([]string{"", "OPEN", "CLOSED"}, state) {
		return out, bad("state", "state may be OPEN or CLOSED.")
	}
	var after *ids.ID
	if v := c.Q("cursor"); v != "" {
		id, err := ids.ParseV7(v)
		if err != nil {
			return out, bad("cursor", "This cursor cannot be read.")
		}
		after = &id
	}
	if out.Current, err = s.fresh(ctx, c.Account, false); err != nil {
		return out, err
	}
	const open = `(NOT r.state=ANY(` + closed + `) OR cardinality(r.next_actions)>0)`
	out.Items, err = s.records(ctx, s.RT.Pool, `(r.account_id=$1 AND r.ended_access_at IS NULL OR r.id IN (SELECT id FROM market_taken_over($1))) AND ($2='' OR r.family=$2) AND ($3='' OR `+open+`=($3='OPEN')) AND ($4::uuid IS NULL OR (r.changed_at,r.id)<(SELECT b.changed_at,b.id FROM market_records b WHERE b.id=$4)) ORDER BY r.changed_at DESC,r.id DESC LIMIT $5`, c.Account, family, state, after, limit+1)
	if err != nil {
		return out, err
	}
	if len(out.Items) > limit {
		out.Items, out.Next = out.Items[:limit], out.Items[limit-1].ID.String()
	}
	rows, err := s.RT.Pool.Query(ctx, `SELECT r.family,count(*) FROM market_held($1) r WHERE `+open+` GROUP BY 1`, c.Account)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var f string
		var n int64
		if err = rows.Scan(&f, &n); err != nil {
			return out, err
		}
		out.Counts[f] = n
	}
	return out, rows.Err()
}

// ownerViews are the customer's own readings at the owner's side.
var ownerViews = map[string]string{
	"agreement": "/agreements/{id}/customer-view", "tenancy": "/tenancies/{id}/customer-view", "loi": "/commercial-lois/{id}/customer-view", "sale": "/transactions/sales/{id}/customer-view", "shortlet": "/customer-shortlet-bookings/{id}",
}

// details reads the record at its origin as this customer may see it.
func (s *Service) details(ctx context.Context, account ids.ID, r Record) (json.RawMessage, error) {
	var out json.RawMessage
	if r.Kind == "acquisition" {
		err := s.call(ctx, account, ids.Nil, http.MethodGet, purchasesPath+"/"+r.SourceID.String(), "", nil, &out)
		return out, err
	}
	if r.Source == "COMPANY" {
		err := s.call(ctx, account, *r.Organisation, http.MethodGet, companyPrefix+"/customer-records/"+r.Kind+"/"+r.SourceID.String(), "", nil, &out)
		return out, err
	}
	path, ok := ownerViews[r.Kind]
	if !ok {
		return json.RawMessage(`{}`), nil
	}
	err := s.call(ctx, account, ids.Nil, http.MethodGet, personalPrefix+strings.Replace(path, "{id}", r.SourceID.String(), 1), "", nil, &out)
	return out, err
}

func (s *Service) recordPage(ctx context.Context, account, id ids.ID, current bool) (RecordPage, error) {
	out := RecordPage{Source: json.RawMessage(`{}`), Related: []Record{}, Steps: []Step{}, Current: current}
	var err error
	if out.Record, err = s.record(ctx, s.RT.Pool, account, id); err != nil {
		return out, err
	}
	if d, err := s.details(ctx, account, out.Record); err == nil {
		out.Source = d
	} else if refused(err) {
		return out, err
	} else {
		out.Current = false
	}
	if out.Related, err = s.records(ctx, s.RT.Pool, `r.account_id=$1 AND r.source=$2 AND r.id<>$3 AND r.ended_access_at IS NULL AND (r.parent_id=$4 OR r.source_id=(SELECT parent_id FROM market_records WHERE id=$3) OR r.listing_id IS NOT NULL AND r.listing_id=(SELECT listing_id FROM market_records WHERE id=$3)) ORDER BY r.created_at,r.id LIMIT 100`, account, out.Record.Source, id, out.Record.SourceID); err != nil {
		return out, err
	}
	rows, err := s.RT.Pool.Query(ctx, `SELECT state,at FROM market_record_steps WHERE record_id=$1 UNION ALL SELECT 'YOU_'||action,at FROM market_record_actions WHERE record_id=$1 ORDER BY 2,1 LIMIT 500`, id)
	if err != nil {
		return out, err
	}
	if out.Steps, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Step]); err != nil {
		return out, err
	}
	if out.Record.Property != nil {
		if list, err := cards(ctx, s.RT.Pool, `SELECT `+cardFields+` FROM market_properties p WHERE p.id=$1`, *out.Record.Property); err != nil {
			return out, err
		} else if len(list) == 1 {
			out.Property = &list[0]
		}
	}
	return out, nil
}

func (s *Service) readRecord(ctx context.Context, c *Call) (RecordPage, error) {
	id, err := c.ID("id")
	if err != nil {
		return RecordPage{}, err
	}
	_, holder, err := s.reach(ctx, c.Account, id, "VIEW")
	if err != nil {
		// It may have been made a moment ago.
		if _, e := s.fresh(ctx, c.Account, false); e != nil {
			return RecordPage{}, e
		}
		if _, holder, err = s.reach(ctx, c.Account, id, "VIEW"); err != nil {
			return RecordPage{}, err
		}
	}
	current, err := s.fresh(ctx, holder, false)
	if err != nil {
		return RecordPage{}, err
	}
	page, err := s.recordPage(ctx, holder, id, current)
	if err == nil {
		if page.Handed, err = s.handedAway(ctx, id); page.Handed && holder == c.Account {
			page.Record.NextActions = []string{}
		}
	}
	return page, err
}

// Access is how to get into an agreed viewing. The code is shown to the
// customer only while the viewing is confirmed.
type Access struct {
	Code     string     `json:"access_code"`
	Until    *time.Time `json:"access_code_expires_at"`
	StartsAt *time.Time `json:"starts_at"`
	EndsAt   *time.Time `json:"ends_at"`
	State    string     `json:"state"`
}

func (s *Service) viewingAccess(ctx context.Context, c *Call) (Access, error) {
	id, err := c.ID("id")
	if err != nil {
		return Access{}, err
	}
	r, err := s.record(ctx, s.RT.Pool, c.Account, id)
	if err != nil {
		return Access{}, err
	}
	if r.Family != "VIEWING" {
		return Access{}, apperrors.NotFound("ACCESS_NOT_ISSUED", "Only a viewing has an access code.")
	}
	if r.Source == "COMPANY" {
		return Access{State: r.State, StartsAt: r.StartsAt, EndsAt: r.EndsAt}, nil
	}
	var out struct {
		Code   string     `json:"access_code"`
		Until  *time.Time `json:"access_code_expires_at"`
		Starts *time.Time `json:"starts_at"`
		Ends   *time.Time `json:"ends_at"`
		Status string     `json:"status"`
	}
	err = s.call(ctx, c.Account, ids.Nil, http.MethodGet, personalPrefix+"/viewings/"+r.SourceID.String()+"/access", "", nil, &out)
	return Access{Code: out.Code, Until: out.Until, StartsAt: out.Starts, EndsAt: out.Ends, State: out.Status}, err
}

// ActInput is what a customer does with a record. The record's next_actions
// name what is possible now.
type ActInput struct {
	Action      string          `json:"action" schema:"required,min=2,max=40"`
	Version     int64           `json:"version" schema:"required,min=1"`
	Statement   string          `json:"statement" schema:"max=4000"`
	Option      string          `json:"option" schema:"max=60"`
	StartsAt    *time.Time      `json:"starts_at"`
	EndsOn      string          `json:"ends_on" schema:"format=date"`
	AmountMinor *int64          `json:"amount_minor" schema:"min=1"`
	Currency    string          `json:"currency" schema:"format=currency"`
	TermMonths  int             `json:"term_months" schema:"max=1200"`
	Evidence    []ids.ID        `json:"evidence" schema:"items=10"`
	Code        string          `json:"code" schema:"max=80"`
	Items       json.RawMessage `json:"items"`
	Terms       json.RawMessage `json:"terms"`
}

// evidenceReaders are the identities under which the origin reads a file.
// Property Operations reads as the owner's or the company's side; Media
// grants nothing to property-operations-service itself.
var evidenceReaders = []platform.Service{platform.IndividualOwnerService, platform.BusinessOperationsService}

// lend checks that the files are the customer's own and scanned, and lets
// the origin read them. They stay private to everyone else.
func (s *Service) lend(ctx context.Context, account ids.ID, files []ids.ID) error {
	if len(files) == 0 {
		return nil
	}
	if err := s.RT.VerifyEvidence(ctx, account, files); err != nil {
		return err
	}
	for _, f := range files {
		if err := s.RT.ShareMediaWith(ctx, f, evidenceReaders...); err != nil {
			return err
		}
	}
	return nil
}

type move struct {
	path string
	body map[string]any
}

// ownerMove translates an action into the owner side's own operation.
func ownerMove(r Record, in ActInput, tenancy ids.ID, key string) (move, error) {
	id := "/" + r.SourceID.String()
	need := func(ok bool, field string) error {
		if ok {
			return nil
		}
		return bad(field, "This action needs "+field+".")
	}
	reason := map[string]any{"action": in.Action}
	if in.Statement != "" {
		reason["reason"] = in.Statement
	}
	decision := map[string]any{"decision": in.Action}
	switch r.Kind + ":" + in.Action {
	case "viewing:ACCEPT_RESCHEDULE", "viewing:CANCEL":
		return move{"/viewings" + id + "/customer-response", map[string]any{"action": in.Action}}, nil
	case "application:WITHDRAW", "application:APPEAL":
		return move{"/applications" + id + "/customer-action", map[string]any{"action": in.Action}}, nil
	case "application:PROVIDE_EVIDENCE":
		body := map[string]any{"evidence_type": in.Option}
		if len(in.Evidence) == 1 {
			body["media_id"] = in.Evidence[0]
		}
		if grant, err := ids.ParseV7(in.Code); err == nil {
			body["grant_id"] = grant
			delete(body, "evidence_type")
		}
		return move{"/applications" + id + "/evidence", body}, need(len(in.Evidence) == 1 && (in.Option != "" || body["grant_id"] != nil), "evidence")
	case "offer:ACCEPT", "offer:DECLINE":
		return move{"/offers" + id + "/response", decision}, nil
	case "agreement:APPROVE_REVIEW", "agreement:REQUEST_CHANGES", "agreement:CONFIRM_SIGNATURE", "agreement:DECLINE_SIGNATURE":
		return move{"/agreements" + id + "/customer-action", reason}, need(in.Action != "REQUEST_CHANGES" || in.Statement != "", "statement")
	case "tenancy:GIVE_NOTICE":
		body := map[string]any{"notice_type": "TERMINATION", "summary": in.Statement}
		if in.EndsOn != "" {
			body["requested_effective_date"] = in.EndsOn
		}
		return move{"/tenancies" + id + "/customer-notices", body}, need(in.Statement != "", "statement")
	case "tenancy:SUBMIT_METER_READING":
		var body map[string]any
		if json.Unmarshal(in.Terms, &body) != nil {
			body = nil
		}
		if body != nil && len(in.Evidence) == 1 {
			body["media_id"] = in.Evidence[0]
		}
		return move{"/tenancies" + id + "/customer-meter-readings", body}, need(body != nil, "terms")
	case "tenancy:REPORT_PROBLEM", "shortlet:REPORT_PROBLEM":
		relation := "TENANT"
		if r.Kind == "shortlet" {
			relation = "GUEST"
		}
		priority := in.Code
		if priority == "" {
			priority = "NORMAL"
		}
		return move{"/resident-issues" + id, map[string]any{"issue_ref": referenceOf(r.SourceID, key), "relationship": relation, "category": in.Option, "priority": priority, "description": in.Statement}}, need(in.Option != "" && in.Statement != "", "option")
	case "deposit:ACCEPT", "deposit:DISPUTE":
		if in.Action == "DISPUTE" {
			decision["reason"] = in.Statement
			if in.AmountMinor != nil {
				decision["disputed_minor"] = *in.AmountMinor
			}
		}
		return move{"/tenancies/" + tenancy.String() + "/deposit/customer-response", decision}, need(in.Action != "DISPUTE" || in.Statement != "", "statement")
	case "move_in_checklist:ACKNOWLEDGE", "move_in_checklist:DISPUTE", "move_out_checklist:ACKNOWLEDGE", "move_out_checklist:DISPUTE":
		if len(in.Items) > 0 {
			decision["items"] = in.Items
		}
		return move{"/tenancies/" + tenancy.String() + "/" + strings.ReplaceAll(r.Kind, "_", "-") + "/customer-response", decision}, need(in.Action != "DISPUTE" || len(in.Items) > 0, "items")
	case "renewal:ACCEPT", "renewal:DECLINE", "renewal:WITHDRAW", "renewal:COUNTER":
		if in.Action == "COUNTER" {
			if in.AmountMinor == nil || in.TermMonths < 1 {
				return move{}, need(false, "amount_minor and term_months")
			}
			counter := map[string]any{"rent_minor": *in.AmountMinor, "term_months": in.TermMonths, "change_explanation": in.Statement}
			if in.StartsAt != nil {
				counter["start_date"] = in.StartsAt.Format(time.DateOnly)
			}
			decision["counter"] = counter
		}
		return move{"/renewals" + id + "/customer-response", decision}, nil
	case "notice:RECEIVED", "notice:ACKNOWLEDGE", "notice:DISPUTE":
		return move{"/notices" + id + "/customer-action", reason}, need(in.Action != "DISPUTE" || in.Statement != "", "statement")
	case "loi:ACCEPT", "loi:DECLINE", "loi:WITHDRAW", "loi:COUNTER":
		if in.Statement != "" {
			decision["note"] = in.Statement
		}
		if in.Action == "COUNTER" {
			decision["counter"] = in.Terms
		}
		return move{"/commercial-lois" + id + "/customer-response", decision}, need(in.Action != "COUNTER" || len(in.Terms) > 0, "terms")
	case "purchase_offer:ACCEPT", "purchase_offer:DECLINE", "purchase_offer:WITHDRAW":
		return move{"/sale-offers" + id + "/customer-response", decision}, nil
	case "sale:CONFIRM_MILESTONE", "sale:DISPUTE", "sale:WITHDRAW":
		body := map[string]any{"action": in.Action}
		if in.Action == "CONFIRM_MILESTONE" {
			body["milestone_code"] = in.Code
		} else if in.Code != "" {
			body["reason_code"] = in.Code
		}
		return move{"/transactions/sales" + id + "/customer-action", body}, need(in.Action != "CONFIRM_MILESTONE" || in.Code != "", "code")
	case "sale:RAISE_CONDITION":
		return move{"/transactions/sales" + id + "/customer-due-diligence", map[string]any{"category": in.Option, "title": clip(in.Statement, 200), "finding": in.Statement, "blocking": true, "evidence_media_ids": in.Evidence}}, need(in.Option != "" && in.Statement != "", "option")
	case "shortlet:CANCEL":
		return move{"/customer-shortlet-bookings" + id + "/action", map[string]any{"action": "CANCEL"}}, nil
	case "shortlet:EXTEND":
		return move{"/customer-shortlet-bookings" + id + "/extensions", map[string]any{"new_check_out": in.EndsOn}}, need(in.EndsOn != "", "ends_on")
	case "shortlet_extension:ACCEPT", "shortlet_extension:DECLINE":
		return move{"/customer-shortlet-extensions" + id + "/response", decision}, nil
	case "damage_claim:ACCEPT", "damage_claim:DISPUTE":
		if in.Statement != "" {
			decision["note"] = in.Statement
		}
		if len(in.Evidence) > 0 {
			decision["evidence_media_ids"] = in.Evidence
		}
		return move{"/damage-claims" + id + "/customer-response", decision}, need(in.Action != "DISPUTE" || in.Statement != "", "statement")
	}
	return move{}, apperrors.Conflict("ACTION_NOT_POSSIBLE", "This cannot be done with the record now.")
}

// referenceOf names what a command makes, so that sending it again names the
// same thing. It keeps the time of the record it belongs to.
func referenceOf(record ids.ID, key string) ids.ID {
	sum := sha256.Sum256([]byte(record.String() + "\x00" + key))
	id := record
	copy(id[6:], sum[:])
	id[6], id[8] = id[6]&0x0f|0x70, id[8]&0x3f|0x80
	return id
}

func clip(v string, n int) string {
	r := []rune(v)
	for len(string(r)) > n {
		r = r[:len(r)-1]
	}
	return string(r)
}

// act carries the customer's decision to the origin. The origin checks the
// state again; Marketplace never assumes that it was accepted.
func (s *Service) act(ctx context.Context, c *Call, in ActInput, key string) (RecordPage, error) {
	id, err := c.ID("id")
	if err != nil {
		return RecordPage{}, err
	}
	in.Action = strings.ToUpper(in.Action)
	r, holder, err := s.reach(ctx, c.Account, id, permissionFor(in.Action))
	if err != nil {
		return RecordPage{}, err
	}
	if holder != c.Account && slices.Contains([]string{"CONFIRM_SIGNATURE", "SIGN", "CONFIRM_SHARE", "DECLINE_SHARE"}, in.Action) {
		mine, err := s.takenOver(ctx, c.Account, id)
		if err != nil {
			return RecordPage{}, err
		}
		if !mine || strings.HasSuffix(in.Action, "_SHARE") {
			return RecordPage{}, apperrors.PermissionDenied("Only the person who is named can answer this.")
		}
		name, err := person(ctx)
		if err != nil {
			return RecordPage{}, err
		}
		in.Statement = signedFor(in.Statement, name, s.RT.Now())
	}
	if in.Version != r.Version {
		return RecordPage{}, apperrors.Conflict("VERSION_CONFLICT", "The record changed. Read it again.")
	}
	if !slices.Contains(r.NextActions, in.Action) || in.Action == "GET_ACCESS" || in.Action == "PAY" {
		return RecordPage{}, apperrors.Conflict("ACTION_NOT_POSSIBLE", "This cannot be done with the record now.")
	}
	if err = s.lend(ctx, c.Account, in.Evidence); err != nil {
		return RecordPage{}, err
	}
	if r.Kind == "remedy" {
		err = s.call(ctx, holder, ids.Nil, http.MethodPost, deskPrefix+"/remedies/"+r.SourceID.String()+"/steps", key, map[string]any{"version": in.Version, "action": in.Action, "note": in.Statement}, nil)
	} else if r.Kind == "acquisition" {
		err = s.actOnPurchase(ctx, c, r, in.Action, key)
	} else if r.Source == "COMPANY" {
		err = s.call(ctx, holder, *r.Organisation, http.MethodPost, companyPrefix+"/customer-records/"+r.Kind+"/"+r.SourceID.String()+"/actions", key,
			compactBody(map[string]any{"version": in.Version, "action": in.Action, "option": in.Option, "starts_at": in.StartsAt, "amount_minor": in.AmountMinor, "currency": in.Currency, "statement": in.Statement, "evidence": in.Evidence}), nil)
	} else {
		var tenancy ids.ID
		if err = s.RT.Pool.QueryRow(ctx, `SELECT coalesce(parent_id,source_id) FROM market_records WHERE id=$1`, id).Scan(&tenancy); err != nil {
			return RecordPage{}, err
		}
		var m move
		if m, err = ownerMove(r, in, tenancy, key); err != nil {
			return RecordPage{}, err
		}
		err = s.call(ctx, holder, ids.Nil, http.MethodPost, personalPrefix+m.path, key, m.body, nil)
	}
	if err != nil {
		return RecordPage{}, err
	}
	current, err := s.fresh(ctx, holder, true)
	if err != nil {
		return RecordPage{}, err
	}
	return s.recordPage(ctx, holder, id, current)
}

// permissionFor says what a member of a group needs to act for another.
// What binds the customer needs SIGN.
func permissionFor(action string) string {
	switch action {
	case "ACCEPT", "ACCEPT_COUNTER", "APPROVE_REVIEW", "CONFIRM_SIGNATURE", "SIGN", "GIVE_NOTICE", "WITHDRAW", "CANCEL", "COUNTER", "EXTEND", "RELEASE", "DECLINE", "DECLINE_SIGNATURE", "CONFIRM_MILESTONE", "CONFIRM", "ESCALATE":
		return "SIGN"
	}
	return "ACT"
}

// compactBody leaves out what the customer did not say.
func compactBody(m map[string]any) map[string]any {
	raw, _ := json.Marshal(m)
	var all map[string]any
	_ = json.Unmarshal(raw, &all)
	for k, v := range all {
		if v == nil || v == "" {
			delete(all, k)
		}
	}
	return all
}

func (s *Service) acted(ctx context.Context, tx pgx.Tx, c *Call, in ActInput, page RecordPage) (Done[RecordPage], error) {
	action := strings.ToUpper(in.Action)
	if _, err := tx.Exec(ctx, `INSERT INTO market_record_actions(id,record_id,account_id,action) VALUES($1,$2,$3,$4)`, ids.New(), page.Record.ID, c.Account, action); err != nil {
		return Done[RecordPage]{}, err
	}
	if page.Record.Kind == "remedy" && action == "ESCALATE" {
		// A person of the platform looks at it from now on.
		statement := in.Statement
		if statement == "" {
			statement = "The other side and I found no solution for the remedy that I asked for."
		}
		if _, err := s.openCase(ctx, tx, c.Account, newCase{area: "DISPUTE", category: "CONTRACT", record: &page.Record.ID, statement: statement}); err != nil {
			return Done[RecordPage]{}, err
		}
	}
	return done(page, "market.record."+strings.ToLower(action), "market_record", page.Record.ID, map[string]any{"family": page.Record.Family, "state": page.Record.State})
}

// ---------------------------------------------------------------- requests

// person is how the customer appears to the other side: the name of the
// account, never a contact detail.
func person(ctx context.Context) (string, error) {
	a, ok := domainkit.AccountFrom(ctx)
	name := strings.TrimSpace(a.DisplayName)
	if !ok || len([]rune(name)) < 2 {
		return "", apperrors.Conflict("NAME_REQUIRED", "Add your name to your profile before you contact an owner or a company.")
	}
	return name, nil
}

// offered reads the place again at its origin and refuses when it is gone,
// changed or cannot be checked.
func (s *Service) offered(ctx context.Context, id ids.ID, version int64, deals ...string) (Property, error) {
	p, fresh, err := s.current(ctx, id)
	if err != nil {
		return p, err
	}
	if !fresh {
		return p, apperrors.Unavailable("The owner's side cannot be reached to confirm this place. Nothing was sent.")
	}
	if version != 0 && version != p.Version {
		return p, apperrors.Conflict("OFFER_CHANGED", "The price or the terms changed since you read them. Look at the place again.")
	}
	if !slices.Contains(deals, p.Deal) {
		return p, apperrors.Conflict("REQUEST_NOT_POSSIBLE", "This place does not take that kind of request.")
	}
	return p, nil
}

// answer sends a request to a company and returns the record it opened.
func (s *Service) answer(ctx context.Context, account ids.ID, p Property, key string, body map[string]any) (Record, error) {
	name, err := person(ctx)
	if err != nil {
		return Record{}, err
	}
	body["offer_id"], body["offer_version"], body["person"] = p.ListingID, p.Version, map[string]any{"display_name": name}
	var out struct {
		ID ids.ID `json:"id"`
	}
	if err = s.call(ctx, account, *p.OrgID, http.MethodPost, companyPrefix+"/customer-records", key, compactBody(body), &out); err != nil {
		return Record{}, err
	}
	return s.bySource(ctx, account, "COMPANY", out.ID)
}

// request sends a request to an owner.
func (s *Service) request(ctx context.Context, account ids.ID, path, key string, body map[string]any) (Record, error) {
	var out struct {
		ID ids.ID `json:"id"`
	}
	if err := s.call(ctx, account, ids.Nil, http.MethodPost, personalPrefix+path, key, compactBody(body), &out); err != nil {
		return Record{}, err
	}
	return s.bySource(ctx, account, "OWNER", out.ID)
}

// InquiryInput asks an owner about a place.
type InquiryInput struct {
	PropertyID ids.ID `json:"property_id" schema:"required"`
	MoveIn     string `json:"intended_move_in" schema:"format=date"`
	Occupants  int    `json:"occupants" schema:"max=100"`
	TermMonths int    `json:"term_months" schema:"max=1200"`
}

func (s *Service) inquire(ctx context.Context, c *Call, in InquiryInput, key string) (Record, error) {
	p, err := s.offered(ctx, in.PropertyID, 0, "RENT", "SALE", "COMMERCIAL_LEASE", "LAND_SALE", "LAND_LEASE", "SHORT_LET", "OFF_PLAN")
	if err != nil {
		return Record{}, err
	}
	if p.Source != "OWNER" {
		return Record{}, apperrors.Conflict("REQUEST_NOT_POSSIBLE", "Ask a company by a viewing or an application.")
	}
	name, err := person(ctx)
	if err != nil {
		return Record{}, err
	}
	body := map[string]any{"channel": "MARKETPLACE", "listing_id": p.ListingID, "customer_display_name": name, "intended_move_in": in.MoveIn}
	if in.Occupants > 0 {
		body["occupants"] = in.Occupants
	}
	if in.TermMonths > 0 {
		body["term_months"] = in.TermMonths
	}
	return s.request(ctx, c.Account, "/inquiries", key, body)
}

// ViewingInput asks for a visit in person or by video.
type ViewingInput struct {
	PropertyID ids.ID     `json:"property_id" schema:"required"`
	Mode       string     `json:"mode" schema:"required,enum=PHYSICAL|VIRTUAL_LIVE|OPEN_HOUSE"`
	StartsAt   *time.Time `json:"starts_at"`
	EndsAt     *time.Time `json:"ends_at"`
	SlotID     *ids.ID    `json:"slot_id"`
	Note       string     `json:"note" schema:"max=1000"`
}

func (s *Service) requestViewing(ctx context.Context, c *Call, in ViewingInput, key string) (Record, error) {
	if in.SlotID == nil && (in.StartsAt == nil || !in.StartsAt.After(s.RT.Now())) {
		return Record{}, bad("starts_at", "Choose a time in the future.")
	}
	p, err := s.offered(ctx, in.PropertyID, 0, "RENT", "SALE", "COMMERCIAL_LEASE", "LAND_SALE", "LAND_LEASE", "SHORT_LET")
	if err != nil {
		return Record{}, err
	}
	if p.Source == "COMPANY" {
		option := "IN_PERSON"
		if in.Mode == "VIRTUAL_LIVE" {
			option = "VIRTUAL"
		}
		return s.answer(ctx, c.Account, p, key, map[string]any{"kind": "VIEWING", "option": option, "starts_at": in.StartsAt, "statement": in.Note})
	}
	name, err := person(ctx)
	if err != nil {
		return Record{}, err
	}
	if in.EndsAt == nil && in.StartsAt != nil {
		end := in.StartsAt.Add(45 * time.Minute)
		in.EndsAt = &end
	}
	return s.request(ctx, c.Account, "/viewings", key, map[string]any{"listing_id": p.ListingID, "customer_display_name": name, "mode": in.Mode, "slot_id": in.SlotID, "starts_at": in.StartsAt, "ends_at": in.EndsAt})
}

// PurchaseOfferInput offers a price for a home, a building or land.
type PurchaseOfferInput struct {
	PropertyID   ids.ID   `json:"property_id" schema:"required"`
	Version      int64    `json:"property_version" schema:"required,min=1"`
	AmountMinor  int64    `json:"amount_minor" schema:"required,min=1"`
	Currency     string   `json:"currency" schema:"required,format=currency"`
	Financing    string   `json:"financing" schema:"required,enum=CASH|MORTGAGE|INSTALLMENT|OTHER"`
	Conditions   []string `json:"conditions" schema:"max=500,items=20"`
	ExpiresIn    int      `json:"expires_in_days" schema:"max=60"`
	ProofOfFunds []ids.ID `json:"proof_of_funds" schema:"items=5"`
	Note         string   `json:"note" schema:"max=1000"`
}

func (s *Service) offerPrice(ctx context.Context, c *Call, in PurchaseOfferInput, key string) (Record, error) {
	if in.AmountMinor < 1 {
		return Record{}, bad("amount_minor", "State the price you offer.")
	}
	p, err := s.offered(ctx, in.PropertyID, in.Version, "SALE", "LAND_SALE")
	if err != nil {
		return Record{}, err
	}
	if in.Currency != p.Currency {
		return Record{}, bad("currency", "Use the currency of the place: "+p.Currency+".")
	}
	if err = s.lend(ctx, c.Account, in.ProofOfFunds); err != nil {
		return Record{}, err
	}
	if p.Source == "COMPANY" {
		option := map[string]string{"CASH": "CASH", "MORTGAGE": "MORTGAGE_BACKED", "INSTALLMENT": "INSTALMENT", "OTHER": "CASH"}[in.Financing]
		body := map[string]any{"kind": "OFFER", "amount_minor": in.AmountMinor, "currency": in.Currency, "statement": in.Note, "evidence": in.ProofOfFunds, "terms": map[string]any{"conditions": in.Conditions, "financing": in.Financing}}
		if p.Deal == "SALE" {
			body["option"] = option
		}
		return s.answer(ctx, c.Account, p, key, body)
	}
	name, err := person(ctx)
	if err != nil {
		return Record{}, err
	}
	body := map[string]any{"listing_id": p.ListingID, "buyer_display_name": name, "amount_minor": in.AmountMinor, "currency": in.Currency, "financing": in.Financing}
	if len(in.Conditions) > 0 {
		body["conditions"] = in.Conditions
	}
	if in.ExpiresIn > 0 {
		body["expires_in_days"] = in.ExpiresIn
	}
	if len(in.ProofOfFunds) > 0 {
		body["proof_of_funds_ref"] = in.ProofOfFunds[0].String()
	}
	return s.request(ctx, c.Account, "/sale-offers", key, body)
}

// IntentInput proposes terms for commercial space or a land lease.
type IntentInput struct {
	PropertyID   ids.ID          `json:"property_id" schema:"required"`
	Version      int64           `json:"property_version" schema:"required,min=1"`
	BusinessName string          `json:"business_name" schema:"required,min=2,max=200"`
	BusinessRef  string          `json:"business_verification_ref" schema:"max=200"`
	Rent         int64           `json:"rent_minor" schema:"required,min=1"`
	Currency     string          `json:"currency" schema:"required,format=currency"`
	Frequency    string          `json:"frequency" schema:"required,enum=MONTHLY|QUARTERLY|BIANNUAL|ANNUAL|ONE_TIME"`
	TermMonths   int             `json:"term_months" schema:"required,min=1,max=1200"`
	StartOn      string          `json:"start_on" schema:"required,format=date"`
	RentFree     int             `json:"rent_free_months" schema:"max=60"`
	EscalationBp int             `json:"escalation_bps" schema:"max=100000"`
	EscalateAt   int             `json:"escalation_after_months" schema:"max=600"`
	Commercial   *CommercialTerm `json:"commercial"`
	Note         string          `json:"note" schema:"max=1000"`
	Evidence     []ids.ID        `json:"evidence" schema:"items=10"`
}

// JointVentureInput offers to develop land together with the company that has
// it. It is an expression of interest: no price, no share and no contract.
type JointVentureInput struct {
	PropertyID   ids.ID   `json:"property_id" schema:"required"`
	Version      int64    `json:"property_version" schema:"required,min=1"`
	BusinessName string   `json:"business_name" schema:"max=200"`
	Brings       []string `json:"brings" schema:"required,enum=MONEY|CONSTRUCTION|DESIGN|MANAGEMENT|SALES|OTHER,items=6"`
	Proposal     string   `json:"proposal" schema:"required,min=20,max=4000"`
	AmountMinor  int64    `json:"amount_minor" schema:"min=0"`
	Evidence     []ids.ID `json:"evidence" schema:"items=10"`
}

func (s *Service) proposeVenture(ctx context.Context, c *Call, in JointVentureInput, key string) (Record, error) {
	p, err := s.offered(ctx, in.PropertyID, in.Version, "LAND_SALE", "LAND_LEASE")
	if err != nil {
		return Record{}, err
	}
	if p.Source != "COMPANY" || !p.Detail.JointVenture {
		return Record{}, apperrors.Conflict("JOINT_VENTURE_NOT_OFFERED", "Nobody looks for a partner for this land.")
	}
	if err = s.lend(ctx, c.Account, in.Evidence); err != nil {
		return Record{}, err
	}
	terms := map[string]any{"brings": in.Brings}
	if in.BusinessName != "" {
		terms["business_name"] = in.BusinessName
	}
	if in.AmountMinor > 0 {
		terms["would_invest_minor"], terms["currency"] = in.AmountMinor, p.Currency
	}
	return s.answer(ctx, c.Account, p, key, map[string]any{"kind": "JOINT_VENTURE", "statement": in.Proposal, "evidence": in.Evidence, "terms": terms})
}

// CommercialTerm are the terms that only business space has.
type CommercialTerm struct {
	PermittedUse  string `json:"permitted_use" schema:"required,min=2,max=300"`
	RepairsBy     string `json:"repairs_by" schema:"required,enum=OWNER|TENANT|SHARED"`
	InsuranceBy   string `json:"insurance_by" schema:"required,enum=OWNER|TENANT|SHARED"`
	ServiceBy     string `json:"service_charge_by" schema:"required,enum=OWNER|TENANT|SHARED"`
	FitOutDays    int    `json:"fit_out_days" schema:"max=730"`
	BreakAfter    int    `json:"break_after_months" schema:"max=600"`
	BreakNotice   int    `json:"break_notice_days" schema:"max=730"`
	ParkingSpaces int    `json:"parking_spaces" schema:"max=10000"`
	Subletting    bool   `json:"subletting_allowed"`
	Signage       bool   `json:"signage_allowed"`
}

func (s *Service) proposeTerms(ctx context.Context, c *Call, in IntentInput, key string) (Record, error) {
	p, err := s.offered(ctx, in.PropertyID, in.Version, "COMMERCIAL_LEASE", "LAND_LEASE")
	if err != nil {
		return Record{}, err
	}
	if in.Currency != p.Currency {
		return Record{}, bad("currency", "Use the currency of the place: "+p.Currency+".")
	}
	if p.Deal == "COMMERCIAL_LEASE" && in.Commercial == nil {
		return Record{}, bad("commercial", "State the use, repairs, insurance and service charge.")
	}
	if err = s.lend(ctx, c.Account, in.Evidence); err != nil {
		return Record{}, err
	}
	terms := map[string]any{"rent_minor": in.Rent, "currency": in.Currency, "frequency": in.Frequency, "term_months": in.TermMonths, "start_date": in.StartOn}
	for k, v := range map[string]int{"rent_free_months": in.RentFree, "escalation_bps": in.EscalationBp, "escalation_after_months": in.EscalateAt} {
		if v > 0 {
			terms[k] = v
		}
	}
	if in.Commercial != nil {
		terms["commercial"] = in.Commercial
	}
	if p.Source == "COMPANY" {
		terms["business_name"] = in.BusinessName
		if in.BusinessRef != "" {
			terms["business_verification_ref"] = in.BusinessRef
		}
		return s.answer(ctx, c.Account, p, key, map[string]any{"kind": "APPLICATION", "amount_minor": in.Rent, "currency": in.Currency, "statement": in.Note, "evidence": in.Evidence, "terms": terms})
	}
	if p.Deal == "LAND_LEASE" {
		return Record{}, apperrors.Conflict("REQUEST_NOT_POSSIBLE", "Ask the owner about this land by an inquiry.")
	}
	return s.request(ctx, c.Account, "/commercial-lois", key, map[string]any{"listing_id": p.ListingID, "business_name": in.BusinessName, "business_verification_ref": in.BusinessRef, "note": in.Note, "terms": terms})
}

// ReservationInput holds one unit of a development for a few days.
type ReservationInput struct {
	PropertyID ids.ID `json:"property_id" schema:"required"`
	Version    int64  `json:"property_version" schema:"required,min=1"`
	Note       string `json:"note" schema:"max=1000"`
}

func (s *Service) reserveUnit(ctx context.Context, c *Call, in ReservationInput, key string) (Record, error) {
	p, err := s.offered(ctx, in.PropertyID, in.Version, "OFF_PLAN")
	if err != nil {
		return Record{}, err
	}
	return s.answer(ctx, c.Account, p, key, map[string]any{"kind": "RESERVATION", "statement": in.Note})
}

// sent stores that the customer made the request.
func sent[In any](action string) func(ctx context.Context, tx pgx.Tx, c *Call, in In, r Record) (Done[Record], error) {
	return func(ctx context.Context, tx pgx.Tx, c *Call, _ In, r Record) (Done[Record], error) {
		if _, err := tx.Exec(ctx, `INSERT INTO market_record_actions(id,record_id,account_id,action) VALUES($1,$2,$3,$4)`, ids.New(), r.ID, c.Account, action); err != nil {
			return Done[Record]{}, err
		}
		return done(r, "market.record.requested", "market_record", r.ID, map[string]any{"family": r.Family, "source": r.Source})
	}
}
