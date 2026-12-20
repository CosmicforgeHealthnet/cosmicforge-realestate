package businesshttp

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/payment"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// Manager fees paid by the organisation (PM-11, approved design). The fee
// obligation and its amount live in property-manager-service (from the
// accepted agreement version); the organisation reads its invoice here and
// pays through payment-service: a MANAGER_FEE quote is locked for the
// organisation's wallet under the Admin-authored policy and collected
// (provider checkout); a worker allocates the manager's share to an
// authority Business issues for the canonical manager assignment
// (payment-service posts the policy's platform commission), releases it on
// mandate, agreement and service-period evidence, and asks
// property-manager-service to read the allocation back before it settles
// the fee. Business never decides that a fee is settled.

// ManagerFeeCheckout pays one manager fee from an organisation wallet.
type ManagerFeeCheckout struct {
	PayerWalletID       ids.ID `json:"payer_wallet_id"`
	LegalPartyReference string `json:"legal_party_reference"`
	ConsentReference    string `json:"consent_reference"`
	Email               string `json:"email"`
	Reason              string `json:"reason"`
}

// ManagerFeeDecision approves or rejects an additional service fee.
type ManagerFeeDecision struct {
	Decision   string `json:"decision"`
	ReasonCode string `json:"reason_code,omitempty"`
}

// ManagerFeeDispute disputes one manager fee.
type ManagerFeeDispute struct {
	Reason string `json:"reason"`
}

// ManagerRating is the organisation's verified rating of a manager.
type ManagerRating struct {
	Score   int    `json:"score"`
	Comment string `json:"comment,omitempty"`
}

// ManagerComplaint is the organisation's complaint about a manager.
type ManagerComplaint struct {
	Category    string `json:"category"`
	Description string `json:"description"`
}

func (h *Handler) registerManagerFees(r chi.Router) {
	r.Get("/manager-agreements/{id}/fees", h.managerAgreementFees)
	r.Post("/manager-fees/payer-wallet", h.managerFeePayerWallet)
	r.Get("/manager-fees/{id}", h.managerFeeGet)
	r.Post("/manager-fees/{id}/checkout", h.managerFeeCheckout)
	r.Post("/manager-fees/{id}/service-decision", h.managerFeeServiceDecision)
	r.Post("/manager-fees/{id}/dispute", h.managerFeeDispute)
	r.Post("/manager-assignments/{id}/rating", h.managerAssignmentRating)
	r.Post("/manager-assignments/{id}/complaints", h.managerAssignmentComplaint)
	r.Get("/manager-reports", h.managerReportList)
	r.Get("/manager-reports/{id}", h.managerReportGet)
	r.Post("/manager-reports/{id}/comments", h.managerReportComment)
	r.Get("/manager-reports/{id}/document", h.managerReportDocument)
}

// ManagerReportComment is the organisation's comment, acknowledgement or
// escalation on a submitted manager report.
type ManagerReportComment struct {
	PropertyID ids.ID `json:"property_id"`
	Kind       string `json:"kind"`
	Body       string `json:"body"`
}

// managerReports calls property-manager-service for the organisation after
// authorizing capability on the property.
func (h *Handler) managerReports(w http.ResponseWriter, r *http.Request, property ids.ID, capability, method, sub string, q url.Values, body any, status int) {
	t, _, e := h.authorize(r.Context(), h.Auth.Service.Pool, capability, "PROPERTY", property, false)
	var key string
	if e == nil && method != http.MethodGet {
		key, e = managerKey(r, t, "manager-report-comment")
	}
	var m interface {
		Reports(context.Context, string, string, url.Values, any, string) (json.RawMessage, error)
	}
	if e == nil {
		m, e = h.managersAPI()
	}
	var raw json.RawMessage
	if e == nil {
		raw, e = m.Reports(orgContext(r.Context(), t), method, sub, q, body, key)
		e = managerError(e)
	}
	if e == nil && method != http.MethodGet {
		e = audit(r.Context(), h.Auth.Service.Pool, t, "MANAGER_REPORT_COMMENTED", "property", property, map[string]any{"report": sub})
	}
	reply(w, r, status, managerView(raw), e)
}

// managerReportList lists the reports managers submitted on a property.
func (h *Handler) managerReportList(w http.ResponseWriter, r *http.Request) {
	property, e := ids.ParseV7(r.URL.Query().Get("property_id"))
	if e != nil {
		reply(w, r, 0, nil, apperrors.InvalidRequest("A property_id is required."))
		return
	}
	h.managerReports(w, r, property, "managers:read", http.MethodGet, "", url.Values{"property_id": {property.String()}}, nil, 200)
}

// managerReportGet reads one submitted report (PM checks it is the
// organisation's).
func (h *Handler) managerReportGet(w http.ResponseWriter, r *http.Request) {
	id, e := managerPathID(r)
	property, pe := ids.ParseV7(r.URL.Query().Get("property_id"))
	if e == nil && pe != nil {
		e = apperrors.InvalidRequest("A property_id is required.")
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	h.managerReports(w, r, property, "managers:read", http.MethodGet, "/"+id.String(), nil, nil, 200)
}

// managerReportDocument returns a short-lived download URL of a submitted
// report's rendered PDF.
func (h *Handler) managerReportDocument(w http.ResponseWriter, r *http.Request) {
	id, e := managerPathID(r)
	property, pe := ids.ParseV7(r.URL.Query().Get("property_id"))
	if e == nil && pe != nil {
		e = apperrors.InvalidRequest("A property_id is required.")
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	h.managerReports(w, r, property, "managers:read", http.MethodGet, "/"+id.String()+"/document", nil, nil, 200)
}

// managerReportComment relays a comment, acknowledgement or escalation.
func (h *Handler) managerReportComment(w http.ResponseWriter, r *http.Request) {
	id, e := managerPathID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var in ManagerReportComment
	if !decode(w, r, &in) {
		return
	}
	if in.PropertyID.ValidateV7() != nil || !slices.Contains([]string{"COMMENT", "ACKNOWLEDGEMENT", "ESCALATION"}, in.Kind) || !validStaffText(in.Body, 1, 4000) {
		reply(w, r, 0, nil, apperrors.InvalidRequest("property_id, kind (COMMENT, ACKNOWLEDGEMENT, ESCALATION) and a body of up to 4000 characters are required."))
		return
	}
	h.managerReports(w, r, in.PropertyID, "managers:write", http.MethodPost, "/"+id.String()+"/comments", nil, map[string]any{"kind": in.Kind, "body": in.Body}, 201)
}

// feeInvoice is property-manager-service's payer invoice.
type feeInvoice struct {
	Obligation struct {
		ID                 ids.ID `json:"id"`
		AgreementID        ids.ID `json:"agreement_id"`
		AgreementVersionID ids.ID `json:"agreement_version_id"`
		ChargeType         string `json:"charge_type"`
		PeriodStart        string `json:"period_start"`
		PeriodEnd          string `json:"period_end"`
		Currency           string `json:"currency"`
		AmountMinor        int64  `json:"amount_minor"`
	} `json:"obligation"`
	ComponentRef string `json:"component_ref"`
	Beneficiary  *struct {
		Role      string `json:"role"`
		AccountID ids.ID `json:"account_id"`
		WalletID  ids.ID `json:"wallet_id"`
	} `json:"beneficiary"`
	Payable bool   `json:"payable"`
	Reason  string `json:"reason"`
}

var feeComponentKind = map[string]string{"MANAGEMENT_FEE": "MANAGER_FEE", "PRORATION_CHARGE": "MANAGER_FEE", "PERCENTAGE_FEE": "MANAGER_FEE", "ADDITIONAL_SERVICE": "SERVICE"}

func orgContext(ctx context.Context, t tenant) context.Context {
	ctx = requestcontext.WithOrganization(ctx, t.Organisation)
	return requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(platform.DomainBusinessOperations), ID: t.Account})
}

// agreementLink is the organisation's assignment for a PM agreement on a
// property the caller holds capability on.
func (h *Handler) agreementLink(ctx context.Context, agreement ids.ID, capability string, mfa bool) (tenant, ids.ID, ids.ID, error) {
	rows, e := h.Auth.Service.Pool.Query(ctx, `SELECT l.property_id,l.assignment_id FROM manager_agreement_links l JOIN manager_assignment_refs a ON a.organisation_id=l.organisation_id AND a.id=l.assignment_id
		WHERE l.pm_agreement_id=$1 ORDER BY (a.state IN ('ACTIVE','EXPIRING')) DESC, l.created_at`, agreement)
	if e != nil {
		return tenant{}, ids.Nil, ids.Nil, e
	}
	type link struct{ property, assignment ids.ID }
	var links []link
	for rows.Next() {
		var l link
		if e = rows.Scan(&l.property, &l.assignment); e != nil {
			rows.Close()
			return tenant{}, ids.Nil, ids.Nil, e
		}
		links = append(links, l)
	}
	rows.Close()
	var last error = apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
	for _, l := range links {
		t, _, e := h.authorize(ctx, h.Auth.Service.Pool, capability, "PROPERTY", l.property, mfa)
		if e == nil {
			return t, l.property, l.assignment, nil
		}
		last = e
	}
	return tenant{}, ids.Nil, ids.Nil, last
}

func (h *Handler) invoice(ctx context.Context, t tenant, obligation ids.ID) (feeInvoice, json.RawMessage, error) {
	var inv feeInvoice
	m, e := h.managersAPI()
	if e != nil {
		return inv, nil, e
	}
	raw, e := m.Fees(orgContext(ctx, t), http.MethodGet, "/"+obligation.String(), nil, nil, "")
	if e != nil {
		return inv, nil, managerError(e)
	}
	return inv, raw, json.Unmarshal(raw, &inv)
}

// managerAgreementFees lists the fees of one manager agreement.
func (h *Handler) managerAgreementFees(w http.ResponseWriter, r *http.Request) {
	id, e := managerPathID(r)
	var t tenant
	if e == nil {
		t, _, _, e = h.agreementLink(r.Context(), id, "managers:read", false)
	}
	var raw json.RawMessage
	if e == nil {
		raw, e = h.Managers.Fees(orgContext(r.Context(), t), http.MethodGet, "", url.Values{"agreement_id": {id.String()}}, nil, "")
		e = managerError(e)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	reply(w, r, 200, managerView(raw), nil)
}

// feeTenant loads the caller and reads the invoice for its organisation.
func (h *Handler) feeTenant(r *http.Request, capability string, mfa bool) (tenant, ids.ID, feeInvoice, json.RawMessage, ids.ID, ids.ID, error) {
	id, e := managerPathID(r)
	if e != nil {
		return tenant{}, id, feeInvoice{}, nil, ids.Nil, ids.Nil, e
	}
	t, e := h.load(r.Context(), h.Auth.Service.Pool)
	if e != nil {
		return t, id, feeInvoice{}, nil, ids.Nil, ids.Nil, e
	}
	inv, raw, e := h.invoice(r.Context(), t, id)
	if e != nil {
		return t, id, inv, raw, ids.Nil, ids.Nil, e
	}
	t, property, assignment, e := h.agreementLink(r.Context(), inv.Obligation.AgreementID, capability, mfa)
	return t, id, inv, raw, property, assignment, e
}

// managerFeeGet is the organisation's invoice for one fee with its payments.
func (h *Handler) managerFeeGet(w http.ResponseWriter, r *http.Request) {
	t, id, _, raw, _, _, e := h.feeTenant(r, "managers:read", false)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	out := managerView(raw)
	rows, e := h.Auth.Service.Pool.Query(r.Context(), `SELECT jsonb_build_object('id',id,'state',state,'intent_id',intent_id,'quote_id',quote_id,'checkout_url',checkout_url,'amount_minor',amount_minor,
		'net_minor',net_minor,'currency',currency,'allocation_id',allocation_id,'reason_code',reason_code,'created_at',created_at) FROM manager_fee_payments WHERE organisation_id=$1 AND obligation_id=$2 ORDER BY created_at DESC`, t.Organisation, id)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	defer rows.Close()
	payments := []json.RawMessage{}
	for rows.Next() {
		var p json.RawMessage
		if e = rows.Scan(&p); e != nil {
			reply(w, r, 0, nil, e)
			return
		}
		payments = append(payments, p)
	}
	out["payments"] = payments
	reply(w, r, 200, out, rows.Err())
}

func validStaffText(s string, min, max int) bool {
	s = strings.TrimSpace(s)
	return len(s) >= min && len(s) <= max
}

// managerFeeCheckout pays one fee: a quote locked for the organisation's
// wallet under the MANAGER_FEE policy and a payment-service collection.
// finance:write with recent MFA on the agreement's property.
func (h *Handler) managerFeeCheckout(w http.ResponseWriter, r *http.Request) {
	var in ManagerFeeCheckout
	if !decode(w, r, &in) {
		return
	}
	address, ae := mail.ParseAddress(in.Email)
	if in.PayerWalletID.ValidateV7() != nil || !validStaffText(in.LegalPartyReference, 3, 300) || !validStaffText(in.ConsentReference, 3, 300) || ae != nil || address.Address != in.Email || !validStaffText(in.Reason, 3, 500) {
		reply(w, r, 0, nil, apperrors.InvalidRequest("payer_wallet_id, legal_party_reference, consent_reference, a valid email and a reason are required."))
		return
	}
	t, id, inv, _, property, assignment, e := h.feeTenant(r, "finance:write", true)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	pay, ok := h.Payment.(payment.FeePayments)
	if !ok || h.Payment == nil {
		reply(w, r, 0, nil, apperrors.Unavailable("Manager fee payment needs payment-service, which is not configured."))
		return
	}
	var open bool
	if e = h.Auth.Service.Pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM manager_fee_payments WHERE organisation_id=$1 AND obligation_id=$2 AND state IN ('CHECKOUT_PENDING','COLLECTED','ALLOCATED'))`, t.Organisation, id).Scan(&open); e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	kind := feeComponentKind[inv.Obligation.ChargeType]
	if open || !inv.Payable || inv.Beneficiary == nil || kind == "" || inv.Obligation.AmountMinor <= 0 {
		reason := inv.Reason
		if open {
			reason = "PAYMENT_IN_PROGRESS"
		}
		reply(w, r, 0, nil, apperrors.Conflict("MANAGER_FEE_NOT_PAYABLE", "This fee cannot be paid now ("+reason+")."))
		return
	}
	ctx := orgContext(r.Context(), t)
	policy, e := pay.ResolveFeePolicy(ctx, "NG", inv.Obligation.Currency, h.Auth.Service.Now().UTC())
	if e != nil {
		reply(w, r, 0, nil, managerError(e))
		return
	}
	schedule := "ONE_TIME"
	if !slices.Contains(policy.Schedules, schedule) && len(policy.Schedules) > 0 {
		schedule = policy.Schedules[0]
	}
	recurrence := "RECURRING"
	if inv.Obligation.ChargeType == "ADDITIONAL_SERVICE" {
		recurrence = "ONE_TIME"
	}
	var attempts int
	if e = h.Auth.Service.Pool.QueryRow(r.Context(), `SELECT count(*) FROM manager_fee_payments WHERE obligation_id=$1`, id).Scan(&attempts); e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	paymentID := ids.New()
	businessRef := "manager_fee_obligation:" + id.String() + ":" + strconv.Itoa(attempts+1)
	q := payment.Quote{ID: ids.New(), Domain: string(platform.DomainBusinessOperations), BusinessRef: businessRef, PayerWalletID: in.PayerWalletID, PayerType: "BUSINESS",
		PayerConsentRef: in.ConsentReference, LegalPartyRef: in.LegalPartyReference, QuoteVersion: inv.Obligation.AgreementVersionID.String() + ":" + id.String(),
		AgreementRef: inv.Obligation.AgreementID.String(), AgreementVersion: inv.Obligation.AgreementVersionID.String(), PolicyID: policy.ID, Currency: inv.Obligation.Currency,
		Jurisdiction: policy.Jurisdiction, Schedule: schedule, AmountMinor: inv.Obligation.AmountMinor,
		Components: []payment.Component{{Ref: inv.ComponentRef, Kind: kind, AmountMinor: inv.Obligation.AmountMinor, PayerRef: in.LegalPartyReference, Recurrence: recurrence}}}
	quote, e := pay.Lock(ctx, q, "business-manager-fee:"+businessRef)
	if e == nil && (quote.ID != q.ID || quote.AmountMinor != q.AmountMinor) {
		e = apperrors.Unavailable("payment-service returned another quote.")
	}
	if e != nil {
		reply(w, r, 0, nil, managerError(e))
		return
	}
	intent, e := pay.Collect(ctx, payment.IntentInput{LockedQuoteID: &quote.ID, WalletID: quote.PayerWalletID, AmountMinor: quote.AmountMinor, Currency: quote.Currency, Country: policy.Jurisdiction,
		Category: policy.Key, EvidenceRef: quote.QuoteVersion, PolicyVersion: policy.Version, Email: in.Email, RequiresCustody: policy.RequiresCustody}, "business-manager-fee:"+businessRef+":intent")
	if e != nil {
		reply(w, r, 0, nil, managerError(e))
		return
	}
	if _, e = h.Managers.Fees(ctx, http.MethodPost, "/"+id.String()+"/collection", nil, map[string]any{"intent_id": intent.ID, "quote_id": quote.ID}, "business-fee-collection:"+paymentID.String()); e != nil {
		reply(w, r, 0, nil, managerError(e))
		return
	}
	legalEntity := "cosmicforge-ng"
	h.execute(w, r, "managers:fee-checkout:"+id.String(), in, "finance:write", "PROPERTY", property, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		var out json.RawMessage
		e := tx.QueryRow(ctx, `INSERT INTO manager_fee_payments(id,organisation_id,obligation_id,pm_agreement_id,agreement_version_id,assignment_id,property_id,component_ref,component_kind,business_ref,quote_id,intent_id,
				checkout_url,amount_minor,currency,policy_id,policy_version,commission_bps,legal_entity,beneficiary_role,beneficiary_account_id,beneficiary_wallet_id,period_start,period_end,state,created_by)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,'CHECKOUT_PENDING',$25)
			RETURNING jsonb_build_object('id',id,'state',state,'intent_id',intent_id,'quote_id',quote_id,'checkout_url',checkout_url,'amount_minor',amount_minor,'currency',currency)`,
			paymentID, t.Organisation, id, inv.Obligation.AgreementID, inv.Obligation.AgreementVersionID, assignment, property, inv.ComponentRef, kind, businessRef, quote.ID, intent.ID,
			intent.CheckoutURL, inv.Obligation.AmountMinor, inv.Obligation.Currency, policy.ID, policy.Version, policy.CommissionBPS, legalEntity, inv.Beneficiary.Role,
			inv.Beneficiary.AccountID, inv.Beneficiary.WalletID, inv.Obligation.PeriodStart, inv.Obligation.PeriodEnd, t.Account).Scan(&out)
		if e != nil {
			return 0, nil, e
		}
		return 200, out, audit(ctx, tx, t, "MANAGER_FEE_CHECKOUT", "manager_fee_payment", paymentID, map[string]any{"obligation_id": id, "intent_id": intent.ID, "amount_minor": inv.Obligation.AmountMinor, "reason": in.Reason})
	})
}

// ManagerFeePayerWallet asks for the organisation's payer wallet.
type ManagerFeePayerWallet struct {
	Currency string `json:"currency"`
}

// managerFeePayerWallet registers the organisation at payment-service (an
// ORGANIZATION party, idempotent) and returns the wallet and canonical legal
// party reference a manager-fee checkout names. finance:write with recent
// MFA.
func (h *Handler) managerFeePayerWallet(w http.ResponseWriter, r *http.Request) {
	var in ManagerFeePayerWallet
	if !decode(w, r, &in) {
		return
	}
	if in.Currency != "NGN" {
		reply(w, r, 0, nil, apperrors.InvalidRequest("currency must be NGN."))
		return
	}
	mfa := true
	t, _, e := h.authorize(r.Context(), h.Auth.Service.Pool, "finance:write", "COMPANY", ids.Nil, mfa)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	type ensurer interface {
		EnsureOrganisationWallet(ctx context.Context, org ids.ID, currency, legalEntity string) (payment.OrganisationWallet, error)
	}
	pay, ok := h.Payment.(ensurer)
	if !ok || h.Payment == nil {
		reply(w, r, 0, nil, apperrors.Unavailable("Manager fee payment needs payment-service, which is not configured."))
		return
	}
	// The wallet is the organisation's: the call carries no user actor.
	call, cancel := context.WithTimeout(requestcontext.WithOrganization(context.Background(), t.Organisation), 15*time.Second)
	defer cancel()
	wallet, e := pay.EnsureOrganisationWallet(call, t.Organisation, in.Currency, "cosmicforge-ng")
	if e != nil {
		reply(w, r, 0, nil, managerError(e))
		return
	}
	if e = audit(r.Context(), h.Auth.Service.Pool, t, "MANAGER_FEE_PAYER_WALLET", "organisation", t.Organisation, map[string]any{"wallet_id": wallet.WalletID, "currency": wallet.Currency}); e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	reply(w, r, 200, map[string]any{"wallet_id": wallet.WalletID, "currency": wallet.Currency, "state": wallet.State, "legal_entity": wallet.LegalEntity,
		"legal_party_reference": string(platform.DomainBusinessOperations) + ":" + t.Organisation.String()}, nil)
}

// managerFeeServiceDecision relays the organisation's decision on an
// additional service fee.
func (h *Handler) managerFeeServiceDecision(w http.ResponseWriter, r *http.Request) {
	var in ManagerFeeDecision
	if !decode(w, r, &in) {
		return
	}
	if in.Decision != "APPROVE" && in.Decision != "REJECT" {
		reply(w, r, 0, nil, apperrors.InvalidRequest("decision must be APPROVE or REJECT."))
		return
	}
	body := map[string]any{"decision": in.Decision}
	if in.ReasonCode != "" {
		body["reason_code"] = in.ReasonCode
	}
	h.feeRelay(w, r, "/service-decision", "managers:write", body, "manager-fee-decision")
}

// managerFeeDispute holds one fee at property-manager-service.
func (h *Handler) managerFeeDispute(w http.ResponseWriter, r *http.Request) {
	var in ManagerFeeDispute
	if !decode(w, r, &in) {
		return
	}
	if !validStaffText(in.Reason, 3, 500) {
		reply(w, r, 0, nil, apperrors.InvalidRequest("A reason of 3-500 characters is required."))
		return
	}
	h.feeRelay(w, r, "/dispute", "managers:write", map[string]any{"reason": strings.TrimSpace(in.Reason)}, "manager-fee-dispute")
}

func (h *Handler) feeRelay(w http.ResponseWriter, r *http.Request, sub, capability string, body any, op string) {
	t, id, _, _, _, _, e := h.feeTenant(r, capability, false)
	var key string
	if e == nil {
		key, e = managerKey(r, t, op)
	}
	var raw json.RawMessage
	if e == nil {
		raw, e = h.Managers.Fees(orgContext(r.Context(), t), http.MethodPost, "/"+id.String()+sub, nil, body, key)
		e = managerError(e)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	reply(w, r, 200, managerView(raw), nil)
}

// managerAssignmentRating records the organisation's verified rating of the
// manager of one of its assignments.
func (h *Handler) managerAssignmentRating(w http.ResponseWriter, r *http.Request) {
	var in ManagerRating
	if !decode(w, r, &in) {
		return
	}
	if in.Score < 1 || in.Score > 5 || len(in.Comment) > 2000 {
		reply(w, r, 0, nil, apperrors.InvalidRequest("score 1-5 and an optional comment of up to 2000 characters."))
		return
	}
	h.managerTrust(w, r, "ratings", "managers:write", func(assignment ids.ID) map[string]any {
		return map[string]any{"assignment_id": assignment, "score": in.Score, "comment": in.Comment}
	})
}

// managerAssignmentComplaint files the organisation's complaint about the
// manager of one of its assignments; admin-service decides it.
func (h *Handler) managerAssignmentComplaint(w http.ResponseWriter, r *http.Request) {
	var in ManagerComplaint
	if !decode(w, r, &in) {
		return
	}
	if !slices.Contains([]string{"SERVICE_QUALITY", "CONDUCT", "FINANCIAL", "SAFETY", "DATA_PRIVACY", "OTHER"}, in.Category) || !validStaffText(in.Description, 10, 4000) {
		reply(w, r, 0, nil, apperrors.InvalidRequest("A known category and a description of 10-4000 characters are required."))
		return
	}
	h.managerTrust(w, r, "complaints", "managers:write", func(assignment ids.ID) map[string]any {
		return map[string]any{"assignment_id": assignment, "category": in.Category, "description": strings.TrimSpace(in.Description)}
	})
}

func (h *Handler) managerTrust(w http.ResponseWriter, r *http.Request, kind, capability string, body func(ids.ID) map[string]any) {
	id, e := managerPathID(r)
	var property ids.ID
	var state string
	if e == nil {
		e = h.Auth.Service.Pool.QueryRow(r.Context(), `SELECT property_id,state FROM manager_assignment_refs WHERE id=$1`, id).Scan(&property, &state)
		if errors.Is(e, pgx.ErrNoRows) {
			e = apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
		}
	}
	var t tenant
	if e == nil {
		t, _, e = h.authorize(r.Context(), h.Auth.Service.Pool, capability, "PROPERTY", property, false)
	}
	if e == nil && state == "PROPOSED" {
		e = apperrors.Unprocessable("NO_VERIFIED_RELATIONSHIP", "The manager assignment was never activated.")
	}
	var key string
	if e == nil {
		key, e = managerKey(r, t, "manager-"+kind)
	}
	var m interface {
		Trust(context.Context, string, any, string) (json.RawMessage, error)
	}
	if e == nil {
		m, e = h.managersAPI()
	}
	var raw json.RawMessage
	if e == nil {
		raw, e = m.Trust(orgContext(r.Context(), t), kind, body(id), key)
		e = managerError(e)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	if e = audit(r.Context(), h.Auth.Service.Pool, t, "MANAGER_"+strings.ToUpper(strings.TrimSuffix(kind, "s"))+"_SUBMITTED", "manager_assignment", id, map[string]any{"kind": kind}); e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	reply(w, r, 201, managerView(raw), nil)
}

// ProcessManagerFeePayments advances open fee payments from payment-service
// (worker): a verified collection is allocated to the manager's authority
// and released on evidence; failures make the fee payable again at PM.
func (h *Handler) ProcessManagerFeePayments(ctx context.Context, limit int) error {
	pay, ok := h.Payment.(payment.FeePayments)
	if !ok || h.Payment == nil || h.Managers == nil {
		return nil
	}
	rows, e := h.Auth.Service.Pool.Query(ctx, `SELECT id FROM manager_fee_payments WHERE state IN ('CHECKOUT_PENDING','COLLECTED','ALLOCATED') AND next_attempt_at<=now() ORDER BY next_attempt_at,id LIMIT $1`, limit)
	if e != nil {
		return e
	}
	var batch []ids.ID
	for rows.Next() {
		var id ids.ID
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return e
		}
		batch = append(batch, id)
	}
	rows.Close()
	for _, id := range batch {
		if err := h.advanceFeePayment(ctx, pay, id); err != nil {
			_, _ = h.Auth.Service.Pool.Exec(ctx, `UPDATE manager_fee_payments SET attempts=attempts+1,next_attempt_at=now()+make_interval(secs=>least(3600,30*power(2,least(attempts,7)))),updated_at=now() WHERE id=$1`, id)
		}
	}
	return nil
}

type feePaymentRow struct {
	id, org, obligation, agreement, version, assignment, intent, account, wallet, actor ids.ID
	componentRef, kind, currency, policyVersion, role, state, start, end, ref, entity   string
	amount                                                                              int64
	bps                                                                                 int
	authority, allocation, line                                                         *ids.ID
	net                                                                                 *int64
}

func (h *Handler) setFeePayment(ctx context.Context, id ids.ID, state string, set map[string]any) error {
	sql, args := `UPDATE manager_fee_payments SET state=$2,attempts=0,next_attempt_at=now(),updated_at=now()`, []any{id, state}
	for _, k := range []string{"authority_id", "allocation_id", "line_id", "net_minor", "reason_code"} {
		if v, ok := set[k]; ok {
			args = append(args, v)
			sql += "," + k + "=$" + strconv.Itoa(len(args))
		}
	}
	_, e := h.Auth.Service.Pool.Exec(ctx, sql+` WHERE id=$1`, args...)
	return e
}

// authorityExpiry is a deterministic expiry (a year after the service
// period ends) so a retried authority request repeats the same body under
// its idempotency key.
func authorityExpiry(periodEnd string) time.Time {
	end, e := time.Parse(time.DateOnly, periodEnd)
	if e != nil {
		end = time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	return end.UTC().AddDate(1, 0, 0)
}

func (h *Handler) advanceFeePayment(ctx context.Context, pay payment.FeePayments, id ids.ID) error {
	var r feePaymentRow
	if e := h.Auth.Service.Pool.QueryRow(ctx, `SELECT id,organisation_id,obligation_id,pm_agreement_id,agreement_version_id,assignment_id,intent_id,beneficiary_account_id,beneficiary_wallet_id,created_by,
		component_ref,component_kind,currency,policy_version,beneficiary_role,state,period_start::text,period_end::text,business_ref,legal_entity,amount_minor,commission_bps,authority_id,allocation_id,line_id,net_minor
		FROM manager_fee_payments WHERE id=$1`, id).Scan(&r.id, &r.org, &r.obligation, &r.agreement, &r.version, &r.assignment, &r.intent, &r.account, &r.wallet, &r.actor,
		&r.componentRef, &r.kind, &r.currency, &r.policyVersion, &r.role, &r.state, &r.start, &r.end, &r.ref, &r.entity, &r.amount, &r.bps, &r.authority, &r.allocation, &r.line, &r.net); e != nil {
		return e
	}
	call := requestcontext.WithOrganization(ctx, r.org)
	call = requestcontext.WithActor(call, requestcontext.Actor{Domain: string(platform.DomainBusinessOperations), ID: r.actor})
	switch r.state {
	case "CHECKOUT_PENDING":
		in, e := pay.Intent(call, r.intent)
		if e != nil {
			return e
		}
		switch in.State {
		case "VERIFIED_SUCCESS":
			return h.setFeePayment(ctx, id, "COLLECTED", nil)
		case "FAILED", "CANCELLED", "EXPIRED", "ABANDONED", "REVERSED":
			if _, e := h.Managers.Fees(call, http.MethodPost, "/"+r.obligation.String()+"/collection-failed", nil, map[string]any{"reason_code": "PAYMENT_" + in.State}, "business-fee-failed:"+id.String()); e != nil {
				return e
			}
			return h.setFeePayment(ctx, id, "FAILED", map[string]any{"reason_code": "PAYMENT_" + in.State})
		}
		_, e = h.Auth.Service.Pool.Exec(ctx, `UPDATE manager_fee_payments SET next_attempt_at=now()+interval '1 minute' WHERE id=$1`, id)
		return e
	case "COLLECTED":
		authority := ids.New()
		if r.authority != nil {
			authority = *r.authority
		}
		wallet := r.wallet
		if e := pay.PutFeeAuthority(call, payment.FeeAuthority{ID: authority, Domain: string(platform.DomainBusinessOperations), BusinessRef: r.ref, WalletID: &wallet,
			LegalPartyRef: "property-manager:" + r.account.String(), Role: r.role, Currency: r.currency, LegalEntity: r.entity, Components: []string{r.kind},
			EvidenceRef: "pm-agreement:" + r.agreement.String() + ":" + r.version.String(), MandateRef: r.assignment.String(), MaxMinor: r.amount,
			ExpiresAt: authorityExpiry(r.end)}, "business-fee-authority:"+id.String()); e != nil {
			_ = h.setFeePayment(ctx, id, "COLLECTED", map[string]any{"authority_id": authority})
			return e
		}
		x := new(big.Int).Mul(big.NewInt(r.amount), big.NewInt(int64(r.bps)))
		net := r.amount - x.Quo(x, big.NewInt(10000)).Int64()
		a, e := pay.AllocateFee(call, r.intent, []payment.FeeLine{{AuthorityID: authority, ComponentRef: r.componentRef, Kind: "BENEFICIARY", AmountMinor: net, Currency: r.currency}}, "business-fee-allocation:"+id.String())
		if e != nil {
			_ = h.setFeePayment(ctx, id, "COLLECTED", map[string]any{"authority_id": authority})
			return e
		}
		var line *ids.ID
		for _, l := range a.Lines {
			if l.Kind == "BENEFICIARY" && l.ComponentRef == r.componentRef {
				lid := l.ID
				line = &lid
			}
		}
		if line == nil {
			return errors.New("allocation has no manager line")
		}
		if e := h.setFeePayment(ctx, id, "ALLOCATED", map[string]any{"authority_id": authority, "allocation_id": a.ID, "line_id": *line, "net_minor": net}); e != nil {
			return e
		}
		_, e = h.Managers.Fees(call, http.MethodPost, "/"+r.obligation.String()+"/readback", nil, map[string]any{"allocation_id": a.ID}, "")
		return e
	case "ALLOCATED":
		if r.line == nil || r.allocation == nil || r.net == nil {
			return errors.New("allocated payment without a line")
		}
		var live bool
		if e := h.Auth.Service.Pool.QueryRow(ctx, `SELECT state IN ('ACTIVE','EXPIRING','EXPIRED') FROM manager_assignment_refs WHERE organisation_id=$1 AND id=$2`, r.org, r.assignment).Scan(&live); e != nil {
			return e
		}
		if !live {
			return h.setFeePayment(ctx, id, "REVIEW_REQUIRED", map[string]any{"reason_code": "MANDATE_NOT_CURRENT"})
		}
		refs := map[string]string{"MANDATE": "manager-assignment:" + r.assignment.String(), "FEE_AGREEMENT": "pm-agreement:" + r.agreement.String() + ":" + r.version.String(),
			"SERVICE_PERIOD": "service-period:" + r.start + ".." + r.end}
		var evidence []ids.ID
		for _, c := range []string{"MANDATE", "FEE_AGREEMENT", "SERVICE_PERIOD"} {
			eid, e := pay.SubmitFeeEvidence(call, *r.line, c, refs[c], r.policyVersion)
			if e != nil {
				return e
			}
			evidence = append(evidence, eid)
		}
		if e := pay.ReleaseFee(call, *r.line, *r.net, r.policyVersion, evidence, "business-fee-release:"+id.String()); e != nil {
			return e
		}
		if e := h.setFeePayment(ctx, id, "RELEASED", nil); e != nil {
			return e
		}
		_, e := h.Managers.Fees(call, http.MethodPost, "/"+r.obligation.String()+"/readback", nil, map[string]any{"allocation_id": *r.allocation}, "")
		return e
	}
	return nil
}
