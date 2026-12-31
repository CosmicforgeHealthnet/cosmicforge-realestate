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

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// Durable consumers of the events that say a customer's records changed.
const (
	OwnerRecordsConsumer   = "marketplace-service-owner-records"
	CompanyRecordsConsumer = "marketplace-service-company-records"
)

// OwnerRecordEvents and CompanyRecordEvents only tell whom to read again.
var (
	OwnerRecordEvents   = []string{"application.updated.v1", "rental_offer.updated.v1", "shortlet.booking.updated.v1", "tenancy.started.v1", "tenancy.ended.v1", "viewing.updated.v1", "sale.transaction.updated.v1"}
	CompanyRecordEvents = []string{"listing.viewing.updated.v1", "rental.application.updated.v1", "rental.offer.updated.v1", "tenancy.updated.v1", "agreement.updated.v1", "tenancy.obligation.updated.v1", "tenancy.deposit.updated.v1", "tenancy.notice.updated.v1", "tenancy.renewal.updated.v1",
		"tenancy.move_out.updated.v1", "commercial.deal.updated.v1", "commercial.transaction.updated.v1", "sale.offer.updated.v1", "sale.transaction.updated.v1", "sale.due_diligence.updated.v1", "sale.closing.updated.v1", "land.transaction.updated.v1",
		"development.allocation.updated.v1", "development.snag.updated.v1", "dispute.updated.v1", "maintenance.request.updated.v1", "stay.request.updated.v1"}
)

// families give both origins one vocabulary.
var families = map[string]string{
	"inquiry": "INQUIRY", "viewing": "VIEWING", "application": "APPLICATION", "rental_application": "APPLICATION", "offer": "RENTAL_OFFER", "rental_offer": "RENTAL_OFFER", "agreement": "AGREEMENT", "tenancy": "TENANCY",
	"deposit": "DEPOSIT", "deposit_obligation": "DEPOSIT", "renewal": "RENEWAL", "renewal_case": "RENEWAL", "notice": "NOTICE", "move_in_checklist": "MOVE_IN", "move_out_checklist": "MOVE_OUT", "move_out_case": "MOVE_OUT",
	"loi": "LETTER_OF_INTENT", "commercial_loi": "LETTER_OF_INTENT", "commercial_deal": "COMMERCIAL_LEASE", "purchase_offer": "PURCHASE_OFFER", "sale_offer": "PURCHASE_OFFER", "sale": "PURCHASE", "sale_transaction": "PURCHASE", "land_transaction": "LAND",
	"due_diligence_item": "CONDITION", "closing_milestone": "MILESTONE", "development_allocation": "RESERVATION", "snag_item": "DEFECT", "project": "PROJECT", "works_permission": "WORKS_PERMISSION", "dispute": "DISPUTE", "maintenance_request": "REPAIR",
	"acquisition": "OWNERSHIP", "shortlet": "STAY", "shortlet_extension": "STAY_EXTENSION", "damage_claim": "DAMAGE_CLAIM", "conversation": "CONVERSATION", "access_pass": "ACCESS", "rent_obligation": "RENT", "remedy": "REMEDY",
}

func familyNames() string {
	set := map[string]bool{}
	out := []string{}
	for _, v := range families {
		if !set[v] {
			set[v], out = true, append(out, v)
		}
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// Record is one matter between a customer and an owner or a company.
type Record struct {
	ID           ids.ID     `json:"id" db:"id"`
	Family       string     `json:"family" db:"family"`
	Source       string     `json:"source" db:"source"`
	Kind         string     `json:"kind" db:"kind"`
	SourceID     ids.ID     `json:"-" db:"source_id"`
	Organisation *ids.ID    `json:"organisation_id" db:"organisation_id"`
	Parent       *ids.ID    `json:"parent_record_id" db:"parent_record_id"`
	Property     *ids.ID    `json:"property_id" db:"property_id"`
	State        string     `json:"state" db:"state"`
	Open         bool       `json:"open" db:"open"`
	Title        string     `json:"title" db:"title"`
	StartsAt     *time.Time `json:"starts_at" db:"starts_at"`
	EndsAt       *time.Time `json:"ends_at" db:"ends_at"`
	RespondBy    *time.Time `json:"respond_by" db:"respond_by"`
	AmountMinor  *int64     `json:"amount_minor" db:"amount_minor"`
	Currency     string     `json:"currency" db:"currency"`
	NextActions  []string   `json:"next_actions" db:"next_actions"`
	Version      int64      `json:"version" db:"version"`
	CreatedAt    time.Time  `json:"created_at" db:"created_at"`
	ChangedAt    time.Time  `json:"changed_at" db:"changed_at"`
	ReadAt       time.Time  `json:"read_from_source_at" db:"synced_at"`
}

// closed are the states in which nothing more is expected of anybody.
const closed = `'{WITHDRAWN,DECLINED,REJECTED,EXPIRED,CANCELLED,CANCELED,ENDED,COMPLETED,CLOSED,LOST,RELEASED,REFUNDED,SETTLED,RESOLVED,NO_SHOW,TERMINATED,CHECKED_OUT,ATTENDED,HANDED_OVER,VERIFIED,SUPERSEDED,VOID,FULLY_REFUNDED,PAID,WAIVED,REVOKED,USED,COMPROMISED}'::text[]`

const recordFields = `r.id,r.family,r.source,r.kind,r.source_id,r.organisation_id,(SELECT p.id FROM market_records p WHERE p.account_id=r.account_id AND p.source=r.source AND p.source_id=r.parent_id LIMIT 1) AS parent_record_id,
 (SELECT p.id FROM market_properties p WHERE p.source=r.source AND p.listing_id=r.listing_id) AS property_id,r.state,(NOT r.state=ANY(` + closed + `) OR cardinality(r.next_actions)>0) AS open,r.title,r.starts_at,r.ends_at,r.respond_by,r.amount_minor,r.currency,r.next_actions,r.version,r.created_at,r.changed_at,r.synced_at`

// OnOwnerRecord and OnCompanyRecord mark whose records must be read again.
// The event itself is never shown: it says too little and may be late.
func OnOwnerRecord(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
	if e.EventType == "shortlet.booking.updated.v1" {
		if err := onHostBooking(ctx, tx, e); err != nil {
			return err
		}
	}
	var p struct {
		Customer *ids.ID `json:"customer_ref_id"`
		Buyer    *ids.ID `json:"buyer_ref_id"`
	}
	if err := e.DecodePayload(&p); err != nil {
		return events.Permanent(err)
	}
	for _, id := range []*ids.ID{p.Customer, p.Buyer} {
		if id != nil && !id.IsZero() {
			if err := markRecords(ctx, tx, *id); err != nil {
				return err
			}
		}
	}
	return nil
}

// OnCompanyRecord is the same for company records.
func (s *Service) OnCompanyRecord(ctx context.Context, tx pgx.Tx, e events.Envelope, b domainkit.BusinessEvent) error {
	if e.EventType == "stay.request.updated.v1" {
		return s.onStayRequest(ctx, tx, b)
	}
	account, ok := s.RT.AccountFromReference(b.Snapshot.CounterpartyReference)
	if !ok {
		// Conditions, milestones and defects name the customer through the
		// record above them.
		var parent ids.ID
		for _, id := range []*ids.ID{b.Snapshot.ParentID, b.Snapshot.SubjectID, &b.TargetID} {
			if id != nil {
				parent = *id
				if err := tx.QueryRow(ctx, `SELECT account_id FROM market_records WHERE source='COMPANY' AND source_id=$1 LIMIT 1`, parent).Scan(&account); err == nil {
					return markRecords(ctx, tx, account)
				} else if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
		}
		return nil
	}
	return markRecords(ctx, tx, account)
}

func markRecords(ctx context.Context, tx pgx.Tx, account ids.ID) error {
	_, err := tx.Exec(ctx, `INSERT INTO market_record_sync(account_id,due_at) SELECT id,now() FROM domain_accounts WHERE id=$1 ON CONFLICT (account_id) DO UPDATE SET due_at=least(market_record_sync.due_at,excluded.due_at),attempts=0`, account)
	return err
}

type deskRecord struct {
	Source       string     `json:"source_domain"`
	Kind         string     `json:"kind"`
	ID           ids.ID     `json:"id"`
	ParentKind   string     `json:"parent_kind"`
	ParentID     *ids.ID    `json:"parent_id"`
	ListingID    *ids.ID    `json:"listing_id"`
	PropertyID   *ids.ID    `json:"property_id"`
	UnitID       *ids.ID    `json:"unit_id"`
	Organisation *ids.ID    `json:"organisation_id"`
	State        string     `json:"state"`
	Title        *string    `json:"title"`
	StartsAt     *time.Time `json:"starts_at"`
	EndsAt       *time.Time `json:"ends_at"`
	RespondBy    *time.Time `json:"respond_by"`
	AmountMinor  *int64     `json:"amount_minor"`
	Currency     *string    `json:"currency"`
	NextActions  []string   `json:"next_actions"`
	Version      int64      `json:"version"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

const (
	recordPages = 25
	freshFor    = 15 * time.Second
)

// Sync reads a customer's records at the origin and stores what changed. A
// record that the origin no longer lists is one the customer lost access to:
// it leaves the lists and keeps its history.
func (s *Service) Sync(ctx context.Context, account ids.ID) error {
	if s.Properties == nil {
		return apperrors.Unavailable("Property Operations is not configured.")
	}
	started := s.RT.Now().UTC()
	var all []deskRecord
	after := ""
	for range recordPages {
		var page struct {
			Items []deskRecord `json:"items"`
			Next  string       `json:"next_cursor"`
		}
		path := deskPrefix + "/records"
		if after != "" {
			path += "?after=" + after
		}
		if err := s.call(ctx, account, ids.Nil, http.MethodGet, path, "", nil, &page); err != nil {
			return err
		}
		all = append(all, page.Items...)
		if after = page.Next; after == "" {
			break
		}
	}
	return inTx(ctx, s, func(ctx context.Context, tx pgx.Tx) error {
		var last time.Time
		if err := tx.QueryRow(ctx, `INSERT INTO market_record_sync(account_id) VALUES($1) ON CONFLICT (account_id) DO UPDATE SET attempts=market_record_sync.attempts RETURNING synced_at`, account).Scan(&last); err != nil {
			return err
		}
		if last.After(started) {
			return nil
		}
		first := last.Year() < 2000
		for _, x := range all {
			if err := s.storeRecord(ctx, tx, account, x, started, first); err != nil {
				return err
			}
		}
		if after == "" {
			if _, err := tx.Exec(ctx, `UPDATE market_records SET ended_access_at=$2 WHERE account_id=$1 AND synced_at<$2 AND ended_access_at IS NULL`, account, started); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE market_record_sync SET synced_at=$2,due_at=CASE WHEN due_at>$2 THEN due_at END,attempts=CASE WHEN due_at>$2 THEN attempts ELSE 0 END,last_error='' WHERE account_id=$1`, account, started)
		return err
	})
}

func (s *Service) storeRecord(ctx context.Context, tx pgx.Tx, account ids.ID, x deskRecord, at time.Time, first bool) error {
	family, ok := families[x.Kind]
	if !ok {
		return nil
	}
	source := "OWNER"
	if x.Source == "business-operations" {
		source = "COMPANY"
	}
	title, currency := "", ""
	if x.Title != nil {
		title = *x.Title
	}
	if x.Currency != nil {
		currency = *x.Currency
	}
	if x.NextActions == nil {
		x.NextActions = []string{}
	}
	var id ids.ID
	var before string
	var beforeActions []string
	err := tx.QueryRow(ctx, `SELECT id,state,next_actions FROM market_records WHERE account_id=$1 AND source=$2 AND kind=$3 AND source_id=$4 FOR UPDATE`, account, source, x.Kind, x.ID).Scan(&id, &before, &beforeActions)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	known := err == nil
	if !known {
		id = ids.New()
	}
	if _, err = tx.Exec(ctx, `INSERT INTO market_records(id,account_id,source,kind,source_id,family,parent_kind,parent_id,listing_id,origin_property_id,unit_id,organisation_id,state,title,starts_at,ends_at,respond_by,amount_minor,currency,next_actions,version,created_at,changed_at,synced_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24)
 ON CONFLICT (account_id,source,kind,source_id) DO UPDATE SET parent_kind=excluded.parent_kind,parent_id=excluded.parent_id,listing_id=excluded.listing_id,origin_property_id=excluded.origin_property_id,unit_id=excluded.unit_id,state=excluded.state,title=excluded.title,
 starts_at=excluded.starts_at,ends_at=excluded.ends_at,respond_by=excluded.respond_by,amount_minor=excluded.amount_minor,currency=excluded.currency,next_actions=excluded.next_actions,version=excluded.version,changed_at=excluded.changed_at,synced_at=excluded.synced_at,ended_access_at=NULL`,
		id, account, source, x.Kind, x.ID, family, x.ParentKind, x.ParentID, x.ListingID, x.PropertyID, x.UnitID, x.Organisation, x.State, title, x.StartsAt, x.EndsAt, x.RespondBy, x.AmountMinor, currency, x.NextActions, x.Version, x.CreatedAt, x.UpdatedAt, at); err != nil {
		return err
	}
	if known && before == x.State && slices.Equal(beforeActions, x.NextActions) {
		return nil
	}
	if _, err = tx.Exec(ctx, `INSERT INTO market_record_steps(id,record_id,state,version,at) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, ids.New(), id, x.State, x.Version, x.UpdatedAt); err != nil {
		return err
	}
	// The first reading of an account fills the list; it is no news. A new
	// record that needs an answer always is.
	// Neither is that the customer read or wrote a message.
	if first || known && before == x.State && len(x.NextActions) <= len(beforeActions) || x.Kind == "conversation" && x.State == "OPEN" ||
		// Rent of later months is a plan, and a customer knows what they did.
		x.Kind == "rent_obligation" && !slices.Contains([]string{"DUE", "PARTIAL", "OVERDUE"}, x.State) || x.Kind == "access_pass" && slices.Contains([]string{"USED", "COMPROMISED"}, x.State) {
		return nil
	}
	kind, needs := "UPDATE", len(waiting(x.NextActions)) > 0
	if needs {
		kind = "ACTION_NEEDED"
	}
	return raise(ctx, tx, account, kind, "record:"+id.String()+":"+itoa(x.Version)+":"+x.State, nil, "record", &id, title, map[string]any{"family": family, "state": x.State, "previous_state": before, "next_actions": x.NextActions, "respond_by": x.RespondBy}, true)
}

// optional are actions that are possible and that nobody waits for.
var optional = []string{"WITHDRAW", "CANCEL", "GET_ACCESS", "GIVE_NOTICE", "SUBMIT_METER_READING", "REPORT_PROBLEM", "RESCHEDULE", "GIVE_FEEDBACK", "PROVIDE_EVIDENCE", "REQUEST_REVIEW", "RAISE_CONDITION", "DISPUTE", "EXTEND", "APPEAL", "COUNTER", "RELEASE", "REPORT_SNAG", "CONFIRM_MILESTONE", "REOPEN", "REQUEST_CHANGES", "DECLINE", "DECLINE_SIGNATURE"}

func waiting(actions []string) []string {
	out := []string{}
	for _, a := range actions {
		if !slices.Contains(optional, a) {
			out = append(out, a)
		}
	}
	return out
}

// SweepRecords reads again whose records changed, and all open ones from time
// to time so that a lost event is not lost for the customer.
func (s *Service) SweepRecords(ctx context.Context) error {
	if s.Properties == nil {
		return nil
	}
	rows, err := s.RT.Pool.Query(ctx, `WITH due AS (SELECT y.account_id FROM market_record_sync y JOIN domain_accounts a ON a.id=y.account_id WHERE y.due_at<=now() OR (y.due_at IS NULL AND y.synced_at<now()-interval '30 minutes' AND EXISTS (SELECT 1 FROM market_records r WHERE r.account_id=y.account_id AND r.ended_access_at IS NULL AND NOT r.state=ANY(`+closed+`)))
 ORDER BY y.due_at NULLS LAST,y.synced_at LIMIT 50 FOR UPDATE OF y SKIP LOCKED)
 UPDATE market_record_sync y SET due_at=now()+least(interval '15 seconds'*power(2,least(y.attempts,8)),interval '1 hour'),attempts=y.attempts+1 FROM due WHERE y.account_id=due.account_id RETURNING y.account_id,y.due_at`)
	if err != nil {
		return err
	}
	type claim struct {
		Account ids.ID
		Due     time.Time
	}
	due, err := pgx.CollectRows(rows, pgx.RowToStructByPos[claim])
	if err != nil {
		return err
	}
	for _, c := range due {
		if e := s.Sync(requestcontext.WithRequestID(ctx, ids.New().String()), c.Account); e != nil {
			_, err = s.RT.Pool.Exec(ctx, `UPDATE market_record_sync SET last_error=left($2,200) WHERE account_id=$1`, c.Account, apperrors.CodeOf(e))
		} else {
			// Only this claim is done: an event that came meanwhile keeps the
			// account due.
			_, err = s.RT.Pool.Exec(ctx, `UPDATE market_record_sync SET due_at=NULL WHERE account_id=$1 AND due_at=$2`, c.Account, c.Due)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// fresh reads the origin unless it was read a moment ago. An outage is told,
// never hidden: the caller says how old the answer is.
func (s *Service) fresh(ctx context.Context, account ids.ID, force bool) (current bool, err error) {
	var last time.Time
	var due *time.Time
	err = s.RT.Pool.QueryRow(ctx, `SELECT synced_at,due_at FROM market_record_sync WHERE account_id=$1`, account).Scan(&last, &due)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	if err == nil && !force && due == nil && s.RT.Now().Sub(last) < freshFor {
		return true, nil
	}
	if err = s.Sync(ctx, account); err != nil {
		var e *apperrors.Error
		if errors.As(err, &e) && e.Status < 500 {
			return false, err
		}
		s.RT.Log.Warn("customer records not refreshed", "code", apperrors.CodeOf(err))
		return false, nil
	}
	return true, nil
}

func (s *Service) records(ctx context.Context, q database.Querier, sql string, args ...any) ([]Record, error) {
	rows, err := q.Query(ctx, `SELECT `+recordFields+` FROM market_records r WHERE `+sql, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByName[Record])
	if out == nil {
		out = []Record{}
	}
	return out, err
}

func (s *Service) record(ctx context.Context, q database.Querier, account, id ids.ID) (Record, error) {
	list, err := s.records(ctx, q, `r.id=$1 AND r.account_id=$2 AND r.ended_access_at IS NULL`, id, account)
	if err == nil && len(list) == 0 {
		err = apperrors.NotFound("RECORD_NOT_FOUND", "This does not exist or you have no access to it any more.")
	}
	if err != nil {
		return Record{}, err
	}
	return list[0], nil
}

// bySource finds the copy of a record that was just made at the origin.
func (s *Service) bySource(ctx context.Context, account ids.ID, source string, id ids.ID) (Record, error) {
	if err := s.Sync(ctx, account); err != nil {
		return Record{}, err
	}
	list, err := s.records(ctx, s.RT.Pool, `r.account_id=$1 AND r.source=$2 AND r.source_id=$3`, account, source, id)
	if err == nil && len(list) == 0 {
		err = apperrors.Unavailable("The request was received; it will appear in your list in a moment.")
	}
	if err != nil {
		return Record{}, err
	}
	return list[0], nil
}

// Step is one state a record had.
type Step struct {
	State string    `json:"state"`
	At    time.Time `json:"at"`
}

// RecordPage is a record with what the origin says about it now.
type RecordPage struct {
	Record   Record          `json:"record"`
	Source   json.RawMessage `json:"details"`
	Related  []Record        `json:"related"`
	Steps    []Step          `json:"timeline"`
	Current  bool            `json:"checked_with_source"`
	Property *Card           `json:"property"`
	// Handed says that a colleague of the company holds this deal now.
	Handed bool `json:"handed_over"`
}
