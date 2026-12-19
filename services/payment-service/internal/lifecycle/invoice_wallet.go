package lifecycle

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type ProviderPayout struct {
	ID       ids.ID `json:"payout_id"`
	Line     ids.ID `json:"line_id"`
	Amount   int64  `json:"amount_minor"`
	Currency string `json:"currency"`
	State    string `json:"state"`
}

type ProviderEarningsLine struct {
	ID            ids.ID `json:"line_id"`
	Allocation    ids.ID `json:"allocation_id"`
	State         string `json:"state"`
	Amount        int64  `json:"amount_minor"`
	Released      int64  `json:"released_minor"`
	Reserved      int64  `json:"reserved_minor"`
	Paid          int64  `json:"paid_minor"`
	Refunded      int64  `json:"refunded_minor"`
	Withheld      int64  `json:"withheld_minor"`
	DisputedMinor int64  `json:"disputed_minor"`
}

type ProviderWallet struct {
	Authority ids.ID                 `json:"authority_id"`
	ID        ids.ID                 `json:"wallet_id"`
	Account   ids.ID                 `json:"account_id"`
	Role      string                 `json:"role"`
	Currency  string                 `json:"currency"`
	State     string                 `json:"state"`
	Lines     []ProviderEarningsLine `json:"lines"`
	Payouts   []ProviderPayout       `json:"payouts"`
}

// Read only this order's allocations. The same personal wallet can be used
// in another workspace, whose balances must stay private.
func (s *Service) ProviderWallet(ctx context.Context, authority ids.ID) (ProviderWallet, error) {
	var out ProviderWallet
	ctx, w, account, e := s.ProviderScope(ctx, authority)
	if e != nil {
		return out, e
	}
	out = ProviderWallet{Authority: authority, ID: w.WalletID, Account: account, Role: w.Role, Currency: w.Currency, State: w.State, Lines: []ProviderEarningsLine{}, Payouts: []ProviderPayout{}}
	rows, e := s.DB.Query(ctx, `SELECT l.line_id,l.allocation_id,l.state,l.amount_minor,l.released_minor,l.reserved_minor,l.paid_minor,`+providerAmounts+`,
 p.payout_id,coalesce(p.amount_minor,0),CASE WHEN EXISTS(SELECT FROM financial_reversals r WHERE r.payout_id=p.payout_id)
 THEN 'REVERSED' ELSE coalesce(p.state,'') END
 FROM allocation_lines l `+providerAmountsJoin+` LEFT JOIN payout_attempts p ON p.line_id=l.line_id AND p.wallet_id=l.wallet_id
 WHERE l.authority_id=$1 AND l.wallet_id=$2 ORDER BY l.line_id,p.payout_id`, authority, w.WalletID)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		var line ProviderEarningsLine
		var id *ids.ID
		var amount int64
		var state string
		if e = rows.Scan(&line.ID, &line.Allocation, &line.State, &line.Amount, &line.Released, &line.Reserved, &line.Paid, &line.Refunded, &line.Withheld, &line.DisputedMinor, &id, &amount, &state); e != nil {
			return ProviderWallet{}, e
		}
		if len(out.Lines) == 0 || out.Lines[len(out.Lines)-1].ID != line.ID {
			out.Lines = append(out.Lines, line)
		}
		if id != nil {
			out.Payouts = append(out.Payouts, ProviderPayout{*id, line.ID, amount, w.Currency, state})
		}
	}
	return out, rows.Err()
}

func (s *Service) ProviderWithdraw(ctx context.Context, authority ids.ID, in Withdrawal) (ProviderPayout, error) {
	ctx, w, _, e := s.ProviderScope(ctx, authority)
	if e != nil {
		return ProviderPayout{}, e
	}
	var linked bool
	e = s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT FROM allocation_lines WHERE authority_id=$1 AND wallet_id=$2 AND line_id=$3)`, authority, w.WalletID, in.LineID).Scan(&linked)
	if e != nil {
		return ProviderPayout{}, e
	}
	if !linked || w.WalletID != in.WalletID {
		return ProviderPayout{}, core.Fail(403, "PROVIDER_LINE_REQUIRED")
	}
	p, e := s.Withdraw(ctx, in, "provider-"+in.ApprovalID.String())
	if e != nil {
		return ProviderPayout{}, e
	}
	p, e = s.Payout(ctx, p.ID)
	if e != nil {
		return ProviderPayout{}, e
	}
	return ProviderPayout{p.ID, p.LineID, p.AmountMinor, p.Currency, p.State}, nil
}
