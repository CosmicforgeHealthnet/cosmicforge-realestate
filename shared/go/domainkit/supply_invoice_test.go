package domainkit

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestSupplyReceiptQuantity(t *testing.T) {
	first := SupplyDelivery{ID: ids.New(), Digest: strings.Repeat("a", 64), Decision: "ACCEPT", Quantity: "0.1"}
	last := SupplyDelivery{ID: ids.New(), Digest: strings.Repeat("b", 64), Decision: "ACCEPT", Quantity: "0.2"}
	i := SupplyInvoice{Delivery: last.Digest}
	terms := ManagedTerms{Unit: "KG", Quantity: "0.300000"}
	if !i.received(terms, []SupplyDelivery{last, first}) {
		t.Fatal("exact split quantity rejected")
	}
	for _, invalid := range []SupplyDelivery{
		{ID: last.ID, Digest: first.Digest, Decision: "ACCEPT", Quantity: "0.1"},
		{ID: first.ID, Digest: first.Digest, Decision: "REJECT", Quantity: "0.1"},
		{ID: first.ID, Digest: first.Digest, Decision: "ACCEPT", Quantity: "0.09"},
		{ID: first.ID, Digest: first.Digest, Decision: "ACCEPT", Quantity: "0.100001"},
	} {
		if i.received(terms, []SupplyDelivery{last, invalid}) {
			t.Fatal("accepted invalid delivery")
		}
	}
}
