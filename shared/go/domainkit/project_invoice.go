package domainkit

import (
	"encoding/hex"
	"math/big"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type ProjectMatchInput struct {
	Order   ids.ID `json:"order_id"`
	Invoice ids.ID `json:"invoice_id"`
	Digest  string `json:"digest"`
	Version int64  `json:"version"`
}

// ProjectInvoiceMatch exposes order and receipt evidence, never a seller's
// private invoice number, payment credentials or workspace records.
type ProjectInvoiceMatch struct {
	Order    ids.ID `json:"order_id"`
	Invoice  ids.ID `json:"invoice_id"`
	Amount   int64  `json:"amount_minor"`
	Quantity string `json:"quantity"`
	Digest   string `json:"digest"`
	Receipt  string `json:"receipt_digest"`
}

func projectDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil
}
func (x ProjectLineOutcome) matched(line ProjectLine, seen map[ids.ID]bool) bool {
	if !line.InvoiceRequired {
		return len(x.Invoices) == 0
	}
	if line.Kind != "MATERIAL" || len(x.Invoices) != x.Orders || x.Orders < 1 || x.Orders > 20 {
		return false
	}
	qty, ok := new(big.Rat).SetString(line.Quantity)
	if !ok {
		return false
	}
	amount := x.Amount
	for _, m := range x.Invoices {
		if m.Order.ValidateV7() != nil || m.Invoice.ValidateV7() != nil || m.Order == m.Invoice || seen[m.Order] || seen[m.Invoice] || m.Amount < 1 || m.Amount > amount || !ValidStockQuantity(m.Quantity, line.Unit) || !projectDigest(m.Digest) || !projectDigest(m.Receipt) {
			return false
		}
		n, ok := new(big.Rat).SetString(m.Quantity)
		if !ok {
			return false
		}
		qty.Sub(qty, n)
		amount -= m.Amount
		seen[m.Order], seen[m.Invoice] = true, true
	}
	return qty.Sign() == 0 && amount == 0
}
