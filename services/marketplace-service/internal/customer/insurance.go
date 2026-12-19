package customer

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func (s *svc) insurance(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.deps.Artisans == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Provider case history unavailable."))
			return
		}
		var report domainkit.IncidentReport
		var claim domainkit.InsuranceClaim
		var update domainkit.ClaimEvidence
		var work domainkit.ClaimWorkResponse
		var body any = &report
		var id ids.ID
		var files = &report.Files
		path := "/internal/v1/vendor-artisan/"
		switch action {
		case "complaints", "incidents":
			path += action
		case "claims":
			path += "insurance/claims"
			body, files = &claim, &claim.Files
		default:
			var e error
			if id, e = pathID(r); e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			path += "insurance/claims/" + id.String()
			if action == "read" {
				var out struct{ Data json.RawMessage }
				if e = s.deps.Artisans.Do(r.Context(), httpx.Request{Method: "GET", Path: path}, &out); e != nil {
					domainkit.Fail(w, r, httpx.ToAppError(e))
					return
				}
				var c domainkit.ClaimReceipt
				if json.Unmarshal(out.Data, &c) != nil || c.ID != id {
					domainkit.Fail(w, r, apperrors.Unavailable("Unexpected claim reference."))
					return
				}
				w.Header().Set("Cache-Control", "private, no-store")
				domainkit.Data(w, 200, out.Data)
				return
			}
			path += "/" + action
			body, files = &update, &update.Files
			if action == "work-response" {
				body = &work
			}
		}
		var env struct{ Data domainkit.ClaimReceipt }
		pre := func(ctx context.Context) error {
			actor := domainkit.ActorID(ctx)
			if len(*files) > 8 {
				return apperrors.InvalidRequest("Choose at most eight evidence files.")
			}
			for i, media := range *files {
				if media.ValidateV7() != nil || slices.Contains((*files)[:i], media) {
					return apperrors.InvalidRequest("Choose distinct evidence files.")
				}
				f, err := s.rt.MediaMetadata(ctx, media)
				if err != nil {
					return err
				}
				if f.ID != media || f.OwnerID != actor || f.OwnerDomain != "marketplace" || !slices.Contains([]string{"ACCOUNT", "USER"}, f.OwnerType) || f.Status != "READY" || f.ScanStatus != "CLEAN" || !slices.Contains([]string{"PRIVATE", "DOMAIN_RESTRICTED"}, f.Classification) || !slices.Contains([]string{"IMAGE", "DOCUMENT", "VIDEO"}, f.Class) {
					return apperrors.PermissionDenied("Choose private, scanned evidence belonging to this account.")
				}
			}
			key := security.SHA256Hex([]byte(actor.String() + ":" + path + ":" + r.Header.Get("Idempotency-Key")))
			if err := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: path, Body: body, IdempotencyKey: key}, &env); err != nil {
				return httpx.ToAppError(err)
			}
			if action == "work-response" && (env.Data.Version != work.Version+1 || !((work.Action == "CONFIRM" && env.Data.State == "FULFILLED") || (work.Action == "DISPUTE" && env.Data.State == "DISPUTED"))) {
				return apperrors.Unavailable("Unexpected work confirmation.")
			}
			if env.Data.ID.ValidateV7() != nil || id != ids.Nil && env.Data.ID != id || env.Data.Version < 1 || env.Data.State == "" {
				return apperrors.Unavailable("Unexpected claim reference.")
			}
			return nil
		}
		name := "insurance." + strings.ReplaceAll(action, "-", "_")
		s.rt.CommandWithPre(w, r, name, body, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			return domainkit.Change{Status: 202, Body: env.Data, Audit: &audit.Event{Action: name, TargetType: "provider_case", TargetID: env.Data.ID}}, nil
		})
	}
}
