// Package documents renders PM-generated documents (manager reports, privacy
// exports) as PDF and stores them in the Media service: PM keeps only the
// media reference, Media scans the upload, and downloads are short-lived
// Media URLs.
package documents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Doc is a document to store.
type Doc struct {
	OwnerType    string // Media owner_type, e.g. MANAGER_REPORT
	OwnerID      ids.ID
	DocumentType string
	Title        string
	Filename     string
	Key          string // idempotency key prefix, unique per document
	Body         []byte
}

// Upload stores d in Media (create, PUT the bytes, complete) and returns
// the media id; Media then scans it.
func Upload(ctx context.Context, rt *domainkit.Runtime, d Doc) (ids.ID, error) {
	if rt.Media == nil {
		return ids.ID{}, apperrors.Unavailable("Media is not configured.")
	}
	sum := sha256.Sum256(d.Body)
	var up struct {
		Data struct {
			Media struct {
				MediaID ids.ID `json:"media_id"`
			} `json:"media"`
			Upload struct {
				URL     string            `json:"url"`
				Method  string            `json:"method"`
				Headers map[string]string `json:"headers"`
			} `json:"upload"`
		} `json:"data"`
	}
	if err := rt.Media.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/media/uploads", IdempotencyKey: d.Key, Body: map[string]any{
		"owner":       map[string]any{"owner_domain": platform.DomainPropertyManager, "owner_type": d.OwnerType, "owner_id": d.OwnerID},
		"media_class": "DOCUMENT", "filename": d.Filename, "mime_type": "application/pdf", "size_bytes": len(d.Body),
		"checksum_sha256": hex.EncodeToString(sum[:]), "access_classification": "PRIVATE", "document_type": d.DocumentType, "title": d.Title}}, &up); err != nil {
		return ids.ID{}, err
	}
	method := up.Data.Upload.Method
	if method == "" {
		method = http.MethodPut
	}
	req, err := http.NewRequestWithContext(ctx, method, up.Data.Upload.URL, bytes.NewReader(d.Body))
	if err != nil {
		return ids.ID{}, err
	}
	for k, v := range up.Data.Upload.Headers {
		req.Header.Set(k, v)
	}
	req.ContentLength = int64(len(d.Body))
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return ids.ID{}, err
	}
	_, _ = io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode >= 300 {
		return ids.ID{}, fmt.Errorf("document upload: storage answered %d", res.StatusCode)
	}
	media := up.Data.Media.MediaID
	if err = rt.Media.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/media/" + media.String() + "/complete", IdempotencyKey: d.Key + ":complete"}, nil); err != nil {
		return ids.ID{}, err
	}
	return media, nil
}

// Scanned reports READY or FAILED once Media has decided on media; while the
// scan is pending it returns an error (the caller retries).
func Scanned(ctx context.Context, rt *domainkit.Runtime, media ids.ID) (string, error) {
	meta, err := rt.MediaMetadata(ctx, media)
	if err != nil {
		return "", err
	}
	switch meta.Status {
	case "READY":
		return "READY", nil
	case "REJECTED", "QUARANTINED", "DELETED":
		return "FAILED", nil
	}
	return "", fmt.Errorf("document %s is %s", media, meta.Status)
}

// DownloadURL issues a short-lived Media download URL.
func DownloadURL(ctx context.Context, rt *domainkit.Runtime, media ids.ID, purpose string) (map[string]any, error) {
	if rt.Media == nil {
		return nil, apperrors.Unavailable("Media is not configured.")
	}
	var out struct {
		Data map[string]any `json:"data"`
	}
	if err := rt.Media.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/media/" + media.String() + "/download-url", Body: map[string]any{"purpose": purpose}}, &out); err != nil {
		return nil, httpx.ToAppError(err)
	}
	return out.Data, nil
}

// Wrap breaks s into indented lines of at most n bytes.
func Wrap(s string, n int) []string {
	var out []string
	for len(s) > n {
		out = append(out, "  "+s[:n])
		s = s[n:]
	}
	return append(out, "  "+s)
}

// RenderPDF lays text lines out as a minimal PDF 1.4 document (Helvetica,
// A4, 60 lines per page). Non-ASCII characters are replaced.
func RenderPDF(lines []string) []byte {
	const perPage = 60
	clean := func(s string) string {
		var b strings.Builder
		for _, r := range s {
			switch {
			case r == '(' || r == ')' || r == '\\':
				b.WriteByte('\\')
				b.WriteRune(r)
			case r >= 32 && r < 127:
				b.WriteRune(r)
			default:
				b.WriteByte('?')
			}
		}
		return b.String()
	}
	var pages [][]string
	for i := 0; i < len(lines); i += perPage {
		pages = append(pages, lines[i:min(i+perPage, len(lines))])
	}
	if len(pages) == 0 {
		pages = [][]string{{""}}
	}
	var objs []string
	objs = append(objs, "<< /Type /Catalog /Pages 2 0 R >>", "")                  // 1, 2 (pages filled below)
	objs = append(objs, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>") // 3
	var kids []string
	for _, p := range pages {
		var cs strings.Builder
		cs.WriteString("BT /F1 9 Tf 12 TL 40 800 Td\n")
		for _, l := range p {
			cs.WriteString("(" + clean(l) + ") '\n")
		}
		cs.WriteString("ET")
		content := cs.String()
		objs = append(objs, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))
		contentRef := len(objs)
		objs = append(objs, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", contentRef))
		kids = append(kids, fmt.Sprintf("%d 0 R", len(objs)))
	}
	objs[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids))
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}
