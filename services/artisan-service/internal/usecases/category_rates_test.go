package usecases

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"testing"
	"time"
)

func TestCategoryFeePreview(t *testing.T) {
	now := time.Now().UTC()
	const category = "vendor/garden-outdoor-property-exterior/gardening-tools"
	fee := materialRate{Component: "GOODS", Base: "COMPONENT_GROSS", Bearer: "BENEFICIARY", Rate: money.Rate{BPS: 100, Rounding: "UP"}, Categories: []domainkit.CategoryRate{{Key: category, Rate: money.Rate{BPS: 500, CapMinor: 300, Rounding: "DOWN"}}}}
	tax := materialRate{Component: "GOODS", Base: "COMPONENT_GROSS", Bearer: "PAYER", Rate: money.Rate{BPS: 100, Rounding: "UP"}, Categories: []domainkit.CategoryRate{{Key: category, Rate: money.Rate{BPS: 0, Rounding: "HALF_UP"}}}}
	p := displayPolicy{Approval: "approved", Refund: "returns", Cancellation: "refund-guidance"}
	p.ID, p.Version, p.Key, p.Currency, p.Jurisdiction, p.Product, p.Contract, p.Active, p.From = ids.New(), "fixture", "VENDOR_GOODS", "NGN", "NG", "GOODS", "READY_STOCK", true, now.Add(-time.Hour)
	p.Schedules, p.Fees, p.Taxes = []string{"ONE_TIME"}, []materialRate{fee}, []materialRate{tax}
	b := feeBasis{Currency: p.Currency, Product: p.Product, Contract: p.Contract, Key: p.Key, Expires: now.Add(time.Hour), Amounts: [3]int64{10050}}
	if _, _, e := b.display(ids.New(), p, now); e == nil {
		t.Fatal("unreviewed merchandise received a differentiated quote")
	}
	b.Category = category
	got, _, e := b.display(ids.New(), p, now)
	if e != nil || got["category_key"] != category || got["fee_minor"] != int64(300) || got["tax_minor"] != int64(0) || got["payer_total_minor"] != int64(10050) {
		t.Fatal(got, e)
	}
	b.Category = "vendor/electrical-energy-lighting-security/solar-renewable-energy"
	got, _, e = b.display(ids.New(), p, now)
	if e != nil || got["fee_minor"] != int64(101) || got["tax_minor"] != int64(101) {
		t.Fatal("fallback", got, e)
	}
}
