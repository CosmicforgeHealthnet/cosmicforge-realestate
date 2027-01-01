package businesshttp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// The customer desk is where a person who signed in to Marketplace answers a
// company's offer and acts on the records that follow from it. Marketplace
// signs the call and names the person. The company's own rules, states and
// history apply as for its staff, and the desk decides nothing for the
// company: an application is not approved here and an offer is not accepted.

func (h *Handler) registerMarketDesk(r chi.Router) {
	r.Use(serviceauth.RequireCaller(platform.MarketplaceService))
	r.Get("/market-offers/{id}", h.deskOffer)
	r.Post("/customer-records", h.deskCreate)
	r.Get("/customer-records/{domain}/{id}", h.deskRecord)
	r.Post("/customer-records/{domain}/{id}/actions", h.deskAct)
	h.registerGuestDesk(r)
}

// customerMove is what one customer action does to a record. Without a
// transition it only adds what the customer said.
type customerMove struct {
	Transition string
	Evidence   bool // the customer must attach documents
	Statement  bool // the customer must write something
	Amount     bool
	Starts     bool
	Opens      string // creates a record of this domain below the subject
}

var customerMoves = map[string]map[string]customerMove{
	"viewing":                {"CANCEL": {Transition: "CANCEL"}, "RESCHEDULE": {Transition: "RESCHEDULE", Starts: true}, "GIVE_FEEDBACK": {Statement: true}},
	"rental_application":     {"WITHDRAW": {Transition: "WITHDRAW"}, "PROVIDE_EVIDENCE": {Evidence: true}, "REQUEST_REVIEW": {Statement: true}},
	"rental_offer":           {"ACCEPT": {Transition: "RECORD_ACCEPTANCE"}, "DECLINE": {Transition: "RECORD_DECLINE"}},
	"tenancy":                {"GIVE_NOTICE": {Transition: "GIVE_NOTICE", Statement: true}, "REPORT_PROBLEM": {Opens: "maintenance_request", Statement: true}},
	"agreement":              {"SIGN": {Transition: "RECORD_SIGNATURE", Statement: true}, "REQUEST_CHANGES": {Statement: true}},
	"deposit_obligation":     {"DISPUTE": {Transition: "DISPUTE", Statement: true}},
	"notice":                 {"ACKNOWLEDGE": {Transition: "ACKNOWLEDGE"}, "DISPUTE": {Transition: "DISPUTE", Statement: true}},
	"renewal_case":           {"ACCEPT": {Transition: "RECORD_ACCEPTANCE"}, "DECLINE": {Transition: "RECORD_DECLINE"}, "COUNTER": {Amount: true, Statement: true}},
	"move_out_case":          {"ACCEPT": {Transition: "AGREE_SETTLEMENT"}, "DISPUTE": {Transition: "DISPUTE", Statement: true}},
	"commercial_deal":        {"WITHDRAW": {Transition: "LOSE"}, "COUNTER": {Amount: true, Statement: true}, "PROVIDE_EVIDENCE": {Evidence: true}},
	"commercial_loi":         {"SIGN": {Transition: "RECORD_COUNTERSIGNATURE", Statement: true}},
	"sale_offer":             {"WITHDRAW": {Transition: "WITHDRAW"}, "ACCEPT_COUNTER": {}},
	"sale_transaction":       {"RAISE_CONDITION": {Opens: "due_diligence_item", Statement: true}},
	"land_transaction":       {"WITHDRAW": {Transition: "CANCEL"}, "RAISE_CONDITION": {Opens: "due_diligence_item", Statement: true}, "PROVIDE_EVIDENCE": {Evidence: true}},
	"due_diligence_item":     {"PROVIDE_EVIDENCE": {Evidence: true}},
	"closing_milestone":      {"SUBMIT_EVIDENCE": {Transition: "SUBMIT_EVIDENCE", Evidence: true}},
	"development_allocation": {"RELEASE": {Transition: "RELEASE"}, "REPORT_SNAG": {Opens: "snag_item", Statement: true}},
	"snag_item":              {"VERIFY": {Transition: "VERIFY"}, "REOPEN": {Transition: "REOPEN", Statement: true}},
	"dispute":                {"PROVIDE_EVIDENCE": {Evidence: true}, "WITHDRAW": {Transition: "WITHDRAW"}},
}

// CustomerAnswer opens a record from a published offer.
type CustomerAnswer struct {
	OfferID      ids.ID         `json:"offer_id"`
	OfferVersion int64          `json:"offer_version"`
	Kind         string         `json:"kind"`
	Option       string         `json:"option,omitempty"`
	StartsAt     *time.Time     `json:"starts_at,omitempty"`
	AmountMinor  *int64         `json:"amount_minor,omitempty"`
	Currency     string         `json:"currency,omitempty"`
	Statement    string         `json:"statement,omitempty"`
	Evidence     []ids.ID       `json:"evidence,omitempty"`
	Terms        map[string]any `json:"terms,omitempty"`
	Person       map[string]any `json:"person"`
}

// CustomerAction is what the person does with a record of theirs.
type CustomerAction struct {
	Version     int64      `json:"version"`
	Action      string     `json:"action"`
	Option      string     `json:"option,omitempty"`
	StartsAt    *time.Time `json:"starts_at,omitempty"`
	AmountMinor *int64     `json:"amount_minor,omitempty"`
	Currency    string     `json:"currency,omitempty"`
	Statement   string     `json:"statement,omitempty"`
	Evidence    []ids.ID   `json:"evidence,omitempty"`
}

// CustomerRecord is what Marketplace may show the person. Notes, evidence of
// the company, staff names and other customers are not in it.
type CustomerRecord struct {
	Domain       string           `json:"domain"`
	ID           ids.ID           `json:"id"`
	Organisation ids.ID           `json:"organisation_id"`
	ScopeKind    string           `json:"scope_kind"`
	ScopeID      ids.ID           `json:"scope_id"`
	ParentID     *ids.ID          `json:"parent_id"`
	SubjectID    *ids.ID          `json:"subject_id"`
	Kind         string           `json:"kind"`
	State        string           `json:"state"`
	Title        string           `json:"title"`
	AmountMinor  *int64           `json:"amount_minor"`
	Currency     *string          `json:"currency"`
	StartsAt     *time.Time       `json:"starts_at"`
	EndsAt       *time.Time       `json:"ends_at"`
	Terms        map[string]any   `json:"terms"`
	Market       json.RawMessage  `json:"market"`
	NextActions  []string         `json:"next_actions"`
	History      []CustomerStep   `json:"history"`
	Documents    []CustomerNotice `json:"documents"`
	Version      int64            `json:"version"`
	UpdatedAt    time.Time        `json:"updated_at"`
}

// CustomerStep is one move of the record.
type CustomerStep struct {
	Action string    `json:"action"`
	State  string    `json:"state"`
	At     time.Time `json:"at"`
}

// CustomerNotice names a document that the company addressed to the person.
type CustomerNotice struct {
	MediaID ids.ID `json:"media_id"`
	Purpose string `json:"purpose"`
}

// deskTerms are the attributes that are part of the deal itself.
var deskTerms = []string{"conditions", "occupants", "term_months", "escalation_bps", "rent_review_months", "break_notice_days", "permitted_use", "fit_out", "service_charge_minor", "deductions", "proposed_deductions_minor", "effective_on", "frozen_milestone_schedule", "payment_plan", "delivery_method", "condition", "obligation_minor", "scope_of_work"}

// deskDocuments are the domains whose evidence is addressed to the customer.
var deskDocuments = []string{"agreement", "notice", "commercial_loi"}

func deskPerson(r *http.Request) (org, person ids.ID, err error) {
	p, ok := serviceauth.PrincipalFrom(r.Context())
	if !ok || p.Delegation.OrganizationID.IsZero() || p.Delegation.ActorDomain != platform.DomainMarketplace || p.Delegation.ActorID.ValidateV7() != nil {
		return org, person, apperrors.PermissionDenied("Name the company and the person who acts.")
	}
	return p.Delegation.OrganizationID, p.Delegation.ActorID, nil
}

func (h *Handler) deskOffer(w http.ResponseWriter, r *http.Request) {
	p, _ := serviceauth.PrincipalFrom(r.Context())
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil || p.Delegation.OrganizationID.IsZero() {
		reply(w, r, 0, nil, apperrors.InvalidRequest("Name the company and the offer."))
		return
	}
	rec, err := opsGet[OpsRecord](r.Context(), h.Auth.Service.Pool, "market_offers", p.Delegation.OrganizationID, id)
	if err == nil && (rec.State == "DRAFT" || rec.State == "IN_REVIEW") {
		err = apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
	}
	if err == nil && rec.State == "PUBLISHED" {
		// The proof may have ended since the offer was last looked at.
		var problems []apperrors.Detail
		if _, problems, _, _, err = h.offerStanding(r.Context(), h.Auth.Service.Pool, p.Delegation.OrganizationID, rec, true); len(problems) > 0 {
			rec.State = "PAUSED"
		}
	}
	d := offerDomain(rec.Kind)
	reply(w, r, 200, PartnerRecord{Domain: "market_offer", Record: OpsRecord{ID: rec.ID, ScopeKind: rec.ScopeKind, ScopeID: rec.ScopeID, PropertyID: rec.PropertyID, SubjectID: rec.SubjectID, Kind: rec.Kind, State: rec.State, Title: rec.Title, AmountMinor: rec.AmountMinor, Currency: rec.Currency, Version: rec.Version, CreatedAt: rec.CreatedAt},
		Attributes: publicAttributes(d.Key, rec.Attributes), Allowed: []string{}}, err)
}

// deskReceipt keeps the signed action. A repeated key returns the record of
// the first call; the same key with another body is refused.
func deskReceipt(ctx context.Context, tx pgx.Tx, org, person ids.ID, key, domain, action, statement string, record ids.ID, body any, now time.Time) (receipt, seen ids.ID, err error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return receipt, seen, err
	}
	sum := sha256.Sum256(append(raw, domain+action...))
	digest := hex.EncodeToString(sum[:])
	receipt = ids.New()
	tag, err := tx.Exec(ctx, `INSERT INTO market_customer_actions VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT (customer_id,request_key) DO NOTHING`, receipt, org, domain, record, person, action, key, digest, statement, now)
	if err != nil || tag.RowsAffected() == 1 {
		return receipt, seen, err
	}
	var before string
	if err = tx.QueryRow(ctx, `SELECT record_id,request_digest FROM market_customer_actions WHERE customer_id=$1 AND request_key=$2`, person, key).Scan(&seen, &before); err == nil && before != digest {
		err = apperrors.Conflict("IDEMPOTENCY_KEY_REUSED", "This key was used for another request.")
	}
	return receipt, seen, err
}

func (h *Handler) deskRecord(w http.ResponseWriter, r *http.Request) {
	org, person, err := deskPerson(r)
	id, bad := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil || bad != nil {
		reply(w, r, 0, nil, errors.Join(err, apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")))
		return
	}
	var out CustomerRecord
	err = withServiceTx(r.Context(), h, func(ctx context.Context, tx pgx.Tx) (err error) {
		out, err = h.customerRecord(ctx, tx, org, person, chi.URLParam(r, "domain"), id)
		return err
	})
	reply(w, r, 200, out, err)
}

func (h *Handler) customerRecord(ctx context.Context, tx pgx.Tx, org, person ids.ID, domain string, id ids.ID) (CustomerRecord, error) {
	d := opsDomains[domain]
	out := CustomerRecord{Domain: domain, ID: id, Organisation: org, Terms: map[string]any{}, History: []CustomerStep{}, Documents: []CustomerNotice{}}
	if d == nil {
		return out, apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
	}
	var raw json.RawMessage
	err := tx.QueryRow(ctx, `SELECT v.next_actions,coalesce(v.market,'{}'),to_jsonb(x),v.updated_at FROM market_customer_records($1) v JOIN `+d.Table+` x ON x.id=v.id WHERE v.organisation_id=$2 AND v.domain=$3 AND v.id=$4`,
		PartnerReference(platform.MarketplaceService, person), org, domain, id).Scan(&out.NextActions, &out.Market, &raw, &out.UpdatedAt)
	if err != nil {
		return out, opsNotFound(err)
	}
	var rec OpsRecord
	if err = json.Unmarshal(raw, &rec); err != nil {
		return out, err
	}
	out.ScopeKind, out.ScopeID, out.ParentID, out.SubjectID, out.Kind, out.State, out.Title = rec.ScopeKind, rec.ScopeID, rec.ParentID, rec.SubjectID, rec.Kind, rec.State, rec.Title
	out.AmountMinor, out.Currency, out.StartsAt, out.EndsAt, out.Version = rec.AmountMinor, rec.Currency, rec.StartsAt, rec.EndsAt, rec.Version
	all := attr(&rec)
	for _, k := range deskTerms {
		if v, ok := all[k]; ok {
			out.Terms[k] = v
		}
	}
	rows, err := tx.Query(ctx, `SELECT action,to_state,created_at FROM operations_history WHERE organisation_id=$1 AND entity_type=$2 AND entity_id=$3 ORDER BY sequence LIMIT 200`, org, domain, id)
	if err != nil {
		return out, err
	}
	steps, err := pgx.CollectRows(rows, pgx.RowToStructByPos[CustomerStep])
	if err != nil {
		return out, err
	}
	out.History = append(out.History, steps...)
	if slices.Contains(deskDocuments, domain) {
		var files []ids.ID
		_ = json.Unmarshal(rec.EvidenceRefs, &files)
		rows, err := tx.Query(ctx, `SELECT f FROM unnest($1::uuid[]) WITH ORDINALITY u(f,n) WHERE NOT EXISTS (SELECT 1 FROM market_customer_actions a WHERE a.id=f) ORDER BY n`, files)
		if err != nil {
			return out, err
		}
		if files, err = pgx.CollectRows(rows, pgx.RowTo[ids.ID]); err != nil {
			return out, err
		}
		for _, f := range files {
			out.Documents = append(out.Documents, CustomerNotice{MediaID: f, Purpose: domain})
		}
	}
	return out, nil
}

func deskKey(r *http.Request) (string, error) {
	key := r.Header.Get("Idempotency-Key")
	if !opsText(key, 8, 200) {
		return "", apperrors.InvalidRequest("An Idempotency-Key is required.")
	}
	return key, nil
}

func (h *Handler) deskAct(w http.ResponseWriter, r *http.Request) {
	org, person, err := deskPerson(r)
	id, bad := ids.ParseV7(chi.URLParam(r, "id"))
	key, noKey := deskKey(r)
	if err = errors.Join(err, noKey); err != nil || bad != nil {
		if err == nil {
			err = apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
		}
		reply(w, r, 0, nil, err)
		return
	}
	var in CustomerAction
	if !decode(w, r, &in) {
		return
	}
	domain := chi.URLParam(r, "domain")
	var out CustomerRecord
	err = withServiceTx(r.Context(), h, func(ctx context.Context, tx pgx.Tx) (err error) {
		out, err = h.customerAct(ctx, tx, org, person, key, domain, id, in)
		return err
	})
	reply(w, r, 200, out, err)
}

func (h *Handler) customerAct(ctx context.Context, tx pgx.Tx, org, person ids.ID, key, domain string, id ids.ID, in CustomerAction) (CustomerRecord, error) {
	move, known := customerMoves[domain][in.Action]
	if !known || !validEvidence(in.Evidence) || len(in.Statement) > 4000 || move.Statement && !opsText(in.Statement, 5, 4000) || move.Evidence && len(in.Evidence) == 0 || move.Amount && in.AmountMinor == nil ||
		in.AmountMinor != nil && (*in.AmountMinor < 1 || !validCurrency(in.Currency)) || move.Starts && (in.StartsAt == nil || !in.StartsAt.After(h.Auth.Service.Now())) {
		return CustomerRecord{}, apperrors.InvalidRequest("This action needs a statement, documents, an amount or a time that is missing.")
	}
	d := opsDomains[domain]
	if _, err := h.customerRecord(ctx, tx, org, person, domain, id); err != nil {
		return CustomerRecord{}, err
	}
	rec, err := opsLock[OpsRecord](ctx, tx, d.Table, org, id)
	if err != nil {
		return CustomerRecord{}, err
	}
	now := h.Auth.Service.Now().UTC()
	receipt, seen, err := deskReceipt(ctx, tx, org, person, key, domain, in.Action, in.Statement, id, in, now)
	if err != nil || !seen.IsZero() {
		if err != nil {
			return CustomerRecord{}, err
		}
		return h.customerRecord(ctx, tx, org, person, domain, id)
	}
	// Read again under the lock: what was possible a moment ago may not be.
	view, err := h.customerRecord(ctx, tx, org, person, domain, id)
	if err != nil {
		return view, err
	}
	if in.Version != rec.Version {
		return view, apperrors.Conflict("VERSION_CONFLICT", "The record changed. Read it again.")
	}
	if !slices.Contains(view.NextActions, in.Action) {
		return view, apperrors.Conflict("INVALID_TRANSITION", "This cannot be done with the record now.")
	}
	t := workerTenant(org)
	market := map[string]any{}
	_ = json.Unmarshal(view.Market, &market)
	said := map[string]any{"action": in.Action, "receipt": receipt, "at": now}
	if in.Statement != "" {
		said["statement"] = in.Statement
	}
	if in.AmountMinor != nil {
		said["amount_minor"], said["currency"] = *in.AmountMinor, in.Currency
	}
	if in.StartsAt != nil {
		said["starts_at"] = in.StartsAt.UTC()
	}
	list, _ := market["said"].([]any)
	if len(list) >= 20 {
		list = list[1:]
	}
	market["said"] = append(list, said)
	if move.Opens != "" {
		if err = h.customerOpens(ctx, tx, t, person, rec, move.Opens, in, receipt); err != nil {
			return view, err
		}
	}
	cmd := OpsRecordTransition{Version: rec.Version, Action: move.Transition, EvidenceRefs: append(slices.Clone(in.Evidence), receipt), ExternalReference: "marketplace-action:" + receipt.String(), Attributes: map[string]any{"market": market}, Reason: "The customer acted on Marketplace"}
	return h.customerMoved(ctx, tx, t, person, d, rec, cmd, in.Action, in.StartsAt)
}

// customerMoved writes the change. Domain rules run as for staff; the
// receipt stands for the evidence that staff would have attached.
func (h *Handler) customerMoved(ctx context.Context, tx pgx.Tx, t tenant, person ids.ID, d *opsDomain, rec OpsRecord, cmd OpsRecordTransition, action string, starts *time.Time) (CustomerRecord, error) {
	to, last := rec.State, "CUSTOMER_"+action
	if cmd.Action != "" {
		rule := d.Transitions[cmd.Action]
		if !slices.Contains(rule.From, rec.State) {
			return CustomerRecord{}, apperrors.Conflict("INVALID_TRANSITION", "This cannot be done with the record now.")
		}
		to, last = rule.To, cmd.Action
		if hook := opsHooks[d.Key]; hook != nil {
			if err := hook(ctx, tx, h, t, d, &rec, "before:"+cmd.Action, &cmd); err != nil {
				return CustomerRecord{}, err
			}
		}
	}
	attributes := attr(&rec)
	for k, v := range cmd.Attributes {
		attributes[k] = v
	}
	var evidence []ids.ID
	_ = json.Unmarshal(rec.EvidenceRefs, &evidence)
	if evidence = append(evidence, cmd.EvidenceRefs...); len(evidence) > 50 {
		return CustomerRecord{}, apperrors.Conflict("EVIDENCE_LIMIT", "This record holds no more documents.")
	}
	terminal := !slices.ContainsFunc(d.Edges, func(e string) bool { return len(e) > len(to) && e[:len(to)+1] == to+">" })
	if _, err := tx.Exec(ctx, `UPDATE `+d.Table+` SET state=$3,attributes=$4,evidence_refs=$5,starts_at=coalesce($6,starts_at),external_reference=CASE WHEN external_reference='' THEN $7 ELSE external_reference END,last_actor_id=NULL,last_action=$8,closed_at=CASE WHEN $9 THEN now() ELSE closed_at END,version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`,
		t.Organisation, rec.ID, to, marshalCommercial(attributes), marshalCommercial(evidence), starts, cmd.ExternalReference, last, terminal); err != nil {
		return CustomerRecord{}, err
	}
	out, err := opsGet[OpsRecord](ctx, tx, d.Table, t.Organisation, rec.ID)
	if err != nil {
		return CustomerRecord{}, err
	}
	if hook := opsHooks[d.Key]; hook != nil && cmd.Action != "" {
		if err = hook(ctx, tx, h, t, d, &out, "after:"+cmd.Action, &cmd); err != nil {
			return CustomerRecord{}, err
		}
	}
	if err = h.opsDomainCommit(ctx, tx, t, d, out, last, rec.State, "customer:"+cmd.Reason); err != nil {
		return CustomerRecord{}, err
	}
	return h.customerRecord(ctx, tx, t.Organisation, person, d.Key, rec.ID)
}

// customerOpens files a condition, a defect or a problem below a record.
func (h *Handler) customerOpens(ctx context.Context, tx pgx.Tx, t tenant, person ids.ID, rec OpsRecord, domain string, in CustomerAction, receipt ids.ID) error {
	d := opsDomains[domain]
	kind := in.Option
	if !slices.Contains(d.Kinds, kind) {
		return apperrors.InvalidRequest("Choose what it is about in option.")
	}
	subject := rec.SubjectID
	if domain == "due_diligence_item" {
		subject = &rec.ID
	}
	_, err := h.customerInsert(ctx, tx, t, person, d, OpsRecord{ScopeKind: rec.ScopeKind, ScopeID: rec.ScopeID, PropertyID: rec.PropertyID, SubjectID: subject, Kind: kind, Title: clip(in.Statement, 200)},
		map[string]any{"statement": in.Statement, "about": map[string]any{"domain_record": rec.ID}, "receipt": receipt}, append(slices.Clone(in.Evidence), receipt), nil)
	return err
}

func clip(s string, n int) string {
	r := []rune(s)
	for len(string(r)) > n {
		r = r[:len(r)-1]
	}
	return string(r)
}

func (h *Handler) customerInsert(ctx context.Context, tx pgx.Tx, t tenant, person ids.ID, d *opsDomain, rec OpsRecord, market map[string]any, evidence []ids.ID, terms map[string]any) (OpsRecord, error) {
	rec.ID, rec.State = ids.New(), d.Initial
	attributes := map[string]any{"market": market}
	for k, v := range terms {
		attributes[k] = v
	}
	rec.Attributes, rec.CounterpartyReference = marshalCommercial(attributes), PartnerReference(platform.MarketplaceService, person)
	if len(rec.Attributes) > 16384 {
		return rec, apperrors.InvalidRequest("The request holds too much text.")
	}
	if hook := opsHooks[d.Key]; hook != nil {
		if err := hook(ctx, tx, h, t, d, &rec, "create", &OpsRecordTransition{Attributes: attributes, EvidenceRefs: evidence}); err != nil {
			return rec, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO `+d.Table+`(id,organisation_id,scope_kind,scope_id,property_id,parent_id,subject_id,kind,state,title,counterparty_reference,external_reference,amount_minor,currency,starts_at,ends_at,attributes,evidence_refs) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)`,
		rec.ID, t.Organisation, rec.ScopeKind, rec.ScopeID, rec.PropertyID, rec.ParentID, rec.SubjectID, rec.Kind, rec.State, rec.Title, rec.CounterpartyReference, "marketplace", rec.AmountMinor, rec.Currency, rec.StartsAt, rec.EndsAt, rec.Attributes, marshalCommercial(append([]ids.ID{}, evidence...))); err != nil {
		return rec, err
	}
	out, err := opsGet[OpsRecord](ctx, tx, d.Table, t.Organisation, rec.ID)
	if err != nil {
		return out, err
	}
	if hook := opsHooks[d.Key]; hook != nil {
		if err = hook(ctx, tx, h, t, d, &out, "after:CREATE", &OpsRecordTransition{Attributes: attributes}); err != nil {
			return out, err
		}
	}
	return out, h.opsDomainCommit(ctx, tx, t, d, out, "CREATED_BY_CUSTOMER", "", "customer:Sent from Marketplace")
}

func (h *Handler) deskCreate(w http.ResponseWriter, r *http.Request) {
	org, person, err := deskPerson(r)
	key, noKey := deskKey(r)
	if err = errors.Join(err, noKey); err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	var in CustomerAnswer
	if !decode(w, r, &in) {
		return
	}
	var out CustomerRecord
	err = withServiceTx(r.Context(), h, func(ctx context.Context, tx pgx.Tx) (err error) {
		out, err = h.customerAnswer(ctx, tx, org, person, key, in)
		return err
	})
	reply(w, r, 201, out, err)
}

// answerDomains say which record an answer opens, by the kind of offer.
var answerDomains = map[string]map[string]string{
	"VIEWING":     {"RENT": "viewing", "SALE": "viewing", "COMMERCIAL_LEASE": "viewing", "LAND_SALE": "viewing", "LAND_LEASE": "viewing"},
	"APPLICATION": {"RENT": "rental_application", "COMMERCIAL_LEASE": "commercial_deal", "LAND_LEASE": "land_transaction"},
	"OFFER":       {"SALE": "sale_offer", "LAND_SALE": "land_transaction"},
	"RESERVATION": {"OFF_PLAN": "development_allocation"},
	// Somebody would like to develop the land together with the company.
	"JOINT_VENTURE": {"LAND_SALE": "land_transaction", "LAND_LEASE": "land_transaction"},
}

func (h *Handler) customerAnswer(ctx context.Context, tx pgx.Tx, org, person ids.ID, key string, in CustomerAnswer) (CustomerRecord, error) {
	now := h.Auth.Service.Now().UTC()
	name, _ := in.Person["display_name"].(string)
	if in.OfferID.ValidateV7() != nil || !validEvidence(in.Evidence) || len(in.Statement) > 4000 || !opsText(name, 2, 200) || in.AmountMinor != nil && (*in.AmountMinor < 1 || !validCurrency(in.Currency)) || in.StartsAt != nil && in.StartsAt.Before(now.Add(-24*time.Hour)) {
		return CustomerRecord{}, apperrors.InvalidRequest("Name the offer and the person; amounts and dates must be possible.")
	}
	offer, err := opsLock[OpsRecord](ctx, tx, "market_offers", org, in.OfferID)
	if err != nil {
		return CustomerRecord{}, err
	}
	domain := answerDomains[in.Kind][offer.Kind]
	d := opsDomains[domain]
	if d == nil {
		return CustomerRecord{}, apperrors.InvalidRequest("This offer does not take that kind of answer.")
	}
	id := ids.New()
	receipt, seen, err := deskReceipt(ctx, tx, org, person, key, domain, "CREATE", in.Statement, id, in, now)
	if err != nil {
		return CustomerRecord{}, err
	}
	if !seen.IsZero() {
		var made ids.ID
		if err = tx.QueryRow(ctx, `SELECT id FROM `+d.Table+` WHERE organisation_id=$1 AND attributes->'market'->>'request'=$2`, org, seen.String()).Scan(&made); err != nil {
			return CustomerRecord{}, opsNotFound(err)
		}
		return h.customerRecord(ctx, tx, org, person, domain, made)
	}
	if offer.State != "PUBLISHED" {
		return CustomerRecord{}, apperrors.Conflict("OFFER_NOT_AVAILABLE", "This offer is no longer available.")
	}
	if in.Kind == "JOINT_VENTURE" {
		if open, _ := attr(&offer)["accepts_joint_venture"].(bool); !open {
			return CustomerRecord{}, apperrors.Conflict("JOINT_VENTURE_NOT_OFFERED", "The company does not look for a partner for this land.")
		}
	}
	if in.OfferVersion != 0 && in.OfferVersion != offer.Version {
		return CustomerRecord{}, apperrors.Conflict("OFFER_CHANGED", "The offer changed since you read it. Look at it again.")
	}
	// The proof that carried the publication must still hold today.
	_, problems, err := h.offerProof(ctx, tx, org, offer, true)
	if err != nil {
		return CustomerRecord{}, err
	}
	if len(problems) > 0 {
		return CustomerRecord{}, apperrors.Conflict("OFFER_NOT_AVAILABLE", "This offer is no longer available.")
	}
	if err = h.offerAvailable(ctx, tx, org, offer); err != nil {
		return CustomerRecord{}, err
	}
	var open ids.ID
	err = tx.QueryRow(ctx, `SELECT v.id FROM market_customer_records($1) v WHERE v.organisation_id=$2 AND v.domain=$3 AND v.market->>'offer_id'=$4 AND cardinality(v.next_actions)>0 AND NOT (v.next_actions && '{GIVE_FEEDBACK,REQUEST_REVIEW}') LIMIT 1`, PartnerReference(platform.MarketplaceService, person), org, domain, offer.ID.String()).Scan(&open)
	if err == nil {
		return CustomerRecord{}, apperrors.Conflict("ALREADY_OPEN", "You already have an open request for this offer.").WithDetails(apperrors.Detail{Field: "record_id", Code: "OPEN_RECORD", Message: open.String()})
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return CustomerRecord{}, err
	}
	rec := OpsRecord{ScopeKind: offer.ScopeKind, ScopeID: offer.ScopeID, PropertyID: offer.PropertyID, SubjectID: offer.SubjectID, Title: clip(offer.Title, 200), AmountMinor: in.AmountMinor, StartsAt: in.StartsAt, Kind: in.Option}
	if in.AmountMinor != nil {
		rec.Currency = &in.Currency
		if offer.Currency != nil && *offer.Currency != in.Currency {
			return CustomerRecord{}, apperrors.InvalidRequest("Use the currency of the offer.")
		}
	}
	missing := ""
	switch domain {
	case "viewing":
		if in.StartsAt == nil || !in.StartsAt.After(now) {
			missing = "Choose a time for the viewing."
		}
	case "commercial_deal":
		rec.Kind = "LEASE"
	case "land_transaction":
		rec.Kind = map[string]string{"LAND_SALE": "SALE", "LAND_LEASE": "LEASE"}[offer.Kind]
		rec.SubjectID, rec.PropertyID = nil, nil
		if in.Kind == "JOINT_VENTURE" {
			rec.Title = clip("Joint venture: "+offer.Title, 200)
			if len(strings.TrimSpace(in.Statement)) < 20 {
				missing = "Describe what you would do with the land and what you bring."
			}
			break
		}
		if offer.Kind == "LAND_SALE" && in.AmountMinor == nil {
			missing = "State the price you offer."
		}
	case "sale_offer":
		if in.AmountMinor == nil {
			missing = "State the price you offer."
			break
		}
		sale, err := ids.ParseV7(attrString(attr(&offer), "sale_id"))
		if err != nil {
			return CustomerRecord{}, apperrors.Conflict("OFFER_NOT_AVAILABLE", "This offer is no longer available.")
		}
		rec.ParentID, rec.SubjectID = &sale, nil
	case "development_allocation":
		ends := now.Add(7 * 24 * time.Hour)
		rec.Kind, rec.EndsAt, rec.AmountMinor, rec.Currency = "OFF_PLAN", &ends, offer.AmountMinor, offer.Currency
		var held bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM development_allocations WHERE organisation_id=$1 AND scope_id=$2 AND subject_id=$3 AND state NOT IN ('AVAILABLE','RELEASED','CANCELLED'))`, org, offer.ScopeID, offer.SubjectID).Scan(&held); err != nil {
			return CustomerRecord{}, err
		}
		if held {
			return CustomerRecord{}, apperrors.Conflict("UNIT_HELD", "Someone else holds this unit.")
		}
	}
	if missing == "" && !slices.Contains(d.Kinds, rec.Kind) {
		missing = "Choose one of the listed options."
	}
	if missing != "" {
		return CustomerRecord{}, apperrors.InvalidRequest(missing)
	}
	market := map[string]any{"offer_id": offer.ID, "offer_version": offer.Version, "request": id, "kind": in.Kind, "person": in.Person, "statement": in.Statement, "terms": in.Terms, "receipt": receipt}
	out, err := h.customerInsert(ctx, tx, workerTenant(org), person, d, rec, market, append(slices.Clone(in.Evidence), receipt), nil)
	if err != nil {
		return CustomerRecord{}, err
	}
	return h.customerRecord(ctx, tx, org, person, domain, out.ID)
}

// May says whether this member may do something at a property of the company.
// Property Operations asks before it lets staff speak for the company.
func (h *Handler) May(ctx context.Context, account, session, organisation ids.ID, capability string, property ids.ID) error {
	// A development is a place of the company too.
	kind := "PROPERTY"
	err := h.Auth.Service.Pool.QueryRow(ctx, `SELECT kind FROM inventory_nodes WHERE organisation_id=$1 AND id=$2 AND kind IN ('DEVELOPMENT','PARCEL')`, organisation, property).Scan(&kind)
	if err == nil || errors.Is(err, pgx.ErrNoRows) {
		_, _, err = h.authorize(businessauth.WithMember(ctx, account, session, organisation), h.Auth.Service.Pool, capability, kind, property, false)
	}
	return err
}
