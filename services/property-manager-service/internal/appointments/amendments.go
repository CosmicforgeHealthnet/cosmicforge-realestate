package appointments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/notify"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Amendments (spec §6, J06). Adding or removing units or properties, or
// changing add-on coverage, term or package (within the same service),
// re-prices the agreement on an amendment quote and proposes a new immutable
// agreement version with an effective date and disclosed proration:
//
//	DRAFT → QUOTED → ACCEPTED_BY_PARTIES → PENDING_SOURCE → EFFECTIVE
//
// with REJECTED, EXPIRED and CANCELLED side states. Both parties accept the
// exact proposed version (digest); the source then changes its canonical
// assignments (it alone grants permissions), and the version becomes
// current only after PM reads the change back. The previous version stays
// in force until then; signed terms never change retroactively.

const (
	// terminationNoticeDays is the notice a manager gives (agreement terms).
	terminationNoticeDays = 30
	// amendmentSourceTTL bounds how long accepted amendments wait for the
	// source to change its assignments (capacity is held meanwhile).
	amendmentSourceTTL = 14 * 24 * time.Hour
	// handoverDue is when a handover case is expected to be complete.
	handoverDue = 30 * 24 * time.Hour
)

var openAmendment = []string{"DRAFT", "QUOTED", "ACCEPTED_BY_PARTIES", "PENDING_SOURCE"}

// Amendment is a proposed change to an agreement.
type Amendment struct {
	ID                 ids.ID          `json:"id"`
	AgreementID        ids.ID          `json:"agreement_id"`
	Number             int             `json:"number"`
	RequestedByParty   string          `json:"requested_by_party"`
	Reason             string          `json:"reason"`
	Changes            []string        `json:"changes"`
	BaseVersionID      ids.ID          `json:"base_version_id"`
	QuoteID            ids.ID          `json:"quote_id"`
	ProposedVersionID  ids.ID          `json:"proposed_version_id"`
	Digest             string          `json:"digest"`
	Terms              json.RawMessage `json:"terms"`
	EffectiveOn        string          `json:"effective_on"`
	Proration          json.RawMessage `json:"proration"`
	AddedPropertyIDs   []ids.ID        `json:"added_property_ids"`
	RemovedPropertyIDs []ids.ID        `json:"removed_property_ids"`
	State              string          `json:"state"`
	StateReason        *string         `json:"state_reason"`
	ExpiresAt          time.Time       `json:"expires_at"`
	EffectiveAt        *time.Time      `json:"effective_at"`
	Version            int64           `json:"version"`
	CreatedAt          time.Time       `json:"created_at"`
	Acceptances        []Acceptance    `json:"acceptances"`
	Quote              *Quote          `json:"quote,omitempty"`
	reservation        *ids.ID
}

const amendCols = `x.id,x.agreement_id,x.number,x.requested_by_party,x.reason,x.changes,x.base_version_id,x.quote_id,x.proposed_version_id,v.digest,v.terms,x.effective_on::text,x.proration,
	x.added_property_ids,x.removed_property_ids,
	CASE WHEN x.state IN ('QUOTED','ACCEPTED_BY_PARTIES','PENDING_SOURCE') AND x.expires_at<=now() THEN 'EXPIRED' ELSE x.state END,
	x.state_reason,x.expires_at,x.effective_at,x.version,x.created_at,x.capacity_reservation_id`
const amendFrom = ` FROM agreement_amendments x JOIN agreement_versions v ON v.id=x.proposed_version_id `

type querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func scanAmendment(row pgx.Row) (Amendment, error) {
	var x Amendment
	err := row.Scan(&x.ID, &x.AgreementID, &x.Number, &x.RequestedByParty, &x.Reason, &x.Changes, &x.BaseVersionID, &x.QuoteID, &x.ProposedVersionID, &x.Digest, &x.Terms, &x.EffectiveOn,
		&x.Proration, &x.AddedPropertyIDs, &x.RemovedPropertyIDs, &x.State, &x.StateReason, &x.ExpiresAt, &x.EffectiveAt, &x.Version, &x.CreatedAt, &x.reservation)
	if errors.Is(err, pgx.ErrNoRows) {
		return x, apperrors.NotFound("AMENDMENT_NOT_FOUND", "Amendment not found.")
	}
	return x, err
}

// loadAmendment reads one amendment of agreement with its acceptances and quote.
func (m *Module) loadAmendment(ctx context.Context, q querier, agreement, id ids.ID, lock bool) (Amendment, error) {
	sql := `SELECT ` + amendCols + amendFrom + `WHERE x.id=$1 AND x.agreement_id=$2`
	if lock {
		sql += ` FOR UPDATE OF x`
	}
	x, err := scanAmendment(q.QueryRow(ctx, sql, id, agreement))
	if err != nil {
		return x, err
	}
	if x.Acceptances, err = m.acceptances(ctx, q, x.ProposedVersionID); err != nil {
		return x, err
	}
	quote, err := scanQuote(q.QueryRow(ctx, `SELECT `+quoteCols+` FROM fee_quotes WHERE id=$1`, x.QuoteID))
	x.Quote = &quote
	return x, err
}

func (m *Module) acceptances(ctx context.Context, q querier, version ids.ID) ([]Acceptance, error) {
	rows, err := q.Query(ctx, `SELECT party,actor_domain,actor_id,digest,method,accepted_at FROM agreement_acceptances WHERE agreement_version_id=$1 ORDER BY accepted_at`, version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Acceptance{}
	for rows.Next() {
		var a Acceptance
		if err = rows.Scan(&a.Party, &a.ActorDomain, &a.ActorID, &a.Digest, &a.Method, &a.AcceptedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (m *Module) listAmendments(ctx context.Context, q querier, agreement ids.ID) ([]Amendment, error) {
	rows, err := q.Query(ctx, `SELECT `+amendCols+amendFrom+`WHERE x.agreement_id=$1 ORDER BY x.number DESC LIMIT 100`, agreement)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Amendment{}
	for rows.Next() {
		x, err := scanAmendment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (m *Module) amendmentEvent(ctx context.Context, g Agreement, x Amendment) (events.Envelope, error) {
	return m.rt.Event(ctx, "property_manager.amendment.updated.v1", "agreement_amendment", x.ID, map[string]any{"amendment_id": x.ID, "agreement_id": g.ID, "source": g.Source,
		"source_party_id": g.SourcePartyID, "number": x.Number, "state": x.State, "quote_id": x.QuoteID, "agreement_version_id": x.ProposedVersionID, "digest": x.Digest,
		"effective_on": x.EffectiveOn, "version": x.Version})
}

// moveAmendment transitions an amendment inside tx, recording history.
func (m *Module) moveAmendment(ctx context.Context, tx pgx.Tx, x *Amendment, to, reason, domain string, actor ids.ID) error {
	var r *string
	if reason != "" {
		r = &reason
	}
	if err := tx.QueryRow(ctx, `UPDATE agreement_amendments SET state=$2,state_reason=coalesce($3,state_reason),version=version+1,updated_at=now() WHERE id=$1 RETURNING version`, x.ID, to, r).Scan(&x.Version); err != nil {
		return err
	}
	from := x.State
	x.State = to
	if r != nil {
		x.StateReason = r
	}
	return m.amendmentHistory(ctx, tx, x.ID, from, to, reason, domain, actor)
}

func (m *Module) amendmentHistory(ctx context.Context, tx pgx.Tx, amendment ids.ID, from, to, reason, domain string, actor ids.ID) error {
	var f, rs, d *string
	if from != "" {
		f = &from
	}
	if reason != "" {
		rs = &reason
	}
	if domain != "" {
		d = &domain
	}
	var a *ids.ID
	if !actor.IsZero() {
		a = &actor
	}
	_, err := tx.Exec(ctx, `INSERT INTO amendment_status_history(id,amendment_id,from_state,to_state,reason,actor_domain,actor_id) VALUES($1,$2,$3,$4,$5,$6,$7)`, ids.New(), amendment, f, to, rs, d, a)
	return err
}

// versionQuote is the quote behind an agreement version.
func (m *Module) versionQuote(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, version ids.ID) (Quote, error) {
	return scanQuote(q.QueryRow(ctx, `SELECT `+quoteCols+` FROM fee_quotes WHERE id=(SELECT quote_id FROM agreement_versions WHERE id=$1)`, version))
}

// ---- proration ----

// ProrationPart is one side (outgoing or incoming price) of a proration.
type ProrationPart struct {
	Interval      string `json:"interval"`
	TotalMinor    int64  `json:"total_minor"`
	PeriodStart   string `json:"period_start,omitempty"`
	PeriodEnd     string `json:"period_end,omitempty"`
	PeriodDays    int    `json:"period_days"`
	RemainingDays int    `json:"remaining_days"`
	AmountMinor   int64  `json:"amount_minor"`
}

// Proration discloses how the change is billed for the billing period in
// which it takes effect: the unused part of the outgoing price is credited
// and the remaining part of the incoming price charged, by day. From the
// next period the new price applies in full. One-time prices are not
// prorated. Execution is Payment's (PM-11); this is the disclosed basis.
type Proration struct {
	Method          string        `json:"method"`
	EffectiveOn     string        `json:"effective_on"`
	Currency        string        `json:"currency"`
	Outgoing        ProrationPart `json:"outgoing"`
	Incoming        ProrationPart `json:"incoming"`
	CreditMinor     int64         `json:"credit_minor"`
	ChargeMinor     int64         `json:"charge_minor"`
	AdjustmentMinor int64         `json:"adjustment_minor"`
}

var periodMonths = map[string]int{"MONTHLY": 1, "QUARTERLY": 3, "ANNUAL": 12}

// prorate computes the proration of a price change taking effect on
// effective, for an agreement whose billing periods start on startsOn.
func prorate(startsOn, effective time.Time, currency, oldInterval string, oldTotal int64, newInterval string, newTotal int64) Proration {
	part := func(interval string, total int64) ProrationPart {
		p := ProrationPart{Interval: interval, TotalMinor: total}
		months, ok := periodMonths[interval]
		if !ok || effective.Before(startsOn) {
			return p
		}
		k := 0
		for !startsOn.AddDate(0, (k+1)*months, 0).After(effective) {
			k++
		}
		start, end := startsOn.AddDate(0, k*months, 0), startsOn.AddDate(0, (k+1)*months, 0)
		p.PeriodStart, p.PeriodEnd = start.Format("2006-01-02"), end.Format("2006-01-02")
		p.PeriodDays = int(end.Sub(start).Hours() / 24)
		p.RemainingDays = int(end.Sub(effective).Hours() / 24)
		if p.PeriodDays > 0 {
			p.AmountMinor = (total*int64(p.RemainingDays)*2 + int64(p.PeriodDays)) / (int64(p.PeriodDays) * 2) // rounded half up
		}
		return p
	}
	pr := Proration{Method: "DAILY_PRORATION", EffectiveOn: effective.Format("2006-01-02"), Currency: currency, Outgoing: part(oldInterval, oldTotal), Incoming: part(newInterval, newTotal)}
	if periodMonths[oldInterval] == 0 && periodMonths[newInterval] == 0 {
		pr.Method = "NOT_PRORATED_ONE_TIME"
	}
	pr.CreditMinor, pr.ChargeMinor = pr.Outgoing.AmountMinor, pr.Incoming.AmountMinor
	pr.AdjustmentMinor = pr.ChargeMinor - pr.CreditMinor
	return pr
}

// ---- proposing ----

// amendmentChange is a requested change, already expressed as a full new
// scope (attested by the source, or a subset of the current one).
type amendmentChange struct {
	PriceBookID ids.ID
	Scope       []ScopeItem
	Addons      []string
	TermMonths  int
	EffectiveOn string
	Reason      string
}

func sortedCopy(in []string) []string {
	out := append([]string{}, in...)
	sort.Strings(out)
	return out
}

// propose prices the change on an amendment quote and records the proposed
// version (QUOTED). partyName is who asked; both parties still accept.
func (m *Module) propose(ctx context.Context, tx pgx.Tx, g Agreement, partyName, domain string, actor ids.ID, c amendmentChange) (Amendment, []events.Envelope, error) {
	switch {
	case g.State != "ACTIVE":
		return Amendment{}, nil, apperrors.Conflict("AGREEMENT_NOT_ACTIVE", "Only an active agreement can be amended (it is "+g.State+").")
	case g.TerminationEffectiveOn != nil:
		return Amendment{}, nil, apperrors.Conflict("TERMINATION_NOTICE_GIVEN", "Notice of termination has been given; the agreement can no longer be amended.")
	}
	reason := strings.TrimSpace(c.Reason)
	if len(reason) < 3 || len(reason) > 500 {
		return Amendment{}, nil, apperrors.InvalidRequest("A reason of 3-500 characters is required.")
	}
	var open bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM agreement_amendments WHERE agreement_id=$1 AND state=ANY($2) AND expires_at>now())`, g.ID, openAmendment).Scan(&open); err != nil {
		return Amendment{}, nil, err
	}
	if open {
		return Amendment{}, nil, apperrors.Conflict("AMENDMENT_IN_PROGRESS", "Another amendment of this agreement is in progress; finish, reject or let it expire first.")
	}
	// Close an open amendment that lapsed but was not swept yet.
	lapsed, err := m.expireLapsed(ctx, tx, g)
	if err != nil {
		return Amendment{}, nil, err
	}
	cur, err := m.versionQuote(ctx, tx, g.CurrentVersionID)
	if err != nil {
		return Amendment{}, nil, err
	}
	starts, _ := time.Parse("2006-01-02", g.StartsOn)
	effective, err := time.Parse("2006-01-02", c.EffectiveOn)
	today := m.rt.Now().UTC().Truncate(24 * time.Hour)
	if err != nil || effective.Before(today) || effective.Before(starts) {
		return Amendment{}, nil, apperrors.InvalidRequest("effective_on must be a date from today and within the agreement.")
	}
	if c.TermMonths < 1 || c.TermMonths > 120 || !starts.AddDate(0, c.TermMonths, 0).After(effective) {
		return Amendment{}, nil, apperrors.InvalidRequest("term_months (1-120, counted from the agreement start) must run past effective_on.")
	}
	if c.PriceBookID.IsZero() {
		c.PriceBookID = cur.PriceBookID
	}
	q, serviceCode, err := m.price(ctx, tx, quoteInput{ProfileID: cur.ProfileID, PriceBookID: c.PriceBookID, Scope: c.Scope, Addons: c.Addons, BillingStart: c.EffectiveOn, TermMonths: c.TermMonths},
		capacityCredit{Rule: cur.capacityRule, Units: cur.UnitCount})
	if err != nil {
		return Amendment{}, nil, err
	}
	var curService string
	if err = tx.QueryRow(ctx, `SELECT service_code FROM package_versions WHERE id=$1`, cur.PackageVersionID).Scan(&curService); err != nil {
		return Amendment{}, nil, err
	}
	if q.ManagerOwnerType != g.ManagerOwnerType || q.ManagerOwnerID != g.ManagerOwnerID || serviceCode != curService {
		return Amendment{}, nil, apperrors.Unprocessable("SERVICE_CHANGE_REQUIRES_NEW_APPOINTMENT", "An amendment keeps the same manager and service; a different service needs a new appointment.")
	}
	changes := []string{}
	if q.ScopeDigest != cur.ScopeDigest {
		changes = append(changes, "SCOPE")
	}
	if !slices.Equal(sortedCopy(q.Addons), sortedCopy(cur.Addons)) {
		changes = append(changes, "COVERAGE")
	}
	if c.TermMonths != cur.TermMonths {
		changes = append(changes, "TERM")
	}
	if q.PackageID != cur.PackageID || q.PackageVersionID != cur.PackageVersionID || q.PriceBookID != cur.PriceBookID {
		changes = append(changes, "PACKAGE")
	}
	// A published revision can change the charge without replacing
	// either book. Keep both versions bound to their own signed quotes.
	if q.PriceBookVersionID != cur.PriceBookVersionID {
		changes = append(changes, "PRICE")
	}
	if len(changes) == 0 {
		return Amendment{}, nil, apperrors.Unprocessable("NO_CHANGE", "The requested scope, coverage, term, package and price are those already agreed.")
	}
	before, after := map[ids.ID]bool{}, map[ids.ID]bool{}
	for _, it := range cur.Scope {
		before[it.PropertyID] = true
	}
	added, removed := []ids.ID{}, []ids.ID{}
	for _, it := range q.Scope {
		after[it.PropertyID] = true
		if !before[it.PropertyID] {
			added = append(added, it.PropertyID)
		}
	}
	for _, it := range cur.Scope {
		if !after[it.PropertyID] {
			removed = append(removed, it.PropertyID)
		}
	}
	q.Source, q.SourcePartyID = g.Source, g.SourcePartyID
	if err = m.insertQuote(ctx, tx, &q, actor, &g.ID); err != nil {
		return Amendment{}, nil, err
	}
	x := Amendment{ID: ids.New(), AgreementID: g.ID, RequestedByParty: partyName, Reason: reason, Changes: changes, BaseVersionID: g.CurrentVersionID, QuoteID: q.ID,
		ProposedVersionID: ids.New(), EffectiveOn: c.EffectiveOn, AddedPropertyIDs: added, RemovedPropertyIDs: removed, State: "DRAFT", ExpiresAt: q.ExpiresAt, Version: 1}
	if err = tx.QueryRow(ctx, `SELECT coalesce(max(number),0)+1 FROM agreement_amendments WHERE agreement_id=$1`, g.ID).Scan(&x.Number); err != nil {
		return Amendment{}, nil, err
	}
	pr := prorate(starts, effective, q.Currency, cur.Interval, cur.TotalMinor, q.Interval, q.TotalMinor)
	terms, _, err := m.buildTerms(ctx, tx, q, starts)
	if err != nil {
		return Amendment{}, nil, err
	}
	terms["amendment"] = map[string]any{"number": x.Number, "base_version_id": g.CurrentVersionID, "base_digest": g.Digest, "effective_on": c.EffectiveOn, "changes": changes,
		"added_property_ids": added, "removed_property_ids": removed, "proration": pr, "reason": reason}
	digest, _ := digestOf(terms)
	raw, _ := json.Marshal(terms)
	prRaw, _ := json.Marshal(pr)
	var number int
	if err = tx.QueryRow(ctx, `SELECT max(number)+1 FROM agreement_versions WHERE agreement_id=$1`, g.ID).Scan(&number); err != nil {
		return Amendment{}, nil, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO agreement_versions(id,agreement_id,number,quote_id,terms,digest) VALUES($1,$2,$3,$4,$5,$6)`, x.ProposedVersionID, g.ID, number, q.ID, raw, digest); err != nil {
		return Amendment{}, nil, err
	}
	if err = tx.QueryRow(ctx, `INSERT INTO agreement_amendments(id,agreement_id,number,requested_by_party,requested_by_domain,requested_by_actor,reason,changes,base_version_id,quote_id,proposed_version_id,
			effective_on,proration,added_property_ids,removed_property_ids,state,expires_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,'DRAFT',$16) RETURNING created_at`,
		x.ID, g.ID, x.Number, partyName, domain, actor, reason, changes, g.CurrentVersionID, q.ID, x.ProposedVersionID, effective, prRaw, added, removed, x.ExpiresAt).Scan(&x.CreatedAt); err != nil {
		if database.IsUniqueViolation(err, "") {
			return Amendment{}, nil, apperrors.Conflict("AMENDMENT_IN_PROGRESS", "Another amendment of this agreement is in progress.")
		}
		return Amendment{}, nil, err
	}
	if err = m.amendmentHistory(ctx, tx, x.ID, "", "DRAFT", reason, domain, actor); err != nil {
		return Amendment{}, nil, err
	}
	if err = m.moveAmendment(ctx, tx, &x, "QUOTED", "", domain, actor); err != nil {
		return Amendment{}, nil, err
	}
	x, err = m.loadAmendment(ctx, tx, g.ID, x.ID, false)
	return x, lapsed, err
}

func (m *Module) proposed(ctx context.Context, g Agreement, x Amendment, lapsed []events.Envelope) (domainkit.Change, error) {
	ev, err := m.amendmentEvent(ctx, g, x)
	if err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Status: http.StatusCreated, Body: x, Events: append(lapsed, ev),
		Audit: &audit.Event{Action: "agreement.amendment_proposed", TargetType: "agreement", TargetID: g.ID,
			Metadata: map[string]any{"amendment_id": x.ID, "changes": x.Changes, "quote_id": x.QuoteID, "digest": x.Digest, "party": x.RequestedByParty}}}, nil
}

// ---- accepting, rejecting, readback ----

// acceptAmendment records one party's acceptance of the exact proposed
// version. When both have accepted, the amendment quote is accepted, the
// extra capacity held, and the amendment waits for the source
// (ACCEPTED_BY_PARTIES → PENDING_SOURCE).
func (m *Module) acceptAmendment(ctx context.Context, tx pgx.Tx, g Agreement, x Amendment, partyName, domain string, actor ids.ID, digest string) (domainkit.Change, error) {
	switch {
	case x.State != "QUOTED":
		return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "The amendment is "+x.State+".")
	case g.State != "ACTIVE" || g.TerminationEffectiveOn != nil:
		return domainkit.Change{}, apperrors.Conflict("AGREEMENT_NOT_ACTIVE", "The agreement is no longer open to amendment.")
	case digest != x.Digest:
		return domainkit.Change{}, apperrors.Conflict("AGREEMENT_VERSION_MISMATCH", "Review the proposed terms (digest "+x.Digest+").")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO agreement_acceptances(id,agreement_version_id,party,actor_domain,actor_id,digest) VALUES($1,$2,$3,$4,$5,$6)`, ids.New(), x.ProposedVersionID, partyName, domain, actor, digest); err != nil {
		if database.IsUniqueViolation(err, "") {
			return domainkit.Change{}, apperrors.Conflict("ALREADY_ACCEPTED", "This party has already accepted this amendment.")
		}
		return domainkit.Change{}, err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM agreement_acceptances WHERE agreement_version_id=$1`, x.ProposedVersionID).Scan(&n); err != nil {
		return domainkit.Change{}, err
	}
	if n == 2 {
		tag, err := tx.Exec(ctx, `UPDATE fee_quotes SET state='ACCEPTED',accepted_at=now() WHERE id=$1 AND state='LOCKED' AND expires_at>now()`, x.QuoteID)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() == 0 {
			return domainkit.Change{}, apperrors.Conflict("QUOTE_EXPIRED", "The amendment quote has expired; propose the amendment again.")
		}
		cur, err := m.versionQuote(ctx, tx, x.BaseVersionID)
		if err != nil {
			return domainkit.Change{}, err
		}
		units := x.Quote.UnitCount
		if x.Quote.capacityRule == cur.capacityRule {
			units -= cur.UnitCount
		}
		if units > 0 {
			res, err := firms.Reserve(ctx, tx, x.Quote.capacityRule, units, "AMENDMENT", x.ID, m.rt.Now().Add(amendmentSourceTTL))
			if err != nil {
				return domainkit.Change{}, err
			}
			if _, err = tx.Exec(ctx, `UPDATE agreement_amendments SET capacity_reservation_id=$2 WHERE id=$1`, x.ID, res); err != nil {
				return domainkit.Change{}, err
			}
		}
		if err = m.moveAmendment(ctx, tx, &x, "ACCEPTED_BY_PARTIES", "", domain, actor); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.moveAmendment(ctx, tx, &x, "PENDING_SOURCE", "", domain, actor); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE agreement_amendments SET expires_at=$2 WHERE id=$1`, x.ID, m.rt.Now().Add(amendmentSourceTTL)); err != nil {
			return domainkit.Change{}, err
		}
	}
	x, err := m.loadAmendment(ctx, tx, g.ID, x.ID, false)
	if err != nil {
		return domainkit.Change{}, err
	}
	ev, err := m.amendmentEvent(ctx, g, x)
	if err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Body: x, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "agreement.amendment_accepted", TargetType: "agreement", TargetID: g.ID,
		Metadata: map[string]any{"amendment_id": x.ID, "party": partyName, "digest": digest}}}, nil
}

// closeAmendment ends an open amendment (REJECTED, CANCELLED or EXPIRED),
// releasing held capacity and an unaccepted amendment quote.
func (m *Module) closeAmendment(ctx context.Context, tx pgx.Tx, x *Amendment, to, reason, domain string, actor ids.ID) error {
	if x.reservation != nil {
		if err := firms.Release(ctx, tx, *x.reservation); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE fee_quotes SET state=CASE WHEN expires_at<=now() THEN 'EXPIRED' ELSE 'CANCELLED' END WHERE id=$1 AND state='LOCKED'`, x.QuoteID); err != nil {
		return err
	}
	return m.moveAmendment(ctx, tx, x, to, reason, domain, actor)
}

func (m *Module) rejectAmendment(ctx context.Context, tx pgx.Tx, g Agreement, x Amendment, partyName, domain string, actor ids.ID, reason string) (domainkit.Change, error) {
	reason = strings.TrimSpace(reason)
	to := "REJECTED"
	switch {
	case len(reason) < 3 || len(reason) > 500:
		return domainkit.Change{}, apperrors.InvalidRequest("A reason of 3-500 characters is required.")
	case x.State == "QUOTED":
	case partyName == "OWNER" && x.State == "PENDING_SOURCE":
		to = "CANCELLED" // the source declines to apply an accepted change
	default:
		return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "The amendment is "+x.State+".")
	}
	if err := m.closeAmendment(ctx, tx, &x, to, reason, domain, actor); err != nil {
		return domainkit.Change{}, err
	}
	ev, err := m.amendmentEvent(ctx, g, x)
	if err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Body: x, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "agreement.amendment_" + strings.ToLower(to), TargetType: "agreement", TargetID: g.ID,
		Metadata: map[string]any{"amendment_id": x.ID, "party": partyName, "reason": reason}}}, nil
}

// expireLapsed closes the agreement's open amendments whose time ran out
// and returns their events.
func (m *Module) expireLapsed(ctx context.Context, tx pgx.Tx, g Agreement) ([]events.Envelope, error) {
	rows, err := tx.Query(ctx, `SELECT `+amendCols+amendFrom+`WHERE x.agreement_id=$1 AND x.state=ANY($2) AND x.expires_at<=now() FOR UPDATE OF x`, g.ID, openAmendment)
	if err != nil {
		return nil, err
	}
	var due []Amendment
	for rows.Next() {
		x, err := scanAmendment(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		due = append(due, x)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	var evs []events.Envelope
	for i := range due {
		if err = tx.QueryRow(ctx, `SELECT state FROM agreement_amendments WHERE id=$1`, due[i].ID).Scan(&due[i].State); err != nil {
			return nil, err
		}
		if err = m.closeAmendment(ctx, tx, &due[i], "EXPIRED", "NOT_COMPLETED_IN_TIME", "", ids.Nil); err != nil {
			return nil, err
		}
		ev, err := m.amendmentEvent(ctx, g, due[i])
		if err != nil {
			return nil, err
		}
		evs = append(evs, ev)
	}
	return evs, nil
}

// ---- source change readback (PENDING_SOURCE → EFFECTIVE) ----

// makeEffective checks that the source's canonical assignments match the
// amended scope (every property in it bound and live, every removed
// property's assignment ended), then makes the proposed version current,
// moves the agreement's term and capacity, and records EFFECTIVE.
func (m *Module) makeEffective(ctx context.Context, tx pgx.Tx, g Agreement, x Amendment, pty party) (domainkit.Change, error) {
	if x.State != "PENDING_SOURCE" {
		return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "The amendment is "+x.State+".")
	}
	if g.State != "ACTIVE" && g.State != "SUSPENDED" {
		return domainkit.Change{}, apperrors.Conflict("AGREEMENT_NOT_ACTIVE", "The agreement is "+g.State+".")
	}
	status := map[ids.ID]string{}
	rows, err := tx.Query(ctx, `SELECT property_id,status FROM source_assignment_bindings WHERE agreement_id=$1 ORDER BY bound_at`, g.ID)
	if err != nil {
		return domainkit.Change{}, err
	}
	for rows.Next() {
		var p ids.ID
		var s string
		if err = rows.Scan(&p, &s); err != nil {
			rows.Close()
			return domainkit.Change{}, err
		}
		// Any live binding wins over an ended one for the same property.
		if prev, ok := status[p]; !ok || sourceEnded[prev] {
			status[p] = s
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return domainkit.Change{}, err
	}
	var missing, lingering []string
	for _, it := range x.Quote.Scope {
		if s := status[it.PropertyID]; s != "ACTIVE" && s != "ACCEPTED" && s != "SUSPENDED" {
			missing = append(missing, it.PropertyID.String())
		}
	}
	for _, p := range x.RemovedPropertyIDs {
		if s, ok := status[p]; ok && !sourceEnded[s] {
			lingering = append(lingering, p.String())
		}
	}
	if len(missing) > 0 || len(lingering) > 0 {
		msg := "The source has not finished the change."
		if len(missing) > 0 {
			msg += " Not yet bound and active: " + strings.Join(missing, ", ") + "."
		}
		if len(lingering) > 0 {
			msg += " Still assigned although removed: " + strings.Join(lingering, ", ") + "."
		}
		return domainkit.Change{}, apperrors.Conflict("AMENDMENT_SOURCE_PENDING", msg)
	}
	a, err := scanAppt(tx.QueryRow(ctx, `SELECT `+apptCols+apptFrom+`WHERE a.id=$1 FOR UPDATE OF a`, g.AppointmentID))
	if err != nil {
		return domainkit.Change{}, err
	}
	cur, err := m.versionQuote(ctx, tx, x.BaseVersionID)
	if err != nil {
		return domainkit.Change{}, err
	}
	// Capacity: the agreement now holds the amended unit count on its rule.
	switch {
	case a.reservation == nil:
	case x.Quote.capacityRule == cur.capacityRule:
		if x.reservation != nil {
			if err = firms.Release(ctx, tx, *x.reservation); err != nil {
				return domainkit.Change{}, err
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE capacity_reservations SET units=$2,updated_at=now() WHERE id=$1`, *a.reservation, x.Quote.UnitCount); err != nil {
			return domainkit.Change{}, err
		}
	default:
		if x.reservation == nil {
			return domainkit.Change{}, apperrors.Conflict("RESERVATION_EXPIRED", "The capacity held for this amendment is gone.")
		}
		if err = firms.Confirm(ctx, tx, *x.reservation); err != nil {
			return domainkit.Change{}, err
		}
		if err = firms.Release(ctx, tx, *a.reservation); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE appointment_requests SET capacity_reservation_id=$2,version=version+1,updated_at=now() WHERE id=$1`, a.ID, *x.reservation); err != nil {
			return domainkit.Change{}, err
		}
	}
	starts, _ := time.Parse("2006-01-02", g.StartsOn)
	if _, err = tx.Exec(ctx, `UPDATE management_agreements SET current_version_id=$2,ends_on=$3,version=version+1,updated_at=now() WHERE id=$1`,
		g.ID, x.ProposedVersionID, starts.AddDate(0, x.Quote.TermMonths, 0)); err != nil {
		return domainkit.Change{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE agreement_amendments SET effective_at=now() WHERE id=$1`, x.ID); err != nil {
		return domainkit.Change{}, err
	}
	if err = m.moveAmendment(ctx, tx, &x, "EFFECTIVE", "", pty.Domain, pty.Actor); err != nil {
		return domainkit.Change{}, err
	}
	if x, err = m.loadAmendment(ctx, tx, g.ID, x.ID, false); err != nil {
		return domainkit.Change{}, err
	}
	if g, err = m.loadAgreement(ctx, tx, g.ID, false); err != nil {
		return domainkit.Change{}, err
	}
	ae, err := m.amendmentEvent(ctx, g, x)
	if err != nil {
		return domainkit.Change{}, err
	}
	ge, err := m.agreementEvent(ctx, g)
	if err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Body: x, Events: []events.Envelope{ae, ge}, Audit: &audit.Event{Action: "agreement.amendment_effective", TargetType: "agreement", TargetID: g.ID,
		Metadata: map[string]any{"amendment_id": x.ID, "agreement_version_id": x.ProposedVersionID, "effective_on": x.EffectiveOn}}}, nil
}

// ---- termination and handover ----

// endAgreement ends an agreement (TERMINATED or EXPIRED) with its
// appointment (TERMINATED or REVOKED): open amendments are cancelled,
// capacity is released and a handover case opened (keys, documents, open
// tasks and balances; no operational access during handover). It is the
// one place termination happens, whoever caused it.
func (m *Module) endAgreement(ctx context.Context, tx pgx.Tx, g Agreement, final, apptTo, by, reason, domain string, actor ids.ID) ([]events.Envelope, error) {
	if _, err := tx.Exec(ctx, `UPDATE management_agreements SET state=$2,terminated_at=now(),termination_requested_by=coalesce(termination_requested_by,$3),
		termination_reason=coalesce(termination_reason,$4),version=version+1,updated_at=now() WHERE id=$1`, g.ID, final, by, reason); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT `+amendCols+amendFrom+`WHERE x.agreement_id=$1 AND x.state=ANY($2) FOR UPDATE OF x`, g.ID, openAmendment)
	if err != nil {
		return nil, err
	}
	var open []Amendment
	for rows.Next() {
		x, err := scanAmendment(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		open = append(open, x)
	}
	rows.Close()
	var evs []events.Envelope
	for i := range open {
		if err = tx.QueryRow(ctx, `SELECT state FROM agreement_amendments WHERE id=$1`, open[i].ID).Scan(&open[i].State); err != nil {
			return nil, err
		}
		if err = m.closeAmendment(ctx, tx, &open[i], "CANCELLED", "AGREEMENT_ENDED", domain, actor); err != nil {
			return nil, err
		}
		ev, err := m.amendmentEvent(ctx, g, open[i])
		if err != nil {
			return nil, err
		}
		evs = append(evs, ev)
	}
	a, err := scanAppt(tx.QueryRow(ctx, `SELECT `+apptCols+apptFrom+`WHERE a.id=$1 FOR UPDATE OF a`, g.AppointmentID))
	if err != nil {
		return nil, err
	}
	if a.State == "ACTIVE" || a.State == "SUSPENDED" || a.State == "PENDING_AUTHORITY" {
		if err = m.release(ctx, tx, a); err != nil {
			return nil, err
		}
		if err = m.move(ctx, tx, &a, apptTo, reason, domain, actor); err != nil {
			return nil, err
		}
		ev, err := m.apptEvent(ctx, a)
		if err != nil {
			return nil, err
		}
		evs = append(evs, ev)
	}
	items, _ := json.Marshal([]map[string]any{
		{"kind": "KEYS", "state": "PENDING", "description": "Return keys, access devices and codes; access is revoked at the source."},
		{"kind": "DOCUMENTS", "state": "PENDING", "description": "Hand over property documents, inspection records and tenancy files."},
		{"kind": "OPEN_TASKS", "state": "PENDING", "description": "Close or transfer open tasks, work orders and viewings."},
		{"kind": "BALANCES", "state": "PENDING", "description": "Final settlement under the agreement terms, executed by Payment."},
	})
	handoverID := ids.New()
	tag, err := tx.Exec(ctx, `INSERT INTO handover_cases(id,agreement_id,appointment_id,source,source_party_id,manager_owner_type,manager_owner_id,opened_by,reason,items,due_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT (agreement_id) DO NOTHING`,
		handoverID, g.ID, g.AppointmentID, g.Source, g.SourcePartyID, g.ManagerOwnerType, g.ManagerOwnerID, by, reason, items, m.rt.Now().Add(handoverDue))
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 1 && g.ManagerOwnerType == "ACCOUNT" {
		if err = notify.Enqueue(ctx, tx, g.ManagerOwnerID, notify.TemplateHandoverOpened, map[string]string{"agreement_ref": g.ID.String(),
			"due_at": m.rt.Now().Add(handoverDue).Format("2 January 2006")}, "handover:"+g.ID.String()); err != nil {
			return nil, err
		}
	}
	if tag.RowsAffected() == 1 {
		ev, err := m.rt.Event(ctx, "property_manager.handover.opened.v1", "handover_case", handoverID, map[string]any{"handover_case_id": handoverID, "agreement_id": g.ID,
			"source": g.Source, "source_party_id": g.SourcePartyID, "opened_by": by, "reason": reason, "due_at": m.rt.Now().Add(handoverDue)})
		if err != nil {
			return nil, err
		}
		evs = append(evs, ev)
	}
	if g, err = m.loadAgreement(ctx, tx, g.ID, false); err != nil {
		return nil, err
	}
	ge, err := m.agreementEvent(ctx, g)
	if err != nil {
		return nil, err
	}
	return append(evs, ge), nil
}

type terminateInput struct {
	Reason string `json:"reason" schema:"required,min=3,max=500"`
}

// terminateSource ends the agreement at once: the source has revoked or is
// revoking its canonical assignments (it is the authority), so access stops
// now and handover begins.
func (m *Module) terminateSource(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "agreement_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in terminateInput
	m.rt.Command(w, r, "agreements.terminate.source", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		g, pty, err := m.sourceAgreement(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		reason := strings.TrimSpace(in.Reason)
		switch {
		case len(reason) < 3 || len(reason) > 500:
			return domainkit.Change{}, apperrors.InvalidRequest("A reason of 3-500 characters is required.")
		case g.State != "SIGNED" && g.State != "ACTIVE" && g.State != "SUSPENDED":
			return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "The agreement is "+g.State+"; an agreement that is not yet signed is ended by cancelling the appointment.")
		}
		evs, err := m.endAgreement(ctx, tx, g, "TERMINATED", "TERMINATED", "OWNER", reason, pty.Domain, pty.Actor)
		if err != nil {
			return domainkit.Change{}, err
		}
		if g, err = m.loadAgreement(ctx, tx, g.ID, false); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: g, Events: evs, Audit: &audit.Event{Action: "agreement.terminated", TargetType: "agreement", TargetID: g.ID, Metadata: map[string]any{"by": "OWNER", "reason": reason}}}, nil
	})
}

func noticePeriod(raw json.RawMessage) (int, error) {
	var terms struct {
		Termination struct {
			NoticeDays *int `json:"notice_days"`
		} `json:"termination"`
	}
	if err := json.Unmarshal(raw, &terms); err != nil || terms.Termination.NoticeDays == nil || *terms.Termination.NoticeDays < 0 {
		return 0, apperrors.Conflict("NOTICE_PERIOD_UNAVAILABLE", "The notice period cannot be verified against the signed agreement.")
	}
	return *terms.Termination.NoticeDays, nil
}

// terminateManager records the manager's notice; the agreement ends when
// the agreed notice period has run (the source is told by the agreement
// state and revokes its assignment). Open amendments are cancelled.
func (m *Module) terminateManager(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "agreement_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in terminateInput
	m.rt.Command(w, r, "agreements.terminate.manager", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		g, err := m.managerAgreement(ctx, tx, id, true, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		reason := strings.TrimSpace(in.Reason)
		switch {
		case len(reason) < 3 || len(reason) > 500:
			return domainkit.Change{}, apperrors.InvalidRequest("A reason of 3-500 characters is required.")
		case g.State != "ACTIVE" && g.State != "SUSPENDED":
			return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "The agreement is "+g.State+".")
		case g.TerminationEffectiveOn != nil:
			return domainkit.Change{}, apperrors.Conflict("TERMINATION_NOTICE_GIVEN", "Notice of termination has already been given (effective "+*g.TerminationEffectiveOn+").")
		}
		days, err := noticePeriod(g.Terms)
		if err != nil {
			return domainkit.Change{}, err
		}
		effective := m.rt.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, days)
		actor := domainkit.ActorID(ctx)
		domain := string(platform.DomainPropertyManager)
		if _, err = tx.Exec(ctx, `UPDATE management_agreements SET termination_requested_by='MANAGER',termination_reason=$2,termination_effective_on=$3,version=version+1,updated_at=now() WHERE id=$1`,
			g.ID, reason, effective); err != nil {
			return domainkit.Change{}, err
		}
		var evs []events.Envelope
		open, err := m.listAmendments(ctx, tx, g.ID)
		if err != nil {
			return domainkit.Change{}, err
		}
		for i := range open {
			if !slices.Contains(openAmendment, open[i].State) {
				continue
			}
			if open[i], err = m.loadAmendment(ctx, tx, g.ID, open[i].ID, true); err != nil {
				return domainkit.Change{}, err
			}
			if err = m.closeAmendment(ctx, tx, &open[i], "CANCELLED", "TERMINATION_NOTICE", domain, actor); err != nil {
				return domainkit.Change{}, err
			}
			ev, err := m.amendmentEvent(ctx, g, open[i])
			if err != nil {
				return domainkit.Change{}, err
			}
			evs = append(evs, ev)
		}
		if effective.After(m.rt.Now()) {
			if g, err = m.loadAgreement(ctx, tx, g.ID, false); err != nil {
				return domainkit.Change{}, err
			}
			ge, err := m.agreementEvent(ctx, g)
			if err != nil {
				return domainkit.Change{}, err
			}
			evs = append(evs, ge)
		} else {
			ended, err := m.endAgreement(ctx, tx, g, "TERMINATED", "TERMINATED", "MANAGER", reason, domain, actor)
			if err != nil {
				return domainkit.Change{}, err
			}
			evs = append(evs, ended...)
			if g, err = m.loadAgreement(ctx, tx, g.ID, false); err != nil {
				return domainkit.Change{}, err
			}
		}
		return domainkit.Change{Body: g, Events: evs, Audit: &audit.Event{Action: "agreement.termination_notice", TargetType: "agreement", TargetID: g.ID,
			Metadata: map[string]any{"by": "MANAGER", "reason": reason, "effective_on": effective.Format("2006-01-02")}}}, nil
	})
}

// ---- HTTP: source (internal) ----

type amendmentInput struct {
	PriceBookID *ids.ID     `json:"price_book_id,omitempty"`
	Scope       []ScopeItem `json:"scope" schema:"required,maxItems=200"`
	Addons      []string    `json:"addons,omitempty" schema:"maxItems=20"`
	TermMonths  int         `json:"term_months" schema:"required,min=1,max=120"`
	EffectiveOn string      `json:"effective_on" schema:"required,pattern=^\\d{4}-\\d{2}-\\d{2}$"`
	Reason      string      `json:"reason" schema:"required,min=3,max=500"`
}

func (m *Module) proposeSource(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "agreement_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in amendmentInput
	m.rt.Command(w, r, "agreements.amend.source", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		g, pty, err := m.sourceAgreement(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		c := amendmentChange{Scope: in.Scope, Addons: in.Addons, TermMonths: in.TermMonths, EffectiveOn: in.EffectiveOn, Reason: in.Reason}
		if in.PriceBookID != nil {
			c.PriceBookID = *in.PriceBookID
		}
		x, lapsed, err := m.propose(ctx, tx, g, "OWNER", pty.Domain, pty.Actor, c)
		if err != nil {
			return domainkit.Change{}, err
		}
		return m.proposed(ctx, g, x, lapsed)
	})
}

// sourceAmendmentCommand runs fn on a locked agreement and amendment of the
// requesting source party.
func (m *Module) sourceAmendmentCommand(w http.ResponseWriter, r *http.Request, scope string, in any, fn func(ctx context.Context, tx pgx.Tx, g Agreement, x Amendment, pty party) (domainkit.Change, error)) {
	id, err := param(r, "agreement_id")
	var aid ids.ID
	if err == nil {
		aid, err = param(r, "amendment_id")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	m.rt.Command(w, r, scope, in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		g, pty, err := m.sourceAgreement(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		x, err := m.loadAmendment(ctx, tx, g.ID, aid, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		return fn(ctx, tx, g, x, pty)
	})
}

func (m *Module) acceptAmendmentSource(w http.ResponseWriter, r *http.Request) {
	var in digestInput
	m.sourceAmendmentCommand(w, r, "agreements.amendment.accept.owner", &in, func(ctx context.Context, tx pgx.Tx, g Agreement, x Amendment, pty party) (domainkit.Change, error) {
		return m.acceptAmendment(ctx, tx, g, x, "OWNER", pty.Domain, pty.Actor, in.Digest)
	})
}

func (m *Module) rejectAmendmentSource(w http.ResponseWriter, r *http.Request) {
	var in terminateInput
	m.sourceAmendmentCommand(w, r, "agreements.amendment.reject.owner", &in, func(ctx context.Context, tx pgx.Tx, g Agreement, x Amendment, pty party) (domainkit.Change, error) {
		return m.rejectAmendment(ctx, tx, g, x, "OWNER", pty.Domain, pty.Actor, in.Reason)
	})
}

func (m *Module) effectiveAmendmentSource(w http.ResponseWriter, r *http.Request) {
	m.sourceAmendmentCommand(w, r, "agreements.amendment.effective", nil, func(ctx context.Context, tx pgx.Tx, g Agreement, x Amendment, pty party) (domainkit.Change, error) {
		return m.makeEffective(ctx, tx, g, x, pty)
	})
}

func (m *Module) getAmendmentSource(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "agreement_id")
	var aid ids.ID
	if err == nil {
		aid, err = param(r, "amendment_id")
	}
	var x Amendment
	if err == nil {
		_, _, err = m.sourceAgreement(r.Context(), m.rt.Pool, id, false)
	}
	if err == nil {
		x, err = m.loadAmendment(r.Context(), m.rt.Pool, id, aid, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, x)
}

func (m *Module) listAmendmentsSource(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "agreement_id")
	var out []Amendment
	if err == nil {
		_, _, err = m.sourceAgreement(r.Context(), m.rt.Pool, id, false)
	}
	if err == nil {
		out, err = m.listAmendments(r.Context(), m.rt.Pool, id)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

// ---- HTTP: manager ----

type amendmentRequestInput struct {
	PriceBookID       *ids.ID   `json:"price_book_id,omitempty"`
	RemovePropertyIDs []ids.ID  `json:"remove_property_ids,omitempty" schema:"maxItems=200"`
	Addons            *[]string `json:"addons,omitempty" schema:"maxItems=20"`
	TermMonths        int       `json:"term_months,omitempty" schema:"min=0,max=120"`
	EffectiveOn       string    `json:"effective_on" schema:"required,pattern=^\\d{4}-\\d{2}-\\d{2}$"`
	Reason            string    `json:"reason" schema:"required,min=3,max=500"`
}

// proposeManager is the manager's amendment request. The manager can drop
// properties, change coverage, term or package; adding properties needs
// the source's attestation and is proposed by the owner.
func (m *Module) proposeManager(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "agreement_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in amendmentRequestInput
	m.rt.Command(w, r, "agreements.amend.manager", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		g, err := m.managerAgreement(ctx, tx, id, true, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		cur, err := m.versionQuote(ctx, tx, g.CurrentVersionID)
		if err != nil {
			return domainkit.Change{}, err
		}
		drop := map[ids.ID]bool{}
		for _, p := range in.RemovePropertyIDs {
			drop[p] = true
		}
		c := amendmentChange{Addons: cur.Addons, TermMonths: cur.TermMonths, EffectiveOn: in.EffectiveOn, Reason: in.Reason}
		for _, it := range cur.Scope {
			if drop[it.PropertyID] {
				delete(drop, it.PropertyID)
				continue
			}
			c.Scope = append(c.Scope, it)
		}
		switch {
		case len(drop) > 0:
			return domainkit.Change{}, apperrors.Unprocessable("PROPERTY_NOT_IN_SCOPE", "Only properties in the agreement can be removed.")
		case len(c.Scope) == 0:
			return domainkit.Change{}, apperrors.Unprocessable("SCOPE_EMPTY", "At least one property must remain; to end the agreement, terminate it.")
		}
		if in.Addons != nil {
			c.Addons = *in.Addons
		}
		if in.TermMonths > 0 {
			c.TermMonths = in.TermMonths
		}
		if in.PriceBookID != nil {
			c.PriceBookID = *in.PriceBookID
		}
		x, lapsed, err := m.propose(ctx, tx, g, "MANAGER", string(platform.DomainPropertyManager), domainkit.ActorID(ctx), c)
		if err != nil {
			return domainkit.Change{}, err
		}
		return m.proposed(ctx, g, x, lapsed)
	})
}

func (m *Module) managerAmendmentCommand(w http.ResponseWriter, r *http.Request, scope string, in any, fn func(ctx context.Context, tx pgx.Tx, g Agreement, x Amendment) (domainkit.Change, error)) {
	id, err := param(r, "agreement_id")
	var aid ids.ID
	if err == nil {
		aid, err = param(r, "amendment_id")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	m.rt.Command(w, r, scope, in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		g, err := m.managerAgreement(ctx, tx, id, true, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		x, err := m.loadAmendment(ctx, tx, g.ID, aid, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		return fn(ctx, tx, g, x)
	})
}

func (m *Module) acceptAmendmentManager(w http.ResponseWriter, r *http.Request) {
	var in digestInput
	m.managerAmendmentCommand(w, r, "agreements.amendment.accept.manager", &in, func(ctx context.Context, tx pgx.Tx, g Agreement, x Amendment) (domainkit.Change, error) {
		return m.acceptAmendment(ctx, tx, g, x, "MANAGER", string(platform.DomainPropertyManager), domainkit.ActorID(ctx), in.Digest)
	})
}

func (m *Module) rejectAmendmentManager(w http.ResponseWriter, r *http.Request) {
	var in terminateInput
	m.managerAmendmentCommand(w, r, "agreements.amendment.reject.manager", &in, func(ctx context.Context, tx pgx.Tx, g Agreement, x Amendment) (domainkit.Change, error) {
		return m.rejectAmendment(ctx, tx, g, x, "MANAGER", string(platform.DomainPropertyManager), domainkit.ActorID(ctx), in.Reason)
	})
}

func (m *Module) getAmendmentManager(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "agreement_id")
	var aid ids.ID
	if err == nil {
		aid, err = param(r, "amendment_id")
	}
	var x Amendment
	if err == nil {
		_, err = m.managerAgreement(r.Context(), m.rt.Pool, id, false, false)
	}
	if err == nil {
		x, err = m.loadAmendment(r.Context(), m.rt.Pool, id, aid, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, x)
}

func (m *Module) listAmendmentsManager(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "agreement_id")
	var out []Amendment
	if err == nil {
		_, err = m.managerAgreement(r.Context(), m.rt.Pool, id, false, false)
	}
	if err == nil {
		out, err = m.listAmendments(r.Context(), m.rt.Pool, id)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

// ---- sweep ----

// sweepAmendmentsAndNotices expires lapsed amendments and ends agreements
// whose manager notice period has run.
func (m *Module) sweepAmendmentsAndNotices(ctx context.Context) error {
	collect := func(sql string) ([]ids.ID, error) {
		rows, err := m.rt.Pool.Query(ctx, sql)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []ids.ID
		for rows.Next() {
			var id ids.ID
			if err = rows.Scan(&id); err != nil {
				return nil, err
			}
			out = append(out, id)
		}
		return out, rows.Err()
	}
	lapsed, err := collect(`SELECT DISTINCT agreement_id FROM agreement_amendments WHERE state IN ('DRAFT','QUOTED','ACCEPTED_BY_PARTIES','PENDING_SOURCE') AND expires_at<=now() LIMIT 100`)
	if err != nil {
		return err
	}
	for _, id := range lapsed {
		if err := database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			g, err := m.loadAgreement(ctx, tx, id, true)
			if err != nil {
				return err
			}
			evs, err := m.expireLapsed(ctx, tx, g)
			if err != nil {
				return err
			}
			return m.rt.Commit(ctx, tx, domainkit.Change{Events: evs})
		}); err != nil {
			return err
		}
	}
	due, err := collect(`SELECT id FROM management_agreements WHERE termination_effective_on IS NOT NULL AND termination_effective_on<=current_date AND state IN ('ACTIVE','SUSPENDED') LIMIT 100`)
	if err != nil {
		return err
	}
	for _, id := range due {
		if err := database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			g, err := m.loadAgreement(ctx, tx, id, true)
			if err != nil || (g.State != "ACTIVE" && g.State != "SUSPENDED") {
				return err
			}
			reason := "MANAGER_NOTICE_ELAPSED"
			if g.TerminationReason != nil {
				reason = *g.TerminationReason
			}
			evs, err := m.endAgreement(ctx, tx, g, "TERMINATED", "TERMINATED", "MANAGER", reason, "", ids.Nil)
			if err != nil {
				return err
			}
			return m.rt.Commit(ctx, tx, domainkit.Change{Events: evs})
		}); err != nil {
			return err
		}
	}
	return nil
}
