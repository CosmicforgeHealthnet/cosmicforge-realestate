package domainkit

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestProjectVariationBounds(t *testing.T) {
	line := ProjectLine{ID: ids.New(), Type: ids.New(), Kind: "MATERIAL", Unit: "BAG", Specification: "Grade 42.5", Quantity: "1000", Ceiling: 100000, InvoiceRequired: true}
	old := ProjectSchedule{Grant: ProjectGrant{Digest: strings.Repeat("a", 64)}, Version: 3, Lines: []ProjectLine{line}}
	old.Digest = old.ComputeDigest()
	data, err := json.Marshal(old)
	if err != nil || strings.Contains(string(data), "variation") {
		t.Fatal("prior digest format changed")
	}
	v := &ProjectVariation{Previous: old.Digest, Reason: "Manufacturer discontinued this specification"}
	updated := old
	updated.Variation = v
	updated.Version++
	updated.Lines = []ProjectLine{line}
	if updated.Replaces(&old) || updated.Replaces(nil) {
		t.Fatal("empty or unbound variation")
	}
	updated.Lines[0].Specification = "Grade 52.5"
	if !updated.Replaces(&old) {
		t.Fatal("valid replacement denied")
	}
	for name, change := range map[string]func(*ProjectSchedule){
		"grant":    func(p *ProjectSchedule) { p.Grant.Digest = strings.Repeat("c", 64) },
		"revision": func(p *ProjectSchedule) { p.Version = old.Version },
		"baseline": func(p *ProjectSchedule) {
			p.Variation = &ProjectVariation{Previous: strings.Repeat("b", 64), Reason: v.Reason}
		},
		"order":    func(p *ProjectSchedule) { p.Lines[0].ID = ids.New() },
		"quantity": func(p *ProjectSchedule) { p.Lines[0].Quantity = "1001" },
		"price":    func(p *ProjectSchedule) { p.Lines[0].Ceiling++ },
		"unit":     func(p *ProjectSchedule) { p.Lines[0].Unit = "KG" },
		"kind":     func(p *ProjectSchedule) { p.Lines[0].Kind = "TRADE" },
		"invoice":  func(p *ProjectSchedule) { p.Lines[0].InvoiceRequired = false },
		"omitted":  func(p *ProjectSchedule) { p.Lines = nil },
	} {
		candidate := updated
		candidate.Lines = append([]ProjectLine(nil), updated.Lines...)
		change(&candidate)
		if candidate.Replaces(&old) {
			t.Errorf("accepted changed %s", name)
		}
	}
}
