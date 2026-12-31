package businesshttp

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/portfolio"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type offerFilesKey struct{}

// offerFiles are the pictures and plans that m names.
func offerFiles(m map[string]any) ([]ids.ID, error) {
	var out []ids.ID
	raw, _ := json.Marshal(m["media"])
	if err := json.Unmarshal(raw, &out); err != nil || len(out) > 40 || slices.ContainsFunc(out, func(id ids.ID) bool { return id.ValidateV7() != nil }) {
		return nil, apperrors.InvalidRequest("media: name up to 40 files by their ids.")
	}
	return out, nil
}

func offerGoesOut(stage string) bool {
	return stage == "before:SUBMIT" || stage == "before:PUBLISH" || stage == "before:RESUME"
}

// offerFilesReady lets an offer name only files of the company, and lets
// Marketplace read them before customers see the offer.
func offerFilesReady(ctx context.Context, h *Handler, _ *opsDomain, rec *OpsRecord, stage string, create *OpsRecordCreate, cmd *OpsRecordTransition) (context.Context, error) {
	var scope ids.ID
	var given map[string]any
	var known []ids.ID
	if create != nil {
		given = create.Attributes
		if create.ScopeID != nil {
			scope = *create.ScopeID
		}
	} else {
		given, scope = cmd.Attributes, rec.ScopeID
		known, _ = offerFiles(attr(rec))
	}
	files := known
	if _, changed := given["media"]; changed {
		var err error
		if files, err = offerFiles(given); err != nil {
			return ctx, err
		}
	} else if !offerGoesOut(stage) {
		return ctx, nil
	}
	if h.Media == nil {
		return ctx, apperrors.Unavailable("Pictures cannot be checked at the moment.")
	}
	t, err := h.load(ctx, h.Auth.Service.Pool)
	if err != nil {
		return ctx, err
	}
	for _, id := range files {
		m, err := h.Media.Get(ctx, id)
		if err != nil {
			return ctx, httpx.ToAppError(err)
		}
		// A colleague's own upload was checked when the colleague added it.
		mine := mediaOwned(m, t, portfolio.Node{ID: scope}) || slices.Contains(known, id) && m.OwnerDomain == string(platform.DomainBusinessOperations)
		if m.ID != id || !mine || m.Class != "IMAGE" && m.Class != "DOCUMENT" {
			return ctx, apperrors.Unprocessable("MEDIA_NOT_USABLE", "File "+id.String()+" is not a picture or plan of the company.")
		}
		if !offerGoesOut(stage) {
			continue
		}
		if m.Status != "READY" {
			return ctx, apperrors.Conflict("MEDIA_NOT_READY", "File "+id.String()+" is "+m.Status+"; wait until it was scanned.")
		}
		if m.Classification == "PUBLIC" {
			continue
		}
		sharer, ok := h.Media.(media.Sharer)
		if !ok {
			return ctx, apperrors.Unavailable("Pictures cannot be shared at the moment.")
		}
		if err = sharer.Share(ctx, m, platform.MarketplaceService); err != nil {
			return ctx, httpx.ToAppError(err)
		}
	}
	return context.WithValue(ctx, offerFilesKey{}, files), nil
}

// offerFilesUnchanged compares the locked offer with what was checked.
func offerFilesUnchanged(ctx context.Context, m map[string]any) error {
	files, err := offerFiles(m)
	if err != nil {
		return err
	}
	if checked, _ := ctx.Value(offerFilesKey{}).([]ids.ID); !slices.Equal(checked, files) {
		return apperrors.Conflict("VERSION_CONFLICT", "The pictures of the offer changed; read it again.")
	}
	return nil
}
