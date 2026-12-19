package commands

import (
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/go-chi/chi/v5"
)

func (m *Module) supplyFeedback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "private, no-store")
	mandate, e := ids.ParseV7(chi.URLParam(r, "id"))
	cmd, ce := ids.ParseV7(chi.URLParam(r, "command_id"))
	if e != nil || ce != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Canonical mandate and command IDs required."))
		return
	}
	c, e := m.own(ctx, cmd)
	if e == nil && (c.MandateID != mandate || c.Action != domainkit.ManagedService || c.State != "COMMITTED") {
		e = apperrors.NotFound("SUPPLY_NOT_FOUND", "No matching service command.")
	}
	if e == nil {
		e = m.currentSupply(ctx, c)
	}
	if e == nil {
		if m.stepUp == nil {
			e = apperrors.Unavailable("Step-up is not configured.")
		} else {
			e = m.stepUp(ctx)
		}
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	view, e := m.supplyView(ctx, c)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if view.State != "ACCEPTED" || view.Provider == nil || view.Provider.Command != cmd || m.supply == nil {
		domainkit.Fail(w, r, domainkit.SupplyConflict())
		return
	}
	target := domainkit.SupplyFeedbackTarget{Command: cmd, Request: view.Provider.ID, Digest: c.Digest}
	status := 200
	var email, key string
	var in *domainkit.SupplyFeedbackInput
	if r.Method == "POST" {
		in = &domainkit.SupplyFeedbackInput{}
		if !decode(w, r, in) {
			return
		}
		k := r.Header.Get("Idempotency-Key")
		if len(k) < 8 || len(k) > 128 {
			domainkit.Fail(w, r, domainkit.SupplyConflict())
			return
		}
		if e = m.rt.Pool.QueryRow(ctx, "SELECT email FROM domain_accounts WHERE id=$1 AND status='ACTIVE'", c.ActorAccountID).Scan(&email); e != nil {
			domainkit.Fail(w, r, apperrors.PermissionDenied("Confirm your manager account email."))
			return
		}
		key = security.SHA256Hex([]byte(c.ActorAccountID.String() + "|feedback|" + cmd.String() + "|" + k))
		status = 202
	}
	v, e := target.Send(ctx, m.supply, domainkit.SupplyPrefix+"/"+cmd.String()+"/manager-feedback", in, email, key)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if e = m.currentSupply(ctx, c); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, status, v)
}
