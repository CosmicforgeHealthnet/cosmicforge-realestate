package engagements

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Clients send files for professional work here. Media stores them privately
// for this service, so that no client's own files need to be opened to it.

// UploadInput announces one file.
type UploadInput struct {
	Filename  string `json:"filename" schema:"required,min=1,max=200"`
	MIME      string `json:"mime_type" schema:"required,max=100"`
	SizeBytes int64  `json:"size_bytes" schema:"required,min=1"`
	SHA256    string `json:"checksum_sha256" schema:"required,min=64,max=64"`
	Resumable bool   `json:"resumable"`
}

// Upload is where the client sends the bytes: all at once, or in parts.
type Upload struct {
	MediaID ids.ID            `json:"media_id"`
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
	Parts   *UploadParts      `json:"parts"`
}

// UploadParts is the progress of an upload in parts.
type UploadParts struct {
	PartSizeBytes int64     `json:"part_size_bytes"`
	PartCount     int       `json:"part_count"`
	Received      []int     `json:"received"`
	Next          []PartURL `json:"next"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// PartURL takes one missing part.
type PartURL struct {
	Number    int               `json:"number"`
	SizeBytes int64             `json:"size_bytes"`
	URL       string            `json:"url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expires_at"`
}

// holder owns the uploads of a party; colleagues share those of their
// organisation.
func (p Party) holder() ids.ID {
	switch {
	case p.Domain == "":
		return p.Client
	case !p.Org.IsZero():
		return p.Org
	}
	return p.ID
}

// File reads a scanned file of the party: one uploaded here, or one of its
// own that its service has shared with this one.
func (p Party) File(c *core.C, id ids.ID) (core.File, error) {
	f, err := c.File(id, platform.DomainProfessionalServices, p.holder(), p.ID)
	if errors.Is(err, core.ErrFile) && p.Domain != "" && p.Domain != platform.DomainProfessionalServices {
		return c.File(id, p.Domain, p.ID, p.Org)
	}
	return f, err
}

func media(c *core.C, method, path, key string, body, out any) error {
	err := c.E.Call(c, core.Remote{Client: c.E.RT.Media, Name: "Media & Document", Method: method, Path: "/internal/v1/media/" + path, Key: key, Body: body}, out)
	if err != nil {
		return httpx.ToAppError(err)
	}
	return nil
}

// Keep a delegated upload stable when Media has committed but the client
// or the professional service loses the response. The key must be scoped
// to the actual signed party, including the management mandate.
func mediaIntent(c *core.C, p Party, operation string) string {
	if c.R != nil {
		if key := c.R.Header.Get("Idempotency-Key"); key != "" {
			return "professional:" + security.SHA256Hex([]byte(operation+"|"+p.Name()+"|"+p.Workspace.String()+"|"+key))
		}
	}
	// Private links and legacy callers may have no request key.
	return "professional:" + ids.New().String()
}

// StartUpload reserves a place for one file of the party.
func StartUpload(c *core.C, p Party, in UploadInput) (Upload, error) {
	class := "DOCUMENT"
	switch {
	case strings.HasPrefix(in.MIME, "image/vnd.") || in.MIME == "application/x-step":
		class = "DESIGN_MODEL"
	case strings.HasPrefix(in.MIME, "image/"):
		class = "IMAGE"
	case strings.HasPrefix(in.MIME, "video/"):
		class = "VIDEO"
	}
	body := map[string]any{"owner": map[string]any{"owner_domain": platform.DomainProfessionalServices, "owner_type": "CLIENT", "owner_id": p.holder()}, "media_class": class, "filename": in.Filename, "mime_type": in.MIME, "size_bytes": in.SizeBytes, "checksum_sha256": in.SHA256, "access_classification": "PRIVATE"}
	if class == "DOCUMENT" {
		body["document_type"] = "CLIENT_EVIDENCE"
	}
	if in.Resumable {
		body["resumable"] = true
	}
	var out struct {
		Media  core.File    `json:"media"`
		Upload Upload       `json:"upload"`
		Parts  *UploadParts `json:"parts"`
	}
	if err := media(c, http.MethodPost, "uploads", mediaIntent(c, p, "client-upload"), body, &out); err != nil {
		return Upload{}, err
	}
	out.Upload.MediaID, out.Upload.Parts = out.Media.ID, out.Parts
	return out.Upload, nil
}

// uploadOf finds an upload of the party, whatever its state.
func uploadOf(c *core.C, p Party, id ids.ID) (path string, f core.File, err error) {
	path = url.PathEscape(id.String())
	if err = media(c, http.MethodGet, path, "", nil, &f); err == nil && (f.OwnerDomain != string(platform.DomainProfessionalServices) || f.OwnerID != p.holder()) {
		err = core.Missing("file")
	}
	return path, f, err
}

// NextParts says what has arrived and where the missing parts go.
func NextParts(c *core.C, p Party, id ids.ID) (UploadParts, error) {
	path, _, err := uploadOf(c, p, id)
	if err != nil {
		return UploadParts{}, err
	}
	var out UploadParts
	err = media(c, http.MethodPost, path+"/upload-parts", "", map[string]any{}, &out)
	return out, err
}

// UploadState tells the client to wait for the scan.
type UploadState struct {
	MediaID ids.ID `json:"media_id"`
	Status  string `json:"status"`
}

// FinishUpload tells Media that all bytes were sent. The file can be used
// once Media has scanned it.
func FinishUpload(c *core.C, p Party, id ids.ID) (UploadState, error) {
	path, _, err := uploadOf(c, p, id)
	if err != nil {
		return UploadState{}, err
	}
	var f core.File
	if err = media(c, http.MethodPost, path+"/complete", mediaIntent(c, p, "client-complete:"+id.String()), map[string]any{}, &f); err != nil {
		return UploadState{}, err
	}
	return UploadState{MediaID: id, Status: f.Status}, nil
}

func fileRoutes() []core.Route {
	return core.Tagged("Clients of professionals", slices.Concat(
		BothX("/files", "Start to upload a file for professional work", StartUpload, func(_ *core.C, _ Party, _ UploadInput, u Upload) (Upload, error) { return u, nil }, core.Status(201)),
		Reads("/files/{media_id}/parts", "Parts of my upload that are still missing, with links", func(c *core.C, p Party) (UploadParts, error) { return NextParts(c, p, c.ID("media_id")) }),
		Reads("/files/{media_id}", "Whether my uploaded file has been scanned", func(c *core.C, p Party) (UploadState, error) {
			_, f, err := uploadOf(c, p, c.ID("media_id"))
			return UploadState{c.ID("media_id"), f.Status}, err
		}),
		BothX("/files/{media_id}/complete", "Say that all parts of my file were sent", func(c *core.C, p Party, _ core.None) (UploadState, error) {
			return FinishUpload(c, p, c.ID("media_id"))
		}, func(_ *core.C, _ Party, _ core.None, s UploadState) (UploadState, error) { return s, nil }),
	)...)
}
