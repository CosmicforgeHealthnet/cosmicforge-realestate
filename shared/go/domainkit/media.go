package domainkit

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// MediaRef is the Media & Document metadata a domain service checks before
// it cites a file as evidence; bytes never pass through the domain service.
type MediaRef struct {
	ID          ids.ID `json:"media_id"`
	OwnerDomain string `json:"owner_domain"`
	OwnerType   string `json:"owner_type"`
	OwnerID     ids.ID `json:"owner_id"`
	Class       string `json:"media_class"`
	Status      string `json:"status"`
	ScanStatus  string `json:"scan_status"`
}

// MediaMetadata reads one file's metadata from media-document-service.
// Media answers 404 for a file this service may not see.
func (rt *Runtime) MediaMetadata(ctx context.Context, id ids.ID) (MediaRef, error) {
	if rt.Media == nil {
		return MediaRef{}, apperrors.Unavailable("Media & Document is not configured; evidence cannot be checked.")
	}
	var env struct {
		Data MediaRef `json:"data"`
	}
	if err := rt.Media.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/media/" + url.PathEscape(id.String())}, &env); err != nil {
		var re *httpx.RemoteError
		if errors.As(err, &re) && re.Status == http.StatusNotFound {
			return MediaRef{}, apperrors.Unprocessable("EVIDENCE_NOT_FOUND", "Evidence "+id.String()+" is not a file you uploaded.")
		}
		return MediaRef{}, httpx.ToAppError(err)
	}
	return env.Data, nil
}

// VerifyEvidence checks that every referenced file is one actor uploaded in
// this service's domain and that Media has finished scanning it (READY).
// Anything else is refused: another party's file, an unknown id, or a file
// still scanning or rejected.
func (rt *Runtime) VerifyEvidence(ctx context.Context, actor ids.ID, media []ids.ID) error {
	seen := map[ids.ID]bool{}
	for _, id := range media {
		if seen[id] {
			continue
		}
		seen[id] = true
		m, err := rt.MediaMetadata(ctx, id)
		if err != nil {
			return err
		}
		if m.OwnerDomain != string(rt.Cfg.Domain) || m.OwnerID != actor {
			return apperrors.Unprocessable("EVIDENCE_NOT_FOUND", "Evidence "+id.String()+" is not a file you uploaded.")
		}
		if m.Status != "READY" {
			return apperrors.Conflict("EVIDENCE_NOT_READY", "Evidence "+id.String()+" is "+m.Status+"; wait until Media has scanned it.")
		}
	}
	return nil
}
