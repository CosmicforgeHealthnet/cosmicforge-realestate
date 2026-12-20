package usecases

import (
	"context"
	"encoding/json"
	"regexp"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// An insurance reference records why the request is held. A claim entered
// by an owner can never prove a partner decision or authorize a payment.
func (s *Service) bindMaintenancePayer(ctx context.Context, subj authz.Subject, m db.MaintenanceRequest, claim *ids.ID) error {
	tx := mustTx(ctx)
	if _, e := tx.Exec(ctx, "UPDATE maintenance_payer_references SET state='SUPERSEDED' WHERE request_id=$1 AND state IN ('CLAIM_RECORDED','ACCEPTED','PENDING','DECLINED')", m.ID); e != nil {
		return e
	}
	if m.Responsibility != "INSURER" {
		if claim != nil {
			return shareChanged()
		}
		return nil
	}
	if claim == nil || claim.ValidateV7() != nil || subj.Account == nil {
		return shareChanged()
	}
	var ok bool
	e := tx.QueryRow(ctx, `SELECT true FROM insurance_claims c JOIN insurance_policies p ON c.policy_id=p.id
 WHERE c.id=$1 AND c.property_id=$2 AND p.property_id=c.property_id AND p.account_id=$3 AND c.related_ref_type='maintenance_request'
 AND c.related_ref_id=$4 AND c.currency=$5 AND c.status IN ('SUBMITTED','UNDER_REVIEW','APPROVED','PARTIALLY_APPROVED','PAID')
 AND p.status<>'CANCELLED' AND c.incident_date BETWEEN p.starts_on AND p.ends_on FOR SHARE OF c,p`, *claim, m.PropertyID, accountOf(subj), m.ID, m.Currency).Scan(&ok)
	if isNoRows(e) {
		return shareChanged()
	}
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, "INSERT INTO maintenance_payer_references(id,request_id,request_version,claim_id,state) VALUES($1,$2,$3,$4,'CLAIM_RECORDED')", ids.New(), m.ID, m.Version, *claim)
	return e
}

type MaintenanceShareOffer struct {
	Quote   ids.ID    `json:"quote_id" v:"required"`
	Version int64     `json:"request_version" v:"required,min=1"`
	Owner   int64     `json:"owner_minor" v:"required,min=1"`
	Expires time.Time `json:"expires_at" v:"required"`
}

func shareChanged() error {
	return conflict("MAINTENANCE_PAYER_CHANGED", "Refresh the request, exact quote and current payer agreement.")
}
func quoteFingerprint(q db.MaintenanceQuote) string {
	raw, _ := json.Marshal([]any{q.ID, q.RequestID, q.ProviderRef, q.ExternalQuoteRef, q.Scope, q.AmountMinor, q.Currency, q.WarrantyDays, q.ValidUntil, q.EarliestStartAt, q.EvidenceMediaIds})
	return security.SHA256Hex(raw)
}

var shareContact = regexp.MustCompile(`(?i)@|https?://|www\.|(?:\d[ ()+.-]*){8}`)

// Only the current tenant who opened the issue may see or agree a share.
// Keep the request lock until the decision, quote or final approval commits.
func (s *Service) sharedScope(ctx context.Context, id, owner, tenant ids.ID) (db.MaintenanceRequest, ids.ID, error) {
	tx := mustTx(ctx)
	m, e := s.q.GetMaintenanceRequestForUpdate(ctx, tx, id)
	if isNoRows(e) {
		return m, ids.Nil, notFound(AggMaintenance)
	}
	if e != nil {
		return m, ids.Nil, e
	}
	var resident ids.ID
	e = tx.QueryRow(ctx, `SELECT r.actor_ref FROM maintenance_resident_reports r
 JOIN tenancies t ON t.id=r.tenancy_id AND t.customer_ref_id=r.actor_ref JOIN properties p ON p.id=t.property_id
 WHERE r.request_id=$1 AND t.id=$2 AND t.property_id=$3 AND t.unit_id IS NOT DISTINCT FROM $4::uuid AND p.status<>'ARCHIVED'
 AND ($5::uuid IS NULL OR p.owner_account_id=$5) AND ($6::uuid IS NULL OR t.customer_ref_id=$6)
 AND t.status IN ('ACTIVE','RENEWAL_PENDING','TERMINATION_PENDING','MOVE_OUT_PENDING') AND t.ended_at IS NULL AND t.move_in_at<=$7
 AND (t.start_date::timestamp AT TIME ZONE p.timezone)<=$7 AND (t.end_date IS NULL OR ((t.end_date+1)::timestamp AT TIME ZONE p.timezone)>$7)
 AND (t.termination_effective_date IS NULL OR ((t.termination_effective_date+1)::timestamp AT TIME ZONE p.timezone)>$7)
 FOR SHARE OF t,p`, id, m.TenancyID, m.PropertyID, m.UnitID, optionalPayer(owner), optionalPayer(tenant), s.now()).Scan(&resident)
	if isNoRows(e) {
		return m, resident, notFound(AggMaintenance)
	}
	if e != nil {
		return m, resident, e
	}
	if m.Status != "APPROVAL_PENDING" || m.Responsibility != "SHARED" {
		return m, resident, shareChanged()
	}
	return m, resident, nil
}
func optionalPayer(id ids.ID) *ids.ID {
	if id.IsZero() {
		return nil
	}
	return &id
}

func (s *Service) currentShare(ctx context.Context, m db.MaintenanceRequest, resident ids.ID) (domainkit.MaintenanceShare, error) {
	tx := mustTx(ctx)
	var v domainkit.MaintenanceShare
	var state, digest string
	e := tx.QueryRow(ctx, `SELECT terms,state,digest FROM maintenance_payer_references WHERE request_id=$1 AND request_version=$2
 AND tenant_ref=$3 AND state IN ('PENDING','ACCEPTED','DECLINED') ORDER BY id DESC LIMIT 1 FOR UPDATE`, m.ID, m.Version, resident).Scan(&v, &state, &digest)
	if isNoRows(e) {
		return v, shareChanged()
	}
	if e != nil {
		return v, e
	}
	v.State = state
	if !v.Valid(m.ID) || v.Version != m.Version || v.Digest != digest || !v.Expires.After(s.now()) {
		return v, shareChanged()
	}
	q, e := s.q.GetMaintenanceQuote(ctx, tx, db.GetMaintenanceQuoteParams{ID: v.Quote, RequestID: m.ID})
	if isNoRows(e) {
		return v, shareChanged()
	}
	if e != nil {
		return v, e
	}
	if q.Status != "SUBMITTED" || q.AmountMinor != v.Total || q.Currency != v.Currency || q.Scope != v.Scope || quoteFingerprint(q) != v.QuoteDigest || q.ValidUntil != nil && q.ValidUntil.Before(v.Expires) {
		return v, shareChanged()
	}
	return v, nil
}

func (s *Service) OwnerShare(ctx context.Context, subj authz.Subject, id ids.ID, in *MaintenanceShareOffer) (domainkit.MaintenanceShare, error) {
	var out domainkit.MaintenanceShare
	e := s.InTx(ctx, func(ctx context.Context) error {
		if subj.Account == nil {
			return notFound(AggMaintenance)
		}
		m, tenant, e := s.sharedScope(ctx, id, accountOf(subj), ids.Nil)
		if e != nil {
			return e
		}
		if _, e = s.authorize(ctx, subj, authz.Do(authz.CapMaintenanceApprove), m.PropertyID); e != nil {
			return e
		}
		if in == nil {
			out, e = s.currentShare(ctx, m, tenant)
			return e
		}
		tx := mustTx(ctx)
		q, e := s.q.GetMaintenanceQuote(ctx, tx, db.GetMaintenanceQuoteParams{ID: in.Quote, RequestID: id})
		if isNoRows(e) {
			return shareChanged()
		}
		if e != nil {
			return e
		}
		until := in.Expires.UTC().Truncate(time.Microsecond)
		if !s.stepUpFresh(subj) || m.Version != in.Version || in.Owner < 1 || in.Owner >= q.AmountMinor || q.Status != "SUBMITTED" || q.Currency != m.Currency || !until.After(s.now()) || until.After(s.now().Add(7*24*time.Hour)) || q.ValidUntil != nil && until.After(*q.ValidUntil) || shareContact.MatchString(q.Scope) {
			return shareChanged()
		}
		out = domainkit.MaintenanceShare{ID: ids.New(), Request: id, Quote: q.ID, Version: m.Version, Scope: q.Scope, QuoteDigest: quoteFingerprint(q), Owner: in.Owner, Resident: q.AmountMinor - in.Owner, Total: q.AmountMinor, Currency: m.Currency, Expires: until, State: "PENDING"}
		out.Digest = out.ComputeDigest()
		if !out.Valid(m.ID) {
			return shareChanged()
		}
		if _, e = tx.Exec(ctx, "UPDATE maintenance_payer_references SET state='SUPERSEDED' WHERE request_id=$1 AND state IN ('PENDING','ACCEPTED','DECLINED')", id); e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO maintenance_payer_references(id,request_id,request_version,quote_id,tenant_ref,terms,digest,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, out.ID, id, m.Version, q.ID, tenant, out, out.Digest, out.State); e != nil {
			return e
		}
		return s.record(ctx, "maintenance.share.propose", AggMaintenance, id, map[string]any{"agreement_id": out.ID}, nil)
	})
	return out, e
}

func (s *Service) ResidentShare(ctx context.Context, subj authz.Subject, id ids.ID, in *domainkit.MaintenanceShareDecision) (domainkit.MaintenanceShare, error) {
	var out domainkit.MaintenanceShare
	actor, e := s.requireCustomer(ctx, subj)
	if e != nil {
		return out, e
	}
	e = s.InTx(ctx, func(ctx context.Context) error {
		m, resident, e := s.sharedScope(ctx, id, ids.Nil, actor)
		if e != nil {
			return e
		}
		out, e = s.currentShare(ctx, m, resident)
		if e != nil || in == nil {
			return e
		}
		if !in.Valid() || in.Digest != out.Digest || out.State != "PENDING" {
			return shareChanged()
		}
		out.State = in.Decision
		if _, e = mustTx(ctx).Exec(ctx, "UPDATE maintenance_payer_references SET state=$2,decided_at=$3 WHERE id=$1", out.ID, out.State, s.now()); e != nil {
			return e
		}
		return s.record(ctx, "maintenance.share.decision", AggMaintenance, id, map[string]any{"agreement_id": out.ID, "state": out.State}, nil)
	})
	return out, e
}

func (s *Service) commitShare(ctx context.Context, subj authz.Subject, m db.MaintenanceRequest, q db.MaintenanceQuote, in ApprovalInput) error {
	if m.Responsibility != "SHARED" {
		if in.ShareDigest != "" || in.FrontTotal {
			return shareChanged()
		}
		return nil
	}
	if !in.FrontTotal || len(in.ShareDigest) != 64 || subj.Account == nil || !s.stepUpFresh(subj) {
		return shareChanged()
	}
	_, resident, e := s.sharedScope(ctx, m.ID, accountOf(subj), ids.Nil)
	if e != nil {
		return e
	}
	v, e := s.currentShare(ctx, m, resident)
	if e != nil {
		return e
	}
	if v.State != "ACCEPTED" || v.Quote != q.ID || v.Digest != in.ShareDigest {
		return shareChanged()
	}
	_, e = mustTx(ctx).Exec(ctx, "UPDATE maintenance_payer_references SET state='COMMITTED' WHERE id=$1", v.ID)
	return e
}
