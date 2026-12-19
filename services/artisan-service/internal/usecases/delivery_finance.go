package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

type freightSource struct {
	Seller, Owner, Payer ids.ID
	Contract             CarrierContract
	Terms                domainkit.DeliveryTerms
	State                string
	Version              int64
	Approved, Authorized *ids.ID
	Email                string
	Frozen               map[string]any
	Blocked              bool
}

const freightSourceSQL = `SELECT i.workspace_id,i.issuer,CASE WHEN w.legal_type='BUSINESS' THEN w.id ELSE i.issuer END,j.carrier_contract,
 o.id,j.id,j.proof_ref,i.amount_minor,i.issued_at,coalesce(p.state,'OFFERED'),coalesce(p.version,0),p.approved_by,p.authorized_by,
 coalesce(a.email,''),p.approved_terms,j.digest,j.quote_ref,j.job_ref,j.remote_version,h.inspected_at,
 (EXISTS(SELECT FROM provider_credit_notes n WHERE n.invoice_id=i.id)
 OR EXISTS(SELECT FROM vendor_order_disputes d JOIN vendor_order_lines l ON l.id=d.line_id WHERE l.order_id=o.id AND d.reason='DELIVERY' AND d.state NOT IN ('REJECTED','RESOLVED')))
 FROM provider_commercial_invoices i JOIN vendor_transport_jobs j ON j.id=i.source_id
 JOIN vendor_shipments h ON h.id=j.shipment_id JOIN vendor_seller_orders o ON o.id=h.order_id
 JOIN provider_workspaces w ON w.id=o.workspace_id JOIN vendor_order_authorities v ON v.order_id=o.id AND v.approved_by=i.issuer
 JOIN domain_accounts a ON a.id=i.issuer AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 LEFT JOIN provider_delivery_payments p ON p.id=i.id
 WHERE i.id=$1 AND i.workspace_id=o.workspace_id AND i.source='DELIVERY' AND i.direction='PAYABLE' AND i.issued_at IS NOT NULL
 AND j.state='DELIVERED' AND j.proof_ref IS NOT NULL AND j.job_ref IS NOT NULL AND j.quote_ref IS NOT NULL AND j.remote_version>0
 AND j.terms->>'mode'='KARRYAM' AND j.fee_minor=i.amount_minor AND (j.carrier_contract->>'tax_minor')::bigint=i.tax_minor
 AND h.inspected_at IS NOT NULL AND h.state='ACCEPTED'
 AND (i.issuer=$2 OR EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=(j.carrier_contract->>'workspace_id')::uuid AND m.account_id=$2 AND m.membership='OWNER'))`

func readFreight(ctx context.Context, db querier, id ids.ID, lock bool) (freightSource, error) {
	var f freightSource
	var quote, job ids.ID
	var revision int64
	var digest string
	var accepted, issued time.Time
	q := freightSourceSQL
	if lock {
		q += " FOR UPDATE OF i"
	}
	actor := domainkit.ActorID(ctx)
	t := &f.Terms
	e := db.QueryRow(ctx, q, id, actor).Scan(&f.Seller, &f.Owner, &f.Payer, &f.Contract, &t.Order, &t.Job, &t.Proof, &t.Amount, &issued, &f.State, &f.Version, &f.Approved, &f.Authorized, &f.Email, &f.Frozen, &digest, &quote, &job, &revision, &accepted, &f.Blocked)
	if errors.Is(e, pgx.ErrNoRows) {
		return f, missingInvoice()
	}
	if e != nil {
		return f, e
	}
	scope, role := f.Seller, "VENDOR"
	if actor != f.Owner {
		scope, role = f.Contract.Workspace, "ARTISAN"
	}
	if f.Seller == f.Contract.Workspace || f.Approved != nil && actor != f.Owner && actor != *f.Approved {
		return f, missingInvoice()
	}
	if e = financeOwner(ctx, db, scope); e != nil {
		return f, e
	}
	if e = staffRole(ctx, db, scope, role); e != nil {
		return f, e
	}
	if e = requireStaffStepUp(ctx, db); e != nil {
		return f, e
	}
	raw, _ := json.Marshal([]any{f.Contract, f.Seller, f.Owner, digest, quote, job, revision, accepted.UTC(), issued.UTC()})
	t.Invoice, t.Payment, t.Carrier, t.Tax, t.Agreement = id, id, f.Contract.Workspace, f.Contract.Tax, security.SHA256Hex(raw)
	t.Expires = issued.UTC().Add(7 * 24 * time.Hour)
	return f, nil
}

func (s *svc) freightPreview(ctx context.Context, f *freightSource) (map[string]any, error) {
	unavailable := apperrors.Unavailable("Payment could not confirm the carrier terms.")
	t := &f.Terms
	if s.payment == nil {
		return nil, unavailable
	}
	var result struct {
		Data struct {
			displayPolicy
			Conditions []string `json:"release_conditions"`
			Services   []string `json:"evidence_services"`
			Review     bool     `json:"human_review"`
		}
	}
	b := feeBasis{Key: "COMMERCE_DELIVERY", Contract: "PROOF_OF_DELIVERY", Product: "FREIGHT", Currency: "NGN", Expires: t.Expires, Amounts: [3]int64{t.Amount - t.Tax}}
	if e := s.payment.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/financial-policies/resolve", Body: map[string]any{"policy_key": b.Key, "contract_type": b.Contract, "product": b.Product, "currency": "NGN", "jurisdiction": "NG", "effective_at": s.rt.Now().UTC()}}, &result); e != nil {
		return nil, unavailable
	}
	p := result.Data
	view, expires, e := b.display(t.Payment, p.displayPolicy, s.rt.Now())
	if e != nil || p.Review || len(p.Conditions) != 2 || !slices.Contains(p.Conditions, "ACCEPTANCE") || !slices.Contains(p.Conditions, "DELIVERY") || !slices.Contains(p.Services, "artisan-service") || view["payer_total_minor"] != t.Amount {
		return nil, unavailable
	}
	t.Policy, t.Version, t.Expires, t.Fee = p.ID, p.Version, expires.UTC(), view["fee_minor"].(int64)
	view["terms_digest"], view["contract_ref"], view["carrier_workspace_id"], view["fee_payer"] = t.Digest(), f.Contract.Agreement, t.Carrier, "VENDOR"
	return view, nil
}

func (s *svc) deliveryPayment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Action string `json:"action"`
		Digest string `json:"terms_digest"`
		Amount int64  `json:"amount_minor"`
	}
	var f freightSource
	var legal saleScope
	var wallet earningWallet
	var receipt domainkit.DeliveryBacking
	if r.Method == "GET" {
		f, e = readFreight(r.Context(), s.rt.Pool, id, false)
		if e == nil && f.State == "OFFERED" {
			f.Frozen, e = s.freightPreview(r.Context(), &f)
		}
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		domainkit.Data(w, 200, map[string]any{"id": id, "state": f.State, "terms": f.Frozen, "blocked": f.Blocked})
		return
	}
	// Enforce a fresh step-up even on idempotent checkout URL replays.
	if err := requireStaffStepUp(r.Context(), s.rt.Pool); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	pre := func(ctx context.Context) error {
		var err error
		f, err = readFreight(ctx, s.rt.Pool, id, false)
		if err != nil {
			return err
		}
		actor := domainkit.ActorID(ctx)
		if input.Amount != f.Terms.Amount || len(input.Digest) != 64 || input.Action != "CHECK" && f.Blocked {
			return invoiceChanged()
		}
		if input.Action == "PREPARE" {
			if actor == f.Owner || f.State != "OFFERED" {
				return invoiceChanged()
			}
		} else if actor != f.Owner {
			return missingInvoice()
		}
		if input.Action == "PREPARE" || input.Action == "AUTHORIZE" || input.Action == "COLLECT" {
			if input.Action == "AUTHORIZE" && f.State != "PREPARED" || input.Action == "COLLECT" && f.State != "AUTHORIZED" {
				return invoiceChanged()
			}
			current, err := s.freightPreview(ctx, &f)
			if err != nil {
				return err
			}
			if input.Digest != f.Terms.Digest() || f.Frozen != nil && f.Frozen["terms_digest"] != input.Digest {
				return invoiceChanged()
			}
			f.Frozen = current
			legal, err = getBookingScope(ctx, s.rt.Pool, f.Contract.Service, f.Contract.Revision, false)
			if err != nil || legal.Workspace != f.Contract.Workspace || legal.Requirement != "BUSINESS_REGISTRATION" || legal.Subject != legal.Workspace || s.verify == nil {
				return invoiceChanged()
			}
			checks, err := s.verifyScopes(ctx, saleChecks{[]saleScope{legal}, f.Terms.Expires}, "ARTISAN")
			if err != nil {
				return err
			}
			if checks.validUntil.Before(f.Terms.Expires) {
				return invoiceChanged()
			}
			if input.Action == "PREPARE" {
				var attestation financialAttestation
				return s.registerVendorEarnings(ctx, legal, legal.Workspace, id, f.Terms.Expires, input.Amount-f.Terms.Tax-f.Terms.Fee, "delivery:"+f.Terms.Job.String(), "DELIVERY", "freight:"+input.Digest, &wallet, &attestation)
			}
		} else {
			if input.Action != "CHECK" && input.Action != "RELEASE" {
				return invoiceChanged()
			}
			if err = s.rt.Pool.QueryRow(ctx, `SELECT terms FROM provider_delivery_payments WHERE id=$1 AND terms_digest=$2 AND authorized_by=$3`, id, input.Digest, actor).Scan(&f.Terms); err != nil {
				return invoiceChanged()
			}
		}
		ctx, payer, err := s.readInvoiceWallet(ctx, f.Seller, f.Terms.Order)
		if err != nil {
			return err
		}
		if payer.Account != f.Payer || payer.State != "ACTIVE" || input.Digest != f.Terms.Digest() {
			return invoiceChanged()
		}
		if input.Action == "AUTHORIZE" {
			return nil
		}
		if f.Authorized == nil || *f.Authorized != actor {
			return invoiceChanged()
		}
		cmd := domainkit.DeliveryCollection{Terms: f.Terms, Consent: input.Digest, Action: input.Action}
		if input.Action == "COLLECT" {
			cmd.Email = f.Email
		}
		receipt, err = postFinancial[domainkit.DeliveryBacking](ctx, s.payment, "delivery-collections", "freight-"+input.Action+"-"+id.String(), cmd)
		if err != nil {
			return err
		}
		return checkFreightReceipt(f.Terms, f.Payer, receipt)
	}
	s.rt.CommandWithPre(w, r, "finance.delivery.payment", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		locked, e := readFreight(ctx, tx, id, true)
		if e != nil {
			return domainkit.Change{}, e
		}
		if locked.Terms.Agreement != f.Terms.Agreement || locked.Seller != f.Seller || locked.Payer != f.Payer || locked.Version != f.Version || locked.Blocked && input.Action != "CHECK" {
			return domainkit.Change{}, invoiceChanged()
		}
		actor := domainkit.ActorID(ctx)
		state := receipt.State
		switch input.Action {
		case "PREPARE":
			l, err := getBookingScope(ctx, tx, f.Contract.Service, f.Contract.Revision, true)
			if err != nil || l != legal {
				return domainkit.Change{}, invoiceChanged()
			}
			state = "PREPARED"
			_, e = tx.Exec(ctx, `INSERT INTO provider_delivery_payments(id,job_id,workspace_id,carrier_id,approved_by,wallet_ref,payer_ref,terms,terms_digest,approved_terms,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'PREPARED')`, id, f.Terms.Job, f.Seller, f.Contract.Workspace, actor, wallet.ID, f.Payer, f.Terms, input.Digest, f.Frozen)
		case "AUTHORIZE":
			state = "AUTHORIZED"
			_, e = tx.Exec(ctx, `UPDATE provider_delivery_payments SET authorized_by=$2,authorized_at=now(),version=version+1,state='AUTHORIZED' WHERE id=$1`, id, actor)
		default:
			e = saveFreightReceipt(ctx, tx, f.Version, receipt)
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		body := map[string]any{"id": id, "state": state, "amount_minor": input.Amount, "refunded_minor": receipt.Refunded, "released_minor": receipt.Released}
		if receipt.Checkout != nil {
			body["checkout_url"] = receipt.Checkout
		}
		return domainkit.Change{Body: body, Audit: &audit.Event{Action: "delivery.payment." + strings.ToLower(input.Action), TargetType: "commercial_invoice", TargetID: id}}, nil
	})
}

func (s *svc) freightInbox(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	workspace, e := ids.ParseV7(r.URL.Query().Get("workspace_id"))
	if e != nil {
		domainkit.Fail(w, r, missingInvoice())
		return
	}
	if e = financeOwner(ctx, s.rt.Pool, workspace); e == nil {
		e = staffRole(ctx, s.rt.Pool, workspace, "ARTISAN")
	}
	if e == nil {
		e = requireStaffStepUp(ctx, s.rt.Pool)
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	rows, e := s.rt.Pool.Query(ctx, `SELECT i.id,j.carrier_contract->>'contract_ref',i.amount_minor,coalesce(p.state,'OFFERED')
 FROM provider_commercial_invoices i JOIN vendor_transport_jobs j ON j.id=i.source_id
 JOIN vendor_shipments h ON h.id=j.shipment_id
 LEFT JOIN provider_delivery_payments p ON p.id=i.id
 WHERE i.source='DELIVERY' AND i.workspace_id<>$1 AND i.issuer<>$2 AND i.issued_at IS NOT NULL AND i.amount_minor=j.fee_minor
 AND (j.carrier_contract->>'workspace_id')::uuid=$1 AND j.state='DELIVERED' AND h.state='ACCEPTED'
 AND (p.approved_by IS NULL OR p.approved_by=$2) ORDER BY i.id DESC LIMIT 100`, workspace, domainkit.ActorID(ctx))
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	type item struct {
		Invoice  ids.ID `json:"invoice_id"`
		Contract string `json:"contract_ref"`
		Amount   int64  `json:"amount_minor"`
		State    string `json:"state"`
	}
	items, e := pgx.CollectRows(rows, pgx.RowToStructByPos[item])
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items})
}
