package domainkit

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"

// ProjectProgress contains only existing schedule references and status.
// It cannot identify a supplier, customer, payment or individual bid.
type ProjectProgress struct {
	Contract ids.ID                `json:"contract_id"`
	Digest   string                `json:"digest"`
	Revision int64                 `json:"boq_version"`
	Lines    []ProjectLineProgress `json:"lines"`
}

type ProjectLineProgress struct {
	Line     ids.ID `json:"line_id"`
	State    string `json:"state"`
	Orders   int64  `json:"orders"`
	Received int64  `json:"received"`
	Matched  int64  `json:"matched"`
}

// Check the exact line sequence. Progress is advisory and never replaces
// signed handover, source approval or a fresh credential check.
func (v ProjectProgress) Check(p ProjectSchedule) (string, bool) {
	if v.Contract != p.Grant.Contract || v.Digest != p.Digest || v.Revision != p.Version || len(v.Lines) != len(p.Lines) || len(v.Lines) == 0 {
		return "", false
	}
	state := "DOCUMENTED"
	for i, x := range v.Lines {
		l := p.Lines[i]
		if x.Line != l.ID || x.Orders < 0 || x.Received < 0 || x.Matched < 0 || x.Received > x.Orders || x.Matched > x.Received ||
			!l.InvoiceRequired && x.Matched != 0 || l.Kind != "MATERIAL" && x.Orders != 0 {
			return "", false
		}
		switch x.State {
		case "UNREQUESTED", "AWAITING_AWARD":
			if x.Orders != 0 {
				return "", false
			}
		case "EQUIPMENT_ACTIVE":
			if l.Kind != "EQUIPMENT" {
				return "", false
			}
		case "TRADE_ACTIVE":
			if l.Kind != "TRADE" {
				return "", false
			}
		case "AWAITING_DELIVERY", "PARTIAL_RECEIPT", "USAGE_PENDING", "INVOICE_PENDING":
			if l.Kind != "MATERIAL" || x.Orders == 0 || x.State == "INVOICE_PENDING" && (!l.InvoiceRequired || x.Matched == x.Orders) {
				return "", false
			}
		case "DOCUMENTED":
			if l.Kind == "MATERIAL" && (x.Orders == 0 || x.Received != x.Orders || l.InvoiceRequired && x.Matched != x.Orders) {
				return "", false
			}
			continue
		case "DISCREPANCY":
			state = "REVIEW"
		default:
			return "", false
		}
		if state != "REVIEW" {
			state = "IN_PROGRESS"
		}
	}
	return state, true
}
