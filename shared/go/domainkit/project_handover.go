package domainkit

import (
	"context"
	"encoding/json"
	"math/big"
	"strings"
	"time"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// ProjectWorkmanship preserves the exact contractual terms at handover.
// Derived lifecycle state and subsequent private claims cannot change the
// approved handover digest.
type ProjectWorkmanship struct {
	ID      ids.ID    `json:"warranty_id"`
	Booking ids.ID    `json:"booking_id"`
	Terms   string    `json:"terms"`
	Start   time.Time `json:"starts_at"`
	End     time.Time `json:"ends_at"`
}

func (p ProjectWorkmanship) valid(booking ids.ID) bool {
	duration := p.End.Sub(p.Start)
	return p.ID.ValidateV7() == nil && p.Booking == booking && !p.Start.IsZero() && duration >= 24*time.Hour && duration <= 36500*24*time.Hour && duration%(24*time.Hour) == 0 && strings.TrimSpace(p.Terms) != ""
}

// Line evidence references immutable site entries or a completed, accepted
// trade report. The amount is the agreed supply price, never a payment claim.
type ProjectLineOutcome struct {
	Workmanship *ProjectWorkmanship   `json:"workmanship,omitempty"`
	Hire        *ProjectHireReceipt   `json:"hire,omitempty"`
	Line        ids.ID                `json:"line_id"`
	Request     ids.ID                `json:"request_id"`
	Amount      int64                 `json:"amount_minor"`
	Evidence    string                `json:"evidence_digest"`
	Booking     *ids.ID               `json:"booking_id,omitempty"`
	Orders      int                   `json:"received_orders,omitempty"`
	Consumed    string                `json:"consumed,omitempty"`
	Waste       string                `json:"waste,omitempty"`
	Loss        string                `json:"loss,omitempty"`
	Returned    string                `json:"returned,omitempty"`
	Invoices    []ProjectInvoiceMatch `json:"invoice_matches,omitempty"`
}
type ProjectOutcome struct {
	Grant        ids.ID               `json:"grant_id"`
	Contract     ids.ID               `json:"contract_id"`
	Schedule     string               `json:"schedule_digest"`
	DesignDigest string               `json:"design_digest,omitempty"`
	Lines        []ProjectLineOutcome `json:"lines"`
	Total        int64                `json:"supply_total_minor"`
	Currency     string               `json:"currency"`
	Digest       string               `json:"digest"`
}

func (p ProjectOutcome) ComputeDigest() string {
	p.Digest = ""
	raw, _ := json.Marshal(p)
	return security.SHA256Hex(raw)
}
func (x ProjectLineOutcome) balances(line ProjectLine) bool {
	if !ValidStockQuantity(x.Consumed, line.Unit) {
		return false
	}
	target, ok := new(big.Rat).SetString(line.Quantity)
	if !ok {
		return false
	}
	for _, q := range []string{x.Consumed, x.Waste, x.Loss, x.Returned} {
		if q == "0" {
			continue
		}
		if !ValidStockQuantity(q, line.Unit) {
			return false
		}
		n, ok := new(big.Rat).SetString(q)
		if !ok {
			return false
		}
		target.Sub(target, n)
	}
	return target.Sign() == 0
}
func (p ProjectOutcome) Valid(s ProjectSchedule, now time.Time) bool {
	if !s.Valid(now) || p.Contract != s.Grant.Contract || p.Grant != s.Grant.ID || p.Schedule != s.Digest || p.DesignDigest != s.Grant.DesignDigest || p.Currency != s.Grant.Currency || len(p.Lines) != len(s.Lines) || p.Digest != p.ComputeDigest() {
		return false
	}
	seen := map[ids.ID]bool{}
	matchedIDs := map[ids.ID]bool{}
	var sum int64
	for i, x := range p.Lines {
		line := s.Lines[i]
		if line.ID != x.Line || x.Request.ValidateV7() != nil || seen[x.Request] || x.Amount <= 0 || x.Amount > line.Ceiling || !projectDigest(x.Evidence) || !x.matched(line, matchedIDs) {
			return false
		}
		if x.Workmanship != nil && (line.Kind != "TRADE" || x.Booking == nil || !x.Workmanship.valid(*x.Booking) || seen[x.Workmanship.ID] || x.Request == x.Workmanship.ID) {
			return false
		}
		if x.Workmanship != nil {
			seen[x.Workmanship.ID] = true
		}
		if line.Kind == "EQUIPMENT" {
			if !x.hireMatches(line) {
				return false
			}
		} else if x.Hire != nil {
			return false
		} else if line.Kind == "TRADE" {
			if x.Booking == nil || x.Booking.ValidateV7() != nil || x.Orders != 0 || x.Consumed != "" || x.Waste != "" || x.Loss != "" || x.Returned != "" {
				return false
			}
		} else if x.Booking != nil || x.Orders <= 0 || !x.balances(line) {
			return false
		}
		seen[x.Request] = true
		sum += x.Amount
	}
	return sum == p.Total && sum <= s.Grant.Budget
}

type ProjectHandover struct {
	ID         ids.ID         `json:"id"`
	Version    int64          `json:"version"`
	State      string         `json:"state"`
	Contractor ids.ID         `json:"contractor_account_id"`
	Summary    string         `json:"summary"`
	Inspector  *ids.ID        `json:"inspector_account_id,omitempty"`
	Finding    string         `json:"finding,omitempty"`
	Outcome    ProjectOutcome `json:"outcome"`
	Digest     string         `json:"digest"`
}

func (h ProjectHandover) ComputeDigest() string {
	h.Digest = ""
	raw, _ := json.Marshal(h)
	return security.SHA256Hex(raw)
}
func (h ProjectHandover) Approved(s ProjectSchedule, now time.Time) bool {
	return h.ID.ValidateV7() == nil && h.Version > 0 && h.State == "APPROVED" && h.Contractor == s.Grant.Contractor && h.Inspector != nil && *h.Inspector == s.Grant.Inspector &&
		len(strings.TrimSpace(h.Summary)) >= 3 && len(h.Summary) <= 1500 && len(strings.TrimSpace(h.Finding)) >= 3 && len(h.Finding) <= 1500 && h.Outcome.Valid(s, now) && h.Digest == h.ComputeDigest()
}

type ProjectReceipt struct {
	Handover   ProjectHandover `json:"handover"`
	Acceptance *ids.ID         `json:"acceptance_id,omitempty"`
	AcceptedAt *time.Time      `json:"accepted_at,omitempty"`
}

func ReadProjectHandover(ctx context.Context, c *httpx.Client, s *ProjectSchedule, now func() time.Time) (ProjectReceipt, error) {
	var env struct{ Data ProjectHandover }
	if c == nil {
		return ProjectReceipt{}, apperrors.Unavailable("Professional inspection unavailable.")
	}
	if s == nil || !s.Valid(now()) {
		return ProjectReceipt{}, SupplyConflict()
	}
	path := "/internal/v1/professionals/project-contracts/" + s.Grant.Contract.String() + "/handover"
	if e := c.Do(requestcontext.WithActor(ctx, requestcontext.Actor{}), httpx.Request{Method: "GET", Path: path}, &env); e != nil {
		return ProjectReceipt{}, httpx.ToAppError(e)
	}
	if !env.Data.Approved(*s, now()) {
		return ProjectReceipt{}, SupplyConflict()
	}
	return ProjectReceipt{Handover: env.Data}, nil
}
