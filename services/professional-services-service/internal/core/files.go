package core

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// File is what Media & Document knows about a scanned file. Its digest was
// computed there from the bytes, never taken from a client.
type File struct {
	ID          ids.ID `json:"media_id"`
	OwnerDomain string `json:"owner_domain"`
	OwnerID     ids.ID `json:"owner_id"`
	MIME        string `json:"mime_type"`
	Size        int64  `json:"size_bytes"`
	SHA256      string `json:"checksum_sha256"`
	Status      string `json:"status"`
	Scan        string `json:"scan_status"`
}

// ErrFile refuses a file without telling whether it exists.
var ErrFile = Bad("EVIDENCE_NOT_FOUND", "That file is not one you uploaded here, or it is not ready.")

// File reads a scanned file that domain and one of owners hold.
func (c *C) File(id ids.ID, domain platform.Domain, owners ...ids.ID) (File, error) {
	f, err := c.fileAsIs(id)
	if err != nil {
		return f, err
	}
	for _, o := range owners {
		if !o.IsZero() && f.OwnerDomain == string(domain) && f.OwnerID == o {
			return f, nil
		}
	}
	return File{}, ErrFile
}

func (c *C) fileAsIs(id ids.ID) (File, error) {
	var f File
	err := c.E.Call(c, Remote{Client: c.E.RT.Media, Name: "Media & Document", Method: http.MethodGet, Path: "/internal/v1/media/" + url.PathEscape(id.String()), Actor: c.P.Account}, &f)
	var re *httpx.RemoteError
	if errors.As(err, &re) && re.Status == http.StatusNotFound {
		return f, ErrFile
	}
	if err != nil {
		return f, httpx.ToAppError(err)
	}
	if f.ID != id || f.Status != "READY" || f.Scan != "CLEAN" || len(f.SHA256) != 64 {
		return f, ErrFile
	}
	return f, nil
}

// Unchanged re-reads a file and compares it with the recorded digest.
func (c *C) Unchanged(id ids.ID, sha256 string) error {
	f, err := c.fileAsIs(id)
	if errors.Is(err, ErrFile) {
		return Refuse("EVIDENCE_UNAVAILABLE", "A file is no longer available from its owner.")
	}
	if err == nil && f.SHA256 != sha256 {
		err = Refuse("EVIDENCE_CHANGED", "A file differs from the version on record.")
	}
	return err
}

// Link is a short-lived download address.
type Link struct {
	URL       string    `json:"url"`
	Method    string    `json:"method"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Download asks Media for a short-lived address. The caller has already
// decided access; Media decides again for this service.
func (c *C) Download(ctx context.Context, id ids.ID, purpose string) (Link, error) {
	var l Link
	err := c.E.Call(ctx, Remote{Client: c.E.RT.Media, Name: "Media & Document", Method: http.MethodPost, Path: "/internal/v1/media/" + url.PathEscape(id.String()) + "/download-url", Body: map[string]string{"purpose": purpose}, Actor: c.P.Account}, &l)
	if err != nil {
		return l, httpx.ToAppError(err)
	}
	return l, nil
}
