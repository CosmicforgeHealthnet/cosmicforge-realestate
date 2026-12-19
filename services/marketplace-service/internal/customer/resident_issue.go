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

func (s *svc) residentIssue(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	occupancy, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in domainkit.ResidentIssue
	var receipt domainkit.ResidentIssueReceipt
	pre := func(ctx context.Context) error {
		if !in.Valid() {
			return apperrors.InvalidRequest("Choose a current tenancy or checked-in stay and describe the repair.")
		}
		actor := domainkit.ActorID(ctx)
		path := "/resident-issues/" + occupancy.String()
		key := security.SHA256Hex([]byte(actor.String() + ":" + path + ":" + r.Header.Get(requestcontext.HeaderIdempotencyKey)))
		if err := s.rt.CallOwner(ctx, actor, http.MethodPost, path, key, in, &receipt); err != nil {
			return err
		}
		if receipt.ID.ValidateV7() != nil || receipt.Reference != in.Reference || receipt.Receipt != in.Fingerprint(actor, occupancy) || receipt.Status != "RECEIVED" {
			return apperrors.Conflict("RESIDENT_RECEIPT_MISMATCH", "Refresh the report receipt.")
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "resident.issue", &in, pre, func(context.Context, pgx.Tx) (domainkit.Change, error) {
		response := map[string]any{"issue_ref": in.Reference, "request_id": receipt.ID, "submission_status": receipt.Status}
		if in.Priority == "EMERGENCY" {
			response["safety_notice"] = "For immediate danger, call local emergency services. This report does not dispatch emergency assistance."
		}
		return domainkit.Change{Status: http.StatusAccepted, Body: response, Audit: &audit.Event{Action: "resident.issue", TargetType: "maintenance_request", TargetID: receipt.ID}}, nil
	})
}
