package usecases

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Signed downloads have a short lifetime and cannot be cached in command
// responses. Verify assignment again after the network round trip.
func (s *svc) reviewProductDocument(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input domainkit.ModerationDocument
	if err = httpx.DecodeJSON(w, r, &input, 1024); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if !input.Valid() {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a review version, document type and valid position."))
		return
	}
	ctx := r.Context()
	req := domainkit.ModerationRead{ModerationDocument: input, Reviewer: domainkit.ActorID(ctx)}
	if err = s.canReviewDocument(ctx, id, req); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	upstream := s.deps.Subjects[platform.ArtisanService]
	if upstream == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Provider unavailable."))
		return
	}
	var env struct{ Data domainkit.ModerationLink }
	if err = upstream.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/admin/listings/" + id.String() + "/document", Body: req}, &env); err != nil {
		domainkit.Fail(w, r, httpx.ToAppError(err))
		return
	}
	d := env.Data
	if d.Case != id || d.Receipt.ValidateV7() != nil || d.ModerationRead != req || !d.Link.Valid(s.rt.Now()) {
		domainkit.Fail(w, r, apperrors.Unavailable("Invalid review document receipt."))
		return
	}
	if err = s.canReviewDocument(ctx, id, req); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, d.Link)
}

func (s *svc) canReviewDocument(ctx context.Context, id ids.ID, in domainkit.ModerationRead) error {
	c, e := s.loadCase(ctx, s.rt.Pool, id, false)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return e
	}
	if e != nil || c.State != "IN_REVIEW" || c.Kind != "MODERATION" || c.SourceService != string(platform.ArtisanService) || !strings.HasPrefix(c.SourceReference, "vendor-product:") || c.AssigneeID == nil || *c.AssigneeID != in.Reviewer || c.Version != in.Version {
		return apperrors.NotFound("CASE_NOT_FOUND", "No assigned review at this version.")
	}
	return nil
}
