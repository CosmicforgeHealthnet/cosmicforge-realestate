package usecases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

// Resolve only a photograph already attached to this buyer's visit.
// Never store a signed URL in a booking, replay record or event.
func (s *svc) visitEvidence(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input domainkit.VisitPhoto
	if err = httpx.DecodeJSON(w, r, &input, 1024); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	actor := domainkit.ActorID(ctx)
	if !signedBuyer(ctx, actor) || input.Index < 0 || input.Index >= 8 || input.Version < 1 {
		domainkit.Fail(w, r, missingBooking())
		return
	}
	var media ids.ID
	err = s.rt.Pool.QueryRow(ctx, `SELECT e.media_id FROM artisan_visit_evidence e JOIN artisan_service_bookings b ON b.id=e.booking_id
 JOIN vendor_product_uploads u ON u.media_id=e.media_id AND u.booking_id=b.id
 WHERE b.id=$1 AND b.buyer_ref=$2`+marketplaceBooking+`AND b.state='CONFIRMED' AND e.version=$3 AND u.purpose IN ('SERVICE_BEFORE','SERVICE_AFTER','SERVICE_CHANGE','SERVICE_DURING')
 ORDER BY e.media_id LIMIT 1 OFFSET $4`, id, actor, input.Version, input.Index).Scan(&media)
	if errors.Is(err, pgx.ErrNoRows) {
		domainkit.Fail(w, r, missingBooking())
		return
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	receipt := ids.New()
	link, err := s.visitLink(ctx, media, "BUYER "+id.String()+" "+receipt.String())
	if err == nil {
		err = s.recordVisitRead(ctx, visitRead{scope: "BUYER", caller: platform.MarketplaceService, booking: id, media: media, actor: actor, version: input.Version, index: input.Index}, receipt, link)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, link)
}

func (s *svc) visitLink(ctx context.Context, media ids.ID, purpose string) (domainkit.VisitLink, error) {
	if s.rt.Media == nil {
		return domainkit.VisitLink{}, apperrors.Unavailable("Media unavailable.")
	}
	var out struct {
		Data struct {
			Media   ids.ID    `json:"media_id"`
			Method  string    `json:"method"`
			URL     string    `json:"url"`
			Expires time.Time `json:"expires_at"`
		}
	}
	// Media accepts the owning service principal. Keep the buyer binding in
	// the booking query and correlate the Media audit record to that booking.
	mediaCtx := requestcontext.WithActor(ctx, requestcontext.Actor{})
	err := s.rt.Media.Do(mediaCtx, httpx.Request{Method: "POST", Path: "/internal/v1/media/" + media.String() + "/download-url", Body: map[string]string{"purpose": purpose}}, &out)
	if err != nil {
		return domainkit.VisitLink{}, httpx.ToAppError(err)
	}
	link := domainkit.VisitLink{URL: out.Data.URL, Expires: out.Data.Expires}
	if out.Data.Media != media || out.Data.Method != "GET" || !link.Valid(s.rt.Now()) {
		return domainkit.VisitLink{}, apperrors.Unavailable("Invalid evidence link.")
	}
	return link, nil
}
