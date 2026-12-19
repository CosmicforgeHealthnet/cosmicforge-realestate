package usecases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

func postFinancial[T any](ctx context.Context, client *httpx.Client, path, key string, body any) (T, error) {
	var response struct {
		Data T `json:"data"`
	}
	err := client.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/" + path, IdempotencyKey: key, Body: body}, &response)
	if err != nil {
		return response.Data, httpx.ToAppError(err)
	}
	return response.Data, nil
}

type earningWallet struct {
	ID       ids.ID `json:"wallet_id"`
	Identity ids.ID `json:"identity_id"`
	State    string `json:"state"`
	Domain   string `json:"domain"`
	Currency string `json:"currency"`
	Entity   string `json:"legal_entity"`
}
type financialAttestation struct {
	ID           ids.ID    `json:"attestation_id"`
	Verification ids.ID    `json:"verification_id"`
	Identity     ids.ID    `json:"financial_identity_id"`
	State        string    `json:"state"`
	Expires      time.Time `json:"expires_at"`
}
type orderAuthority struct {
	ID       ids.ID `json:"authority_id"`
	Wallet   ids.ID `json:"wallet_id"`
	Business string `json:"business_ref"`
	Role     string `json:"role"`
	Maximum  int64  `json:"max_minor"`
}

// Only the workspace owner can authorize their own earnings. A business
// uses its verified workspace identity, never the owner's personal wallet.
// Payment's authority ID is the immutable seller order ID.
func (s *svc) authorizeEarnings(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Version int64 `json:"version"`
	}
	var wallet earningWallet
	var proof, labourProof financialAttestation
	var labourWallet earningWallet
	var quote domainkit.CommerceQuote
	var checks saleChecks
	var hold, workspace ids.ID
	var expires time.Time
	pre := func(ctx context.Context) error {
		actor := domainkit.ActorID(ctx)
		var amount int64
		var acceptance ids.ID
		err := s.rt.Pool.QueryRow(ctx, `SELECT q.snapshot,h.id,o.workspace_id,o.expires_at,o.acceptance_ref,
 (SELECT sum((l.snapshot->>'subtotal_minor')::bigint-l.fee_minor) FROM vendor_order_lines l WHERE l.order_id=o.id)`+ownedOrder+`
 AND o.state='AWAITING_PAYMENT' AND h.state='HELD' AND o.version=$3 AND o.expires_at>clock_timestamp()`, id, actor, input.Version).Scan(&quote, &hold, &workspace, &expires, &acceptance, &amount)
		if errors.Is(err, pgx.ErrNoRows) {
			return missingOrder()
		}
		if err != nil {
			return err
		}
		unavailable := apperrors.Unavailable("Payment could not verify the earnings account. No payment has been taken.")
		if s.payment == nil || s.verify == nil || amount <= 0 {
			return unavailable
		}
		checks, err = s.verifySale(ctx, quote)
		if err != nil {
			return err
		}
		var legal saleScope
		for _, scope := range checks.scopes {
			if scope.Workspace != workspace {
				continue
			}
			if !legal.LegalProof.IsZero() && legal.LegalProof != scope.LegalProof {
				return staleSale()
			}
			legal = scope
		}
		if quote.Visit != nil && quote.Visit.Partnership != nil {
			var ready bool
			if err = s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_installation_authorities a JOIN provider_mixed_checkouts x ON x.booking_id=a.booking_id
 WHERE x.order_id=$1 AND x.booking_id=$2 AND x.package_id=$3 AND x.wallet_ref IS NOT NULL)`, id, quote.Visit.Booking, quote.Visit.Package).Scan(&ready); err != nil {
				return err
			}
			if !ready {
				return mixedChanged()
			}
		}
		if err = s.registerVendorEarnings(ctx, legal, workspace, id, expires, amount, "commerce:"+quote.Checkout.String(), "GOODS", acceptance.String(), &wallet, &proof); err != nil || quote.Visit == nil || quote.Visit.Partnership != nil {
			return err
		}
		var net int64
		if err = s.rt.Pool.QueryRow(ctx, `SELECT labour_minor-labour_fee_minor FROM provider_mixed_checkouts WHERE order_id=$1 AND booking_id=$2`, id, quote.Visit.Booking).Scan(&net); err != nil {
			return mixedError(err)
		}
		return s.registerVendorEarnings(ctx, legal, workspace, quote.Visit.Booking, expires, net, "commerce:"+quote.Checkout.String(), "LABOUR", acceptance.String(), &labourWallet, &labourProof)
	}
	s.rt.CommandWithPre(w, r, "seller.order.earnings", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		var locked ids.ID
		err := tx.QueryRow(ctx, "SELECT h.id"+ownedOrder+" AND h.state='HELD' AND o.state='AWAITING_PAYMENT' AND o.version=$3 FOR UPDATE OF h,o", id, actor, input.Version).Scan(&locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, missingOrder()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if locked != hold {
			return domainkit.Change{}, staleSale()
		}
		if err = verifyHeldSale(ctx, tx, quote, hold, checks, expires); err != nil {
			return domainkit.Change{}, err
		}
		if quote.Visit != nil && quote.Visit.Partnership == nil {
			tag, e := tx.Exec(ctx, "UPDATE provider_mixed_checkouts SET wallet_ref=$2,attestation_ref=$3 WHERE order_id=$1 AND wallet_ref IS NULL", id, labourWallet.ID, labourProof.ID)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, mixedChanged()
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO vendor_order_authorities(order_id,wallet_ref,verification_ref,attestation_ref,approved_by) VALUES($1,$2,$3,$4,$5)`, id, wallet.ID, proof.Verification, proof.ID, actor)
		if err != nil {
			return domainkit.Change{}, err
		}
		_, err = tx.Exec(ctx, `UPDATE vendor_seller_orders SET version=version+1 WHERE id=$1`, id)
		if err != nil {
			return domainkit.Change{}, err
		}
		err = s.orderEvent(ctx, tx, id, quote.Checkout, "AWAITING_PAYMENT", input.Version+1)
		return domainkit.Change{Body: map[string]any{"id": id, "earnings_ready": true, "version": input.Version + 1}, Audit: &audit.Event{Action: "seller.order.earnings", TargetType: "seller_order", TargetID: id}}, err
	})
}

func (s *svc) registerVendorEarnings(ctx context.Context, legal saleScope, workspace, id ids.ID, expires time.Time, amount int64, business, component, mandate string, wallet *earningWallet, proof *financialAttestation, additional ...string) error {
	actor := domainkit.ActorID(ctx)
	unavailable := apperrors.Unavailable("Payment could not verify the earnings account. No payment has been taken.")
	var err error
	role, kind := "VENDOR", "PERSON"
	switch {
	case legal.Requirement == "IDENTITY" && legal.Subject == actor:
	case legal.Requirement == "BUSINESS_REGISTRATION" && legal.Subject == workspace:
		role, kind = "VENDOR_COMPANY", "ORGANIZATION"
		ctx = requestcontext.WithOrganization(ctx, workspace)
	default:
		return staleSale()
	}
	walletKey := "earnings-" + workspace.String()
	if component == "LABOUR" || component == "MANPOWER" || component == "MILESTONE" || component == "DELIVERY" {
		role = "ARTISAN"
		if kind == "ORGANIZATION" {
			role = "SERVICE_COMPANY"
		}
		walletKey = "labour-" + workspace.String()
	}
	entity := s.rt.Cfg.Loader.String("PAYMENT_LEGAL_ENTITY", "cosmicforge-ng")
	*wallet, err = postFinancial[earningWallet](ctx, s.payment, "wallets/ensure", walletKey, map[string]any{
		"domain": "artisan", "account_id": legal.Subject, "role": role, "party_kind": kind, "currency": "NGN", "legal_entity": entity, "registration_ref": "vendor:" + workspace.String(),
	})
	if err != nil {
		return err
	}
	if wallet.ID.ValidateV7() != nil || wallet.Identity.ValidateV7() != nil || wallet.State != "ACTIVE" || wallet.Domain != "artisan" || wallet.Currency != "NGN" || wallet.Entity != entity {
		return unavailable
	}
	*proof, err = postFinancial[financialAttestation](ctx, s.verify, "financial-attestations", "attest-"+legal.LegalProof.String(), map[string]any{
		"verification_id": legal.LegalProof, "financial_identity_id": wallet.Identity, "wallet_id": wallet.ID,
	})
	if err != nil {
		return err
	}
	if proof.ID.ValidateV7() != nil || proof.Verification != legal.LegalProof || proof.Identity != wallet.Identity || proof.State != "ATTESTED" || proof.Expires.Before(expires) {
		return unavailable
	}

	authority, err := postFinancial[orderAuthority](ctx, s.payment, "beneficiary-authorities", "order-"+id.String(), map[string]any{
		"authority_id": id, "wallet_id": wallet.ID, "domain": "artisan", "role": role, "business_ref": business, "legal_party_ref": "artisan:" + legal.Subject.String(),
		"currency": "NGN", "legal_entity": entity, "components": append([]string{component}, additional...), "evidence_ref": proof.ID.String(), "mandate_ref": mandate, "max_minor": amount, "expires_at": proof.Expires,
	})
	if err != nil {
		return err
	}
	if authority.ID != id || authority.Wallet != wallet.ID || authority.Business != business || authority.Maximum != amount || authority.Role != role {
		return unavailable
	}
	return nil
}
