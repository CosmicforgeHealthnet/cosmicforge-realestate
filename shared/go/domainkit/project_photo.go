package domainkit

import (
	"context"
	"encoding/hex"
	"time"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// ProjectPhoto identifies an ordinal within one submitted report's before
// or after set. Clients cannot supply a raw media identifier.
type ProjectPhoto struct {
	Request ids.ID `json:"request_id"`
	Booking ids.ID `json:"booking_id"`
	Digest  string `json:"report_digest"`
	Phase   string `json:"phase"`
	Index   int    `json:"index"`
}

func (p ProjectPhoto) Valid() bool {
	_, e := hex.DecodeString(p.Digest)
	return p.Request.ValidateV7() == nil && p.Booking.ValidateV7() == nil && len(p.Digest) == 64 && e == nil && (p.Phase == "BEFORE" || p.Phase == "AFTER") && p.Index >= 0 && p.Index < 8
}

type ProjectPhotoScope struct {
	Photo ProjectPhoto `json:"photo"`
	Grant *ids.ID      `json:"grant_id,omitempty"`
	// Accepted is the word of the property source that it accepted the works.
	// Their contract ended with that, and the photographs stay readable.
	Accepted bool `json:"accepted,omitempty"`
}

// Only the current property source may attach a grant ID. The inspector
// path deliberately carries no source grant and requires the delegated actor.
func (p ProjectPhoto) Read(ctx context.Context, provider *httpx.Client, receipt *ProjectReceipt, now func() time.Time) (VisitLink, error) {
	var env struct {
		Data struct {
			Photo ProjectPhoto `json:"photo"`
			Link  VisitLink    `json:"link"`
		}
	}
	denied := apperrors.NotFound("PROJECT_PHOTO_NOT_FOUND", "No matching project photograph.")
	if !p.Valid() {
		return VisitLink{}, denied
	}
	scope := ProjectPhotoScope{Photo: p}
	if receipt != nil {
		h := receipt.Handover
		if receipt.Acceptance != nil || h.State != "APPROVED" || h.Digest != h.ComputeDigest() || h.Outcome.Grant.ValidateV7() != nil {
			return VisitLink{}, denied
		}
		for _, x := range h.Outcome.Lines {
			if p.Request == x.Request && x.Booking != nil && p.Booking == *x.Booking && p.Digest == x.Evidence {
				scope.Grant, scope.Accepted = &h.Outcome.Grant, receipt.AcceptedAt != nil
				break
			}
		}
		if scope.Grant == nil {
			return VisitLink{}, denied
		}
	}
	if provider == nil {
		return VisitLink{}, apperrors.Unavailable("Project evidence unavailable.")
	}
	if e := provider.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/project-supply/evidence", Body: scope}, &env); e != nil {
		return VisitLink{}, httpx.ToAppError(e)
	}
	if env.Data.Photo != p || !env.Data.Link.Valid(now()) {
		return VisitLink{}, apperrors.Unavailable("Invalid evidence link.")
	}
	return env.Data.Link, nil
}
