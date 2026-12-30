package lifecycle

import (
	"context"
	"encoding/hex"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func projectReference(ref string) bool {
	return strings.HasPrefix(ref, "project-material:") || strings.HasPrefix(ref, "project-trade:")
}

func projectDeposit(q Quote) bool { return q.Project != nil && q.Project.Phase == "DEPOSIT" }

// A separately approved project charge is one immutable payment, including
// when several installments refer to the same original order or booking.
func validateProjectQuote(ctx context.Context, db query, p Policy, q Quote) error {
	c := q.Project
	changed := core.Fail(403, "PROJECT_CHARGE_SCOPE_REQUIRED")
	if c == nil {
		if projectReference(q.BusinessRef) {
			return changed
		}
		return nil
	}
	if !c.Valid(time.Now()) || finance.ProjectPayer(ctx, *c) != nil || c.ID != q.ID || c.Policy != q.PolicyID || c.PolicyVersion != p.Version || c.RequiresCustody != p.RequiresCustody ||
		string(c.Source) != q.Domain || c.BusinessRef() != q.BusinessRef || c.ConsentRef() != q.PayerConsentRef || c.PayerWallet != q.PayerWalletID ||
		q.LegalPartyRef != q.Domain+":"+c.Sponsor.String() || q.AgreementRef != c.Payable.Reference.String() || q.AgreementVersion != c.Payable.EvidenceDigest ||
		q.QuoteVersion != c.Digest || c.Amount != q.AmountMinor || c.Payable.Currency != q.Currency || q.ExpiresAt == nil || !c.Expires.Equal(*q.ExpiresAt) ||
		q.Schedule != "ONE_TIME" || len(q.Components) == 0 {
		return changed
	}
	if c.Source == platform.DomainBusinessOperations && q.PayerType != "BUSINESS" || c.Source == platform.DomainIndividualOwner && q.PayerType != "OWNER" || c.Source == platform.DomainMarketplace && q.PayerType != "CUSTOMER" {
		return changed
	}
	component, category := "GOODS", c.Payable.Category
	if c.Payable.Kind == domainkit.ProjectTrade {
		if p.Key != "ARTISAN_TRADE" || p.ContractType != domainkit.TradeMilestone || p.Product != "SERVICE" {
			return changed
		}
		// MILESTONE has no category-specific rate in the published trade policy.
		component, category = "MILESTONE", ""
	} else if p.Key != "VENDOR_GOODS" || p.ContractType != "READY_STOCK" || p.Product != "GOODS" {
		return changed
	}

	base := q.Components[0]
	if projectDeposit(q) {
		if c.Mode != domainkit.ProjectInApp || c.Fee != 0 || c.Tax != 0 || len(q.Components) != 1 || base.Kind != "DEPOSIT" || base.Recurrence != "REFUNDABLE_DEPOSIT" ||
			base.AmountMinor != c.Amount || base.FeeMinor != 0 || base.Beneficiary != nil || base.Category != "" {
			return changed
		}
	} else {
		if base.Kind != component || base.Recurrence != "ONE_TIME" || base.Category != category || base.AmountMinor != c.Amount-c.Tax ||
			base.FeeMinor != c.Fee || c.Mode == domainkit.ProjectInApp && (base.Beneficiary == nil || *base.Beneficiary != c.ID) ||
			c.Mode == domainkit.ProjectExternal && (base.Beneficiary != nil || c.RequiresCustody) {
			return changed
		}
		if c.Tax > 0 {
			if len(q.Components) != 2 {
				return changed
			}
			t := q.Components[1]
			if t.Kind != "TAX" || t.AmountMinor != c.Tax || t.TaxBaseRef != base.Ref || t.Beneficiary != nil || t.FeeMinor != 0 {
				return changed
			}
		} else if len(q.Components) != 1 {
			return changed
		}
	}
	return finance.VerifyProjectWallet(ctx, db, *c)
}

func projectPayee(c *domainkit.ProjectCharge, a Authority) bool {
	if c == nil {
		return true
	}
	account := c.Payable.Seller
	if a.Role == "VENDOR_COMPANY" || a.Role == "SERVICE_COMPANY" {
		account = c.Payable.Workspace
	}
	return a.ID == c.ID && a.MandateRef == c.Digest && a.LegalPartyRef == "artisan:"+account.String() &&
		a.MaxMinor == c.Amount-c.Tax-c.Fee && len(a.Components) == 1
}

// Exclude per-charge approvals, phases, mode and the optional later receipt.
// A refreshed receipt may complete the evidence, never replace the seller,
// property, invoice, currency or original maximum.
func projectBinding(c domainkit.ProjectCharge) string {
	payable := c.Payable
	payable.ReceiptDigest = ""
	return core.Fingerprint(struct {
		Source                                      platform.Domain
		Sponsor, Property, Project, Grant, Contract ids.ID
		Schedule                                    string
		Payable                                     domainkit.ProjectPayable
	}{c.Source, c.Sponsor, c.Property, c.Project, c.Grant, c.Contract, c.ScheduleDigest, payable})
}

func reserveProject(ctx context.Context, tx pgx.Tx, c domainkit.ProjectCharge) error {
	if err := lock(ctx, tx, "charge:"+c.BusinessRef()); err != nil {
		return err
	}
	var used int64
	var changed bool
	digest := projectBinding(c)
	err := tx.QueryRow(ctx, `SELECT coalesce(sum(amount_minor),0)::bigint,coalesce(bool_or(binding_digest<>$2 OR (receipt_digest<>'' AND receipt_digest<>$3) OR phase='FINAL'),false)
 FROM project_charge_bindings WHERE business_ref=$1`, c.BusinessRef(), digest, c.Payable.ReceiptDigest).Scan(&used, &changed)
	if err != nil {
		return err
	}
	remaining := c.Payable.Amount - used
	// A final approval closes the payable and must cover its complete
	// unreserved balance, including earlier direct external settlements.
	if changed || c.Amount > remaining || c.Phase == "FINAL" && c.Amount != remaining {
		return core.Fail(409, "PROJECT_PAYABLE_LIMIT")
	}
	tag, err := tx.Exec(ctx, `INSERT INTO project_charge_bindings(quote_id,approval_id,business_ref,binding_digest,receipt_digest,mode,phase,amount_minor)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, c.ID, c.Approval, c.BusinessRef(), digest, c.Payable.ReceiptDigest, c.Mode, c.Phase, c.Amount)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return core.Fail(409, "PROJECT_APPROVAL_CONSUMED")
	}
	return nil
}

// Approval to collect does not satisfy release conditions. Each accepted
// receipt is independently asserted by the original evidence service.
func (s *Service) projectEvidence(ctx context.Context, id ids.ID, in Evidence) error {
	var c *domainkit.ProjectCharge
	if err := s.DB.QueryRow(ctx, `SELECT snapshot->'project' FROM locked_quotes WHERE quote_id=$1`, id).Scan(&c); err != nil {
		return err
	}
	if c == nil {
		return nil
	}
	digest, err := hex.DecodeString(in.Reference)
	if c.Phase == "DEPOSIT" || c.Mode != domainkit.ProjectInApp || in.Version != c.Digest || err != nil || len(digest) != 32 ||
		strings.ToLower(in.Reference) != in.Reference || c.Payable.ReceiptDigest != "" && c.Payable.ReceiptDigest != in.Reference ||
		core.DomainCaller(ctx, string(c.Source)) != nil || finance.ProjectPayer(ctx, *c) != nil {
		return core.Fail(403, "PROJECT_RELEASE_EVIDENCE_REQUIRED")
	}
	return nil
}
