package usecases

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/jackc/pgx/v5"
)

func validSiteAppointment(site *domainkit.SiteDelivery, mode string, start, end, now time.Time) bool {
	if !site.Consent || site.Payer != "VENDOR" || !jobText(site.Instructions) || strings.ContainsRune(site.Instructions, 0) || len(site.Instructions) > 500 ||
		site.Start.Before(start) || site.End.After(end) || !site.End.After(site.Start) || !site.End.After(now) || site.End.After(now.Add(30*24*time.Hour)) {
		return false
	}
	if site.Loading != "VENDOR" && !(mode == "KARRYAM" && site.Loading == "CARRIER") {
		return false
	}
	return site.Unloading == "VENDOR" || site.Unloading == "RECIPIENT" || mode == "KARRYAM" && site.Unloading == "CARRIER"
}

func (s *svc) deliveryInstructions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	if err = requireStaffStepUp(ctx, s.rt.Pool); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var out struct {
		Instructions string    `json:"instructions"`
		Expires      time.Time `json:"expires_at"`
	}
	err = s.rt.Pool.QueryRow(ctx, `SELECT i.instructions,i.expires_at FROM vendor_delivery_instructions i
 JOIN vendor_transport_jobs j ON j.shipment_id=i.shipment_id AND j.state IN ('BOOKED','DISPATCHED')
 JOIN vendor_shipments sh ON sh.id=i.shipment_id AND sh.state='PACKED'
 JOIN vendor_seller_orders o ON o.id=sh.order_id AND o.state IN ('PAID','PARTIAL')
 JOIN provider_workspaces w ON w.id=o.workspace_id AND w.closed_at IS NULL
 JOIN provider_workspace_memberships m ON m.workspace_id=w.id AND m.membership='OWNER' AND m.account_id=w.created_by
 WHERE i.shipment_id=$1 AND w.created_by=$2 AND i.expires_at>clock_timestamp()`, id, domainkit.ActorID(ctx)).Scan(&out.Instructions, &out.Expires)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("SITE_INSTRUCTIONS_UNAVAILABLE", "No available instructions for this booking.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, 200, out)
}
