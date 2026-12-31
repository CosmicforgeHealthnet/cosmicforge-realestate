package domainkit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// MediaRef is the Media & Document metadata a domain service checks before
// it cites a file as evidence; bytes never pass through the domain service.
type MediaRef struct {
	ID          ids.ID `json:"media_id"`
	OwnerDomain string `json:"owner_domain"`
	OwnerType   string `json:"owner_type"`
	OwnerID     ids.ID `json:"owner_id"`
	Class       string `json:"media_class"`
	// Classification is the access classification (PUBLIC, PRIVATE, ...).
	Classification string `json:"access_classification"`
	Status         string `json:"status"`
	ScanStatus     string `json:"scan_status"`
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
			return MediaRef{}, apperrors.Unprocessable("EVIDENCE_NOT_FOUND", "Evidence "+id.String()+" is not a file of yours that this service may read.")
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
	return rt.verifyEvidence(ctx, actor, media, false)
}

// VerifyScannedEvidence additionally requires the exact Media object and an
// explicit clean verdict. Existing callers retain their previous validation.
func (rt *Runtime) VerifyScannedEvidence(ctx context.Context, actor ids.ID, media []ids.ID) error {
	return rt.verifyEvidence(ctx, actor, media, true)
}

func (rt *Runtime) verifyEvidence(ctx context.Context, actor ids.ID, media []ids.ID, strict bool) error {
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
		if m.OwnerDomain != string(rt.Cfg.Domain) || m.OwnerID != actor || strict && m.ID != id {
			return apperrors.Unprocessable("EVIDENCE_NOT_FOUND", "Evidence "+id.String()+" is not a file of yours that this service may read.")
		}
		if m.Status != "READY" || strict && m.ScanStatus != "CLEAN" {
			return apperrors.Conflict("EVIDENCE_NOT_READY", "Evidence "+id.String()+" is "+m.Status+"; wait until Media has scanned it.")
		}
	}
	return nil
}

// ShareMediaWith lets the named services read a file this service's domain
// owns (a SERVICE grant at Media), keeping its access classification, so the
// file stays private to everyone else. Media replaces the file's grants with
// the given set. Used when evidence is handed to the service that must check
// it (an artisan's completion photo to Individual Owner, a manager's
// evidence to the property source).
func (rt *Runtime) ShareMediaWith(ctx context.Context, id ids.ID, services ...platform.Service) error {
	m, err := rt.MediaMetadata(ctx, id)
	if err != nil {
		return err
	}
	grants := make([]map[string]any, 0, len(services))
	key := "share:" + id.String()
	for _, s := range services {
		grants = append(grants, map[string]any{"grantee_type": "SERVICE", "service": string(s)})
		key += ":" + string(s)
	}
	body := map[string]any{"access_classification": m.Classification, "grants": grants}
	if err := rt.Media.Do(ctx, httpx.Request{Method: http.MethodPut, Path: "/internal/v1/media/" + url.PathEscape(id.String()) + "/access-policy", Body: body,
		IdempotencyKey: key}, nil); err != nil {
		return httpx.ToAppError(err)
	}
	return nil
}

// MediaLink asks Media for a short-lived link to a file this service may
// read. The caller has checked before that its person may see the file.
func (rt *Runtime) MediaLink(ctx context.Context, id ids.ID, purpose string) (json.RawMessage, error) {
	return rt.MediaCopy(ctx, id, purpose, "", "")
}

// MediaCopy is MediaLink to a smaller copy of a picture (THUMBNAIL, SMALL or
// LARGE), or to one that a mark is drawn over. Other files open as they are;
// size and marked in the answer say what the link opens.
func (rt *Runtime) MediaCopy(ctx context.Context, id ids.ID, purpose, size, mark string) (json.RawMessage, error) {
	if rt.Media == nil {
		return nil, apperrors.Unavailable("Media is not configured.")
	}
	ctx = requestcontext.WithOrganization(requestcontext.WithActor(ctx, requestcontext.Actor{}), ids.Nil)
	body := map[string]string{"purpose": purpose}
	if size != "" {
		body["size"] = size
	}
	if mark != "" {
		body["mark"] = mark
	}
	var out struct{ Data json.RawMessage }
	if err := rt.Media.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/media/" + url.PathEscape(id.String()) + "/download-url", Body: body}, &out); err != nil {
		return nil, httpx.ToAppError(err)
	}
	return out.Data, nil
}
