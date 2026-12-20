package domainkit

import (
	"encoding/json"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

const (
	ProjectMaterial = "MATERIAL"
	ProjectTrade    = "TRADE"
	ProjectInApp    = "IN_APP"
	ProjectExternal = "EXTERNAL"
)

// ProjectPayableRequest lets an authenticated original source present the
// approved scope for readback from Provider. Receipt is present after the
// source has accepted the independently reviewed handover.
type ProjectPayableRequest struct {
	Sponsor  ids.ID          `json:"sponsor_id"`
	Schedule ProjectSchedule `json:"schedule"`
	Receipt  *ProjectReceipt `json:"receipt,omitempty"`
}

// ProjectPayable is Provider's immutable order or booking evidence. It does
// not grant the source permission to debit its payer.
type ProjectPayable struct {
	Kind           string  `json:"kind"`
	Line           ids.ID  `json:"line_id"`
	Request        ids.ID  `json:"request_id"`
	Reference      ids.ID  `json:"reference_id"`
	Invoice        *ids.ID `json:"invoice_id,omitempty"`
	Workspace      ids.ID  `json:"payee_workspace_id"`
	Seller         ids.ID  `json:"payee_account_id"`
	Category       string  `json:"category_key"`
	Amount         int64   `json:"amount_minor"`
	Currency       string  `json:"currency"`
	EvidenceDigest string  `json:"evidence_digest"`
	ReceiptDigest  string  `json:"receipt_digest,omitempty"`
}

func (p ProjectPayable) Valid() bool {
	for _, id := range []ids.ID{p.Line, p.Request, p.Reference, p.Workspace, p.Seller} {
		if id.ValidateV7() != nil {
			return false
		}
	}
	return (p.Kind == ProjectMaterial && p.Invoice != nil && p.Invoice.ValidateV7() == nil && ValidCategoryKey("GOODS", p.Category) ||
		p.Kind == ProjectTrade && p.Invoice == nil && ValidCategoryKey("LABOUR", p.Category)) &&
		p.Amount > 0 && p.Amount <= 9000000000000000 && p.Currency == "NGN" && canonicalProjectDigest(p.EvidenceDigest) &&
		(p.ReceiptDigest == "" || canonicalProjectDigest(p.ReceiptDigest))
}

// ProjectCharge binds a separate approval to one amount on one payable.
// Reference caps include tax. Fees are deducted from the non-tax amount.
type ProjectCharge struct {
	ID              ids.ID          `json:"charge_id"`
	Source          platform.Domain `json:"source_domain"`
	Project         ids.ID          `json:"project_id"`
	Property        ids.ID          `json:"property_id"`
	Grant           ids.ID          `json:"grant_id"`
	Contract        ids.ID          `json:"contract_id"`
	Sponsor         ids.ID          `json:"sponsor_id"`
	Actor           ids.ID          `json:"approved_payer_account_id"`
	Approval        ids.ID          `json:"approval_id"`
	PayerWallet     ids.ID          `json:"payer_wallet_id"`
	Policy          ids.ID          `json:"policy_id"`
	PolicyVersion   string          `json:"policy_version"`
	Payable         ProjectPayable  `json:"payable"`
	ScheduleDigest  string          `json:"schedule_digest"`
	HandoverDigest  string          `json:"handover_digest,omitempty"`
	Phase           string          `json:"phase"`
	Mode            string          `json:"mode"`
	Amount          int64           `json:"amount_minor"`
	Tax             int64           `json:"tax_minor"`
	Fee             int64           `json:"fee_minor"`
	RequiresCustody bool            `json:"requires_custody"`
	Expires         time.Time       `json:"expires_at"`
	Digest          string          `json:"digest"`
}

func (c ProjectCharge) ComputeDigest() string {
	c.Digest = ""
	c.Expires = c.Expires.UTC().Truncate(time.Microsecond)
	data, _ := json.Marshal(c)
	return security.SHA256Hex(append([]byte("project-charge:v1\n"), data...))
}

// ApprovalDigest is available before the approval engine assigns its ID.
// ComputeDigest additionally binds the actual approved request for charging.
func (c ProjectCharge) ApprovalDigest() string {
	c.Approval = ids.Nil
	return c.ComputeDigest()
}

func (c ProjectCharge) Valid(now time.Time) bool {
	for _, id := range []ids.ID{c.ID, c.Project, c.Property, c.Grant, c.Contract, c.Sponsor, c.Actor, c.Approval, c.PayerWallet, c.Policy} {
		if id.ValidateV7() != nil {
			return false
		}
	}
	if c.Source != platform.DomainBusinessOperations && (c.Source != platform.DomainIndividualOwner || c.Sponsor != c.Actor) {
		return false
	}
	switch c.Phase {
	case "DEPOSIT", "INSTALLMENT":
	case "FINAL":
		if !canonicalProjectDigest(c.HandoverDigest) || c.Payable.ReceiptDigest == "" {
			return false
		}
	case "MILESTONE":
		if c.Payable.ReceiptDigest == "" {
			return false
		}
	default:
		return false
	}
	return c.Payable.Valid() && (c.Mode == ProjectInApp || c.Mode == ProjectExternal) &&
		c.Amount > 0 && c.Amount <= c.Payable.Amount && c.Tax >= 0 && c.Tax < c.Amount && c.Fee >= 0 && c.Fee < c.Amount-c.Tax &&
		len(c.PolicyVersion) > 0 && len(c.PolicyVersion) <= 100 && (c.Mode != ProjectExternal || c.Fee == 0) &&
		canonicalProjectDigest(c.ScheduleDigest) && (c.HandoverDigest == "" || canonicalProjectDigest(c.HandoverDigest)) &&
		c.Expires.After(now) && c.Digest == c.ComputeDigest()
}

func (c ProjectCharge) BusinessRef() string {
	prefix := "project-material:"
	if c.Payable.Kind == ProjectTrade {
		prefix = "project-trade:"
	}
	return prefix + c.Payable.Reference.String()
}

func (c ProjectCharge) ConsentRef() string { return "approved:" + c.Approval.String() }

func canonicalProjectDigest(digest string) bool {
	if len(digest) != 64 {
		return false
	}
	for _, char := range digest {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}
