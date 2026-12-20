package businesshttp

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/payment"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workforce"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

type MaintenanceCollectionApproval struct {
	Version int64  `json:"work_order_version"`
	Policy  ids.ID `json:"policy_id"`
	Reason  string `json:"reason"`
}
type MaintenanceCheckout struct {
	Quote ids.ID `json:"quote_id"`
	Email string `json:"email"`
}
type MaintenanceBinding struct {
	Assignment ids.ID `json:"assignment_id"`
	Work       ids.ID `json:"work_order_id"`
	Quote      ids.ID `json:"quote_id"`
	Amount     int64  `json:"amount_minor"`
	Currency   string `json:"currency"`
}
type MaintenancePayment struct {
	ConfirmedRefundMinor int64      `json:"confirmed_refund_minor"`
	RefundPending        bool       `json:"refund_pending"`
	RefundObservedAt     *time.Time `json:"refund_observed_at,omitempty"`
	Assignment           ids.ID     `json:"assignment_id"`
	Work                 ids.ID     `json:"work_order_id"`
	Collection           string     `json:"collection_state"`
	Settlement           string     `json:"settlement_state,omitempty"`
	Funding              bool       `json:"funding_confirmed"`
	Reversed             int64      `json:"reversed_minor"`
}
type maintenanceAuthority struct {
	MaintenanceBinding
	Property, Account, Policy ids.ID
	Version                   int64
	ref                       string
	Intent, Wallet            *ids.ID
}

func maintenanceMismatch() error {
	return apperrors.Conflict("MAINTENANCE_PAYMENT_CHANGED", "Check the approved assignment, work order, policy and payment binding.")
}
func maintenancePair(ctx context.Context, q database.Querier, org, id ids.ID) (maintenanceAuthority, error) {
	var a maintenanceAuthority
	e := q.QueryRow(ctx, `SELECT p.id,w.id,w.scope_id,w.version,w.amount_minor,w.currency,p.counterparty_reference
 FROM provider_assignment_refs p JOIN work_orders w ON w.id=p.parent_id AND w.organisation_id=p.organisation_id AND w.scope_id=p.scope_id
 WHERE p.organisation_id=$1 AND p.id=$2 AND p.kind='ARTISAN' AND p.state='COMPLETED' AND w.state='VERIFIED'
 AND w.amount_minor>0 AND w.currency='NGN' AND NOT p.attributes ? 'rework_of'
 AND NOT EXISTS(SELECT FROM business_maintenance_rework r WHERE r.assignment_id=p.id)
 AND NOT EXISTS(SELECT FROM provider_assignment_refs other WHERE other.parent_id=w.id AND other.id<>p.id
 AND other.state NOT IN ('CANCELLED','DECLINED') AND NOT EXISTS(
 SELECT FROM business_maintenance_rework r WHERE r.assignment_id=other.id AND r.original_id=p.id
 AND r.organisation_id=p.organisation_id AND r.work_order_id=w.id AND other.state='COMPLETED'
 AND other.counterparty_reference=p.counterparty_reference AND other.kind='ARTISAN'))
 FOR SHARE OF p,w`, org, id).Scan(&a.Assignment, &a.Work, &a.Property, &a.Version, &a.Amount, &a.Currency, &a.ref)
	if errors.Is(e, pgx.ErrNoRows) {
		return a, maintenanceMismatch()
	}
	if e != nil {
		return a, e
	}
	account, e := ids.ParseV7(strings.TrimPrefix(a.ref, string(platform.ArtisanService)+":account:"))
	if e != nil || PartnerReference(platform.ArtisanService, account) != a.ref {
		return a, maintenanceMismatch()
	}
	a.Account = account
	return a, nil
}
func (h *Handler) approveMaintenanceCollection(w http.ResponseWriter, r *http.Request) {
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var in MaintenanceCollectionApproval
	if !decode(w, r, &in) {
		return
	}
	if !validStaffReason(in.Reason) || in.Policy.ValidateV7() != nil || in.Version < 1 {
		reply(w, r, 0, nil, apperrors.InvalidRequest("Policy, work order version and reason required."))
		return
	}
	h.financeCommand(w, r, "maintenance-collection:"+id.String(), "finance:approve", true, in, func(ctx context.Context, tx pgx.Tx, t tenant, _ workforce.Target) (int, any, error) {
		a, e := maintenancePair(ctx, tx, t.Organisation, id)
		if e != nil {
			return 0, nil, e
		}
		if _, _, e = h.authorize(ctx, tx, "maintenance:approve", "PROPERTY", a.Property, true); e != nil {
			return 0, nil, e
		}
		if e = h.commercialGate(ctx, tx, t, a.Property); e != nil {
			return 0, nil, e
		}
		if a.Version != in.Version {
			return 0, nil, maintenanceMismatch()
		}
		a.Quote = ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO business_maintenance_collections(assignment_id,organisation_id,work_order_id,quote_id,policy_id,work_version,artisan_account_id,approved_by,amount_minor,currency,reason)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT DO NOTHING`, id, t.Organisation, a.Work, a.Quote, in.Policy, a.Version, a.Account, t.Account, a.Amount, a.Currency, in.Reason)
		if e != nil {
			return 0, nil, e
		}
		if tag.RowsAffected() != 1 {
			return 0, nil, maintenanceMismatch()
		}
		return 201, a.MaintenanceBinding, h.opsCommit(ctx, tx, t, a.Property, a.Quote, "maintenance_collection", "APPROVE", "", "APPROVED", "maintenance.collection.updated.v1", 1, a.MaintenanceBinding)
	})
}
func currentMaintenance(ctx context.Context, q database.Querier, org, id ids.ID) (maintenanceAuthority, error) {
	a, e := maintenancePair(ctx, q, org, id)
	if e != nil {
		return a, e
	}
	e = q.QueryRow(ctx, `SELECT quote_id,policy_id,intent_id,wallet_id FROM business_maintenance_collections WHERE organisation_id=$1 AND assignment_id=$2 AND work_order_id=$3 AND work_version=$4 AND amount_minor=$5 AND artisan_account_id=$6 FOR SHARE`, org, id, a.Work, a.Version, a.Amount, a.Account).Scan(&a.Quote, &a.Policy, &a.Intent, &a.Wallet)
	if errors.Is(e, pgx.ErrNoRows) {
		e = maintenanceMismatch()
	}
	return a, e
}
func maintenanceQuote(a maintenanceAuthority, org, wallet ids.ID) payment.Quote {
	party := string(platform.DomainBusinessOperations) + ":" + org.String()
	return payment.Quote{ID: a.Quote, Domain: string(platform.DomainBusinessOperations), BusinessRef: "maintenance_assignment:" + a.Assignment.String(), PayerWalletID: wallet, PayerType: "BUSINESS", PayerConsentRef: "maintenance_approval:" + a.Quote.String(), LegalPartyRef: party, QuoteVersion: a.Quote.String(), AgreementRef: a.Work.String(), AgreementVersion: strconv.FormatInt(a.Version, 10), PolicyID: a.Policy, Currency: a.Currency, Jurisdiction: "NG", Schedule: "ONE_TIME", AmountMinor: a.Amount, Components: []payment.Component{{Ref: "labour", Kind: "LABOUR", AmountMinor: a.Amount, PayerRef: party, Recurrence: "EVENT_DRIVEN"}}}
}
func (h *Handler) maintenanceCheckout(w http.ResponseWriter, r *http.Request) {
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var in MaintenanceCheckout
	if !decode(w, r, &in) {
		return
	}
	address, e := mail.ParseAddress(in.Email)
	key := r.Header.Get("Idempotency-Key")
	if e != nil || address.Address != in.Email || in.Quote.ValidateV7() != nil || len(key) < 8 || len(key) > 128 {
		reply(w, r, 0, nil, apperrors.InvalidRequest("Current quote, email and idempotency key required."))
		return
	}
	t, _, e := h.authorize(r.Context(), h.Auth.Service.Pool, "finance:write", "COMPANY", ids.Nil, true)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var a maintenanceAuthority
	e = database.WithTx(r.Context(), h.Auth.Service.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var e error
		a, e = currentMaintenance(ctx, tx, t.Organisation, id)
		if e != nil {
			return e
		}
		if a.Quote != in.Quote {
			return maintenanceMismatch()
		}
		if _, _, e = h.authorize(ctx, tx, "maintenance:read", "PROPERTY", a.Property, false); e != nil {
			return e
		}
		return h.commercialGate(ctx, tx, t, a.Property)
	})
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	pay, ok := h.Payment.(interface {
		EnsureOrganisationWallet(context.Context, ids.ID, string, string) (payment.OrganisationWallet, error)
	})
	if !ok {
		reply(w, r, 0, nil, apperrors.Unavailable("Payment service unavailable."))
		return
	}
	ctx := orgContext(r.Context(), t)
	policy, e := h.Payment.Policy(ctx, a.Policy)
	if e != nil {
		reply(w, r, 0, nil, managerError(e))
		return
	}
	now := h.Auth.Service.Now()
	if policy.ID != a.Policy || !policy.Active || policy.EffectiveFrom.After(now) || policy.EffectiveUntil != nil && !policy.EffectiveUntil.After(now) || policy.Currency != a.Currency || policy.Jurisdiction != "NG" || policy.Key != "MAINTENANCE" || policy.ContractType != "MAINTENANCE_JOB" || policy.Product != "PROPERTY_MAINTENANCE" || !slices.Contains(policy.Schedules, "ONE_TIME") {
		reply(w, r, 0, nil, maintenanceMismatch())
		return
	}
	wallet, e := pay.EnsureOrganisationWallet(requestcontext.WithActor(ctx, requestcontext.Actor{}), t.Organisation, a.Currency, "cosmicforge-ng")
	if e != nil {
		reply(w, r, 0, nil, managerError(e))
		return
	}
	if wallet.WalletID.ValidateV7() != nil || wallet.Currency != a.Currency || wallet.LegalEntity != "cosmicforge-ng" {
		reply(w, r, 0, nil, maintenanceMismatch())
		return
	}
	q := maintenanceQuote(a, t.Organisation, wallet.WalletID)
	key = "business-maintenance:" + q.ID.String()
	locked, e := h.Payment.Lock(ctx, q, key)
	if e != nil {
		reply(w, r, 0, nil, managerError(e))
		return
	}
	if !sameMaintenanceQuote(q, locked) {
		reply(w, r, 0, nil, maintenanceMismatch())
		return
	}
	intent, e := h.Payment.Collect(ctx, payment.IntentInput{LockedQuoteID: &q.ID, WalletID: q.PayerWalletID, AmountMinor: q.AmountMinor, Currency: q.Currency, Country: policy.Jurisdiction, Category: policy.Key, EvidenceRef: q.QuoteVersion, PolicyVersion: policy.Version, Email: in.Email, RequiresCustody: policy.RequiresCustody}, key+":intent")
	if e != nil {
		reply(w, r, 0, nil, managerError(e))
		return
	}
	if intent.ID.ValidateV7() != nil || intent.WalletID != q.PayerWalletID || intent.AmountMinor != q.AmountMinor || intent.Currency != q.Currency {
		reply(w, r, 0, nil, maintenanceMismatch())
		return
	}
	h.financeCommand(w, r, "maintenance-checkout:"+id.String(), "finance:write", true, in, func(ctx context.Context, tx pgx.Tx, t tenant, _ workforce.Target) (int, any, error) {
		current, e := currentMaintenance(ctx, tx, t.Organisation, id)
		if e != nil {
			return 0, nil, e
		}
		if current.Quote != q.ID || current.Intent != nil && *current.Intent != intent.ID {
			return 0, nil, maintenanceMismatch()
		}
		if current.Intent == nil {
			if _, e = tx.Exec(ctx, "UPDATE business_maintenance_collections SET intent_id=$1,wallet_id=$2 WHERE quote_id=$3", intent.ID, q.PayerWalletID, q.ID); e != nil {
				return 0, nil, e
			}
			if e = h.opsCommit(ctx, tx, t, a.Property, a.Quote, "maintenance_collection", "CHECKOUT", "APPROVED", "CHECKOUT_PENDING", "maintenance.collection.updated.v1", 2, a.MaintenanceBinding); e != nil {
				return 0, nil, e
			}
		}
		return 200, intent, nil
	})
}
func sameMaintenanceQuote(want, got payment.Quote) bool {
	return want.ID == got.ID && want.Domain == got.Domain && want.BusinessRef == got.BusinessRef && want.AmountMinor == got.AmountMinor && want.Currency == got.Currency && want.PayerWalletID == got.PayerWalletID && want.LegalPartyRef == got.LegalPartyRef && want.AgreementRef == got.AgreementRef && want.AgreementVersion == got.AgreementVersion && want.PolicyID == got.PolicyID && want.QuoteVersion == got.QuoteVersion && want.PayerConsentRef == got.PayerConsentRef && slices.Equal(want.Components, got.Components)
}
func (h *Handler) internalMaintenanceReadback(w http.ResponseWriter, r *http.Request) {
	if _, e := partnerCaller(r); e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	h.maintenanceReadback(w, r)
}
func (h *Handler) maintenanceReadback(w http.ResponseWriter, r *http.Request) {
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var org, actor ids.ID
	if p, err := partnerCaller(r); err == nil && p.Service == platform.ArtisanService {
		org = p.Delegation.OrganizationID
		actor, e = ids.ParseV7(r.URL.Query().Get("account_id"))
		if e != nil {
			reply(w, r, 0, nil, apperrors.InvalidRequest("Provider account required."))
			return
		}
	} else {
		t, _, e := h.authorize(r.Context(), h.Auth.Service.Pool, "finance:read", "COMPANY", ids.Nil, false)
		if e != nil {
			reply(w, r, 0, nil, e)
			return
		}
		org = t.Organisation
	}
	pair, e := opsGet[OpsRecord](r.Context(), h.Auth.Service.Pool, "provider_assignment_refs", org, id)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	if !actor.IsZero() {
		e = partnerOwns(platform.ArtisanService, opsDomains["provider_assignment"], pair, actor)
	} else {
		_, _, e = h.authorize(r.Context(), h.Auth.Service.Pool, "maintenance:read", "PROPERTY", pair.ScopeID, false)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	if pair.ParentID == nil || pair.Kind != "ARTISAN" {
		reply(w, r, 0, nil, maintenanceMismatch())
		return
	}
	out := MaintenancePayment{Assignment: id, Work: *pair.ParentID, Collection: "AWAITING_COLLECTION"}
	var a maintenanceAuthority
	e = h.Auth.Service.Pool.QueryRow(r.Context(), `SELECT quote_id,policy_id,work_version,intent_id,wallet_id,amount_minor,currency,artisan_account_id FROM business_maintenance_collections WHERE organisation_id=$1 AND assignment_id=$2 AND work_order_id=$3`, org, id, out.Work).Scan(&a.Quote, &a.Policy, &a.Version, &a.Intent, &a.Wallet, &a.Amount, &a.Currency, &a.Account)
	if errors.Is(e, pgx.ErrNoRows) {
		reply(w, r, 200, out, nil)
		return
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	if pair.CounterpartyReference != PartnerReference(platform.ArtisanService, a.Account) {
		reply(w, r, 0, nil, maintenanceMismatch())
		return
	}
	if a.Intent == nil {
		reply(w, r, 200, out, nil)
		return
	}
	if h.Payment == nil {
		reply(w, r, 0, nil, apperrors.Unavailable("Payment service unavailable."))
		return
	}
	a.Assignment = id
	a.Work = out.Work
	receipt, e := h.Payment.Receipt(requestcontext.WithActor(requestcontext.WithOrganization(r.Context(), org), requestcontext.Actor{}), a.Quote)
	if e != nil {
		reply(w, r, 0, nil, managerError(e))
		return
	}
	if !sameMaintenanceQuote(maintenanceQuote(a, org, *a.Wallet), receipt.Quote) || receipt.IntentID == nil || *receipt.IntentID != *a.Intent || receipt.ReversedMinor < 0 || receipt.ReversedMinor > a.Amount {
		reply(w, r, 0, nil, maintenanceMismatch())
		return
	}
	if receipt.RefundedMinor < 0 || receipt.RefundPendingMinor < 0 || receipt.RefundedMinor > a.Amount || receipt.RefundPendingMinor > a.Amount-receipt.RefundedMinor || receipt.RefundObservedAt != nil && receipt.RefundObservedAt.IsZero() {
		reply(w, r, 0, nil, maintenanceMismatch())
		return
	}
	out.ConfirmedRefundMinor, out.RefundPending, out.RefundObservedAt = receipt.RefundedMinor, receipt.RefundPendingMinor > 0, receipt.RefundObservedAt
	out.Collection = receipt.CollectionState
	out.Settlement = receipt.SettlementState
	out.Funding = receipt.FundingConfirmed
	out.Reversed = receipt.ReversedMinor
	w.Header().Set("Cache-Control", "private, no-store")
	reply(w, r, 200, out, nil)
}
