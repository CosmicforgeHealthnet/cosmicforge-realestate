package businesshttp

import (
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Reauthorize both the organisation and the individual property before each
// private read and submission. Only the signed account identifies the author.
func (h *Handler) supplyFeedback(w http.ResponseWriter, r *http.Request) {
	ctx, rec, ok := h.supplyVisitScope(w, r)
	if !ok {
		return
	}
	var in *domainkit.SupplyFeedbackInput
	var key, email string
	status := 200
	if r.Method == "POST" {
		in = &domainkit.SupplyFeedbackInput{}
		if !decode(w, r, in) {
			return
		}
		k := r.Header.Get("Idempotency-Key")
		if len(k) < 8 || len(k) > 128 {
			reply(w, r, 0, nil, domainkit.SupplyConflict())
			return
		}
		actor := domainkit.ActorID(ctx)
		if err := h.Auth.Service.Pool.QueryRow(ctx, "SELECT email FROM business_accounts WHERE id=$1", actor).Scan(&email); err != nil {
			reply(w, r, 0, nil, err)
			return
		}
		key = security.SHA256Hex([]byte(rec.Principal.String() + "|" + actor.String() + "|feedback|" + rec.Order.ID.String() + "|" + k))
		status = 202
	}
	v, err := rec.Order.VisitFeedback(ctx, h.Suppliers, in, email, key)
	reply(w, r, status, v, err)
}
