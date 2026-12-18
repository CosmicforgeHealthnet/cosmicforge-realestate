package customer

import (
	"context"
	"net/http"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func (s *svc) warrantyResponse(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in domainkit.ServiceWarrantyAction
	var env struct {
		Data domainkit.ServiceWarrantyReceipt
	}
	pre := func(ctx context.Context) error {
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Warranty service unavailable.")
		}
		actor := domainkit.ActorID(ctx)
		if in.Action == "submit" {
			if in.Media == nil || in.Media.ValidateV7() != nil {
				return apperrors.InvalidRequest("Choose scanned evidence for this claim.")
			}
			file, e := s.rt.MediaMetadata(ctx, *in.Media)
			if e != nil {
				return e
			}
			if file.ID != *in.Media || file.OwnerID != actor || file.OwnerDomain != "marketplace" || !slices.Contains([]string{"ACCOUNT", "USER"}, file.OwnerType) || file.Status != "READY" || file.ScanStatus != "CLEAN" || !slices.Contains([]string{"PRIVATE", "DOMAIN_RESTRICTED", "ADMIN_RESTRICTED"}, file.Classification) {
				return apperrors.PermissionDenied("Choose private, scanned evidence belonging to this account.")
			}
		}
		path := "/internal/v1/vendor-artisan/service-warranties/" + id.String() + "/actions"
		key := security.SHA256Hex([]byte(actor.String() + ":" + path + ":" + r.Header.Get("Idempotency-Key")))
		if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: path, Body: in, IdempotencyKey: key}, &env); e != nil {
			return httpx.ToAppError(e)
		}
		d := env.Data
		valid := d.Warranty == id && d.ID.ValidateV7() == nil
		switch in.Action {
		case "submit":
			valid = valid && d.State == "SUBMITTED" && d.Version == 1 && d.ID != id
		case "accept_claim", "appeal":
			valid = valid && in.Claim != nil && d.ID == *in.Claim && d.Version == in.ClaimVersion+1 && d.State == map[string]string{"appeal": "APPEALED", "accept_claim": "ACCEPTED"}[in.Action]
		case "approve", "transfer", "cancel_transfer", "decline":
			valid = valid && d.ID == id && d.Version == in.Version+1 && (d.State == "ACTIVE" || in.Action == "decline" && d.State == "DECLINED")
		default:
			valid = false
		}
		if !valid {
			return apperrors.Unavailable("The warranty response could not be confirmed.")
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "service_warranty.respond", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: env.Data, Audit: &audit.Event{Action: "service_warranty." + in.Action, TargetType: "service_warranty", TargetID: id}}, nil
	})
}
