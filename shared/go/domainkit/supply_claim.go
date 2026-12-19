package domainkit

import (
	"context"
	"encoding/json"
	"reflect"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// SupplyOrigin is filled only by the authorizing source. No inbound buyer
// command accepts these internal supplier and authority references.
type SupplyOrigin struct {
	ProtectedAllocation *ids.ID `json:"protected_allocation_id,omitempty"`
	Order               ids.ID  `json:"order_id"`
	Assignment          ids.ID  `json:"assignment_id"`
	Digest              string  `json:"source_digest"`
}

// SupplyReturnDigest binds a full return to the exact approved invoice,
// delivery, protected allocation and source claim. Payment recomputes it
// independently using the original locked quote.
func SupplyReturnDigest(claim, command, allocation, order, variant ids.ID, amount int64, invoice, delivery string) string {
	raw, _ := json.Marshal([]any{"property-supply-return-v1", claim, command, allocation, order, variant, amount, invoice, delivery})
	return security.SHA256Hex(raw)
}

type SupplyClaimEvent struct {
	Request   ids.ID    `json:"request_id"`
	Version   int64     `json:"version"`
	Kind      string    `json:"kind"`
	Action    string    `json:"action"`
	State     string    `json:"state"`
	Reason    string    `json:"reason,omitempty"`
	Reference string    `json:"reference,omitempty"`
	Previous  string    `json:"previous_digest"`
	At        time.Time `json:"at"`
	Digest    string    `json:"digest"`
}

func (e SupplyClaimEvent) ComputeDigest() string {
	e.Digest = ""
	raw, _ := json.Marshal(e)
	return security.SHA256Hex(raw)
}

func (s *SupplyRecord) bindClaim(ctx context.Context, tx pgx.Tx) error {
	o := s.Order
	t := o.Terms
	if t.Original == nil || *t.Original == o.ID {
		return SupplyConflict()
	}
	original, e := LoadSupply(ctx, tx, s.Principal, *t.Original, true)
	if e != nil {
		return e
	}
	parent := original.Order
	p := parent.Provider
	if parent.Property != o.Property || parent.Action != ManagedPurchase || parent.State != "ACCEPTED" ||
		!reflect.DeepEqual(parent.Terms.UnitID, t.UnitID) || parent.Terms.Listing != t.Listing ||
		p == nil || p.ID.ValidateV7() != nil || p.State != "ACCEPTED" || p.Command != parent.ID || p.Digest != parent.Digest ||
		p.Version != t.Revision || len(p.Deliveries) == 0 || p.Deliveries[0].Digest != t.Delivery || p.Deliveries[0].Decision != "ACCEPT" ||
		(!o.Direct && (parent.Direct || original.Grant.Assignment != s.Grant.Assignment || original.Grant.Manager != s.Grant.Manager)) {
		return SupplyConflict()
	}
	var exists bool
	if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM property_supply_orders WHERE principal_id=$1 AND id<>$2
 AND approval_id IS NOT NULL AND grant_data->'terms'->>'original_command_id'=$3 AND grant_data->'terms' ? 'claim_kind')`,
		s.Principal, o.ID, t.Original.String()).Scan(&exists); e != nil {
		return e
	}
	if exists {
		return SupplyConflict()
	}
	s.Grant.Origin = &SupplyOrigin{Order: p.ID, Assignment: original.Grant.Assignment, Digest: original.Grant.Digest}
	// Only the source can identify the protected allocation. Seller action
	// alone never authorizes or confirms a refund.
	if t.Claim == "RETURN" && parent.Payment != nil {
		pay := parent.Payment
		if p.Invoice == nil || !p.Invoice.Valid(parent) || parent.PaymentApproval == nil || parent.PaymentDigest != p.Invoice.Digest ||
			pay.State != "VERIFIED_SUCCESS" || !pay.Funded || pay.Review || pay.Refunded != 0 || pay.Reversed != 0 ||
			pay.Amount != p.Invoice.Amount || pay.Currency != p.Invoice.Currency || pay.Allocation == nil || pay.Allocation.ID.ValidateV7() != nil || pay.Allocation.Released != 0 {
			return SupplyConflict()
		}
		s.Grant.Origin.ProtectedAllocation = &pay.Allocation.ID
	}
	return nil
}

// Validate every link, including the immutable prefix already observed.
func currentSupplyClaim(o SupplyOrder, p SupplyStatus) bool {
	if o.Terms.Claim == "" {
		return len(p.Claim) == 0
	}
	if o.Action != ManagedReturn || int64(len(p.Claim)) != p.Version || p.Version < 1 || p.Version > 4 {
		return false
	}
	prev, state := o.Terms.Delivery, ""
	for idx, v := range p.Claim {
		if v.Request != p.ID || v.Version != int64(idx+1) || v.Previous != prev || v.Kind != o.Terms.Claim || v.At.IsZero() || v.Digest != v.ComputeDigest() {
			return false
		}
		if o.Provider != nil && idx < len(o.Provider.Claim) && v.Digest != o.Provider.Claim[idx].Digest {
			return false
		}
		next := ClaimTransition(state, v.Kind, v.Action)
		if next == "" || next != v.State {
			return false
		}
		prev, state = v.Digest, next
	}
	return state == p.State
}

func ClaimTransition(state, kind, action string) string {
	switch state {
	case "":
		if action == "OPEN" && (kind == "RETURN" || kind == "WARRANTY") {
			return "CLAIM_OPEN"
		}
	case "CLAIM_OPEN":
		if action == "AUTHORIZE" {
			return "CLAIM_AUTHORIZED"
		}
		if action == "DECLINE" {
			return "CLAIM_DECLINED"
		}
	case "CLAIM_AUTHORIZED":
		if kind == "RETURN" && action == "RECEIVED" || kind == "WARRANTY" && (action == "REPAIRED" || action == "REPLACED") {
			return "CLAIM_OFFERED"
		}
	case "CLAIM_OFFERED", "CLAIM_DECLINED":
		if action == "ACCEPT" {
			return "CLAIM_CLOSED"
		}
		if action == "DISPUTE" {
			return "CLAIM_DISPUTED"
		}
	}
	return ""
}
