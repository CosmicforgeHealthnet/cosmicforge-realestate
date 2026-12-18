package domainkit

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestSupplyClaimHistory(t *testing.T) {
	now := time.Now().UTC()
	o := SupplyOrder{ID: ids.New(), Action: ManagedReturn, Terms: ManagedTerms{Claim: "WARRANTY", Delivery: strings.Repeat("a", 64)}, Digest: strings.Repeat("b", 64)}
	p := SupplyStatus{ManagedResult: ManagedResult{Command: o.ID, ID: ids.New()}, Digest: o.Digest}
	previous := o.Terms.Delivery
	for idx, action := range []string{"OPEN", "DECLINE"} {
		state := ClaimTransition(p.State, o.Terms.Claim, action)
		v := SupplyClaimEvent{Request: p.ID, Version: int64(idx + 1), Kind: o.Terms.Claim, Action: action, State: state, At: now, Reason: "Missing evidence", Previous: previous}
		v.Digest = v.ComputeDigest()
		previous = v.Digest
		p.Claim = append(p.Claim, v)
		p.Version, p.State = v.Version, v.State
		if !currentSupplyClaim(o, p) {
			t.Fatal("valid signed history was rejected")
		}
		prior := p
		o.Provider = &prior
	}
	if _, e := o.Decide("DISPUTE", p.Claim[0].Digest, "Contested decision", now); e == nil {
		t.Fatal("stale claim decision accepted")
	}
	if _, e := o.Decide("DISPUTE", p.Claim[1].Digest, "Contested decision", now); e != nil {
		t.Fatal(e)
	}
	if _, e := o.Decide("ACCEPT", p.Claim[1].Digest, "", now); e != nil {
		t.Fatal(e)
	}
	p.Claim = append([]SupplyClaimEvent(nil), p.Claim...)
	p.Claim[1].Reason = "Changed"
	if currentSupplyClaim(o, p) {
		t.Fatal("accepted altered reason")
	}
	p.Claim[1].Digest = p.Claim[1].ComputeDigest()
	if currentSupplyClaim(o, p) {
		t.Fatal("accepted rewritten evidence chain")
	}
	if ClaimTransition("CLAIM_OPEN", "RETURN", "ACCEPT") != "" || ClaimTransition("CLAIM_AUTHORIZED", "RETURN", "REPAIRED") != "" || ClaimTransition("CLAIM_CLOSED", "WARRANTY", "DISPUTE") != "" {
		t.Fatal("invalid transition")
	}
}
