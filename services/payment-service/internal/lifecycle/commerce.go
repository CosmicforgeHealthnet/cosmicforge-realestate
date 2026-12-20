package lifecycle

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// An account with two roles must present authority for the correct work.
func commerceEntitlement(family, component, kind string, a Authority) bool {
	if !finance.CommerceCategory(family) {
		return true
	}
	switch component {
	case "TAX", "PROCESSING":
		return a.Role == "PLATFORM" && kind == component
	case "DEPOSIT":
		return kind == "DEPOSIT" && a.Role == "PLATFORM"
	}
	if kind != "BENEFICIARY" || a.Domain != "artisan" || a.MandateRef == "" {
		return false
	}
	vendor := a.Role == "VENDOR" || a.Role == "VENDOR_COMPANY"
	artisan := a.Role == "ARTISAN" || a.Role == "SERVICE_COMPANY"
	switch component {
	case "GOODS", "RENTAL", "MANUFACTURING":
		return vendor
	case "MILESTONE":
		if family == "VENDOR_MANUFACTURING" {
			return vendor
		}
		return artisan
	case "MATERIALS":
		if family == "MIXED_GOODS_SERVICES" {
			return vendor
		}
		return artisan
	case "DELIVERY":
		return a.Role == "SERVICE_COMPANY"
	case "LABOUR", "MANPOWER", "CALL_OUT":
		return artisan
	}
	return false
}

func componentFee(p Policy, c Component) (int64, error) {
	if c.Category != "" && (!domainkit.CategoryRateScope(p.Key, p.ContractType, p.Product, c.Kind) || !domainkit.ValidCategoryKey(c.Kind, c.Category)) {
		return 0, fail("CATEGORY_COMPONENT_MISMATCH")
	}
	for _, fee := range p.ComponentFees {
		if fee.Component == c.Kind {
			rate, e := domainkit.CategoryRateFor(c.Kind, c.Category, fee.Rate, fee.Categories)
			if e != nil {
				return 0, e
			}
			return rate.Apply(c.AmountMinor)
		}
	}
	return 0, nil
}

// Each payer tax is calculated on one named line, never on a deposit,
// another tax or a checkout-wide total. A zero rate still requires policy.
func validateTaxes(p Policy, components []Component) error {
	taxes := map[string]int64{}
	for _, c := range components {
		if c.Kind == "TAX" {
			if c.TaxBaseRef == "" || c.Recurrence != "TAX" || taxes[c.TaxBaseRef] != 0 || c.AmountMinor <= 0 {
				return fail("TAX_COMPONENT_MISMATCH")
			}
			taxes[c.TaxBaseRef] = c.AmountMinor
		} else if c.TaxBaseRef != "" || c.Recurrence == "TAX" || c.Kind == "PROCESSING" || c.Recurrence == "PROVIDER_PROCESSING" {
			return fail("TAX_COMPONENT_MISMATCH")
		}
	}
	for _, c := range components {
		if c.Kind == "DEPOSIT" || c.Kind == "TAX" {
			continue
		}
		configured := false
		for _, rule := range p.ComponentTaxes {
			if rule.Component != c.Kind {
				continue
			}
			configured = true
			rate, e := domainkit.CategoryRateFor(c.Kind, c.Category, rule.Rate, rule.Categories)
			if e != nil {
				return fail("TAX_COMPONENT_MISMATCH")
			}
			amount, err := rate.Apply(c.AmountMinor)
			if err != nil || taxes[c.Ref] != amount {
				return fail("TAX_COMPONENT_MISMATCH")
			}
			delete(taxes, c.Ref)
		}
		if !configured {
			return fail("COMPONENT_TAX_POLICY_REQUIRED")
		}
	}
	if len(taxes) != 0 {
		return fail("TAX_COMPONENT_MISMATCH")
	}
	return nil
}

// Bind each goods or work component to the verified authority before collection.
// The cap applies across all components using that authority.
func validateRecipients(ctx context.Context, db query, p Policy, q Quote) error {
	used := map[ids.ID]int64{}
	for _, c := range q.Components {
		if c.Kind == "TAX" || c.Kind == "DEPOSIT" {
			if c.Beneficiary != nil {
				return fail("COMMERCE_ENTITLEMENT_MISMATCH")
			}
			continue
		}
		if c.Beneficiary == nil || c.Beneficiary.ValidateV7() != nil {
			return fail("COMPONENT_BENEFICIARY_REQUIRED")
		}
		var a Authority
		err := db.QueryRow(ctx, `SELECT a.snapshot FROM beneficiary_authorities a
 JOIN wallets w ON w.wallet_id=a.wallet_id JOIN financial_identities i ON i.identity_id=w.identity_id
 JOIN wallets payer ON payer.wallet_id=$2 AND payer.legal_entity=w.legal_entity AND payer.currency=w.currency
 WHERE a.authority_id=$1 AND a.source_service=$3 AND NOT a.revoked AND a.expires_at>=$4
 AND i.state='ACTIVE' AND NOT EXISTS(SELECT FROM wallet_controls c WHERE c.wallet_id=w.wallet_id AND c.state<>'ACTIVE')
 AND EXISTS(SELECT FROM verification_refs v WHERE v.identity_id=i.identity_id AND v.state='VERIFIED' AND v.expires_at>=$4)
 FOR SHARE OF a,w,i`, *c.Beneficiary, q.PayerWalletID, string(platform.ArtisanService), q.ExpiresAt).Scan(&a)
		net := c.AmountMinor - c.FeeMinor
		if err != nil || net <= 0 || !projectPayee(q.Project, a) || a.BusinessRef != q.BusinessRef || a.Currency != q.Currency || !has(a.Components, c.Kind) || !commerceEntitlement(p.Key, c.Kind, "BENEFICIARY", a) || net > a.MaxMinor-used[a.ID] {
			return fail("COMMERCE_ENTITLEMENT_MISMATCH")
		}
		used[a.ID] += net
	}
	return nil
}
