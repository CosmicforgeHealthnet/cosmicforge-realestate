package domainkit

import (
	"context"
	"encoding/json"
	"net/url"
	"time"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

const SupplyPrefix = "/internal/v1/vendor-artisan/managed-supply"

type SupplyDelivery struct {
	ID         ids.ID     `json:"id"`
	Quantity   string     `json:"quantity"`
	Reference  string     `json:"reference"`
	Digest     string     `json:"digest"`
	Dispatched time.Time  `json:"dispatched_at"`
	Decision   string     `json:"decision,omitempty"`
	Decided    *time.Time `json:"decided_at,omitempty"`
	Reason     string     `json:"reason,omitempty"`
}
type SupplyStatus struct {
	Claim   []SupplyClaimEvent `json:"claim_history,omitempty"`
	Invoice *SupplyInvoice     `json:"invoice,omitempty"`
	ManagedResult
	Digest     string           `json:"source_digest"`
	Deliveries []SupplyDelivery `json:"deliveries,omitempty"`
	Quote      *JobQuote        `json:"quote,omitempty"`
	Booking    *ids.ID          `json:"booking_id,omitempty"`
	Remaining  string           `json:"remaining,omitempty"`
}
type SupplyDecision struct {
	Usage  int64  `json:"usage_minutes,omitempty"`
	ID     ids.ID `json:"id"`
	Action string `json:"action"`
	JobDecision
}
type SupplyOrder struct {
	VisitDecision   *VisitReceipt   `json:"last_visit_decision,omitempty"`
	Handover        *SupplyHandover `json:"handover,omitempty"`
	PaymentApproval *ids.ID         `json:"payment_approval_id,omitempty"`
	PaymentDigest   string          `json:"payment_digest,omitempty"`
	Payment         *SupplyPayment  `json:"payment,omitempty"`
	ID              ids.ID          `json:"id"`
	Version         int64           `json:"version"`
	Property        ids.ID          `json:"property_id"`
	Action          string          `json:"action"`
	Terms           ManagedTerms    `json:"terms"`
	Digest          string          `json:"digest"`
	State           string          `json:"state"`
	Direct          bool            `json:"direct"`
	Budget          *ids.ID         `json:"budget_id,omitempty"`
	Provider        *SupplyStatus   `json:"provider,omitempty"`
	Pending         *SupplyDecision `json:"pending,omitempty"`
	Observed        *time.Time      `json:"observed_at,omitempty"`
}
type SupplyInput struct {
	Property ids.ID       `json:"property_id"`
	Action   string       `json:"action"`
	Terms    ManagedTerms `json:"terms"`
}

func (in SupplyInput) Valid(now time.Time) bool {
	raw, e := json.Marshal(in.Terms)
	var fields map[string]any
	if e != nil || json.Unmarshal(raw, &fields) != nil || in.Property.ValidateV7() != nil || in.Action == ManagedReturn && in.Terms.Claim == "" {
		return false
	}
	_, ok := ParseManagedTerms(in.Action, fields, now)
	return ok
}
func SupplyConflict() error {
	return apperrors.Conflict("SUPPLY_CHANGED", "Refresh the order and review the current supplier terms.")
}
func (o SupplyOrder) Decide(action, digest, reason string, now time.Time) (SupplyDecision, error) {
	p := o.Provider
	if p == nil || p.Digest != o.Digest || o.Pending != nil || len(digest) != 64 || len(reason) > 500 {
		return SupplyDecision{}, SupplyConflict()
	}
	d := SupplyDecision{ID: ids.New(), Action: action, JobDecision: JobDecision{Version: p.Version, Digest: digest, Reason: reason}}
	switch action {
	case "CONFIRM_RENTAL", "RETURN_RENTAL":
		if o.Action != ManagedRental || p.Invoice == nil || p.Invoice.Rental == nil || !p.Invoice.Valid(o) || digest != p.Invoice.Digest {
			return SupplyDecision{}, SupplyConflict()
		}
		if action == "CONFIRM_RENTAL" {
			if p.State != "PAYMENT_PENDING" || !o.RentalFundingConfirmed() || !now.Before(*o.Terms.Start) {
				return SupplyDecision{}, SupplyConflict()
			}
		} else if (p.State != "OUT" && p.State != "OVERDUE" && p.State != "BREAKDOWN") || len(reason) < 5 {
			return SupplyDecision{}, SupplyConflict()
		}
	case "ACCEPT", "DISPUTE":
		if o.Terms.Claim != "" {
			if !currentSupplyClaim(o, *p) || ClaimTransition(p.State, o.Terms.Claim, action) == "" || digest != p.Claim[len(p.Claim)-1].Digest || action == "DISPUTE" && len(reason) < 5 {
				return SupplyDecision{}, SupplyConflict()
			}
			break
		}
		if p.State != "DISPATCHED" || len(p.Deliveries) == 0 || p.Deliveries[0].Digest != digest || p.Deliveries[0].Decision != "" || action == "DISPUTE" && len(reason) < 5 {
			return SupplyDecision{}, SupplyConflict()
		}
	case "ACCEPT_QUOTE":
		q := p.Quote
		if p.State != "QUOTED" || q == nil || q.Digest != digest || q.Request != p.ID || q.Total <= 0 || q.Total > o.Terms.Amount || q.Currency != o.Terms.Currency || !q.Until.After(now) || !o.Terms.Deadline.After(now) {
			return SupplyDecision{}, SupplyConflict()
		}
	case "CANCEL":
		if p.State != "RESERVED" && !(o.Action == ManagedRental && p.State == "HELD" && p.Invoice == nil) || len(p.Deliveries) != 0 || digest != o.Digest || len(reason) < 5 {
			return SupplyDecision{}, SupplyConflict()
		}
	default:
		return SupplyDecision{}, SupplyConflict()
	}
	return d, nil
}

func SupplyCatalogue(ctx context.Context, c *httpx.Client, kind string, q url.Values) (json.RawMessage, error) {
	switch kind {
	case "products", "services", "equipment", "vendors", "wholesale":
	default:
		return nil, apperrors.InvalidRequest("Choose a supply catalogue.")
	}
	if c == nil {
		return nil, apperrors.Unavailable("Supplier catalogue unavailable.")
	}
	var env struct{ Data json.RawMessage }
	e := c.Do(requestcontext.WithActor(ctx, requestcontext.Actor{}), httpx.Request{Method: "GET", Path: SupplyPrefix + "/" + kind, Query: q}, &env)
	if e != nil {
		return nil, httpx.ToAppError(e)
	}
	return env.Data, nil
}

// ReconcileSupply runs after the source has durably approved the command.
// A retry uses the same provider key and resolves ambiguous outcomes via
// signed readback. A delegated reservation can only be opened by the PM.
func ReconcileSupply(ctx context.Context, c *httpx.Client, in ManagedDispatch, o SupplyOrder) (SupplyStatus, error) {
	return reconcileSupply(ctx, c, in, o, true)
}
func reconcileSupply(ctx context.Context, c *httpx.Client, in ManagedDispatch, o SupplyOrder, submit bool) (SupplyStatus, error) {
	var env struct{ Data SupplyStatus }
	if c == nil {
		return env.Data, apperrors.Unavailable("Supply service unavailable.")
	}
	ctx = requestcontext.WithActor(ctx, requestcontext.Actor{})
	query := url.Values{}
	if in.Organisation != nil {
		query.Set("organisation_id", in.Organisation.String())
	}
	var req httpx.Request
	if o.Direct && o.Provider == nil && o.State == "AUTHORIZED" {
		req = httpx.Request{Method: "POST", Path: SupplyPrefix, Body: in, IdempotencyKey: o.ID.String()}
		if o.Terms.RFQ != nil {
			req.Path = ProcurementPrefix + "/awards"
		}
	} else if d := o.Pending; d != nil && o.Provider != nil {
		req = httpx.Request{Method: "POST", Path: SupplyPrefix + "/" + o.Provider.ID.String() + "/decision", Body: d, IdempotencyKey: d.ID.String()}
		if d.Action == "ACCEPT_QUOTE" {
			req.Path = SupplyPrefix + "/" + o.Provider.ID.String() + "/accept"
			req.Body = BuyerJobDecision{Buyer: o.Provider.ID, JobDecision: d.JobDecision}
		}
	}
	var issue error
	if submit && req.Path != "" {
		issue = c.Do(ctx, req, nil)
	}
	e := c.Do(ctx, httpx.Request{Method: "GET", Path: SupplyPrefix + "/" + o.ID.String() + "/status", Query: query}, &env)
	if e != nil {
		if issue != nil {
			return env.Data, httpx.ToAppError(issue)
		}
		return env.Data, httpx.ToAppError(e)
	}
	p := env.Data
	if p.Command != o.ID || p.Digest != o.Digest || p.ID.ValidateV7() != nil || p.Version < 1 || o.Provider != nil && (p.ID != o.Provider.ID || p.Version < o.Provider.Version) || !currentSupplyInvoice(o, p) || !currentSupplyClaim(o, p) {
		return p, SupplyConflict()
	}
	if issue != nil && o.Pending != nil && p.Version == o.Pending.Version {
		return p, httpx.ToAppError(issue)
	}
	return p, nil
}
