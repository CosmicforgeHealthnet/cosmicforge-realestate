package customer

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func (s *svc) residentShare(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	request, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	ctx := r.Context()
	actor := domainkit.ActorID(ctx)
	path := "/resident-issues/" + request.String() + "/cost-share"
	var current domainkit.MaintenanceShare
	// This live check precedes even an idempotency replay. A former occupant
	// cannot learn the current offer or prior decisions.
	if e = s.rt.CallOwner(ctx, actor, "GET", path, "", nil, &current); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	changed := apperrors.Conflict("MAINTENANCE_PAYER_CHANGED", "Refresh the current allocation and quote.")
	if !current.Valid(request) || !current.Expires.After(s.rt.Now()) || current.State != "PENDING" && current.State != "ACCEPTED" && current.State != "DECLINED" {
		domainkit.Fail(w, r, changed)
		return
	}
	if r.Method == "GET" {
		domainkit.Data(w, http.StatusOK, current)
		return
	}
	var in domainkit.MaintenanceShareDecision
	var out domainkit.MaintenanceShare
	pre := func(ctx context.Context) error {
		if !in.Valid() || in.Digest != current.Digest || current.State != "PENDING" && current.State != in.Decision {
			return changed
		}
		key := security.SHA256Hex([]byte(actor.String() + ":" + path + ":" + r.Header.Get(requestcontext.HeaderIdempotencyKey)))
		if e := s.rt.CallOwner(ctx, actor, "POST", path, key, in, &out); e != nil {
			return e
		}
		if !out.Valid(request) || out.State != in.Decision || out.Digest != in.Digest {
			return changed
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "resident.share", &in, pre, func(context.Context, pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: map[string]any{"id": out.ID, "digest": out.Digest, "state": out.State}, Audit: &audit.Event{Action: "resident.share", TargetType: "maintenance_request", TargetID: request}}, nil
	})
}
