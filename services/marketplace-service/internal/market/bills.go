package market

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// A customer pays what they agreed with an owner or a company. Property Operations reads
// the amount from the accepted agreement, Payment opens the provider's page,
// and only Payment says whether money arrived.

// BillPart is one part of what I owe.
type BillPart struct {
	Kind       string `json:"kind"`
	Label      string `json:"label"`
	Amount     int64  `json:"amount_minor"`
	Refundable bool   `json:"refundable"`
}

// AgreedBill is what I owe on one record and how its payment stands.
type AgreedBill struct {
	Record      ids.ID     `json:"record_id"`
	Step        *ids.ID    `json:"step_id"`
	Amount      int64      `json:"amount_minor"`
	Deposit     int64      `json:"deposit_minor"`
	Currency    string     `json:"currency"`
	Parts       []BillPart `json:"parts"`
	RecordState string     `json:"record_state"`
	Payable     bool       `json:"payable"`
	Reason      string     `json:"reason"`
	Payment     string     `json:"payment_state" schema:"enum=NOT_STARTED|OPEN|RECEIVED|FAILED|CANCELLED|REVERSED|UNDER_REVIEW"`
	CheckoutURL string     `json:"checkout_url"`
	Notice      string     `json:"notice"`
	// Refunded went back the way it was paid. Pending is on its way.
	Refunded int64 `json:"refunded_minor"`
	Pending  int64 `json:"refund_pending_minor"`
}

type sourceBill struct {
	Business    string     `json:"business_ref"`
	Amount      int64      `json:"amount_minor"`
	Deposit     int64      `json:"deposit_minor"`
	Currency    string     `json:"currency"`
	Parts       []BillPart `json:"lines"`
	RecordState string     `json:"record_state"`
	Payable     bool       `json:"payable"`
	Reason      string     `json:"reason"`
	State       string     `json:"state"`
	CheckoutURL string     `json:"checkout_url"`
	Refunded    int64      `json:"refunded_minor"`
	Pending     int64      `json:"refund_pending_minor"`
}

// PayInput confirms what the bill showed.
type PayInput struct {
	Step   *ids.ID `json:"step_id"`
	Amount int64   `json:"amount_minor" schema:"required,min=1"`
}

// billed are the matters that a customer pays, as Property Operations calls
// their bills.
var billed = map[string]string{
	"rent_obligation": "rent_obligation", "deposit_obligation": "deposit_obligation", "deposit": "deposit_obligation",
	"shortlet": "shortlet_booking", "shortlet_extension": "shortlet_booking_extension", "closing_milestone": "closing_milestone", "sale": "closing_milestone",
}

// billOf finds the bill behind a record of my own. A member of a group can
// follow it, but only the customer who made the agreement pays from here.
func (s *Service) billOf(ctx context.Context, c *Call, step *ids.ID, permission string) (Record, ids.ID, string, sourceBill, error) {
	var b sourceBill
	id, err := c.ID("id")
	if err != nil {
		return Record{}, ids.Nil, "", b, err
	}
	r, holder, err := s.reach(ctx, c.Account, id, permission)
	if err != nil {
		return r, holder, "", b, err
	}
	kind, about := billed[r.Kind], r.SourceID
	if kind == "" {
		return r, holder, "", b, apperrors.Conflict("NOT_PAID_HERE", "Nothing is paid on this record here.")
	}
	if r.Kind == "sale" {
		if step == nil {
			return r, holder, "", b, bad("step_id", "Name the step of the purchase that you pay.")
		}
		var p sourceProgress
		if err = s.call(ctx, holder, ids.Nil, http.MethodGet, deskPrefix+"/deals/"+domainOf(r.Source)+"/sale/"+r.SourceID.String(), "", nil, &p); err != nil {
			return r, holder, "", b, err
		}
		if !slices.ContainsFunc(p.Steps, func(x DealStep) bool { return x.ID == *step && x.Part == "CLOSING" }) {
			return r, holder, "", b, apperrors.NotFound("STEP_NOT_FOUND", "The purchase has no such step.")
		}
		about = *step
	} else if step != nil {
		return r, holder, "", b, bad("step_id", "Only a purchase has steps.")
	}
	path := deskPrefix + "/bills/" + domainOf(r.Source) + "/" + kind + "/" + about.String()
	return r, holder, path, b, s.call(ctx, holder, ids.Nil, http.MethodGet, path, "", nil, &b)
}

func billView(r Record, step *ids.ID, b sourceBill) AgreedBill {
	out := AgreedBill{Record: r.ID, Step: step, Amount: b.Amount, Deposit: b.Deposit, Currency: b.Currency, Parts: b.Parts, RecordState: b.RecordState, Payable: b.Payable, Reason: b.Reason, CheckoutURL: b.CheckoutURL, Refunded: b.Refunded, Pending: b.Pending, Payment: "OPEN",
		Notice: "The payment counts when the payment service confirms it, not when you return from its page."}
	if out.Parts == nil {
		out.Parts = []BillPart{}
	}
	switch b.State {
	case "NOT_STARTED":
		out.Payment = b.State
	case "VERIFIED_SUCCESS":
		out.Payment, out.Notice = "RECEIVED", "Your payment arrived. The record follows when the money is settled."
	case "VERIFIED_FAILURE":
		out.Payment, out.Notice = "FAILED", "The payment failed or its page expired. You can start it again. Money that still arrives for the old page is looked into and never counted twice."
	case "CANCELLED", "REVERSED":
		out.Payment = b.State
	}
	if b.Reason == "PROPERTY_ON_HOLD" {
		out.Notice = "The platform is looking into a report about this property. Do not pay for it, here or elsewhere, until that is decided."
	}
	if b.Refunded > 0 || b.Pending > 0 {
		out.Notice = "Payment returns this money the way you paid. refunded_minor has left, refund_pending_minor has not yet."
	}
	if b.Reason == "PAYMENT_UNDER_REVIEW" {
		out.Payment = "UNDER_REVIEW"
	}
	return out
}

func (s *Service) bill(ctx context.Context, c *Call) (AgreedBill, error) {
	var step *ids.ID
	if v := c.Q("step_id"); v != "" {
		id, err := ids.ParseV7(v)
		if err != nil {
			return AgreedBill{}, bad("step_id", "A valid identifier is required.")
		}
		step = &id
	}
	r, _, _, b, err := s.billOf(ctx, c, step, "VIEW")
	return billView(r, step, b), err
}

type startedBill struct {
	Bill   AgreedBill
	Fresh  bool
	Holder ids.ID
}

func (s *Service) payBill(ctx context.Context, c *Call, in PayInput, key string) (startedBill, error) {
	var out startedBill
	r, holder, path, b, err := s.billOf(ctx, c, in.Step, "SIGN")
	if err != nil {
		return out, err
	}
	if holder != c.Account {
		mine, err := s.takenOver(ctx, c.Account, r.ID)
		if err != nil {
			return out, err
		}
		if !mine {
			return out, apperrors.PermissionDenied("Only the person who made the agreement can pay it from here.")
		}
	}
	if b.State != "NOT_STARTED" && b.CheckoutURL != "" {
		out.Bill = billView(r, in.Step, b)
		return out, nil
	}
	if !b.Payable {
		return out, apperrors.Conflict("BILL_NOT_PAYABLE", "This cannot be paid now.").WithDetails(apperrors.Detail{Field: "reason", Code: b.Reason, Message: "Why the bill is not open."})
	}
	if in.Amount != b.Amount {
		return out, apperrors.Conflict("AMOUNT_CHANGED", "The amount changed. Read the bill again.")
	}
	if s.Cashier == nil {
		return out, apperrors.Unavailable("Payments are not configured.")
	}
	var email string
	if err = s.RT.Pool.QueryRow(ctx, `SELECT coalesce(email,'') FROM domain_accounts WHERE id=$1 AND status='ACTIVE' AND email_verified_at IS NOT NULL`, c.Account).Scan(&email); errors.Is(err, pgx.ErrNoRows) || err == nil && email == "" {
		return out, apperrors.Conflict("EMAIL_REQUIRED", "Confirm your email address first. The receipt is sent there.")
	}
	if err != nil {
		return out, err
	}
	purse, err := s.Cashier.Purse(ctx, holder, b.Currency)
	if err != nil {
		return out, err
	}
	body := map[string]any{"wallet_id": purse.Wallet, "party_ref": purse.Party, "email": email, "amount_minor": in.Amount}
	if b.Deposit > 0 {
		deposit, err := s.keepDeposit(ctx, holder, purse, b)
		if err != nil {
			return out, err
		}
		body["deposit_authority_id"] = deposit
	}
	var now sourceBill
	if err = s.call(ctx, holder, ids.Nil, http.MethodPost, path+"/payment", key, body, &now); err != nil {
		return out, err
	}
	out.Bill, out.Fresh, out.Holder = billView(r, in.Step, now), true, holder
	return out, nil
}

// Vouch has Verification tell Payment that the holder of a wallet was
// checked. Payment keeps deposits, project money and wallet payments only for such a person.
func (s *Service) Vouch(ctx context.Context, account ids.ID, purse Purse) error {
	var check ids.ID
	err := s.RT.Pool.QueryRow(ctx, `SELECT verification_id FROM market_trust_items WHERE account_id=$1 AND kind='IDENTITY' AND state='VERIFIED' AND verification_id IS NOT NULL AND (expires_at IS NULL OR expires_at>$2) ORDER BY expires_at DESC NULLS LAST LIMIT 1`, account, s.RT.Now()).Scan(&check)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperrors.Conflict("IDENTITY_CHECK_REQUIRED", "Payment needs to know who holds this money. Have your identity checked first, so that it can always be returned to you.")
	}
	if err != nil {
		return err
	}
	if s.Verification == nil {
		return apperrors.Unavailable("Checks are not available at the moment.")
	}
	if err = s.Verification.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/financial-attestations", IdempotencyKey: "customer-wallet:" + check.String(),
		Body: map[string]any{"verification_id": check, "financial_identity_id": purse.Identity}}, nil); err != nil {
		return httpx.ToAppError(err)
	}
	return nil
}

// keepDeposit protects a deposit in the customer's own name.
func (s *Service) keepDeposit(ctx context.Context, account ids.ID, purse Purse, b sourceBill) (ids.ID, error) {
	if err := s.Vouch(ctx, account, purse); err != nil {
		return ids.Nil, err
	}
	d := Deposit{Business: b.Business, Currency: b.Currency, Amount: b.Deposit, Evidence: "customer-bill:" + b.Business}
	// The same bill keeps the same protection when the request is repeated.
	if err := s.RT.Pool.QueryRow(ctx, `INSERT INTO market_deposit_keepers(business_ref,account_id,authority_id,amount_minor,currency,expires_at) VALUES($1,$2,$3,$4,$5,$6)
 ON CONFLICT (business_ref) DO UPDATE SET business_ref=excluded.business_ref WHERE market_deposit_keepers.account_id=excluded.account_id RETURNING authority_id,expires_at`,
		b.Business, account, ids.New(), b.Deposit, b.Currency, s.RT.Now().AddDate(5, 0, 0).Truncate(time.Second)).Scan(&d.ID, &d.Until); err != nil {
		return ids.Nil, err
	}
	d.Until = d.Until.UTC()
	if err := s.Cashier.KeepDeposit(ctx, purse, d); err != nil {
		return ids.Nil, httpx.ToAppError(err)
	}
	return d.ID, nil
}

func (s *Service) billOpened(ctx context.Context, tx pgx.Tx, c *Call, _ PayInput, v startedBill) (Done[AgreedBill], error) {
	if !v.Fresh {
		return Done[AgreedBill]{Body: v.Bill}, nil
	}
	if err := markRecords(ctx, tx, v.Holder); err != nil {
		return Done[AgreedBill]{}, err
	}
	return done(v.Bill, "market.bill.opened", "market_record", v.Bill.Record, map[string]any{"amount_minor": v.Bill.Amount, "currency": v.Bill.Currency})
}
