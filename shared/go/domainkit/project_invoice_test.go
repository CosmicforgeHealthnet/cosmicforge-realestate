package domainkit

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestProjectInvoiceEvidence(t *testing.T) {
	line := ProjectLine{Kind: "MATERIAL", Unit: "KG", Quantity: "0.3"}
	raw, e := json.Marshal(line)
	if e != nil || strings.Contains(string(raw), "invoice_required") {
		t.Fatal("older schedules must retain their exact digest input")
	}
	line.InvoiceRequired = true
	invoice := func(qty string, amount int64) ProjectInvoiceMatch {
		return ProjectInvoiceMatch{Order: ids.New(), Invoice: ids.New(), Amount: amount, Quantity: qty, Digest: strings.Repeat("a", 64), Receipt: strings.Repeat("b", 64)}
	}
	a, b := invoice("0.1", 200), invoice("0.2", 400)
	pair := func(x, y ProjectInvoiceMatch) ProjectLineOutcome {
		return ProjectLineOutcome{Amount: 600, Orders: 2, Invoices: []ProjectInvoiceMatch{x, y}}
	}
	seen := map[ids.ID]bool{}
	if !pair(a, b).matched(line, seen) || pair(a, b).matched(line, seen) {
		t.Fatal("split evidence must balance once across the schedule")
	}
	for reason, alter := range map[string]func(*ProjectInvoiceMatch){
		"repeat order":          func(v *ProjectInvoiceMatch) { v.Order = a.Order },
		"repeat invoice":        func(v *ProjectInvoiceMatch) { v.Invoice = a.Invoice },
		"quantity":              func(v *ProjectInvoiceMatch) { v.Quantity = "0.200001" },
		"amount":                func(v *ProjectInvoiceMatch) { v.Amount++ },
		"negative":              func(v *ProjectInvoiceMatch) { v.Amount = -1 },
		"malformed receipt":     func(v *ProjectInvoiceMatch) { v.Receipt = strings.Repeat("z", 64) },
		"absent invoice digest": func(v *ProjectInvoiceMatch) { v.Digest = "" },
	} {
		c := b
		alter(&c)
		if pair(a, c).matched(line, map[ids.ID]bool{}) {
			t.Error(reason)
		}
	}
	missing := ProjectLineOutcome{Amount: 600, Orders: 2}
	if missing.matched(line, map[ids.ID]bool{}) {
		t.Fatal("missing invoice records")
	}
	line.InvoiceRequired = false
	if !missing.matched(line, map[ids.ID]bool{}) || pair(a, b).matched(line, map[ids.ID]bool{}) {
		t.Fatal("unapproved invoice scope")
	}
}
