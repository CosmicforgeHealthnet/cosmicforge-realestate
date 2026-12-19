package legacy

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Report contains aggregates only. Page digests include stable identifiers
// and original review status, never emails, credentials or changing role data.
type Report struct {
	Pages    int64  `json:"pages"`
	Accounts int64  `json:"accounts"`
	Matched  int64  `json:"matched"`
	SHA256   string `json:"sha256"`
}

var ErrMappingDrift = errors.New("legacy identity count or digest changed")

// Verify compares the sealed and live pages in one database snapshot.
// Missing, extra and changed pages all fail closed.
func Verify(ctx context.Context, pool *pgxpool.Pool) (Report, error) {
	var r Report
	var discrepancies int64
	e := pool.QueryRow(ctx, `SELECT count(*),coalesce(sum(m.entries),0)::bigint,coalesce(sum(p.matched),0)::bigint,
 encode(sha256(convert_to(coalesce(string_agg(m.digest,'' ORDER BY m.page),''),'UTF8')),'hex'),
 count(*) FILTER(WHERE m.digest IS DISTINCT FROM p.digest OR m.entries IS DISTINCT FROM p.entries OR p.entries IS DISTINCT FROM p.matched)
 FROM provider_legacy_identity_manifest m FULL JOIN provider_legacy_identity_pages p USING(page)`).Scan(&r.Pages, &r.Accounts, &r.Matched, &r.SHA256, &discrepancies)
	if e != nil {
		return Report{}, e
	}
	if discrepancies != 0 || r.Accounts != r.Matched {
		return Report{}, ErrMappingDrift
	}
	return r, nil
}
