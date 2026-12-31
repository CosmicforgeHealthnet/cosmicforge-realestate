// Package fees is PM-11 (spec §15): fee obligations computed from the
// accepted agreement version in force for each billing period (and the
// disclosed proration of effective amendments), exactly once per agreement
// + period + charge type + instance. PM owns the fee terms and obligation
// context only; Payment owns collection, allocation, refunds and statements
// of record. Without a Payment port obligations stay DUE; an unknown Payment
// outcome is PENDING_READBACK and read back, never assumed.
package fees

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/admincases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const tag = "10 Fees & Statements"

// Module is the fees bounded context.
type Module struct {
	rt           *domainkit.Runtime
	payment      Payment
	verification Verification
	revenue      Revenue
}

// New builds the module (payment may be nil: earnings and readback are then
// unavailable and obligations stay payable).
func New(rt *domainkit.Runtime, payment Payment) *Module { return &Module{rt: rt, payment: payment} }

// Routes declares the module's HTTP operations.
func (m *Module) Routes() []api.Route {
	a := func(method, path string, status int, req any, h http.HandlerFunc, summary string, q ...api.Param) api.Route {
		return api.Route{Method: method, Path: path, Audience: api.Actor, Tag: tag, Status: status, Req: req, Handler: h, Summary: summary, Query: q}
	}
	in := func(method, path string, status int, req any, h http.HandlerFunc, summary string, q ...api.Param) api.Route {
		return api.Route{Method: method, Path: path, Audience: api.Internal, Tag: "_Internal", Status: status, Req: req, Handler: h, Summary: summary,
			Callers: "individual-owner-service, business-operations-service", Query: q}
	}
	adm := func(method, path string, status int, req any, h http.HandlerFunc, summary string, q ...api.Param) api.Route {
		return api.Route{Method: method, Path: path, Audience: api.Internal, Tag: "_Internal", Status: status, Req: req, Handler: h, Summary: summary,
			Callers: "admin-service", Query: q}
	}
	return []api.Route{
		a(http.MethodGet, "/fees", 200, nil, m.list, "Fee obligations of the manager (or a firm with finance.view).", api.Param{Name: "firm_id"}, api.Param{Name: "state"}, api.Param{Name: "agreement_id"}, api.Param{Name: "limit", Description: "1–500, default 500."}, api.Param{Name: "offset", Description: "0–10000000."}),
		a(http.MethodGet, "/fees/{obligation_id}", 200, nil, m.get, "One fee obligation with its state history (Payment is the authority for settlement).", api.Param{Name: "firm_id"}),
		a(http.MethodPost, "/fees/{obligation_id}/readback", 200, nil, m.managerReadback, "Read the fee's known allocation back from payment-service now (the worker also does); the fee moves only from payment-service's line state.", api.Param{Name: "firm_id"}),
		a(http.MethodGet, "/fee-statements", 200, nil, m.statement, "Statement: obligations by state and currency for a period, with Payment as the authority for settlement.",
			api.Param{Name: "firm_id"}, api.Param{Name: "from"}, api.Param{Name: "to"}),
		a(http.MethodPost, "/fees/additional-services", 201, serviceInput{}, m.requestService, "Request an additional service fee under an active agreement; it becomes payable only when the payer approves."),
		a(http.MethodPut, "/payout-beneficiary", 200, beneficiaryInput{}, m.registerBeneficiary, "Register the earnings wallet at payment-service (account, or firm with firm.manage); verified identity/KYB and a provider-verified payout reference are attested through verification-service."),
		a(http.MethodGet, "/payout-beneficiary", 200, nil, m.getBeneficiary, "The earnings wallets of the manager or firm.", api.Param{Name: "firm_id"}),
		a(http.MethodGet, "/earnings", 200, nil, m.earnings, "Earnings: collected and settled fees (net of platform commission) and payment-service balances.", api.Param{Name: "firm_id"}),
		a(http.MethodPost, "/payouts", 201, payoutInput{}, m.requestPayout, "Request the payout of a settled fee's released earnings (admin approval, then payment-service pays the verified payout account)."),
		a(http.MethodGet, "/payouts", 200, nil, m.listPayouts, "Payout requests of the manager or firm.", api.Param{Name: "firm_id"}, api.Param{Name: "obligation_id"}, api.Param{Name: "limit", Description: "1–200, default 200."}, api.Param{Name: "offset", Description: "0–10000000."}),
		in(http.MethodGet, "/manager-fees", 200, nil, m.sourceList, "The requesting party's fee charges for an agreement.", api.Param{Name: "agreement_id", Required: true}),
		in(http.MethodGet, "/manager-fees/{obligation_id}", 200, nil, m.sourceGet, "The payer's invoice: amount, due date, payment-service component reference and the manager's earnings wallet."),
		in(http.MethodPost, "/manager-fees/{obligation_id}/collection", 200, collectionInput{}, m.sourceCollection, "The payer's service started a payment-service collection for this fee."),
		in(http.MethodPost, "/manager-fees/{obligation_id}/collection-failed", 200, failedInput{}, m.sourceFailed, "payment-service reported the collection failed or was cancelled; the fee is payable again."),
		in(http.MethodPost, "/manager-fees/{obligation_id}/readback", 200, readbackInput{}, m.sourceReadback, "Read the payer's allocation from payment-service as the beneficiary; the fee settles only from payment-service's line state."),
		in(http.MethodPost, "/manager-fees/{obligation_id}/service-decision", 200, decisionInput{}, m.sourceApproveService, "The payer approves or rejects an additional service fee."),
		in(http.MethodPost, "/manager-fees/{obligation_id}/dispute", 200, disputeInput{}, m.sourceDispute, "Dispute one fee: only that fee is held."),
		adm(http.MethodPost, "/fee-obligations/{obligation_id}/remedy", 200, remedyInput{}, m.adminRemedy, "Apply an admin fee-dispute decision: waive, hold, release the hold or record a payment-service refund."),
		adm(http.MethodGet, "/fee-payouts", 200, nil, m.adminPayouts, "Payout requests awaiting an admin decision.", api.Param{Name: "state"}),
		adm(http.MethodPost, "/fee-payouts/{payout_id}/decision", 200, payoutDecisionInput{}, m.adminPayoutDecision, "Admin approval (with the payment-service withdrawal approval) or rejection of a payout request."),
	}
}

// Events declares the event types the module produces.
func (m *Module) Events() []api.Event {
	date := map[string]any{"type": "string", "format": "date"}
	return []api.Event{{Type: "property_manager.fee.updated.v1", Aggregate: "fee_obligation", Payload: map[string]any{"obligation_id": api.UUID, "agreement_id": api.UUID,
		"source": api.Enum("OWNER", "BUSINESS"), "source_party_id": api.UUID, "charge_type": api.Str, "period_start": date, "due_on": date,
		"currency": api.Str, "amount_minor": api.Int, "state": api.Str}, Required: []string{"obligation_id", "agreement_id", "source", "source_party_id", "charge_type", "state"}},
		{Type: "property_manager.payout.updated.v1", Aggregate: "fee_payout", Payload: map[string]any{"payout_id": api.UUID, "obligation_id": api.UUID, "line_id": api.UUID,
			"holder_type": api.Enum("ACCOUNT", "FIRM"), "holder_id": api.UUID, "wallet_id": api.UUID, "payout_account_id": api.UUID, "amount_minor": api.Int, "currency": api.Str, "state": api.Str},
			Required: []string{"payout_id", "obligation_id", "line_id", "amount_minor", "currency", "state"}}}
}

// Obligation is a fee obligation.
type Obligation struct {
	ID                 ids.ID          `json:"id"`
	AgreementID        ids.ID          `json:"agreement_id"`
	AgreementVersionID ids.ID          `json:"agreement_version_id"`
	Source             string          `json:"source"`
	SourcePartyID      ids.ID          `json:"source_party_id"`
	ChargeType         string          `json:"charge_type"`
	ChargeInstance     string          `json:"charge_instance"`
	PeriodStart        string          `json:"period_start"`
	PeriodEnd          string          `json:"period_end"`
	Currency           string          `json:"currency"`
	AmountMinor        int64           `json:"amount_minor"`
	Basis              json.RawMessage `json:"basis"`
	State              string          `json:"state"`
	ReasonCode         *string         `json:"reason_code"`
	PaymentRef         *string         `json:"payment_ref"`
	IdempotencyKey     string          `json:"idempotency_key"`
	DueOn              string          `json:"due_on"`
	Description        *string         `json:"description"`
	Collection         json.RawMessage `json:"collection"`
	Version            int64           `json:"version"`
	CreatedAt          time.Time       `json:"created_at"`
	ownerType          string
	ownerID            ids.ID
	attempts           int
}

const cols = `id,agreement_id,agreement_version_id,source,source_party_id,charge_type,charge_instance,period_start::text,period_end::text,currency,amount_minor,basis,state,reason_code,
	payment_ref,idempotency_key,due_on::text,description,collection,version,created_at,manager_owner_type,manager_owner_id,attempts`

func scan(row pgx.Row) (Obligation, error) {
	var o Obligation
	err := row.Scan(&o.ID, &o.AgreementID, &o.AgreementVersionID, &o.Source, &o.SourcePartyID, &o.ChargeType, &o.ChargeInstance, &o.PeriodStart, &o.PeriodEnd, &o.Currency, &o.AmountMinor,
		&o.Basis, &o.State, &o.ReasonCode, &o.PaymentRef, &o.IdempotencyKey, &o.DueOn, &o.Description, &o.Collection, &o.Version, &o.CreatedAt, &o.ownerType, &o.ownerID, &o.attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return o, apperrors.NotFound("FEE_NOT_FOUND", "Fee obligation not found.")
	}
	return o, err
}

// collectionString reads one payment-service reference of the collection.
func (o Obligation) collectionString(key string) string {
	var c map[string]any
	_ = json.Unmarshal(o.Collection, &c)
	v, _ := c[key].(string)
	return v
}

var periodMonths = map[string]int{"MONTHLY": 1, "QUARTERLY": 3, "ANNUAL": 12}

type versionTerm struct {
	versionID ids.ID
	from      time.Time
	interval  string
	total     int64
	currency  string
	lines     json.RawMessage
	// estimated: a PERCENTAGE price whose amount comes from the verified
	// base of each completed period (billPercentage), never the estimate.
	estimated bool
}

// Bill creates the obligations that are due for active agreements.
func (m *Module) Bill(ctx context.Context) error {
	rows, err := m.rt.Pool.Query(ctx, `SELECT id FROM management_agreements WHERE state='ACTIVE' AND starts_on<=current_date LIMIT 500`)
	if err != nil {
		return err
	}
	var agreements []ids.ID
	for rows.Next() {
		var id ids.ID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		agreements = append(agreements, id)
	}
	rows.Close()
	for _, id := range agreements {
		if err := database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error { return m.billAgreement(ctx, tx, id) }); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) billAgreement(ctx context.Context, tx pgx.Tx, agreement ids.ID) error {
	var source, ownerType string
	var party, ownerID ids.ID
	var starts, ends time.Time
	if err := tx.QueryRow(ctx, `SELECT source,source_party_id,manager_owner_type,manager_owner_id,starts_on,ends_on FROM management_agreements WHERE id=$1 AND state='ACTIVE' FOR UPDATE`, agreement).
		Scan(&source, &party, &ownerType, &ownerID, &starts, &ends); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	// Version timeline: version 1 from the start, then each effective amendment from its date.
	rows, err := tx.Query(ctx, `SELECT v.id,$2::date,q.interval,q.total_minor,q.currency,q.lines,q.estimated FROM agreement_versions v JOIN fee_quotes q ON q.id=v.quote_id WHERE v.agreement_id=$1 AND v.number=1
		UNION ALL
		SELECT x.proposed_version_id,x.effective_on,q.interval,q.total_minor,q.currency,q.lines,q.estimated FROM agreement_amendments x JOIN fee_quotes q ON q.id=x.quote_id WHERE x.agreement_id=$1 AND x.state='EFFECTIVE'
		ORDER BY 2`, agreement, starts)
	if err != nil {
		return err
	}
	var timeline []versionTerm
	for rows.Next() {
		var t versionTerm
		if err = rows.Scan(&t.versionID, &t.from, &t.interval, &t.total, &t.currency, &t.lines, &t.estimated); err != nil {
			rows.Close()
			return err
		}
		timeline = append(timeline, t)
	}
	rows.Close()
	if len(timeline) == 0 {
		return nil
	}
	inForce := func(at time.Time) versionTerm {
		cur := timeline[0]
		for _, t := range timeline {
			if !t.from.After(at) {
				cur = t
			}
		}
		return cur
	}
	today := m.rt.Now().UTC().Truncate(24 * time.Hour)
	var evs []events.Envelope
	insert := func(t versionTerm, charge, instance string, from, to time.Time, amount int64, basis map[string]any) error {
		basisRaw, _ := json.Marshal(basis)
		key := "pm-fee:" + agreement.String() + ":" + from.Format("2006-01-02") + ":" + charge + ":" + instance
		var id ids.ID
		err := tx.QueryRow(ctx, `INSERT INTO fee_obligations(id,agreement_id,agreement_version_id,source,source_party_id,manager_owner_type,manager_owner_id,charge_type,charge_instance,period_start,period_end,
				currency,amount_minor,basis,idempotency_key,due_on) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
			ON CONFLICT (agreement_id,period_start,charge_type,charge_instance) DO NOTHING RETURNING id`,
			ids.New(), agreement, t.versionID, source, party, ownerType, ownerID, charge, instance, from, to, t.currency, amount, basisRaw, key, from.AddDate(0, 0, PaymentTermsDays)).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // already billed
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO fee_obligation_history(id,obligation_id,to_state,actor) VALUES($1,$2,'DUE','BILLING')`, ids.New(), id); err != nil {
			return err
		}
		ev, err := m.rt.Event(ctx, "property_manager.fee.updated.v1", "fee_obligation", id, map[string]any{"obligation_id": id, "agreement_id": agreement, "source": source,
			"source_party_id": party, "charge_type": charge, "period_start": from.Format("2006-01-02"), "due_on": from.AddDate(0, 0, PaymentTermsDays).Format("2006-01-02"),
			"currency": t.currency, "amount_minor": amount, "state": "DUE"})
		if err != nil {
			return err
		}
		evs = append(evs, ev)
		return nil
	}
	// Recurring (or one-time) management fee per period.
	for at := starts; !at.After(today) && at.Before(ends); {
		t := inForce(at)
		months := periodMonths[t.interval]
		next := at.AddDate(0, months, 0)
		if months == 0 {
			next = ends
		}
		if !t.estimated {
			if err = insert(t, "MANAGEMENT_FEE", "base", at, next, t.total, map[string]any{"interval": t.interval, "lines": t.lines, "agreement_version_id": t.versionID}); err != nil {
				return err
			}
		}
		if months == 0 {
			break
		}
		at = next
	}
	// Disclosed proration of each effective amendment, once.
	prows, err := tx.Query(ctx, `SELECT id,effective_on,proration FROM agreement_amendments WHERE agreement_id=$1 AND state='EFFECTIVE' AND effective_on<=current_date`, agreement)
	if err != nil {
		return err
	}
	type proration struct {
		id   ids.ID
		on   time.Time
		data json.RawMessage
	}
	var list []proration
	for prows.Next() {
		var p proration
		if err = prows.Scan(&p.id, &p.on, &p.data); err != nil {
			prows.Close()
			return err
		}
		list = append(list, p)
	}
	prows.Close()
	for _, p := range list {
		var pr struct {
			Currency        string `json:"currency"`
			AdjustmentMinor int64  `json:"adjustment_minor"`
			Incoming        struct {
				PeriodEnd string `json:"period_end"`
			} `json:"incoming"`
		}
		_ = json.Unmarshal(p.data, &pr)
		if pr.AdjustmentMinor == 0 {
			continue
		}
		charge, amount := "PRORATION_CHARGE", pr.AdjustmentMinor
		if amount < 0 {
			charge, amount = "PRORATION_CREDIT", -amount
		}
		to, err := time.Parse("2006-01-02", pr.Incoming.PeriodEnd)
		if err != nil || !to.After(p.on) {
			to = p.on.AddDate(0, 0, 1)
		}
		t := inForce(p.on)
		if pr.Currency != "" {
			t.currency = pr.Currency
		}
		if err = insert(t, charge, p.id.String(), p.on, to, amount, map[string]any{"amendment_id": p.id, "proration": p.data}); err != nil {
			return err
		}
	}
	return m.rt.Commit(ctx, tx, domainkit.Change{Events: evs})
}

// move records a state change (state only; terms are immutable).
func (m *Module) move(ctx context.Context, tx pgx.Tx, o Obligation, to, reason, ref, actor string, retryIn time.Duration) ([]events.Envelope, error) {
	var rc, rf *string
	if reason != "" {
		rc = &reason
	}
	if ref != "" {
		rf = &ref
	}
	if _, err := tx.Exec(ctx, `UPDATE fee_obligations SET state=$2,reason_code=$3,payment_ref=coalesce($4,payment_ref),attempts=attempts+1,next_attempt_at=now()+make_interval(secs=>$5),version=version+1,updated_at=now() WHERE id=$1`,
		o.ID, to, rc, rf, retryIn.Seconds()); err != nil {
		return nil, err
	}
	if to == o.State {
		return nil, nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO fee_obligation_history(id,obligation_id,from_state,to_state,reason_code,actor) VALUES($1,$2,$3,$4,$5,$6)`, ids.New(), o.ID, o.State, to, rc, actor); err != nil {
		return nil, err
	}
	ev, err := m.feeEvent(ctx, o, to)
	if err != nil {
		return nil, err
	}
	return []events.Envelope{ev}, nil
}

var final = map[string]bool{"SETTLED": true, "FAILED": true, "REVERSED": true, "REFUNDED": true, "CANCELLED": true}

// Sweep bills (flat and percentage), reminds payers of overdue fees, reads
// collected fees back and executes approved payouts (worker).
func (m *Module) Sweep(ctx context.Context) error {
	return errors.Join(m.Bill(ctx), m.billPercentage(ctx), m.remind(ctx), m.rereadVerified(ctx), m.payouts(ctx))
}

// ---- reads ----

func (m *Module) subject(r *http.Request) (string, ids.ID, error) {
	ctx := r.Context()
	actor := domainkit.ActorID(ctx)
	s := r.URL.Query().Get("firm_id")
	if s == "" {
		return "ACCOUNT", actor, nil
	}
	firm, err := ids.ParseV7(s)
	if err != nil {
		return "", ids.Nil, apperrors.InvalidRequest("firm_id must be a canonical id.")
	}
	mem, err := firms.LiveMember(ctx, m.rt.Pool, firm, actor, m.rt.Now())
	if errors.Is(err, firms.ErrNotMember) {
		return "", ids.Nil, apperrors.NotFound("FIRM_NOT_FOUND", "Firm not found.")
	}
	if err != nil {
		return "", ids.Nil, err
	}
	if !mem.Has(firms.CapFinanceView) {
		return "", ids.Nil, apperrors.PermissionDenied("Firm fees need finance.view.")
	}
	return "FIRM", firm, nil
}

func (m *Module) list(w http.ResponseWriter, r *http.Request) {
	ownerType, ownerID, err := m.subject(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	q := r.URL.Query()
	limit, offset, err := api.PageBounds(q, 500)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if q.Has("agreement_id") {
		if _, err := ids.ParseV7(q.Get("agreement_id")); err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Invalid agreement."))
			return
		}
	}
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT `+cols+` FROM fee_obligations WHERE manager_owner_type=$1 AND manager_owner_id=$2 AND ($3='' OR state=$3) AND ($4='' OR agreement_id::text=$4)
		ORDER BY period_start DESC,charge_type,id DESC LIMIT $5 OFFSET $6`, ownerType, ownerID, q.Get("state"), q.Get("agreement_id"), limit+1, offset)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Obligation{}
	for rows.Next() {
		o, err := scan(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out[:min(len(out), limit)], "has_more": len(out) > limit})
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	ownerType, ownerID, err := m.subject(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	id, err := ids.ParseV7(chi.URLParam(r, "obligation_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A canonical obligation_id is required."))
		return
	}
	ctx := r.Context()
	o, err := scan(m.rt.Pool.QueryRow(ctx, `SELECT `+cols+` FROM fee_obligations WHERE id=$1 AND manager_owner_type=$2 AND manager_owner_id=$3`, id, ownerType, ownerID))
	if errors.Is(err, pgx.ErrNoRows) {
		domainkit.Fail(w, r, apperrors.NotFound("FEE_NOT_FOUND", "Fee obligation not found."))
		return
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var history []byte
	if err = m.rt.Pool.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('from_state',from_state,'to_state',to_state,'reason_code',reason_code,'actor',actor,'created_at',created_at) ORDER BY created_at),'[]'::jsonb)
		FROM fee_obligation_history WHERE obligation_id=$1`, id).Scan(&history); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"obligation": o, "history": json.RawMessage(history)})
}

func (m *Module) statement(w http.ResponseWriter, r *http.Request) {
	ownerType, ownerID, err := m.subject(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	now := m.rt.Now()
	from, to := now.AddDate(0, -1, 0), now
	if s := r.URL.Query().Get("from"); s != "" {
		if from, err = time.Parse(time.RFC3339, s); err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("from must be RFC 3339."))
			return
		}
	}
	if s := r.URL.Query().Get("to"); s != "" {
		if to, err = time.Parse(time.RFC3339, s); err != nil || !to.After(from) {
			domainkit.Fail(w, r, apperrors.InvalidRequest("to must be RFC 3339 and after from."))
			return
		}
	}
	if !to.After(from) {
		domainkit.Fail(w, r, apperrors.InvalidRequest("The statement must end after it starts."))
		return
	}
	// period_start is a civil date. Interpret both inclusive endpoints in
	// UTC even if the caller supplied an RFC3339 timezone offset.
	from, to = from.UTC(), to.UTC()
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT currency,charge_type,state,count(*),sum(amount_minor) FROM fee_obligations WHERE manager_owner_type=$1 AND manager_owner_id=$2
		AND period_start BETWEEN $3::date AND $4::date GROUP BY 1,2,3 ORDER BY 1,2,3`, ownerType, ownerID, from, to)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	type line struct {
		Currency    string `json:"currency"`
		ChargeType  string `json:"charge_type"`
		State       string `json:"state"`
		Count       int64  `json:"count"`
		AmountMinor int64  `json:"amount_minor"`
	}
	out := []line{}
	for rows.Next() {
		var l line
		if err = rows.Scan(&l.Currency, &l.ChargeType, &l.State, &l.Count, &l.AmountMinor); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"subject": map[string]any{"type": ownerType, "id": ownerID}, "period": map[string]any{"from": from, "to": to}, "lines": out,
		"authority": "Payment Service settles fees; amounts here are obligations, not money held. Credits reduce what the owner owes and are executed by Payment."})
}

// ---- source ----

func sourceParty(ctx context.Context) (string, ids.ID, error) {
	p, ok := serviceauth.PrincipalFrom(ctx)
	if !ok {
		return "", ids.Nil, apperrors.AuthenticationRequired()
	}
	switch p.Service {
	case platform.IndividualOwnerService:
		if !p.Delegation.ActorID.IsZero() {
			return "OWNER", p.Delegation.ActorID, nil
		}
	case platform.BusinessOperationsService:
		if !p.Delegation.OrganizationID.IsZero() {
			return "BUSINESS", p.Delegation.OrganizationID, nil
		}
	}
	return "", ids.Nil, apperrors.PermissionDenied("Only the property source party reads its fees.")
}

func (m *Module) sourceList(w http.ResponseWriter, r *http.Request) {
	source, party, err := sourceParty(r.Context())
	agreement, aerr := ids.ParseV7(r.URL.Query().Get("agreement_id"))
	if err == nil && aerr != nil {
		err = apperrors.InvalidRequest("A canonical agreement_id is required.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT `+cols+` FROM fee_obligations WHERE agreement_id=$1 AND source=$2 AND source_party_id=$3 ORDER BY period_start DESC LIMIT 500`, agreement, source, party)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Obligation{}
	for rows.Next() {
		o, err := scan(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, o)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

type disputeInput struct {
	Reason string `json:"reason" schema:"required,min=3,max=500"`
}

func (m *Module) sourceDispute(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseV7(chi.URLParam(r, "obligation_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A canonical obligation_id is required."))
		return
	}
	var in disputeInput
	m.rt.Command(w, r, "fees.dispute", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		source, party, err := sourceParty(ctx)
		if err != nil {
			return domainkit.Change{}, err
		}
		o, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM fee_obligations WHERE id=$1 AND source=$2 AND source_party_id=$3 FOR UPDATE`, id, source, party))
		if err != nil {
			return domainkit.Change{}, err
		}
		reason := strings.TrimSpace(in.Reason)
		switch {
		case len(reason) < 3:
			return domainkit.Change{}, apperrors.InvalidRequest("A reason is required.")
		case final[o.State] || o.State == "DISPUTED":
			return domainkit.Change{}, apperrors.Conflict("FEE_FINAL", "The fee is "+o.State+".")
		}
		evs, err := m.move(ctx, tx, o, "DISPUTED", "DISPUTED_BY_OWNER", "", "SOURCE", time.Hour)
		if err != nil {
			return domainkit.Change{}, err
		}
		amount, currency := o.AmountMinor, o.Currency
		if err = admincases.Enqueue(ctx, tx, admincases.Request{Kind: "FEE_DISPUTE", Reference: "fee_obligation:" + o.ID.String(), Title: "Manager fee disputed by the " + strings.ToLower(o.Source),
			Summary: reason, AmountMinor: &amount, Currency: &currency, Attributes: map[string]any{"agreement_id": o.AgreementID, "charge_type": o.ChargeType, "state_before": o.State}}); err != nil {
			return domainkit.Change{}, err
		}
		o, err = scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM fee_obligations WHERE id=$1`, id))
		return domainkit.Change{Body: o, Events: evs, Audit: &audit.Event{Action: "fee.disputed", TargetType: "fee_obligation", TargetID: id, Metadata: map[string]any{"reason": reason}}}, err
	})
}
