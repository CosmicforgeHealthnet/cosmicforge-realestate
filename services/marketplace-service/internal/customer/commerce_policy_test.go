package customer

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"testing"
)

func TestMixedCheckoutPriceBasis(t *testing.T) {
	rule := func(component, bearer string, bps int) commerceRule {
		return commerceRule{Component: component, Bearer: bearer, Base: "COMPONENT_GROSS", Rate: money.Rate{BPS: bps, Rounding: "HALF_UP"}}
	}
	goods, labour := rule("GOODS", "PAYER", 100), rule("LABOUR", "PAYER", 0)
	fee := rule("GOODS", "BENEFICIARY", 200)
	p := goodsPolicy{Taxes: []commerceRule{goods, labour}, Fees: []commerceRule{fee, rule("LABOUR", "BENEFICIARY", 300)}}
	// Quote amounts already reflect the selected customer tier and any
	// reserved discount. Do not charge the undiscounted list price again.
	for _, row := range []struct {
		kind             string
		amount, tax, fee int64
	}{
		{"GOODS", 9950, 100, 199}, {"LABOUR", 5100, 0, 153},
	} {
		tax, commission, err := componentCosts(p, row.kind, row.amount)
		if err != nil || tax != row.tax || commission != row.fee {
			t.Fatal(row, tax, commission, err)
		}
	}
	wrongBase := goods
	wrongBase.Base = "ORDER_GROSS"
	for _, bad := range []goodsPolicy{
		{Taxes: []commerceRule{labour}},
		{Taxes: []commerceRule{goods, goods}},
		{Taxes: []commerceRule{wrongBase}},
		{Taxes: []commerceRule{fee}},
		{Taxes: p.Taxes, Fees: []commerceRule{fee, fee}},
		{Taxes: p.Taxes, Fees: []commerceRule{goods}},
		{Taxes: p.Taxes, Fees: []commerceRule{rule("GOODS", "BENEFICIARY", 10000)}},
	} {
		if _, _, err := componentCosts(bad, "GOODS", 9950); err == nil {
			t.Fatal("unapproved basis accepted", bad)
		}
	}
}
