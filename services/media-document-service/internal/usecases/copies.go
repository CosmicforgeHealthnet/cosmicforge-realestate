package usecases

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/media-document-service/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/media-document-service/internal/pictures"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/media-document-service/internal/storage"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

const (
	maxPicture = 32 << 20
	// A marked copy is for one opening. Links end long before.
	markedFor = 24 * time.Hour
)

// Pictures are large in memory, so only a few are made at a time.
var making = make(chan struct{}, 2)

// Copy says which form of a picture is wanted. The zero value is the original.
type Copy struct{ Size, Mark string }

// Check refuses what no copy can be.
func (c Copy) Check() error {
	if _, ok := pictures.Sizes[c.Size]; !ok && c.Size != "" {
		return apperrors.InvalidRequest("size must be THUMBNAIL, SMALL or LARGE.")
	}
	if len(c.Mark) > 80 || strings.ContainsFunc(c.Mark, func(r rune) bool { return r < ' ' || r > '~' }) {
		return apperrors.InvalidRequest("mark must be at most 80 printable ASCII characters.")
	}
	return nil
}

type madeCopy struct {
	key, size string
	marked    bool
}

// copyFor makes the wanted copy or finds it. Nil means the original: none was
// wanted, the file is no picture, or p may not have it. The last is decided
// and recorded again when the link is made.
func (s *Service) copyFor(ctx context.Context, p domain.Principal, id ids.ID, purpose string, want Copy) (*madeCopy, error) {
	if want == (Copy{}) {
		return nil, nil
	}
	if want.Size == "" {
		want.Size = "LARGE"
	}
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	var deadline time.Time
	g, err := s.grantsFor(ctx, s.db, id, purpose, &deadline)
	if err != nil {
		return nil, err
	}
	switch m.MimeType {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return nil, nil
	}
	if m.Status != string(domain.StatusReady) || m.SizeBytes > maxPicture || !domain.CanDownload(ref(m), p, g) {
		return nil, nil
	}
	out := &madeCopy{size: want.Size, marked: want.Mark != ""}
	var until *time.Time
	if out.marked {
		out.key, until = fmt.Sprintf("copies/%s/%s.jpg", id, ids.New()), timePtr(s.now().Add(markedFor))
	} else {
		out.key = fmt.Sprintf("copies/%s/%s.jpg", id, strings.ToLower(want.Size))
		// The row can stand while the picture is still being made.
		if _, err = s.store.HeadObject(ctx, out.key); err == nil {
			return out, nil
		} else if !errors.Is(err, storage.ErrNotFound) {
			return nil, unavailable(err)
		}
	}
	select {
	case making <- struct{}{}:
		defer func() { <-making }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	body, _, err := s.store.GetObject(ctx, m.StorageKey)
	if err != nil {
		return nil, unavailable(err)
	}
	original, err := io.ReadAll(io.LimitReader(body, maxPicture+1))
	_ = body.Close()
	if err != nil || len(original) > maxPicture {
		return nil, unavailable(errors.Join(err, errors.New("the stored picture could not be read whole")))
	}
	picture, err := pictures.Copy(original, pictures.Sizes[want.Size], want.Mark)
	if errors.Is(err, pictures.ErrUnreadable) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// The row comes first: deletion finds every object by its row.
	if _, err = s.db.Exec(ctx, `INSERT INTO media_copies(storage_key,media_id,size,marked,expires_at,created_at) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(storage_key) DO NOTHING`,
		out.key, id, want.Size, out.marked, until, s.now()); err != nil {
		return nil, err
	}
	if err = s.store.PutObject(ctx, out.key, "image/jpeg", picture); err != nil {
		return nil, unavailable(err)
	}
	// The file may have been deleted meanwhile.
	if m, err = s.get(ctx, id); err == nil && m.Status != string(domain.StatusReady) {
		return nil, s.dropCopies(ctx, id)
	}
	return out, err
}

func unavailable(err error) error {
	return apperrors.Unavailable("File storage does not answer. Try again.").WithCause(err)
}

// dropCopies deletes every copy of one file.
func (s *Service) dropCopies(ctx context.Context, media ids.ID) error {
	return s.drop(ctx, `SELECT storage_key FROM media_copies WHERE media_id=$1`, media)
}

// DropMarkedCopies deletes marked copies whose links ended long ago.
func (s *Service) DropMarkedCopies(ctx context.Context) error {
	return s.drop(jobCtx(ctx, "media-copies"), `SELECT storage_key FROM media_copies WHERE expires_at<$1 ORDER BY expires_at LIMIT 500`, s.now())
}

func (s *Service) drop(ctx context.Context, query string, arg any) error {
	rows, err := s.db.Query(ctx, query, arg)
	if err != nil {
		return err
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	var errs []error
	for _, key := range keys {
		if err = s.store.DeleteObject(ctx, key); err == nil {
			_, err = s.db.Exec(ctx, `DELETE FROM media_copies WHERE storage_key=$1`, key)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
