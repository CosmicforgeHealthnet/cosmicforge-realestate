package domainkit

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestProjectEquipmentAuthority(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	grant := ProjectGrant{ID: ids.New(), Source: platform.DomainIndividualOwner, Property: ids.New(), Project: ids.New(), Approval: ids.New(), Contract: ids.New(), Contractor: ids.New(), Inspector: ids.New(), Version: 1, Scope: "Site safety and drainage", Currency: "NGN", Budget: 4100, State: "APPROVED", Expires: now.Add(8 * time.Hour)}
	grant.Digest = grant.ComputeDigest()
	eq := ProjectEquipment{Listing: ids.New(), Revision: 7, Start: now.Add(2 * time.Hour), Deadline: now.Add(time.Hour), Tax: 100, Deposit: 2500}
	line := ProjectLine{ID: ids.New(), Type: ids.New(), Kind: "EQUIPMENT", Specification: "Pump", Quantity: "2", Unit: "HOUR", Ceiling: 4100, Equipment: &eq}
	p := ProjectSchedule{Grant: grant, Lines: []ProjectLine{line}, Version: 1}
	p.Digest = p.ComputeDigest()
	ref := ProjectHireRef{Grant: grant.ID, Contract: grant.Contract, Line: line.ID, Digest: p.Digest}
	m := ManagedTerms{SourceVersion: 1, Listing: eq.Listing, Revision: eq.Revision, Start: &eq.Start, Duration: 2, Deadline: eq.Deadline, Currency: grant.Currency, Amount: 4100, RentalTax: 100, RentalDeposit: 2500, ProjectHire: &ref}
	matches := func(m ManagedTerms) bool { _, ok := p.MatchHire(grant.Source, grant.Property, m, now); return ok }
	in := SupplyInput{Action: ManagedRental, Property: grant.Property, Terms: m}
	if !matches(m) || !in.Valid(now) {
		t.Fatal("valid signed hire rejected")
	}
	if _, ok := p.MatchHire(platform.DomainBusinessOperations, grant.Property, m, now); ok {
		t.Fatal("foreign source accepted")
	}
	if _, ok := p.MatchHire(grant.Source, ids.New(), m, now); ok {
		t.Fatal("foreign property accepted")
	}
	for name, change := range map[string]func(*ManagedTerms){
		"amount":    func(v *ManagedTerms) { v.Amount++ },
		"tax":       func(v *ManagedTerms) { v.RentalTax++ },
		"deposit":   func(v *ManagedTerms) { v.RentalDeposit++ },
		"equipment": func(v *ManagedTerms) { v.Listing = ids.New() },
		"duration":  func(v *ManagedTerms) { v.Duration++ },
		"version":   func(v *ManagedTerms) { v.Revision++ },
		"deadline":  func(v *ManagedTerms) { v.Deadline = now },
		"pickup":    func(v *ManagedTerms) { v.Start = &now },
		"digest":    func(v *ManagedTerms) { v.ProjectHire.Digest = strings.Repeat("a", 64) },
		"contract":  func(v *ManagedTerms) { v.ProjectHire.Contract = ids.New() },
		"line":      func(v *ManagedTerms) { v.ProjectHire.Line = ids.New() },
		"grant":     func(v *ManagedTerms) { v.ProjectHire.Grant = ids.New() },
	} {
		clone, reference := m, ref
		clone.ProjectHire = &reference
		change(&clone)
		if matches(clone) {
			t.Errorf("accepted altered %s", name)
		}
	}
	for name, change := range map[string]func(*ProjectLine){
		"missing":  func(l *ProjectLine) { l.Equipment = nil },
		"material": func(l *ProjectLine) { l.Kind = "MATERIAL" },
		"quantity": func(l *ProjectLine) { l.Quantity = "9999" },
		"unit":     func(l *ProjectLine) { l.Unit = "PIECE" },
		"expiry":   func(l *ProjectLine) { l.Unit = "DAY" },
		"budget":   func(l *ProjectLine) { l.Ceiling++ },
		"invoice":  func(l *ProjectLine) { l.InvoiceRequired = true },
	} {
		candidate := p
		candidate.Lines = []ProjectLine{line}
		change(&candidate.Lines[0])
		candidate.Digest = candidate.ComputeDigest()
		if candidate.Valid(now) {
			t.Errorf("accepted invalid %s", name)
		}
	}
	x := ProjectOutcome{Grant: grant.ID, Contract: grant.Contract, Schedule: p.Digest, Currency: grant.Currency, Total: 1600, Lines: []ProjectLineOutcome{{Request: ids.New(), Line: line.ID, Amount: 1600, Evidence: strings.Repeat("a", 64), Hire: &ProjectHireReceipt{Agreement: strings.Repeat("b", 64), Invoice: strings.Repeat("c", 64), Usage: 120, Refund: eq.Deposit}}}}
	x.Digest = x.ComputeDigest()
	if !x.Valid(p, now) {
		t.Fatal("expected documented return")
	}
	x.Lines[0].Hire.Refund--
	x.Digest = x.ComputeDigest()
	if x.Valid(p, now) {
		t.Fatal("short refund counted as completed")
	}
	raw, _ := json.Marshal(p)
	var live ProjectSchedule
	if json.Unmarshal(raw, &live) != nil || !live.Valid(eq.Start) {
		t.Fatal("readback changed at pickup")
	}
}
