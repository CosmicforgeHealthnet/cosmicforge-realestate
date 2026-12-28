package usecases

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/media-document-service/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/media-document-service/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/media-document-service/internal/storage"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

const (
	partSize     = int64(8 << 20) // storage accepts 5 MiB to 5 GiB, and 10,000 parts
	partsPerCall = 20
	resumableTTL = 24 * time.Hour
)

// PartURL takes one part of the file.
type PartURL struct {
	Number    int32 `json:"number"`
	SizeBytes int64 `json:"size_bytes"`
	storage.SignedURL
}

// PartsView says what storage has and where the next parts go. A client
// that lost its connection asks again and continues.
type PartsView struct {
	PartSizeBytes int64     `json:"part_size_bytes"`
	PartCount     int32     `json:"part_count"`
	Received      []int32   `json:"received"`
	Next          []PartURL `json:"next"`
	ExpiresAt     time.Time `json:"expires_at"`
}

func partCount(size, part int64) int32 { return int32((size + part - 1) / part) }

func partLength(size, part int64, number int32) int64 {
	return min(part, size-int64(number-1)*part)
}

// UploadParts signs links for the next missing parts of an open upload.
func (s *Service) UploadParts(ctx context.Context, p domain.Principal, id ids.ID) (PartsView, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return PartsView{}, err
	}
	if !s.canComplete(m, p) {
		return PartsView{}, domain.ErrNotFound()
	}
	sess, err := s.q.GetUploadSession(ctx, s.db, id)
	if err != nil {
		return PartsView{}, err
	}
	if sess.PartSize == nil {
		return PartsView{}, apperrors.Conflict(domain.CodeNotResumable, "This upload takes the whole file at once.")
	}
	now := s.now()
	if sess.Status != "OPEN" || sess.ExpiresAt.Before(now) || m.Status != string(domain.StatusUploadPending) {
		return PartsView{}, apperrors.Conflict(domain.CodeUploadExpired, "The upload session is closed. Start a new upload.")
	}
	if sess.StorageUploadID == nil {
		upload, err := s.store.StartParts(ctx, m.StorageKey, m.MimeType)
		if err != nil {
			return PartsView{}, apperrors.Unavailable("Object storage is unavailable.").WithCause(err)
		}
		if n, err := s.q.BindStorageUpload(ctx, s.db, db.BindStorageUploadParams{UploadID: sess.UploadID, StorageUploadID: &upload}); err != nil || n == 0 {
			err = errors.Join(err, s.store.AbortParts(ctx, m.StorageKey, upload)) // another request was first
			if err != nil {
				return PartsView{}, err
			}
		}
		if sess, err = s.q.GetUploadSession(ctx, s.db, id); err != nil {
			return PartsView{}, err
		}
		if sess.StorageUploadID == nil {
			return PartsView{}, apperrors.Conflict(domain.CodeUploadExpired, "The upload session is closed. Start a new upload.")
		}
	}
	have, err := s.received(ctx, m, sess)
	if errors.Is(err, storage.ErrNotFound) {
		return PartsView{}, apperrors.Conflict(domain.CodeUploadExpired, "The upload session is closed. Start a new upload.")
	}
	if err != nil {
		return PartsView{}, err
	}
	out := PartsView{PartSizeBytes: *sess.PartSize, PartCount: partCount(m.SizeBytes, *sess.PartSize), Received: []int32{}, Next: []PartURL{}, ExpiresAt: sess.ExpiresAt}
	for n := int32(1); n <= out.PartCount; n++ {
		if _, ok := have[n]; ok {
			out.Received = append(out.Received, n)
			continue
		}
		if len(out.Next) == partsPerCall {
			continue
		}
		size := partLength(m.SizeBytes, *sess.PartSize, n)
		u, err := s.store.CreatePartURL(ctx, storage.PartRequest{Key: m.StorageKey, UploadID: *sess.StorageUploadID, Number: n, ContentLength: size,
			TTL: min(s.opts.UploadURLTTL, sess.ExpiresAt.Sub(now))})
		if err != nil {
			return PartsView{}, err
		}
		out.Next = append(out.Next, PartURL{Number: n, SizeBytes: size, SignedURL: u})
	}
	return out, nil
}

// received returns the parts of the right length; others are sent again.
func (s *Service) received(ctx context.Context, m db.MediaObject, sess db.UploadSession) (map[int32]storage.Part, error) {
	parts, err := s.store.Parts(ctx, m.StorageKey, *sess.StorageUploadID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, err
	}
	if err != nil {
		return nil, apperrors.Unavailable("Object storage is unavailable.").WithCause(err)
	}
	out := map[int32]storage.Part{}
	for _, p := range parts {
		if p.Number >= 1 && p.Number <= partCount(m.SizeBytes, *sess.PartSize) && p.Size == partLength(m.SizeBytes, *sess.PartSize, p.Number) {
			out[p.Number] = p
		}
	}
	return out, nil
}

// joinParts makes the file of an upload in parts. A repeat finds the upload
// gone; the caller then looks for the finished object.
func (s *Service) joinParts(ctx context.Context, m db.MediaObject) error {
	sess, err := s.q.GetUploadSession(ctx, s.db, m.MediaID)
	if err != nil || sess.PartSize == nil {
		return err
	}
	if sess.Status == "EXPIRED" || sess.ExpiresAt.Before(s.now()) {
		return apperrors.Conflict(domain.CodeUploadExpired, "The upload session expired. Start a new upload.")
	}
	missing := apperrors.Conflict(domain.CodeUploadIncomplete, "Some parts of the file have not been uploaded yet.").WithOutcome(apperrors.OutcomeRetryable)
	if sess.StorageUploadID == nil {
		return missing
	}
	have, err := s.received(ctx, m, sess)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	parts := make([]storage.Part, partCount(m.SizeBytes, *sess.PartSize))
	for i := range parts {
		p, ok := have[int32(i+1)]
		if !ok {
			return missing
		}
		parts[i] = p
	}
	if err = s.store.JoinParts(ctx, m.StorageKey, *sess.StorageUploadID, parts); err != nil && !errors.Is(err, storage.ErrNotFound) {
		return apperrors.Unavailable("Object storage is unavailable.").WithCause(err)
	}
	return nil
}
