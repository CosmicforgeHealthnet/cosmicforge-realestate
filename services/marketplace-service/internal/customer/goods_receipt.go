package customer

import (
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) goodsReceipt(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	var q commercePaymentQuote
	var intent ids.ID
	var terms checkoutTerms
	var accepted time.Time
	actor := domainkit.ActorID(ctx)
	err = s.rt.Pool.QueryRow(ctx, `SELECT p.locked_quote,p.intent_ref,a.snapshot,a.accepted_at FROM commerce_checkouts c JOIN commerce_collections p ON p.checkout_id=c.id
 JOIN commerce_acceptances a ON a.id=p.quote_ref AND a.checkout_id=c.id AND a.buyer_id=c.account_id
 WHERE c.id=$1 AND c.account_id=$2 AND c.state='PAID'`, id, actor).Scan(&q, &intent, &terms, &accepted)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("RECEIPT_NOT_FOUND", "No paid checkout found.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	unavailable := apperrors.Unavailable("Payment could not verify this receipt. Please refresh.")
	if s.deps.Payment == nil {
		domainkit.Fail(w, r, unavailable)
		return
	}
	var out struct {
		Quote      commercePaymentQuote `json:"quote"`
		Intent     ids.ID               `json:"intent_id"`
		State      string               `json:"collection_state"`
		Settlement string               `json:"settlement_state"`
		Funded     bool                 `json:"funding_confirmed"`
		Refunded   int64                `json:"refunded_minor"`
		Pending    int64                `json:"refund_pending_minor"`
		Reversed   int64                `json:"reversed_minor"`
		Payer      struct {
			Account ids.ID `json:"source_account_id"`
			Domain  string `json:"source_domain"`
			Wallet  ids.ID `json:"wallet_id"`
		} `json:"payer_context"`
	}
	err = s.payment(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/locked-quotes/" + q.ID.String() + "/receipt"}, &out)
	if err != nil || out.Payer.Account != actor || out.Payer.Domain != "marketplace" || out.Payer.Wallet != q.Wallet || out.Intent != intent || !reflect.DeepEqual(q, out.Quote) || terms.Digest != q.Digest || terms.Amount != q.Amount || out.State != "VERIFIED_SUCCESS" || out.Refunded < 0 || out.Pending < 0 || out.Reversed < 0 || out.Refunded > q.Amount || out.Pending > q.Amount-out.Refunded || out.Reversed > q.Amount {
		domainkit.Fail(w, r, unavailable)
		return
	}
	// No wallet, authority or third-party allocation details in the buyer view.
	w.Header().Set("Cache-Control", "private, no-store")
	result := map[string]any{"checkout_id": id, "intent_id": intent, "terms_accepted_at": accepted, "collection_state": out.State, "settlement_state": out.Settlement, "funding_confirmed": out.Funded, "refunded_minor": out.Refunded, "refund_pending_minor": out.Pending, "reversed_minor": out.Reversed, "amount_minor": q.Amount, "currency": q.Currency, "lines": terms.Lines}
	if terms.Labour != nil {
		result["labour"] = terms.Labour
	}
	domainkit.Data(w, http.StatusOK, result)
}
