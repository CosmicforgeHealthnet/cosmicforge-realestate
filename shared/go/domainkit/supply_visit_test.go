package domainkit

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestManagedVisitBinding(t *testing.T) {
	id, request, booking := ids.New(), ids.New(), ids.New()
	digest := strings.Repeat("a", 64)
	fixture := func() SupplyRecord {
		return SupplyRecord{Order: SupplyOrder{
			ID: id, Action: ManagedService, Digest: digest, State: "ACCEPTED", Version: 4,
			Provider: &SupplyStatus{ManagedResult: ManagedResult{ID: request, Command: id, State: "ACCEPTED"}, Booking: &booking, Digest: digest},
		}}
	}
	receipt := VisitReceipt{ID: booking, Version: 2, State: "SCHEDULED"}
	r := fixture()
	raw, e := json.Marshal(r.Order)
	if e != nil || strings.Contains(string(raw), "last_visit_decision") {
		t.Fatal("unobserved decisions must not change existing supply orders")
	}
	if e = r.BindVisit(receipt); e != nil || r.Order.Version != 5 || *r.Order.VisitDecision != receipt {
		t.Fatal("missing source receipt", e)
	}
	if r.BindVisit(receipt) == nil || r.Order.Version != 5 {
		t.Fatal("duplicate observation advanced the order")
	}
	for name, change := range map[string]func(*SupplyOrder){
		"goods":           func(o *SupplyOrder) { o.Action = ManagedPurchase },
		"stale command":   func(o *SupplyOrder) { o.Provider.Command = ids.New() },
		"wrong terms":     func(o *SupplyOrder) { o.Provider.Digest = strings.Repeat("b", 64) },
		"missing booking": func(o *SupplyOrder) { o.Provider.Booking = nil },
		"foreign booking": func(o *SupplyOrder) { v := ids.New(); o.Provider.Booking = &v },
		"quote only":      func(o *SupplyOrder) { o.State = "QUOTED" },
		"unconfirmed":     func(o *SupplyOrder) { o.Provider.State = "QUOTED" },
		"pending":         func(o *SupplyOrder) { o.Pending = &SupplyDecision{} },
	} {
		r := fixture()
		change(&r.Order)
		if r.BindVisit(receipt) == nil || r.Order.VisitDecision != nil || r.Order.Version != 4 {
			t.Fatal("unrelated decision was attached", name)
		}
	}
	for _, p := range []SupplyVisitPhoto{{Phase: "BEFORE", Index: -1, Digest: digest}, {Phase: "AFTER", Index: 8, Digest: digest}, {Phase: "CHANGE", Digest: digest}, {Phase: "AFTER"}} {
		if p.Valid() {
			t.Fatal("invalid inspection selection", p)
		}
	}
}

func TestVisitDirections(t *testing.T) {
	const code = "c31739e5eb537001"
	if !ValidSiteEntry(false, "", "", "") || !ValidSiteEntry(true, code, "South arch opposite bay 2", "DUTY_MANAGER") {
		t.Fatal("legacy or masked entry rejected")
	}
	if ValidSiteEntry(false, code, "South arch", "FRONT_DESK") || ValidSiteEntry(true, code, "South arch", "") || ValidSiteEntry(true, code, "", "FRONT_DESK") {
		t.Fatal("entry directions escaped authorization")
	}
	for _, text := range []string{"Go to https://untrusted.test", "Contact name@example.test", "Call 1234567", "Copy " + code, "Use pin 9344", "Two\nlines"} {
		if ValidSiteEntry(true, code, text, "SITE_OFFICE") {
			t.Fatal("unexpected instruction accepted")
		}
	}
}
