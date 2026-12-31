package commands

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestSupplyProposalRequiresCurrentSupplierReceipt(t *testing.T) {
	id := ids.New()
	for _, tc := range []struct{ action, state, delivery, want string }{
		{domainkit.ManagedRental, "HELD", "", "RELEASE"},
		{domainkit.ManagedRental, "CANCELLED", "", ""},
		{domainkit.ManagedRental, "ACTIVE", "", ""},
		{domainkit.ManagedPurchase, "ACCEPTED", strings.Repeat("a", 64), "CLAIM"},
		{domainkit.ManagedPurchase, "ACCEPTED", "", ""},
		{domainkit.ManagedPurchase, "HELD", "", "RELEASE"},
		{domainkit.ManagedPurchase, "EXPIRED", "", ""},
		{domainkit.ManagedService, "HELD", "", ""},
		{domainkit.ManagedReturn, "ACCEPTED", strings.Repeat("a", 64), ""},
	} {
		v := supplyReceipt{Source: Command{ID: id, Action: tc.action, State: "COMMITTED"}, SourceVersion: 2, State: "ACCEPTED", Provider: &domainkit.ManagedResult{State: tc.state, Version: 3, Command: id, Delivery: tc.delivery}}
		if v.proposal() != tc.want {
			t.Errorf("%s %s got %s", tc.action, tc.state, v.proposal())
		}
		v.State = "PENDING"
		if v.proposal() != "" {
			t.Error("dispatch not confirmed")
		}
		v.State = "ACCEPTED"
		v.Provider.Command = ids.New()
		if v.proposal() != "" {
			t.Error("receipt for another command")
		}
	}
}
