package businesshttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/portfolio"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Market offers are what a company offers on Marketplace beyond stays: a home
// to rent, commercial space, land, a property for sale or a unit of a
// development. An offer is a governed record like the others. A second person
// publishes it, and only while the company's authority over the place is
// verified, the legal review is current and the publication policy is met.

const marketOfferEvent = "market.offer.updated.v1"

// offerPresentation are the fields a company writes; the public sees them.
var offerPresentation = []string{"description", "category", "property_type", "bedrooms", "bathrooms", "floor_area_sqm", "land_area_sqm", "city", "state_region", "country_code",
	"area_label", "latitude", "longitude", "features", "media", "terms", "available_from", "availability", "unit_label", "phase", "stage", "completion_on", "payment_plan", "accepts_joint_venture"}

// offerProof are the fields the service writes at publication.
var offerProof = []string{"organisation_name", "authority_verified", "authority_verified_at", "authority_expires_at", "legal_review", "published_at", "sale_id", "site_property_id"}

func marketOfferDomain(key, path, scope string, kinds ...string) *opsDomain {
	return &opsDomain{
		Key: key, Table: "market_offers", Path: path, Scope: scope, Read: "content:read", Write: "content:write", Initial: "DRAFT", Event: marketOfferEvent,
		Kinds: kinds, States: []string{"DRAFT", "IN_REVIEW", "PUBLISHED", "PAUSED", "COMPLETED", "WITHDRAWN"}, AmountRequired: true,
		Edges: []string{"DRAFT>IN_REVIEW", "PAUSED>IN_REVIEW", "IN_REVIEW>PUBLISHED", "IN_REVIEW>DRAFT", "PUBLISHED>PAUSED", "PAUSED>PUBLISHED", "DRAFT>WITHDRAWN", "IN_REVIEW>WITHDRAWN", "PUBLISHED>WITHDRAWN", "PAUSED>WITHDRAWN", "PUBLISHED>COMPLETED", "PAUSED>COMPLETED"},
		Transitions: map[string]opsTransition{
			"SUBMIT":   {From: []string{"DRAFT", "PAUSED"}, To: "IN_REVIEW"},
			"PUBLISH":  {From: []string{"IN_REVIEW"}, To: "PUBLISHED", Capability: "publication:approve", MFA: true, Distinct: true},
			"RETURN":   {From: []string{"IN_REVIEW"}, To: "DRAFT", Capability: "publication:approve"},
			"PAUSE":    {From: []string{"PUBLISHED"}, To: "PAUSED"},
			"RESUME":   {From: []string{"PAUSED"}, To: "PUBLISHED"},
			"WITHDRAW": {From: []string{"DRAFT", "IN_REVIEW", "PUBLISHED", "PAUSED"}, To: "WITHDRAWN"},
			"COMPLETE": {From: []string{"PUBLISHED", "PAUSED"}, To: "COMPLETED", Reference: true},
		},
	}
}

func init() {
	opsDomains["market_offer"] = marketOfferDomain("market_offer", "/market-offers", "NODE", "RENT", "SALE", "COMMERCIAL_LEASE", "LAND_SALE", "LAND_LEASE")
	opsDomains["market_offer"].Subject = "UNIT"
	opsDomains["development_offer"] = marketOfferDomain("development_offer", "/development-offers", "DEVELOPMENT", "OFF_PLAN")
	opsDomains["development_offer"].Subject, opsDomains["development_offer"].SubjectRequired = "DEVELOPMENT_UNIT", true
	// Land that carries no property yet can be visited too (migration 00061).
	opsDomains["viewing"].Scope = "NODE"
	registerOpsTable("market_offers")
	for _, key := range []string{"market_offer", "development_offer"} {
		partnerAttributes[key] = append(slices.Clone(offerPresentation), offerProof...)
		opsHooks[key] = marketOfferRule
		opsPreflight[key] = offerFilesReady
	}
}

func (h *Handler) registerMarketOffers(r chi.Router) {
	h.registerStayDesk(r)
	for _, key := range []string{"market_offer", "development_offer"} {
		d := opsDomains[key]
		r.Get(d.Path, func(w http.ResponseWriter, r *http.Request) { h.opsDomainList(w, r, d) })
		r.Post(d.Path, func(w http.ResponseWriter, r *http.Request) { h.opsDomainCreate(w, r, d) })
		r.Get(d.Path+"/{id}", func(w http.ResponseWriter, r *http.Request) { h.opsDomainGet(w, r, d) })
		r.Post(d.Path+"/{id}/transitions", func(w http.ResponseWriter, r *http.Request) { h.opsDomainTransition(w, r, d, "") })
	}
}

// offerTerms are the money terms of an offer next to its price. Amounts are
// minor units in the currency of the price; unknown charges are named, never
// left out silently.
type offerTerms struct {
	Frequency          string     `json:"frequency,omitempty"`
	TermMonths         int        `json:"term_months,omitempty"`
	DepositMinor       int64      `json:"deposit_minor,omitempty"`
	ServiceChargeMinor int64      `json:"service_charge_minor,omitempty"`
	AgencyFeeMinor     int64      `json:"agency_fee_minor,omitempty"`
	LegalFeeMinor      int64      `json:"legal_fee_minor,omitempty"`
	OtherFees          []offerFee `json:"other_fees,omitempty"`
	UndisclosedCharges []string   `json:"undisclosed_charges,omitempty"`
	EscalationBps      int        `json:"escalation_bps,omitempty"`
	EscalationMonths   int        `json:"escalation_after_months,omitempty"`
	RentFreeMonths     int        `json:"rent_free_months,omitempty"`
	PermittedUse       []string   `json:"permitted_use,omitempty"`
	MinimumTermMonths  int        `json:"minimum_term_months,omitempty"`
}

type offerFee struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	AmountMinor int64  `json:"amount_minor"`
	Refundable  bool   `json:"refundable"`
	Recurring   bool   `json:"recurring"`
}

var offerFrequencies = map[string][]string{
	"RENT": {"MONTHLY", "QUARTERLY", "BIANNUAL", "ANNUAL"}, "COMMERCIAL_LEASE": {"MONTHLY", "QUARTERLY", "BIANNUAL", "ANNUAL"}, "LAND_LEASE": {"MONTHLY", "QUARTERLY", "BIANNUAL", "ANNUAL", "ONE_TIME"},
	"SALE": {"ONE_TIME"}, "LAND_SALE": {"ONE_TIME"}, "OFF_PLAN": {"ONE_TIME"},
}

func validOfferTerms(kind string, raw any) bool {
	b, _ := json.Marshal(raw)
	var t offerTerms
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if d.Decode(&t) != nil || !slices.Contains(offerFrequencies[kind], t.Frequency) || len(t.OtherFees) > 20 || len(t.UndisclosedCharges) > 20 || len(t.PermittedUse) > 20 {
		return false
	}
	const top = 1_000_000_000_000_000
	for _, v := range []int64{t.DepositMinor, t.ServiceChargeMinor, t.AgencyFeeMinor, t.LegalFeeMinor} {
		if v < 0 || v > top {
			return false
		}
	}
	for _, f := range t.OtherFees {
		if !opsText(f.Code, 2, 40) || !opsText(f.Label, 2, 120) || f.AmountMinor < 0 || f.AmountMinor > top {
			return false
		}
	}
	return t.TermMonths >= 0 && t.TermMonths <= 1200 && t.MinimumTermMonths >= 0 && t.EscalationBps >= 0 && t.EscalationBps <= 100000 && t.EscalationMonths >= 0 && t.RentFreeMonths >= 0
}

func marketOfferRule(ctx context.Context, tx pgx.Tx, h *Handler, t tenant, d *opsDomain, rec *OpsRecord, stage string, cmd *OpsRecordTransition) error {
	if stage != "create" && !strings.HasPrefix(stage, "before:") {
		return nil
	}
	for k := range cmd.Attributes {
		if stage == "create" && !slices.Contains(offerPresentation, k) || slices.Contains(offerProof, k) {
			return apperrors.InvalidRequest("Unknown or service-owned offer field: " + k + ".")
		}
	}
	m := attr(rec)
	for k, v := range cmd.Attributes {
		if stage != "create" && rec.State != "DRAFT" && rec.State != "PAUSED" {
			return apperrors.Conflict("OFFER_LOCKED", "Pause or return the offer before you change it.")
		}
		m[k] = v
	}
	if rec.AmountMinor == nil || *rec.AmountMinor < 1 {
		return apperrors.InvalidRequest("An offer needs a price.")
	}
	if !validOfferTerms(rec.Kind, m["terms"]) {
		return apperrors.InvalidRequest("terms: a payment frequency that fits the offer and valid amounts are required.")
	}
	if (rec.Kind == "LAND_SALE" || rec.Kind == "LAND_LEASE") != (rec.ScopeKind == "PARCEL") {
		return apperrors.InvalidRequest("Land is offered from its parcel and buildings from their property.")
	}
	if (stage == "before:SUBMIT" || stage == "before:PUBLISH" || stage == "before:RESUME") && cmd.AmountMinor != nil {
		rec.AmountMinor = cmd.AmountMinor
	}
	if offerGoesOut(stage) {
		if err := offerFilesUnchanged(ctx, m); err != nil {
			return err
		}
	}
	switch stage {
	case "before:SUBMIT":
		if problems := offerContent(rec.Kind, m); len(problems) > 0 {
			return apperrors.Unprocessable("OFFER_INCOMPLETE", "Complete the offer before review.").WithDetails(problems...)
		}
		if rec.Kind == "RENT" && rec.SubjectID == nil {
			return apperrors.Unprocessable("UNIT_REQUIRED", "A home is offered by its unit.")
		}
		return h.offerAvailable(ctx, tx, t.Organisation, *rec)
	case "before:PUBLISH", "before:RESUME":
		if err := h.offerAvailable(ctx, tx, t.Organisation, *rec); err != nil {
			return err
		}
		proof, problems, err := h.offerProof(ctx, tx, t.Organisation, *rec, false)
		if err != nil {
			return err
		}
		if len(problems) > 0 {
			return apperrors.Conflict("PUBLICATION_PROOF_REQUIRED", problems[0].Message).WithDetails(problems...)
		}
		if cmd.Attributes == nil {
			cmd.Attributes = map[string]any{}
		}
		for k, v := range proof {
			cmd.Attributes[k] = v
		}
		if rec.Kind == "SALE" {
			cmd.Attributes["sale_id"], err = h.offerSale(ctx, tx, t, *rec)
		}
		return err
	}
	return nil
}

func offerContent(kind string, m map[string]any) []apperrors.Detail {
	var out []apperrors.Detail
	need := func(ok bool, field, text string) {
		if !ok {
			out = append(out, apperrors.Detail{Field: field, Code: "REQUIRED", Message: text})
		}
	}
	text := func(k string, min, max int) bool { return opsText(attrString(m, k), min, max) }
	need(text("description", 40, 6000), "description", "Describe the place in at least 40 characters.")
	need(text("property_type", 2, 60), "property_type", "Name the type of property.")
	need(text("city", 2, 120) && text("state_region", 2, 120) && len(attrString(m, "country_code")) == 2, "city", "City, state and country are required.")
	media, _ := m["media"].([]any)
	need(len(media) > 0 && len(media) <= 40, "media", "Add between one and 40 photographs or plans.")
	land := kind == "LAND_SALE" || kind == "LAND_LEASE"
	area, _ := m["land_area_sqm"].(float64)
	need(!land || area > 0, "land_area_sqm", "State the size of the land.")
	return out
}

// offerAvailable refuses an offer of something that is already let or sold.
func (h *Handler) offerAvailable(ctx context.Context, tx pgx.Tx, org ids.ID, rec OpsRecord) error {
	var taken bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tenancies WHERE organisation_id=$1 AND scope_id=$2 AND subject_id=$3 AND state='ACTIVE' AND $4='RENT')
 OR EXISTS(SELECT 1 FROM sale_transactions WHERE organisation_id=$1 AND scope_id=$2 AND subject_id IS NOT DISTINCT FROM $3 AND state IN ('APPROVED','CONTRACTED','COMPLETED'))
 OR EXISTS(SELECT 1 FROM land_transactions WHERE organisation_id=$1 AND scope_id=$2 AND kind='SALE' AND state IN ('APPROVED','COMPLETED'))
 OR EXISTS(SELECT 1 FROM development_allocations WHERE organisation_id=$1 AND scope_id=$2 AND subject_id=$3 AND state IN ('RESERVED','ALLOCATED','CONTRACTED','HANDED_OVER'))`, org, rec.ScopeID, rec.SubjectID, rec.Kind).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return apperrors.Conflict("PROPERTY_NOT_AVAILABLE", "This place is already let, sold or allocated.")
	}
	return nil
}

// offerProof collects why the company may publish, or what is missing. The
// legal review is a rule of the platform; the publication policy adds more.
func (h *Handler) offerProof(ctx context.Context, tx pgx.Tx, org ids.ID, rec OpsRecord, live bool) (map[string]any, []apperrors.Detail, error) {
	out, problems, check, p, err := h.offerStanding(ctx, tx, org, rec, live)
	if err != nil {
		return out, problems, err
	}
	return out, problems, check.Record(ctx, tx, p, rec.ID, offerCategory(rec.Kind))
}

// offerCategory is how a policy names the kind of deal.
func offerCategory(kind string) string {
	if c := map[string]string{"COMMERCIAL_LEASE": "LEASE", "LAND_LEASE": "LEASE", "LAND_SALE": "SALE"}[kind]; c != "" {
		return c
	}
	return kind
}

// offerStanding looks at the proof without keeping the decision.
func (h *Handler) offerStanding(ctx context.Context, tx database.Querier, org ids.ID, rec OpsRecord, live bool) (map[string]any, []apperrors.Detail, passport.Outcome, passport.Property, error) {
	var check passport.Outcome
	now := h.Auth.Service.Now().UTC()
	place := rec.ScopeID
	p := businessPassport(place)
	if rec.ScopeKind == "DEVELOPMENT" {
		// Authority and title belong to the site that the unit stands on.
		target, err := portfolio.Resolve(ctx, tx, org, string(portfolio.Unit), *rec.SubjectID)
		if err != nil {
			return nil, nil, check, p, err
		}
		for _, a := range target.Ancestors {
			if a.Kind == string(portfolio.Property) {
				place = a.ID
			}
		}
		if place == rec.ScopeID {
			return nil, []apperrors.Detail{{Field: "subject_id", Code: "SITE_REQUIRED", Message: "The unit must stand on a property of the development."}}, check, p, nil
		}
	}
	var name, state, hold, node string
	var verified bool
	var since, until *time.Time
	if err := tx.QueryRow(ctx, `SELECT o.name,o.state,o.platform_hold,n.state,coalesce(v.provider_status='VERIFIED' AND v.node_version=n.version AND (v.expires_at IS NULL OR v.expires_at>$3),false),v.provider_updated_at,v.expires_at
 FROM inventory_nodes n JOIN organisations o ON o.id=n.organisation_id LEFT JOIN LATERAL (SELECT * FROM inventory_verification_links l WHERE l.organisation_id=n.organisation_id AND l.node_id=n.id ORDER BY l.id DESC LIMIT 1) v ON true WHERE n.organisation_id=$1 AND n.id=$2`, org, place, now).Scan(&name, &state, &hold, &node, &verified, &since, &until); err != nil {
		return nil, nil, check, p, opsNotFound(err)
	}
	var problems []apperrors.Detail
	fail := func(code, message string) {
		problems = append(problems, apperrors.Detail{Field: "offer", Code: code, Message: message})
	}
	if state != "ACTIVE" || hold != "" {
		fail("COMPANY_NOT_ACTIVE", "The company may not publish at the moment.")
	}
	if node != "ACTIVE" {
		fail("PROPERTY_NOT_ACTIVE", "Activate the place before you offer it.")
	}
	if !verified {
		fail("AUTHORITY_NOT_VERIFIED", "The company's authority over this place is not verified or has expired.")
	}
	out := map[string]any{"organisation_name": name, "authority_verified": true, "authority_verified_at": since, "authority_expires_at": until, "published_at": now}
	if place != rec.ScopeID {
		out["site_property_id"] = place
	}
	p = businessPassport(place)
	review, err := passport.LegalReview(ctx, tx, p, now)
	if err != nil {
		return nil, nil, check, p, err
	}
	if review != nil {
		out["legal_review"] = review
	}
	// The gate also asks for the legal review.
	check, err = passport.Check(ctx, tx, p, offerCategory(rec.Kind), live, now)
	if err != nil {
		return nil, nil, check, p, err
	}
	for _, x := range check.Problems {
		fail(x.Code, x.Message)
	}
	return out, problems, check, p, nil
}

// ProcessMarketOffers pauses offers whose authority, legal review or proof
// ended. Marketplace learns of it from the same event as any other pause.
func (h *Handler) ProcessMarketOffers(ctx context.Context, limit int) error {
	rows, err := h.Auth.Service.Pool.Query(ctx, `SELECT organisation_id,id FROM market_offers WHERE state='PUBLISHED' ORDER BY coalesce((SELECT max(created_at) FROM market_offer_checks c WHERE c.offer_id=market_offers.id),'-infinity'),id LIMIT $1`, limit)
	if err != nil {
		return err
	}
	type ref struct{ Organisation, Offer ids.ID }
	due, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ref])
	var failures []error
	for _, x := range due {
		failures = append(failures, withServiceTx(ctx, h, func(ctx context.Context, tx pgx.Tx) error {
			rec, err := opsLock[OpsRecord](ctx, tx, "market_offers", x.Organisation, x.Offer)
			if err != nil || rec.State != "PUBLISHED" {
				return err
			}
			if taken, err := h.offersTaken(ctx, tx, x.Organisation, rec); err != nil || taken {
				return err
			}
			_, problems, err := h.offerProof(ctx, tx, x.Organisation, rec, true)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `INSERT INTO market_offer_checks(offer_id,created_at,problems) VALUES($1,now(),$2) ON CONFLICT (offer_id) DO UPDATE SET created_at=excluded.created_at,problems=excluded.problems`, x.Offer, marshalCommercial(append([]apperrors.Detail{}, problems...))); err != nil || len(problems) == 0 {
				return err
			}
			return h.opsSystemTransition(ctx, tx, workerTenant(x.Organisation), offerDomain(rec.Kind), x.Offer, "PAUSED", "PROOF_ENDED")
		}))
	}
	return errors.Join(append(failures, err)...)
}

// offerSale is the sale that buyers' offers belong to. It opens with the
// publication when the company has none for this place yet.
func (h *Handler) offerSale(ctx context.Context, tx pgx.Tx, t tenant, rec OpsRecord) (ids.ID, error) {
	var sale ids.ID
	err := tx.QueryRow(ctx, `SELECT id FROM sale_transactions WHERE organisation_id=$1 AND scope_id=$2 AND subject_id IS NOT DISTINCT FROM $3 AND state IN ('LISTED','UNDER_OFFER') ORDER BY id DESC LIMIT 1`, t.Organisation, rec.ScopeID, rec.SubjectID).Scan(&sale)
	if !errors.Is(err, pgx.ErrNoRows) {
		return sale, err
	}
	sale = ids.New()
	d := opsDomains["sale_transaction"]
	if _, err = tx.Exec(ctx, `INSERT INTO sale_transactions(id,organisation_id,scope_kind,scope_id,property_id,subject_id,kind,state,title,amount_minor,currency,last_actor_id,created_by,created_by_service) VALUES($1,$2,'PROPERTY',$3,$3,$4,'UNIT_SALE','LISTED',$5,$6,$7,$8,$8,'business-operations-service')`,
		sale, t.Organisation, rec.ScopeID, rec.SubjectID, rec.Title, rec.AmountMinor, rec.Currency, nilIfZero(t.Account)); err != nil {
		return sale, err
	}
	out, err := opsGet[OpsRecord](ctx, tx, d.Table, t.Organisation, sale)
	if err != nil {
		return sale, err
	}
	return sale, h.opsDomainCommit(ctx, tx, t, d, out, "OPENED_BY_OFFER", "", "The company put the property up for sale")
}

// offersTaken ends the public offer once the place is let, sold or allocated.
func (h *Handler) offersTaken(ctx context.Context, tx pgx.Tx, org ids.ID, rec OpsRecord) (bool, error) {
	err := h.offerAvailable(ctx, tx, org, rec)
	if err == nil {
		return false, nil
	}
	if apperrors.CodeOf(err) != "PROPERTY_NOT_AVAILABLE" {
		return false, err
	}
	return true, h.opsSystemTransition(ctx, tx, workerTenant(org), offerDomain(rec.Kind), rec.ID, "COMPLETED", "PLACE_TAKEN")
}

func offerDomain(kind string) *opsDomain {
	if kind == "OFF_PLAN" {
		return opsDomains["development_offer"]
	}
	return opsDomains["market_offer"]
}
