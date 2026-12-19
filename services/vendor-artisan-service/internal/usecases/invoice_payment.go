package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

type invoicePayout struct {
	ID       ids.ID `json:"payout_id"`
	Line     ids.ID `json:"line_id"`
	Amount   int64  `json:"amount_minor"`
	Currency string `json:"currency"`
	State    string `json:"state"`
}
type invoiceWallet struct {
	ID        ids.ID `json:"wallet_id"`
	Account   ids.ID `json:"account_id"`
	Authority ids.ID `json:"authority_id"`
	Role      string `json:"role"`
	Currency  string `json:"currency"`
	State     string `json:"state"`
	Lines     []struct {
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
	} `json:"lines"`
	Payouts []invoicePayout `json:"payouts"`
}

func (s *svc) readInvoiceWallet(ctx context.Context, workspace, authority ids.ID) (context.Context, invoiceWallet, error) {
	var empty invoiceWallet
	// Only the named worker may inspect or withdraw this compensation.
	// Match the exact paid authority before entering any personal wallet scope.
	var personal, allocation ids.ID
	var released int64
	e := s.rt.Pool.QueryRow(ctx, `SELECT wallet_ref,allocation_ref,released_minor FROM artisan_crew_payments WHERE id=$1 AND workspace_id=$2
 AND worker_id=$3 AND allocation_ref IS NOT NULL AND state='RELEASED'`, authority, workspace, domainkit.ActorID(ctx)).Scan(&personal, &allocation, &released)
	if e == nil {
		if err := requireStaffStepUp(ctx, s.rt.Pool); err != nil {
			return ctx, empty, err
		}
		scoped, wallet, err := s.checkedInvoiceWallet(ctx, authority, domainkit.ActorID(ctx), ids.Nil, &personal, "ARTISAN")
		if err != nil {
			return ctx, empty, err
		}
		if released <= 0 || len(wallet.Lines) != 1 || wallet.Lines[0].Allocation != allocation || wallet.Lines[0].Amount != released || wallet.Lines[0].Released != released || wallet.Lines[0].ID.ValidateV7() != nil {
			return ctx, empty, invoiceChanged()
		}
		return scoped, wallet, nil
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return ctx, empty, e
	}
	if e := financeOwner(ctx, s.rt.Pool, workspace); e != nil {
		return ctx, empty, e
	}
	if e := requireStaffStepUp(ctx, s.rt.Pool); e != nil {
		return ctx, empty, e
	}

	// An order id or wallet id supplied by the caller alone conveys no access.
	// Require a previously recorded earnings authorization in this workspace.
	var wallet *ids.ID
	var business, labour bool
	e = s.rt.Pool.QueryRow(ctx, `SELECT w.legal_type='BUSINESS',a.wallet_ref,a.labour
 FROM provider_workspaces w JOIN (
 SELECT o.workspace_id,a.wallet_ref,false labour FROM vendor_order_authorities a JOIN vendor_seller_orders o ON o.id=a.order_id
 WHERE a.order_id=$1 AND a.approved_by=$3
 UNION ALL SELECT s.workspace_id,a.wallet_ref,false FROM managed_supply_invoices a JOIN managed_supply_requests s ON s.id=a.request_id
 WHERE a.request_id=$1 AND a.approved_by=$3
 UNION ALL SELECT o.workspace_id,a.wallet_ref,false FROM vendor_factory_advances a JOIN vendor_custom_orders o ON o.id=a.order_id
 WHERE a.payment_id=$1 AND a.retired_at IS NULL
 UNION ALL SELECT e.workspace_id,NULL::uuid,false FROM vendor_rentals r JOIN vendor_equipment e ON r.equipment_id=e.id
 WHERE r.id=$1 AND r.agreement->>'earnings_ready'='true'
 UNION ALL SELECT a.workspace_id,a.wallet_ref,false FROM vendor_pos_charges a WHERE a.id=$1 AND a.approved_by=$3 AND a.allocation_ref IS NOT NULL
 UNION ALL SELECT a.carrier_id,a.wallet_ref,true FROM provider_delivery_payments a WHERE a.id=$1 AND a.approved_by=$3 AND a.allocation_ref IS NOT NULL
 UNION ALL SELECT a.workspace_id,a.wallet_ref,true FROM artisan_booking_payments a WHERE a.id=$1 AND a.owner_id=$3 AND a.allocation_ref IS NOT NULL
 UNION ALL SELECT coalesce(partner.installer,p.workspace_id),x.wallet_ref,true FROM provider_mixed_checkouts x
 JOIN provider_mixed_packages p ON p.id=x.package_id
 LEFT JOIN provider_package_partners partner ON partner.package_id=p.id
 LEFT JOIN provider_installation_authorities a ON a.booking_id=x.booking_id AND a.package_id=partner.package_id
 WHERE x.booking_id=$1 AND x.wallet_ref IS NOT NULL AND
 ((partner.package_id IS NULL AND p.created_by=$3) OR (partner.installer_owner=$3 AND a.approved_by=$3))
 )a ON a.workspace_id=w.id WHERE w.id=$2`, authority, workspace, domainkit.ActorID(ctx)).Scan(&business, &wallet, &labour)
	if errors.Is(e, pgx.ErrNoRows) {
		return ctx, empty, missingInvoice()
	}
	if e != nil {
		return ctx, empty, e
	}

	account, org, role := domainkit.ActorID(ctx), ids.Nil, "VENDOR"
	if business {
		account, org, role = workspace, workspace, "VENDOR_COMPANY"
	}
	requiredRole := "VENDOR"
	if labour {
		requiredRole = "ARTISAN"
		role = "ARTISAN"
		if business {
			role = "SERVICE_COMPANY"
		}
	}
	if e = staffRole(ctx, s.rt.Pool, workspace, requiredRole); e != nil {
		return ctx, empty, e
	}
	return s.checkedInvoiceWallet(ctx, authority, account, org, wallet, role)
}
func (s *svc) checkedInvoiceWallet(ctx context.Context, authority, account, org ids.ID, wallet *ids.ID, role string) (context.Context, invoiceWallet, error) {
	var empty invoiceWallet
	unavailable := apperrors.Unavailable("Payment could not confirm the workspace earnings account.")
	if s.payment == nil {
		return ctx, empty, unavailable
	}
	ctx = requestcontext.WithOrganization(ctx, org)
	var result struct {
		Data invoiceWallet `json:"data"`
	}
	if e := s.payment.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/provider-wallets/" + authority.String()}, &result); e != nil {
		return ctx, empty, httpx.ToAppError(e)
	}
	v := result.Data
	if v.Authority != authority || v.ID.ValidateV7() != nil || wallet != nil && *wallet != v.ID || v.Account != account || v.Role != role || v.Currency != "NGN" || v.State == "" {
		return ctx, empty, unavailable
	}
	for _, line := range v.Lines {
		if line.Withheld < 0 || line.Withheld > line.Amount || line.DisputedMinor < 0 || line.DisputedMinor > line.Withheld || line.Refunded < 0 || line.Refunded > line.Amount {
			return ctx, empty, unavailable
		}
	}
	return ctx, v, nil
}

func (s *svc) walletReadback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	workspace, e := ids.ParseV7(q.Get("workspace_id"))
	authority, err := ids.ParseV7(q.Get("authority_id"))
	if e != nil || err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace and an earnings authority."))
		return
	}
	_, v, e := s.readInvoiceWallet(r.Context(), workspace, authority)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, v)
}

func (s *svc) payoutRequest(w http.ResponseWriter, r *http.Request) {
	// Idempotent replays also require a currently stepped up session.
	if e := requireStaffStepUp(r.Context(), s.rt.Pool); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		Workspace   ids.ID `json:"workspace_id"`
		Authority   ids.ID `json:"authority_id"`
		Approval    ids.ID `json:"approval_id"`
		Line        ids.ID `json:"line_id"`
		Destination ids.ID `json:"payout_account_id"`
		Amount      int64  `json:"amount_minor"`
	}
	var payout invoicePayout
	pre := func(ctx context.Context) error {
		if in.Amount <= 0 || in.Approval.ValidateV7() != nil || in.Line.ValidateV7() != nil || in.Destination.ValidateV7() != nil {
			return apperrors.InvalidRequest("Use a verified destination and a current approved allocation withdrawal.")
		}
		ctx, wallet, e := s.readInvoiceWallet(ctx, in.Workspace, in.Authority)
		if e != nil {
			return e
		}
		var found bool
		for _, l := range wallet.Lines {
			if l.ID == in.Line && in.Amount <= l.Amount {
				found = true
				break
			}
		}
		if !found || wallet.State != "ACTIVE" {
			return invoiceChanged()
		}
		payout, e = postFinancial[invoicePayout](ctx, s.payment, "provider-withdrawals/"+in.Authority.String(), "provider-"+in.Approval.String(), map[string]any{
			"wallet_id": wallet.ID, "line_id": in.Line, "approval_id": in.Approval, "payout_account_id": in.Destination, "amount_minor": in.Amount,
		})
		if e != nil {
			return e
		}
		if payout.ID.ValidateV7() != nil || payout.Line != in.Line || payout.Currency != wallet.Currency || payout.Amount != in.Amount || payout.State == "" {
			return apperrors.Unavailable("Check the payout status with Payment before retrying.")
		}
		return nil
	}
	w.Header().Set("Cache-Control", "private, no-store")
	s.rt.CommandWithPre(w, r, "finance.payout.request", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: payout, Audit: &audit.Event{Action: "finance.payout.request", TargetType: "payment_payout", TargetID: payout.ID}}, nil
	})
}
