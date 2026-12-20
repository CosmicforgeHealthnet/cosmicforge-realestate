package projectpayments

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// ReleaseProof is supplied only by the owning source after its independent
// Provider readback. The ID and expiry must be stable across retries.
type ReleaseProof struct {
	ID               ids.ID
	ReceiptDigest    string
	Condition        string
	ExpiresAt        time.Time
	HumanApprovalRef string
}

func remedyLine(c domainkit.ProjectCharge, r Receipt) (AllocationLine, error) {
	var result AllocationLine
	a := r.Allocation
	if r.Intent.ValidateV7() != nil || a == nil || a.ID.ValidateV7() != nil || a.Intent != r.Intent || a.Quote != c.ID || a.Policy != c.Policy || a.Version < 1 {
		return result, Changed()
	}
	kind, component, amount := "BENEFICIARY", "payee", c.Amount-c.Fee-c.Tax
	if c.Phase == "DEPOSIT" {
		kind, component, amount = "DEPOSIT", "deposit", c.Amount
	}
	for _, line := range a.Lines {
		if line.Kind != kind {
			continue
		}
		if !result.ID.IsZero() || line.ID.ValidateV7() != nil || line.Component != component || line.Authority.ValidateV7() != nil ||
			c.Phase != "DEPOSIT" && line.Authority != c.ID || line.Amount != amount || line.Released < 0 || line.Released > line.Amount {
			return AllocationLine{}, Changed()
		}
		result = line
	}
	if result.ID.IsZero() {
		return result, Changed()
	}
	return result, nil
}

func releasable(c domainkit.ProjectCharge, r Receipt) (AllocationLine, error) {
	if r.Collection != "VERIFIED_SUCCESS" || r.Settlement != "SETTLED" || !r.Funded || r.Review || r.Pending != 0 || r.Refunded != 0 || r.Reversed != 0 {
		return AllocationLine{}, Changed()
	}
	return remedyLine(c, r)
}

// Release requests only the original net beneficiary line. The charge's fee,
// tax and refundable deposit remain separate. Only Payment can post the journal.
func Release(ctx context.Context, pay *httpx.Client, c domainkit.ProjectCharge, proof ReleaseProof, now time.Time) (Receipt, error) {
	digest, err := hex.DecodeString(proof.ReceiptDigest)
	if err != nil || len(digest) != 32 || strings.ToLower(proof.ReceiptDigest) != proof.ReceiptDigest ||
		proof.ID.ValidateV7() != nil || strings.TrimSpace(proof.Condition) == "" || !proof.ExpiresAt.After(now) ||
		c.Mode != domainkit.ProjectInApp || c.Phase == "DEPOSIT" || !c.Valid(time.Time{}) ||
		c.Payable.ReceiptDigest != "" && c.Payable.ReceiptDigest != proof.ReceiptDigest {
		return Receipt{}, Changed()
	}
	r, err := ReadReceipt(ctx, pay, c)
	if err != nil {
		return Receipt{}, err
	}
	line, err := releasable(c, r)
	if err != nil {
		return Receipt{}, err
	}
	if line.Released == line.Amount {
		return r, nil
	}
	if line.Released != 0 {
		return Receipt{}, Changed()
	}
	ctx, err = paymentContext(ctx, c)
	if err != nil {
		return Receipt{}, err
	}
	evidence := map[string]any{"evidence_id": proof.ID, "line_id": line.ID, "condition": proof.Condition,
		"evidence_ref": proof.ReceiptDigest, "evidence_version": c.Digest, "policy_version": c.PolicyVersion,
		"expires_at": proof.ExpiresAt.UTC(), "human_approval_ref": proof.HumanApprovalRef}
	recorded, err := post[struct {
		Recorded bool `json:"recorded"`
	}](ctx, pay, "/internal/v1/release-evidence", "project-evidence-"+proof.ID.String(), evidence)
	if err != nil {
		return Receipt{}, err
	}
	if !recorded.Recorded {
		return Receipt{}, Changed()
	}
	response, submitted := post[struct {
		Journal ids.ID `json:"journal_id"`
	}](ctx, pay, "/internal/v1/allocation-releases", "project-release-"+c.ID.String(),
		map[string]any{"line_id": line.ID, "amount_minor": line.Amount, "policy_version": c.PolicyVersion, "evidence_ids": []ids.ID{proof.ID}})
	// An unrelated release observed at the same time cannot turn an explicit
	// denial or stale evidence rejection into an authorized command.
	var remote *httpx.RemoteError
	if errors.As(submitted, &remote) && remote.Status >= 400 && remote.Status < 500 {
		return Receipt{}, submitted
	}
	// A lost response is resolved by the authoritative allocation. Never infer
	// release from a success envelope, invoice ID or the evidence receipt alone.
	if submitted == nil && response.Journal.ValidateV7() != nil {
		return Receipt{}, Changed()
	}
	observed, err := ReadReceipt(ctx, pay, c)
	if err != nil {
		return Receipt{}, err
	}
	final, err := releasable(c, observed)
	if err != nil || observed.Intent != r.Intent || observed.Allocation.ID != r.Allocation.ID || final.ID != line.ID || final.Released != line.Amount {
		if submitted != nil {
			return Receipt{}, submitted
		}
		return Receipt{}, Changed()
	}
	return observed, nil
}

// RefundStatus reports the Payment decision without exposing provider,
// account, evidence, approval or original instrument identifiers.
type RefundStatus struct {
	Refund   ids.ID  `json:"refund_id"`
	Case     ids.ID  `json:"case_id"`
	Amount   int64   `json:"amount_minor"`
	Currency string  `json:"currency"`
	State    string  `json:"state"`
	Receipt  Receipt `json:"receipt"`
}

// Refund is read-only. Requests, submission, resolution and cancellation
// remain with Payment and the existing authorized Admin workflow.
func Refund(ctx context.Context, pay *httpx.Client, c domainkit.ProjectCharge, refundID ids.ID) (RefundStatus, error) {
	var empty RefundStatus
	if refundID.ValidateV7() != nil || c.Mode != domainkit.ProjectInApp || !c.Valid(time.Time{}) {
		return empty, Changed()
	}
	r, err := ReadReceipt(ctx, pay, c)
	if err != nil {
		return empty, err
	}
	line, err := remedyLine(c, r)
	if err != nil {
		return empty, err
	}
	ctx, err = paymentContext(ctx, c)
	if err != nil {
		return empty, err
	}
	var refund struct {
		Data struct {
			ID       ids.ID `json:"refund_id"`
			Case     ids.ID `json:"case_id"`
			Intent   ids.ID `json:"intent_id"`
			Line     ids.ID `json:"line_id"`
			Wallet   ids.ID `json:"payer_wallet_id"`
			Strategy string `json:"destination_strategy"`
			Amount   int64  `json:"amount_minor"`
			Currency string `json:"currency"`
			State    string `json:"state"`
		} `json:"data"`
	}
	if err = pay.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/refunds/" + refundID.String()}, &refund); err != nil {
		return empty, httpx.ToAppError(err)
	}
	f := refund.Data
	if f.ID != refundID || f.Case.ValidateV7() != nil || f.Intent != r.Intent || f.Line != line.ID || f.Wallet != c.PayerWallet ||
		f.Strategy != "ORIGINAL_INSTRUMENT" || f.Amount <= 0 || f.Amount > line.Amount || f.Currency != c.Payable.Currency {
		return empty, Changed()
	}
	switch f.State {
	case "RESERVED", "SUBMITTED", "PROCESSING", "UNKNOWN_OUTCOME", "REVIEW_REQUIRED", "CONFIRMED_REFUNDED", "CONFIRMED_FAILED", "CANCELLED", "REVERSED":
	default:
		return empty, Changed()
	}
	var decision struct {
		Data struct {
			ID       ids.ID           `json:"case_id"`
			Quote    ids.ID           `json:"quote_id"`
			Policy   ids.ID           `json:"policy_id"`
			Line     ids.ID           `json:"line_id"`
			Intent   ids.ID           `json:"intent_id"`
			Business string           `json:"business_ref"`
			Source   platform.Service `json:"source_service"`
			Amount   int64            `json:"contested_minor"`
			Currency string           `json:"currency"`
			State    string           `json:"state"`
		} `json:"data"`
	}
	if err = pay.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/financial-cases/" + f.Case.String()}, &decision); err != nil {
		return empty, httpx.ToAppError(err)
	}
	d := decision.Data
	source, ok := platform.ServiceForDomain(c.Source)
	if !ok || d.ID != f.Case || d.Quote != c.ID || d.Line != f.Line || d.Policy != c.Policy || d.Intent != f.Intent || d.Source != source ||
		d.Business != c.BusinessRef() || d.Amount < f.Amount || d.Amount > line.Amount || d.Currency != f.Currency || d.State != "CLOSED" {
		return empty, Changed()
	}
	if f.State == "CONFIRMED_REFUNDED" && r.Refunded < f.Amount {
		return empty, Changed()
	}
	return RefundStatus{Refund: f.ID, Case: f.Case, Amount: f.Amount, Currency: f.Currency, State: f.State, Receipt: r}, nil
}
