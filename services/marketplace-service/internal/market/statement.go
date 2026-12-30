package market

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// PaymentStatement is every payment through the platform, as Payment knows
// it, and apart from that what the customer only noted.
type PaymentStatement struct {
	Wallets []WalletStatement `json:"wallets"`
	// Noted are sums the customer wrote down in a group. The platform did
	// not see that money.
	Noted []NotedPayments `json:"noted_elsewhere"`
	AsOf  time.Time       `json:"as_of"`
}

// WalletStatement is one currency. The totals are of the whole wallet, the
// items one page of it.
type WalletStatement struct {
	Wallet   ids.ID          `json:"wallet_id"`
	Currency string          `json:"currency"`
	Totals   StatementTotals `json:"totals"`
	Items    []StatementItem `json:"items"`
	Next     *ids.ID         `json:"next_before"`
}

// StatementTotals never adds a pending sum to a finished one.
type StatementTotals struct {
	Paid          int64 `json:"paid_minor"`
	Pending       int64 `json:"pending_minor"`
	Refunded      int64 `json:"refunded_minor"`
	RefundPending int64 `json:"refund_pending_minor"`
	Reversed      int64 `json:"reversed_minor"`
	Disputed      int64 `json:"disputed_minor"`
	Net           int64 `json:"net_minor"`
}

// StatementItem is one payment, refund, chargeback or dispute.
type StatementItem struct {
	ID        ids.ID          `json:"entry_id"`
	Kind      string          `json:"kind" schema:"enum=PAYMENT|REFUND|CHARGEBACK|DISPUTE"`
	State     string          `json:"state" schema:"enum=PAID|PENDING|CHECKING|FAILED|CANCELLED|REFUNDED|REVERSED|OPEN|DECIDED|CLOSED"`
	Amount    int64           `json:"amount_minor"`
	Currency  string          `json:"currency"`
	Category  string          `json:"category"`
	Reference string          `json:"source_ref"`
	Intent    *ids.ID         `json:"intent_id"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
	About     *StatementAbout `json:"about"`
}

// StatementAbout is what of the customer's own was paid; null when it is not
// a stay or an order.
type StatementAbout struct {
	Kind string `json:"kind" schema:"enum=STAY|ORDER"`
	ID   ids.ID `json:"id"`
}

// NotedPayments are sums of one currency.
type NotedPayments struct {
	Currency string `json:"currency" db:"currency"`
	Amount   int64  `json:"amount_minor" db:"amount_minor"`
	Count    int64  `json:"count" db:"count"`
}

// money asks Payment as the signed-in customer.
func (s *Service) money(ctx context.Context, path string, query url.Values, out any) error {
	if err := s.Payments.Do(ctx, httpx.Request{Method: http.MethodGet, Path: path, Query: query}, out); err != nil {
		return httpx.ToAppError(err)
	}
	return nil
}

func (s *Service) statement(ctx context.Context, c *Call) (PaymentStatement, error) {
	out := PaymentStatement{Wallets: []WalletStatement{}, AsOf: s.RT.Now()}
	if s.Payments == nil {
		return out, apperrors.Unavailable("Payments are not configured.")
	}
	query := url.Values{}
	for _, name := range []string{"before", "limit"} {
		if v := c.Q(name); v != "" {
			query.Set(name, v)
		}
	}
	only := c.Q("wallet_id")
	if only == "" && query.Has("before") {
		return out, apperrors.InvalidRequest("Name the wallet whose next page you want.")
	}
	var mine struct {
		Data []struct {
			ID ids.ID `json:"wallet_id"`
		} `json:"data"`
	}
	if err := s.money(ctx, "/internal/v1/wallets/me", nil, &mine); err != nil {
		return out, err
	}
	for _, w := range mine.Data {
		if only != "" && w.ID.String() != only {
			continue
		}
		var page struct {
			Data WalletStatement `json:"data"`
		}
		if err := s.money(ctx, "/internal/v1/wallets/"+w.ID.String()+"/statement", query, &page); err != nil {
			return out, err
		}
		if page.Data.Items == nil {
			page.Data.Items = []StatementItem{}
		}
		if err := s.statementAbout(ctx, c.Account, page.Data.Items); err != nil {
			return out, err
		}
		out.Wallets = append(out.Wallets, page.Data)
	}
	if only != "" && len(out.Wallets) == 0 {
		return out, apperrors.NotFound("WALLET_NOT_FOUND", "This is not a wallet of yours.")
	}
	rows, err := s.RT.Pool.Query(ctx, `SELECT e.currency,sum(p.amount_minor)::bigint AS amount_minor,count(*) AS count FROM market_expense_payments p JOIN market_expenses e ON e.id=p.expense_id JOIN market_circle_members m ON m.id=p.member_id WHERE m.account_id=$1 GROUP BY e.currency ORDER BY e.currency`, c.Account)
	if err != nil {
		return out, err
	}
	out.Noted, err = pgx.CollectRows(rows, pgx.RowToStructByName[NotedPayments])
	return out, err
}

func (s *Service) statementAbout(ctx context.Context, account ids.ID, items []StatementItem) error {
	var intents []ids.ID
	for _, x := range items {
		if x.Intent != nil {
			intents = append(intents, *x.Intent)
		}
	}
	rows, err := s.RT.Pool.Query(ctx, `SELECT intent_id,'STAY',id FROM checkouts WHERE account_id=$1 AND intent_id=ANY($2)
 UNION ALL SELECT p.intent_ref,'ORDER',k.id FROM commerce_collections p JOIN commerce_checkouts k ON k.id=p.checkout_id WHERE k.account_id=$1 AND p.intent_ref=ANY($2)`, account, intents)
	if err != nil {
		return err
	}
	found := map[ids.ID]StatementAbout{}
	var intent ids.ID
	var about StatementAbout
	if _, err = pgx.ForEachRow(rows, []any{&intent, &about.Kind, &about.ID}, func() error { found[intent] = about; return nil }); err != nil {
		return err
	}
	for i := range items {
		if items[i].Intent != nil {
			if a, ok := found[*items[i].Intent]; ok {
				items[i].About = &a
			}
		}
	}
	return nil
}

func (s *Service) statementRoutes() []Route {
	return []Route{get("/payments/statement", "Payments", "What I paid through the platform, what is pending or being checked, what came back and what is disputed, each apart. Sums I only noted stand separately", s.statement,
		q("wallet_id", "One of my wallets; needed with before"), q("before", "next_before of that wallet"), q("limit", "Entries per wallet, 1 to 100; default 50"))}
}
