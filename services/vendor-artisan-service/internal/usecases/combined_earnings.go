package usecases

import (
	"context"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A seller cannot register a separate company's wallet or act for its
// owner. The payment authority belongs to this booking and this buyer's
// accepted price alone.
func (s *svc) installationEarnings(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Booking ids.ID `json:"booking_id"`
		Digest  string `json:"terms_digest"`
		Net     int64  `json:"net_minor"`
	}
	var q domainkit.CommerceQuote
	var checks saleChecks
	var workspace, hold, acceptance ids.ID
	var expires time.Time
	var wallet earningWallet
	var proof financialAttestation
	var scope saleScope
	pre := func(ctx context.Context) error {
		if e := requireStaffStepUp(ctx, s.rt.Pool); e != nil {
			return e
		}
		if s.payment == nil || s.verify == nil || input.Net <= 0 || input.Booking.ValidateV7() != nil || len(input.Digest) != 64 {
			return mixedChanged()
		}
		e := s.rt.Pool.QueryRow(ctx, `SELECT q.snapshot,a.installer,x.hold_id,o.acceptance_ref,o.expires_at,x.service_scope
 FROM provider_mixed_checkouts x JOIN vendor_commerce_quotes q ON q.id=x.quote_id
 JOIN provider_package_partner_status a ON a.package_id=x.package_id JOIN provider_workspaces w ON w.id=a.installer AND w.created_by=a.installer_owner
 JOIN vendor_seller_orders o ON o.id=x.order_id JOIN vendor_checkout_holds h ON h.id=x.hold_id
 WHERE q.checkout_ref=$1 AND a.installer_owner=$2 AND x.booking_id=$3 AND a.terms_digest=$4 AND x.labour_minor-x.labour_fee_minor=$5
 AND x.wallet_ref IS NULL AND a.state='ACCEPTED' AND w.closed_at IS NULL
 AND h.state='HELD' AND o.state='AWAITING_PAYMENT' AND o.expires_at>clock_timestamp()`, id, domainkit.ActorID(ctx), input.Booking, input.Digest, input.Net).Scan(&q, &workspace, &hold, &acceptance, &expires, &scope)
		if e != nil {
			return mixedError(e)
		}
		if q.Visit == nil || q.Visit.Partnership == nil || q.Visit.Partnership.Digest != input.Digest || q.Visit.Booking != input.Booking || scope.Workspace != workspace {
			return mixedChanged()
		}
		checks, e = s.verifySale(ctx, q)
		if e != nil {
			return e
		}
		current, e := getBookingScope(ctx, s.rt.Pool, q.Visit.Terms.Service.ID, q.Visit.Terms.Service.Version, false)
		if e != nil {
			return e
		}
		if current != scope {
			return mixedChanged()
		}
		return s.registerVendorEarnings(ctx, scope, workspace, input.Booking, expires, input.Net, "commerce:"+id.String(), "LABOUR", acceptance.String(), &wallet, &proof)
	}
	s.rt.CommandWithPre(w, r, "combined.installation_earnings", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		actor := domainkit.ActorID(ctx)
		var locked ids.ID
		e := tx.QueryRow(ctx, `SELECT x.hold_id FROM provider_mixed_checkouts x JOIN vendor_checkout_holds h ON h.id=x.hold_id JOIN vendor_seller_orders o ON o.id=x.order_id
 JOIN provider_package_partners a ON a.package_id=x.package_id AND a.installer_owner=$2
 WHERE x.hold_id=$1 AND x.booking_id=$3 AND o.acceptance_ref=$4 AND x.labour_minor-x.labour_fee_minor=$5
 AND h.state='HELD' AND o.state='AWAITING_PAYMENT' AND o.expires_at>clock_timestamp() AND x.wallet_ref IS NULL
 FOR UPDATE OF h,o,x`, hold, actor, input.Booking, acceptance, input.Net).Scan(&locked)
		if e != nil {
			return domainkit.Change{}, mixedError(e)
		}
		if e = verifyHeldSale(ctx, tx, q, locked, checks, expires); e != nil {
			return domainkit.Change{}, e
		}
		if _, e = tx.Exec(ctx, "UPDATE provider_mixed_checkouts SET wallet_ref=$2,attestation_ref=$3 WHERE booking_id=$1", input.Booking, wallet.ID, proof.ID); e != nil {
			return domainkit.Change{}, e
		}
		if _, e = tx.Exec(ctx, "INSERT INTO provider_installation_authorities(booking_id,package_id,approved_by,verification_ref) VALUES($1,$2,$3,$4)", input.Booking, q.Visit.Package, actor, proof.Verification); e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Body: map[string]any{"booking_id": input.Booking, "earnings_ready": true}, Audit: &audit.Event{Action: "combined.installation_earnings", TargetType: "service_booking", TargetID: input.Booking}}, nil
	})
}
