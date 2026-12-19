package customer

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type collectionView struct {
	Checkout ids.ID  `json:"checkout_id"`
	State    string  `json:"state"`
	Payment  string  `json:"payment_state"`
	Intent   *ids.ID `json:"intent_id,omitempty"`
	URL      string  `json:"checkout_url,omitempty"`
	Amount   int64   `json:"amount_minor"`
	Currency string  `json:"currency"`
}

func (s *svc) payGoods(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		paymentReview
		Consent bool `json:"authorize_payment"`
	}
	var view collectionView
	pre := func(ctx context.Context) error {
		if !input.Consent {
			return apperrors.InvalidRequest("Explicit payment authorization is required.")
		}
		actor := domainkit.ActorID(ctx)
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		if c.State == "HELD" {
			q, err := s.lockGoodsQuote(ctx, id, input.paymentReview)
			if err != nil {
				return err
			}
			// Authorization is durable before the first attempt. A separate worker
			// can resume the same operation without creating a second charge.
			e = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
				tag, e := tx.Exec(ctx, `UPDATE commerce_checkouts SET state='PAYMENT_PENDING',version=version+1,reconcile_at=now()+interval '20 seconds'
 WHERE id=$1 AND account_id=$2 AND state='HELD' AND version=$3 AND pending_action IS NULL AND clock_timestamp()<$4`, id, actor, c.Version, q.Expires)
				if e != nil {
					return e
				}
				if tag.RowsAffected() != 1 {
					return checkoutChanged()
				}
				tag, e = tx.Exec(ctx, `INSERT INTO commerce_collections(checkout_id,quote_ref,locked_quote,policy_version,requires_custody)
 SELECT checkout_id,id,$3,snapshot->'policy'->>'version',(snapshot->'policy'->>'requires_custody')::boolean FROM commerce_acceptances
 WHERE checkout_id=$1 AND id=$2 AND buyer_id=$4`, id, q.ID, q, actor)
				if e != nil {
					return e
				}
				if tag.RowsAffected() != 1 {
					return checkoutChanged()
				}
				return s.rt.Commit(ctx, tx, domainkit.Change{Audit: &audit.Event{Action: "commerce.payment.authorized", TargetType: "commerce_checkout", TargetID: id}})
			})
			if e != nil {
				return e
			}
			c.State = "PAYMENT_PENDING"
		} else {
			var same bool
			if e = s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM commerce_collections WHERE checkout_id=$1 AND quote_ref=$2 AND locked_quote->>'quote_version'=$3 AND (locked_quote->>'amount_minor')::bigint=$4)`, id, input.Acceptance, input.Digest, input.Amount).Scan(&same); e != nil {
				return e
			}
			if !same {
				return checkoutChanged()
			}
		}
		view, e = s.advanceGoodsPayment(ctx, c)
		return e
	}
	s.rt.CommandWithPre(w, r, "commerce.pay", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: view}, nil
	})
}

func (s *svc) goodsPaymentStatus(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	c, err := s.buyerCheckout(r.Context(), id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	view, err := s.advanceGoodsPayment(r.Context(), c)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, view)
}

func (s *svc) advanceGoodsPayment(ctx context.Context, c commerceCheckout) (collectionView, error) {
	view := collectionView{Checkout: c.ID, State: c.State}
	var q commercePaymentQuote
	var version, email string
	var custody bool
	actor := domainkit.ActorID(ctx)
	err := s.rt.Pool.QueryRow(ctx, `SELECT p.locked_quote,p.policy_version,p.requires_custody,p.intent_ref,p.payment_state,a.email FROM commerce_collections p JOIN commerce_checkouts c ON c.id=p.checkout_id JOIN domain_accounts a ON a.id=c.account_id
 WHERE c.id=$1 AND c.account_id=$2`, c.ID, actor).Scan(&q, &version, &custody, &view.Intent, &view.Payment, &email)
	if errors.Is(err, pgx.ErrNoRows) {
		return view, apperrors.NotFound("COLLECTION_NOT_FOUND", "No payment has been authorized.")
	}
	if err != nil {
		return view, err
	}
	view.Amount, view.Currency = q.Amount, q.Currency
	if c.State != "PAYMENT_PENDING" {
		return view, nil
	}
	unavailable := apperrors.Unavailable("Payment confirmation is pending. Refresh payment status before trying again.")
	if s.deps.Payment == nil || s.deps.Artisans == nil || c.Hold == nil || c.Quote == nil {
		return view, unavailable
	}
	var status domainkit.GoodsStatus
	read := func() error {
		status = domainkit.GoodsStatus{}
		if e := s.payment(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/goods-commitments/" + q.ID.String()}, &status); e != nil {
			return httpx.ToAppError(e)
		}
		if status.Quote != q.ID || status.Digest != q.Digest || status.Business != q.Business || status.Amount != q.Amount || status.Currency != q.Currency || !status.Expires.Equal(q.Expires) || (status.Hold != nil && *status.Hold != *c.Hold) || (status.Intent != nil && status.Hold == nil) {
			return unavailable
		}
		return nil
	}
	if err = read(); err != nil {
		return view, err
	}
	if status.State == "UNCOMMITTED" && q.Expires.After(s.rt.Now()) {
		in := domainkit.GoodsAuthorization{CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: actor, Checkout: c.ID, Quote: c.Quote.ID, Digest: c.Quote.Digest}, Acceptance: q.ID, Terms: q.Digest, Amount: q.Amount}
		if err = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: commitmentPath + "authorize", IdempotencyKey: "authorize-" + q.ID.String(), Body: in}, nil); err != nil {
			return view, httpx.ToAppError(err)
		}
		if err = read(); err != nil {
			return view, err
		}
	}
	if status.State == "READY" && status.Hold != nil && q.Expires.After(s.rt.Now()) {
		category := "VENDOR_GOODS"
		if c.Quote.Visit != nil {
			category = "MIXED_GOODS_SERVICES"
		} else if len(c.Quote.Lines) > 0 && c.Quote.Lines[0].Wholesale {
			category = "VENDOR_WHOLESALE"
		}
		err = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/payment-intents", IdempotencyKey: "goods-" + q.ID.String(), Body: map[string]any{
			"locked_quote_id": q.ID, "wallet_id": q.Wallet, "amount_minor": q.Amount, "currency": q.Currency, "country": q.Country, "category": category,
			"evidence_ref": q.Digest, "policy_version": version, "email": email, "requires_custody": custody,
		}}, nil)
		if e := read(); e != nil {
			return view, e
		}
		if status.Intent == nil && err != nil {
			return view, httpx.ToAppError(err)
		}
	}
	if status.State == "VERIFIED_SUCCESS" && status.Intent != nil && status.Allocation == nil {
		var lines []map[string]any
		for _, l := range q.Lines {
			if l.Kind == "GOODS" || l.Kind == "LABOUR" {
				lines = append(lines, map[string]any{"authority_id": l.Authority, "component_ref": l.Ref, "kind": "BENEFICIARY", "amount_minor": l.Amount - l.Fee, "currency": q.Currency})
			}
		}
		err = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/allocations", IdempotencyKey: "allocate-" + q.ID.String(), Body: map[string]any{"intent_id": status.Intent, "version": 1, "lines": lines}}, nil)
		if err != nil {
			return view, httpx.ToAppError(err)
		}
		if err = read(); err != nil {
			return view, err
		}
	}
	view.Payment = status.State
	view.Intent = status.Intent
	switch {
	case status.State == "VERIFIED_SUCCESS" && status.Intent != nil && status.Allocation != nil:
		view.State = "PAID"
	case status.State == "EXPIRED" && status.Intent == nil:
		view.State = "EXPIRED"
	case (status.State == "VERIFIED_FAILURE" || status.State == "CANCELLED") && status.Intent != nil:
		view.State = "PAYMENT_FAILED"
	case status.Intent != nil && (status.State == "INITIALIZED" || status.State == "PENDING"):
		var intent struct {
			ID       ids.ID `json:"intent_id"`
			Wallet   ids.ID `json:"wallet_id"`
			Amount   int64  `json:"amount_minor"`
			Currency string `json:"currency"`
			URL      string `json:"checkout_url"`
			State    string `json:"state"`
		}
		if err = s.payment(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/payment-intents/" + status.Intent.String()}, &intent); err != nil {
			return view, httpx.ToAppError(err)
		}
		if intent.ID != *status.Intent || intent.Wallet != q.Wallet || intent.Amount != q.Amount || intent.Currency != q.Currency {
			return view, unavailable
		}
		if u, e := url.Parse(intent.URL); e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && (intent.State == "INITIALIZED" || intent.State == "PENDING") {
			view.URL = intent.URL
		}
	}
	err = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, `UPDATE commerce_checkouts SET state=$2,version=version+CASE WHEN state=$2 THEN 0 ELSE 1 END,
 reconcile_at=CASE WHEN $2='PAYMENT_PENDING' THEN now()+interval '15 seconds' ELSE NULL END
 WHERE id=$1 AND state='PAYMENT_PENDING'`, c.ID, view.State)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return checkoutChanged()
		}
		_, e = tx.Exec(ctx, `UPDATE commerce_collections SET intent_ref=$2,allocation_ref=$3,payment_state=$4 WHERE checkout_id=$1`, c.ID, status.Intent, status.Allocation, status.State)
		return e
	})
	return view, err
}
