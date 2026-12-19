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

type crewPayable struct {
	Terms                                 domainkit.CrewTerms
	Company, Owner, Qualification, Member ids.ID
	Email, State                          string
	Version                               int64
	Approved                              map[string]any
	Blocked                               bool
}

func loadCrewPayable(ctx context.Context, db querier, sheet ids.ID, lock bool) (crewPayable, error) {
	var c crewPayable
	t := &c.Terms
	var report string
	var worked int
	var started, ended, issued time.Time
	actor := domainkit.ActorID(ctx)
	query := `SELECT i.id,ts.id,ca.id,ts.submitted_by,ts.amount_minor,ts.worked_seconds,ca.arrived_at,ca.departed_at,
 i.workspace_id,i.issuer,i.issued_at,a.email,sh.qualification_id,q.membership_id,b.id,b.report_digest,
 coalesce(p.state,'OFFERED'),coalesce(p.version,0),p.approved_terms,
 (b.state<>'FUNDED' OR EXISTS(SELECT FROM provider_credit_notes n WHERE n.invoice_id=i.id)
 OR NOT EXISTS(SELECT FROM provider_service_payment_refs r WHERE r.quote_ref=b.id AND r.allocation_ref=b.allocation_ref AND r.funding_confirmed AND NOT r.review_required AND NOT r.reversed))
 FROM artisan_timesheets ts JOIN artisan_labour_obligations o ON o.timesheet_id=ts.id AND o.assignment_id=ts.assignment_id
 JOIN artisan_crew_assignments ca ON ca.id=o.assignment_id JOIN artisan_worker_shifts sh ON sh.id=ca.shift_id
 JOIN artisan_worker_checks q ON q.id=sh.qualification_id JOIN provider_staff g ON g.id=q.membership_id AND g.account_id=ts.submitted_by
 JOIN provider_commercial_invoices i ON i.source='CREW' AND i.source_id=ts.id AND i.workspace_id=g.workspace_id AND i.issuer=ts.reviewer
 JOIN provider_workspaces w ON w.id=i.workspace_id AND w.legal_type='BUSINESS' AND w.created_by=i.issuer
 JOIN domain_accounts a ON a.id=i.issuer AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 JOIN artisan_booking_payments b ON b.workspace_id=w.id AND b.booking_id=ca.booking_id AND b.owner_id=i.issuer AND b.allocation_ref IS NOT NULL
 LEFT JOIN artisan_crew_payments p ON p.id=i.id
 WHERE ts.id=$1 AND ts.state='APPROVED' AND ts.amount_minor=i.amount_minor AND ts.currency='NGN'
 AND ca.arrived_at<ca.departed_at AND ca.assigned_by=i.issuer AND ca.released_at IS NULL
 AND i.issued_at IS NOT NULL AND i.direction='PAYABLE' AND ts.submitted_by<>i.issuer AND $2 IN (i.issuer,ts.submitted_by)`
	if lock {
		query += " FOR UPDATE OF i"
	}
	e := db.QueryRow(ctx, query, sheet, actor).Scan(&t.Payment, &t.Sheet, &t.Assignment, &t.Employee, &t.Amount, &worked, &started, &ended, &c.Company, &c.Owner, &issued, &c.Email, &c.Qualification, &c.Member, &t.EmployerAuthority, &report, &c.State, &c.Version, &c.Approved, &c.Blocked)
	if errors.Is(e, pgx.ErrNoRows) {
		return c, missingInvoice()
	}
	if e != nil {
		return c, e
	}
	if actor == c.Owner {
		if e = financeOwner(ctx, db, c.Company); e != nil {
			return c, e
		}
		if e = staffRole(ctx, db, c.Company, "ARTISAN"); e != nil {
			return c, e
		}
	}
	if e = requireStaffStepUp(ctx, db); e != nil {
		return c, e
	}
	raw, _ := json.Marshal([]any{c.Company, c.Owner, c.Member, c.Qualification, worked, started.UTC(), ended.UTC(), issued.UTC(), report})
	t.Agreement = security.SHA256Hex(raw)
	t.Expires = issued.UTC().Add(7 * 24 * time.Hour)
	return c, nil
}

// Preserve the exact approved inclusive charge. Refuse policy rounding
// combinations for which no integer basis and tax sum to that amount.
func crewBase(amount int64, p displayPolicy) (int64, error) {
	if amount <= 0 || amount > 9000000000000000 || len(p.Taxes) != 1 || p.Taxes[0].Component != "MANPOWER" {
		return 0, invoiceChanged()
	}
	lo, hi := int64(1), amount
	for lo <= hi {
		n := lo + (hi-lo)/2
		tax, e := p.Taxes[0].Rate.Apply(n)
		if e != nil {
			return 0, invoiceChanged()
		}
		if n+tax == amount {
			return n, nil
		}
		if n+tax < amount {
			lo = n + 1
		} else {
			hi = n - 1
		}
	}
	return 0, invoiceChanged()
}

func (s *svc) crewPreview(ctx context.Context, t *domainkit.CrewTerms) (map[string]any, error) {
	unavailable := apperrors.Unavailable("Payment could not confirm the crew charge.")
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
	b := feeBasis{Key: "ARTISAN_MANPOWER", Contract: "APPROVED_TIMESHEET", Product: "SERVICE", Currency: "NGN", Expires: t.Expires}
	if e := s.payment.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/financial-policies/resolve", Body: map[string]any{"policy_key": b.Key, "contract_type": b.Contract, "product": b.Product, "currency": "NGN", "jurisdiction": "NG", "effective_at": s.rt.Now().UTC()}}, &result); e != nil {
		return nil, unavailable
	}
	p := result.Data
	base, e := crewBase(t.Amount, p.displayPolicy)
	if e != nil {
		return nil, e
	}
	b.Amounts[0] = base
	view, expires, e := b.display(t.Payment, p.displayPolicy, s.rt.Now())
	if e != nil || p.Review || len(p.Conditions) != 2 || !slices.Contains(p.Conditions, "ATTENDANCE") || !slices.Contains(p.Conditions, "ACCEPTANCE") || !slices.Contains(p.Services, "artisan-service") || view["payer_total_minor"] != t.Amount {
		return nil, unavailable
	}
	t.Policy, t.Version, t.Expires, t.Fee, t.Tax = p.ID, p.Version, expires.UTC(), view["fee_minor"].(int64), t.Amount-base
	view["terms_digest"], view["timesheet_id"], view["payer_role"], view["fee_bearer"] = t.Digest(), t.Sheet, "SERVICE_COMPANY", "BENEFICIARY"
	return view, nil
}

func (s *svc) crewPayment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	sheet, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Action string `json:"action"`
		Digest string `json:"terms_digest"`
		Amount int64  `json:"amount_minor"`
	}
	var c crewPayable
	var wallet earningWallet
	var receipt domainkit.CrewBacking
	if r.Method == "GET" {
		c, e = loadCrewPayable(r.Context(), s.rt.Pool, sheet, false)
		if e == nil && c.State == "OFFERED" {
			c.Approved, e = s.crewPreview(r.Context(), &c.Terms)
		}
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		domainkit.Data(w, 200, map[string]any{"id": c.Terms.Payment, "state": c.State, "terms": c.Approved, "blocked": c.Blocked})
		return
	}
	// Enforce a fresh step-up even on idempotent checkout URL replays.
	if err := requireStaffStepUp(r.Context(), s.rt.Pool); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	pre := func(ctx context.Context) error {
		var err error
		c, err = loadCrewPayable(ctx, s.rt.Pool, sheet, false)
		if err != nil {
			return err
		}
		t := &c.Terms
		actor := domainkit.ActorID(ctx)
		if input.Amount != t.Amount || len(input.Digest) != 64 || input.Action != "CHECK" && c.Blocked {
			return invoiceChanged()
		}
		if input.Action == "PREPARE" {
			if actor != t.Employee || c.State != "OFFERED" {
				return invoiceChanged()
			}
		} else if actor != c.Owner {
			return missingInvoice()
		}
		if input.Action == "PREPARE" || input.Action == "AUTHORIZE" || input.Action == "COLLECT" {
			if input.Action == "AUTHORIZE" && c.State != "PREPARED" || input.Action == "COLLECT" && c.State != "AUTHORIZED" {
				return invoiceChanged()
			}
			current, err := s.crewPreview(ctx, t)
			if err != nil {
				return err
			}
			if input.Digest != t.Digest() || c.Approved != nil && c.Approved["terms_digest"] != input.Digest {
				return invoiceChanged()
			}
			c.Approved = current
			q, err := readWorker(s.rt.Pool.QueryRow(ctx, "SELECT "+workerCols+workerFrom+" WHERE q.id=$1", c.Qualification))
			if err != nil || q.Member != c.Member || q.Worker != t.Employee || q.Workspace != c.Company {
				return workerChanged()
			}
			if _, err = s.verifyWorker(ctx, q, t.Expires); err != nil {
				return err
			}
			if input.Action == "PREPARE" {
				var attestation financialAttestation
				legal := saleScope{Subject: q.Worker, Requirement: "IDENTITY", LegalProof: q.Identity}
				return s.registerVendorEarnings(ctx, legal, q.Worker, t.Payment, t.Expires, t.Amount-t.Fee-t.Tax, "timesheet:"+sheet.String(), "MANPOWER", "crew:"+input.Digest, &wallet, &attestation)
			}
		} else {
			if input.Action != "CHECK" && input.Action != "RELEASE" {
				return invoiceChanged()
			}
			if err = s.rt.Pool.QueryRow(ctx, `SELECT terms FROM artisan_crew_payments WHERE id=$1 AND terms_digest=$2 AND authorized_by=$3`, t.Payment, input.Digest, actor).Scan(t); err != nil {
				return invoiceChanged()
			}
		}
		ctx, payer, err := s.readInvoiceWallet(ctx, c.Company, t.EmployerAuthority)
		if err != nil {
			return err
		}
		if payer.Account != c.Company || payer.Role != "SERVICE_COMPANY" || payer.State != "ACTIVE" || t.Digest() != input.Digest {
			return invoiceChanged()
		}
		if input.Action == "AUTHORIZE" {
			return nil
		}
		cmd := domainkit.CrewCollection{Terms: *t, Consent: input.Digest, Action: input.Action}
		if input.Action == "COLLECT" {
			cmd.Email = c.Email
		}
		receipt, err = postFinancial[domainkit.CrewBacking](ctx, s.payment, "crew-collections", "crew-"+input.Action+"-"+t.Payment.String(), cmd)
		if err != nil {
			return err
		}
		return checkCrewReceipt(*t, c.Company, receipt)
	}
	s.rt.CommandWithPre(w, r, "finance.timesheet.payment", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		locked, e := loadCrewPayable(ctx, tx, sheet, true)
		if e != nil {
			return domainkit.Change{}, e
		}
		t := c.Terms
		if locked.Terms.Agreement != t.Agreement || locked.Version != c.Version || locked.Blocked && input.Action != "CHECK" {
			return domainkit.Change{}, invoiceChanged()
		}
		actor := domainkit.ActorID(ctx)
		state := receipt.State
		switch input.Action {
		case "PREPARE":
			q, err := readWorker(tx.QueryRow(ctx, "SELECT "+workerCols+workerFrom+" WHERE q.id=$1 FOR SHARE OF g,q", c.Qualification))
			if err != nil || q.Worker != actor || q.Member != c.Member {
				return domainkit.Change{}, workerChanged()
			}
			state = "PREPARED"
			_, e = tx.Exec(ctx, `INSERT INTO artisan_crew_payments(id,timesheet_id,company_authority,workspace_id,member_id,worker_id,wallet_ref,terms,terms_digest,approved_terms,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'PREPARED')`, t.Payment, sheet, t.EmployerAuthority, c.Company, c.Member, t.Employee, wallet.ID, t, input.Digest, c.Approved)
		case "AUTHORIZE":
			state = "AUTHORIZED"
			_, e = tx.Exec(ctx, `UPDATE artisan_crew_payments SET authorized_by=$2,authorized_at=now(),version=version+1,state='AUTHORIZED' WHERE id=$1`, t.Payment, actor)
		default:
			e = saveCrewReceipt(ctx, tx, c.Version, receipt)
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		body := map[string]any{"id": t.Payment, "state": state, "amount_minor": input.Amount, "refunded_minor": receipt.Refunded, "released_minor": receipt.Released}
		if receipt.Checkout != nil {
			body["checkout_url"] = receipt.Checkout
		}
		return domainkit.Change{Body: body, Audit: &audit.Event{Action: "timesheet.payment." + strings.ToLower(input.Action), TargetType: "commercial_invoice", TargetID: t.Payment}}, nil
	})
}
