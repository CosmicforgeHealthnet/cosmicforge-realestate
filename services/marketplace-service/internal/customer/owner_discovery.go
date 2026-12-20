package customer

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// A Business connection and a personal listing can have the same UUID. An
// explicit source must never fall through to a different source's operation.
func listingSource(w http.ResponseWriter, r *http.Request, fallback string) string {
	q, err := url.ParseQuery(r.URL.RawQuery)
	values, specified := q["source"]
	if err == nil && !specified {
		return fallback
	}
	if err != nil || len(values) != 1 || (values[0] != "OWNER" && values[0] != "BUSINESS") {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose exactly one listing source, OWNER or BUSINESS."))
		return ""
	}
	return values[0]
}

func listingOperation(source string, handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		selected := listingSource(w, r, source)
		if selected == "" {
			return
		}
		if selected != source {
			domainkit.Fail(w, r, apperrors.InvalidRequest("This operation is unavailable for the selected listing source."))
			return
		}
		handler(w, r)
	}
}

// Store only the index in Marketplace. Recheck the immutable publication and
// current authority before exposing any fields, including the title.
type personalPublication struct {
	listing, property ids.ID
	version           int32
	title             string
}

type ownerListingReadKey struct{}

func (s *svc) readPersonalListing(ctx context.Context, projected personalPublication) (map[string]any, error) {
	if s.rt.Owner == nil {
		return nil, apperrors.Unavailable("Personal listing authority is unavailable.")
	}
	var response struct {
		Data struct {
			Listing  ids.ID `json:"listing_id"`
			Property ids.ID `json:"property_id"`
			Status   string
			Version  int32 `json:"published_version_no"`
			Verified bool  `json:"authority_verified"`
			Bookable bool
			ReadAt   time.Time `json:"read_at"`
			Snapshot struct {
				Listing            ids.ID `json:"listing_id"`
				Property           ids.ID `json:"property_id"`
				Version            int32  `json:"version_no"`
				Title, Description string
				Transaction        string `json:"transaction_type"`
				Pricing            struct {
					ID       ids.ID `json:"pricing_version_id"`
					Currency string
					Amount   int64  `json:"base_amount_minor"`
					Period   string `json:"base_period"`
					Active   bool
				}
			}
		}
	}
	// The public lookup is a service read, with no organisation or customer
	// authority. Keep the exact resource bound through signing and transport.
	v := requestcontext.From(ctx)
	ctx = requestcontext.With(ctx, requestcontext.Values{RequestID: v.RequestID, TraceID: v.TraceID})
	ctx = context.WithValue(ctx, ownerListingReadKey{}, projected.listing)
	req := httpx.Request{Method: http.MethodGet, Path: domainkit.OwnerPrefix + "/listings/" + projected.listing.String()}
	if err := s.rt.Owner.Do(ctx, req, &response); err != nil {
		var remote *httpx.RemoteError
		if errors.As(err, &remote) && remote.Status == http.StatusNotFound {
			return nil, nil
		}
		return nil, apperrors.Unavailable("Unable to confirm the personal listing.")
	}
	l := response.Data
	if l.Status != "PUBLISHED" || !l.Verified || !l.Bookable {
		return nil, nil
	}
	p := l.Snapshot
	price := p.Pricing
	if l.Listing != projected.listing || p.Listing != l.Listing || l.Property != projected.property || p.Property != l.Property ||
		l.Version != projected.version || p.Version != l.Version || l.Version < 1 || l.ReadAt.IsZero() ||
		p.Title != projected.title || strings.TrimSpace(p.Title) == "" || p.Transaction == "" || !price.Active ||
		price.ID.ValidateV7() != nil || price.Amount <= 0 || price.Period == "" || len(price.Currency) != 3 {
		return nil, nil
	}
	// Keep the source's full snapshot private. A base price is indicative
	// only and never becomes a Business product, quote or hold.
	summary := []rune(p.Description)
	if len(summary) > 280 {
		summary = summary[:280]
	}
	item := map[string]any{"source": "OWNER", "listing_id": l.Listing, "published_version_no": l.Version,
		"title": p.Title, "summary": string(summary), "transaction_type": p.Transaction,
		"price_authority": platform.IndividualOwnerService, "availability_observed_at": l.ReadAt,
		"pricing_version_id": price.ID, "base_amount_minor": price.Amount, "base_period": price.Period, "currency": price.Currency}
	if price.Period == "NIGHT" {
		item["from_nightly_minor"] = price.Amount
	}
	return item, nil
}

// Personal search is opt-in. Limit the number and duration of synchronous
// source checks and release the projection connection before doing any I/O.
func (s *svc) personalListings(w http.ResponseWriter, r *http.Request, detail bool) {
	q := r.URL.Query()
	if q.Has("date_from") || q.Has("date_to") {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Personal discovery cannot confirm date availability."))
		return
	}
	text := strings.TrimSpace(q.Get("q"))
	if len(text) > 100 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Search text is limited to 100 characters."))
		return
	}
	var selected *ids.ID
	if detail {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		selected = &id
		text = ""
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	rows, err := s.rt.Pool.Query(ctx, `SELECT listing_id,property_id,version_no,title FROM owner_listings
		WHERE status='PUBLISHED' AND ($1::uuid IS NULL OR listing_id=$1) AND strpos(lower(title),lower($2))>0
		ORDER BY last_occurred_at DESC,listing_id LIMIT 12`, selected, text)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	candidates, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (personalPublication, error) {
		var p personalPublication
		err := row.Scan(&p.listing, &p.property, &p.version, &p.title)
		return p, err
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(candidates))
	for _, p := range candidates {
		item, err := s.readPersonalListing(ctx, p)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if item != nil {
			items = append(items, item)
		}
	}
	if detail {
		if len(items) != 1 {
			domainkit.Fail(w, r, apperrors.NotFound("LISTING_NOT_FOUND", "Listing not found."))
			return
		}
		domainkit.Data(w, http.StatusOK, items[0])
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items, "search_id": ids.New()})
}
