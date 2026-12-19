package domainkit

import (
	"context"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// SupplyAllocation projects only the reconciled net entitlement. Settlement,
// allocation and release remain independent Payment observations.
type SupplyAllocation struct {
	ID       ids.ID `json:"allocation_id"`
	Version  int    `json:"version"`
	Seller   int64  `json:"seller_minor"`
	Released int64  `json:"released_minor"`
}

type supplyAllocationLine struct {
	ID        ids.ID `json:"line_id"`
	Authority ids.ID `json:"authority_id"`
	Component string `json:"component_ref"`
	Kind      string `json:"kind"`
	Amount    int64  `json:"amount_minor"`
	Currency  string `json:"currency"`
	Released  int64  `json:"released_minor"`
}
type supplyAllocationSnapshot struct {
	ID       ids.ID                 `json:"allocation_id"`
	Intent   ids.ID                 `json:"intent_id"`
	Quote    ids.ID                 `json:"quote_id"`
	Policy   ids.ID                 `json:"policy_id"`
	Currency string                 `json:"currency"`
	Version  int                    `json:"version"`
	Lines    []supplyAllocationLine `json:"lines"`
}

func (a supplyAllocationSnapshot) match(i SupplyInvoice, p SupplyPayment) (*SupplyAllocation, error) {
	component, net := i.beneficiary()
	if i.Rental != nil && (i.Rental.Rent != i.Amount-i.Tax-i.Rental.Deposit || i.Rental.Deposit < 0) {
		return nil, SupplyConflict()
	}
	if net < 1 || a.ID.ValidateV7() != nil || a.Intent != p.Intent || a.Quote != i.Command || a.Policy != i.Policy || a.Currency != i.Currency || a.Version < 1 || len(a.Lines) > 4 {
		return nil, SupplyConflict()
	}
	remaining := map[string]int64{"BENEFICIARY": net, "TAX": i.Tax, "PLATFORM": i.Fee}
	if i.Rental != nil {
		remaining["DEPOSIT"] = i.Rental.Deposit
	}
	var released int64
	seen := map[ids.ID]bool{}
	for _, l := range a.Lines {
		if l.ID.ValidateV7() != nil || seen[l.ID] || l.Amount < 1 || remaining[l.Kind] != l.Amount || l.Currency != a.Currency || l.Released < 0 || l.Released > l.Amount || l.Authority.ValidateV7() != nil {
			return nil, SupplyConflict()
		}
		seen[l.ID] = true
		expected := component
		if l.Kind == "TAX" {
			expected = "tax"
		} else if l.Kind == "DEPOSIT" {
			expected = "deposit"
		}
		if l.Component != expected || l.Kind == "DEPOSIT" && l.Released != 0 {
			return nil, SupplyConflict()
		}
		if l.Kind == "BENEFICIARY" {
			if l.Authority != i.Order {
				return nil, SupplyConflict()
			}
			released = l.Released
		}
		remaining[l.Kind] = 0
	}
	for _, n := range remaining {
		if n != 0 {
			return nil, SupplyConflict()
		}
	}
	return &SupplyAllocation{ID: a.ID, Version: a.Version, Seller: net, Released: released}, nil
}

// ReconcileSupplyPayment runs only on explicit source reconciliation or from
// its worker. ReadSupplyPayment never creates an allocation.
func (s SupplyRecord) ReconcileSupplyPayment(ctx context.Context, c *httpx.Client, source platform.Domain, entity string) (SupplyPayment, error) {
	return s.reconcileSupplyPayment(ctx, c, source, entity, false)
}

func (s SupplyRecord) reconcileSupplyPayment(ctx context.Context, c *httpx.Client, source platform.Domain, entity string, worker bool) (SupplyPayment, error) {
	p, e := s.readSupplyPayment(ctx, c, source, entity, worker)
	if e != nil || p.Allocation != nil || p.State != "VERIFIED_SUCCESS" || !p.Funded || p.Review || p.Refunded != 0 || p.Reversed != 0 {
		return p, e
	}
	if source == platform.DomainBusinessOperations {
		ctx = requestcontext.WithOrganization(ctx, s.Principal)
	}
	i := s.Order.Provider.Invoice
	component, net := i.beneficiary()
	line := map[string]any{"authority_id": i.Order, "component_ref": component, "kind": "BENEFICIARY", "amount_minor": net, "currency": i.Currency}
	req := httpx.Request{Method: "POST", Path: "/internal/v1/allocations", IdempotencyKey: "supply-allocation-" + p.Intent.String(), Body: map[string]any{"intent_id": p.Intent, "version": 1, "lines": []any{line}}}
	// A transport timeout may hide a committed allocation. Only the exact
	// signed receipt proves the result, including after a concurrent retry.
	submitted := c.Do(ctx, req, nil)
	next, e := s.readSupplyPayment(ctx, c, source, entity, worker)
	if e != nil {
		return SupplyPayment{}, e
	}
	if next.Allocation == nil {
		if submitted != nil {
			return SupplyPayment{}, httpx.ToAppError(submitted)
		}
		return SupplyPayment{}, SupplyConflict()
	}
	return next, nil
}
