package customer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func (s *svc) listingReviews(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if s.deps.Artisans == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Reviews are unavailable."))
			return
		}
		var env struct{ Data json.RawMessage }
		if e = s.deps.Artisans.Do(r.Context(), httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/" + kind + "/" + id.String() + "/reviews"}, &env); e != nil {
			domainkit.Fail(w, r, httpx.ToAppError(e))
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		domainkit.Data(w, 200, env.Data)
	}
}
func (s *svc) feedback(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path := "/internal/v1/vendor-artisan/reviews"
		var input domainkit.FeedbackInput
		var challenge struct {
			Detail string `json:"detail"`
		}
		var body any = &input
		kind := "REVIEW"
		switch action {
		case "report":
			path = "/internal/v1/vendor-artisan/risk/report"
			kind = "REPORT"
		case "challenge":
			id, e := pathID(r)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			path += "/" + id.String() + "/challenge"
			body = &challenge
			kind = "APPEAL"
		}
		var response struct{ Data domainkit.FeedbackReceipt }
		pre := func(ctx context.Context) error {
			if s.deps.Artisans == nil {
				return apperrors.Unavailable("Reviews are unavailable.")
			}
			actor := domainkit.ActorID(ctx)
			var email string
			e := s.rt.Pool.QueryRow(ctx, "SELECT email FROM domain_accounts WHERE id=$1 AND status='ACTIVE'", actor).Scan(&email)
			if errors.Is(e, pgx.ErrNoRows) {
				return apperrors.PermissionDenied("An active customer account is required.")
			}
			if e != nil {
				return e
			}
			payload := body
			if action != "challenge" {
				if len(input.Evidence) > 8 {
					return apperrors.InvalidRequest("Choose at most eight evidence files.")
				}
				for i, id := range input.Evidence {
					if id.ValidateV7() != nil || slices.Contains(input.Evidence[:i], id) {
						return apperrors.InvalidRequest("Choose distinct evidence files.")
					}
					file, e := s.rt.MediaMetadata(ctx, id)
					if e != nil {
						return e
					}
					if file.ID != id || file.OwnerID != actor || file.OwnerDomain != "marketplace" || !slices.Contains([]string{"ACCOUNT", "USER"}, file.OwnerType) || file.Status != "READY" || file.ScanStatus != "CLEAN" || !slices.Contains([]string{"PRIVATE", "DOMAIN_RESTRICTED", "ADMIN_RESTRICTED"}, file.Classification) {
						return apperrors.PermissionDenied("Choose private, scanned evidence belonging to this account.")
					}
				}
				payload = domainkit.BuyerFeedback{FeedbackInput: input, Buyer: actor, EmailHash: security.SHA256Hex([]byte(strings.ToLower(strings.TrimSpace(email))))}
			}
			key := security.SHA256Hex([]byte(actor.String() + ":" + path + ":" + r.Header.Get("Idempotency-Key")))
			if e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: path, Body: payload, IdempotencyKey: key}, &response); e != nil {
				return httpx.ToAppError(e)
			}
			if response.Data.ID.ValidateV7() != nil || response.Data.Kind != kind || response.Data.State != "PENDING" {
				return apperrors.Unavailable("Feedback status unavailable.")
			}
			return nil
		}
		name := "feedback." + action
		s.rt.CommandWithPre(w, r, name, body, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			return domainkit.Change{Status: 202, Body: response.Data, Audit: &audit.Event{Action: name, TargetType: "feedback", TargetID: response.Data.ID}}, nil
		})
	}
}
