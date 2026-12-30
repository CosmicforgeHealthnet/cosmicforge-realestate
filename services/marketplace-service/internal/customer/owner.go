package customer

// Owner listing reports. The Individual Owner service publishes its
// listings (listing.published/updated/paused/withdrawn.v1); Marketplace
// keeps a minimal projection so that a customer can report a currently live
// owner listing (stale, unavailable, duplicate, misleading, price mismatch,
// suspected fraud). The report is persisted here and delivered to the owner
// as marketplace.listing.reported.v1 with exactly the owner's
// ListingReportInput fields; the owner decides what it means. A customer's
// repeat of the same report on the same listing within ReportDedupeWindow is
// answered with the original report and emits nothing.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/market"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// OwnerConsumer is the durable consumer of owner listing events.
const OwnerConsumer = "marketplace-service-owner-listings"

// OwnerEvents are the consumed Individual Owner event types.
var OwnerEvents = []string{"listing.published.v1", "listing.updated.v1", "listing.paused.v1", "listing.withdrawn.v1"}

// ReportDedupeWindow bounds duplicate reports per customer, listing and type.
const ReportDedupeWindow = 24 * time.Hour

// OwnerHandler exposes the owner listing projection with the producer and
// type checks applied by the worker (worker and tests).
func OwnerHandler(rt *domainkit.Runtime) domainkit.Handler {
	return domainkit.UpstreamHandler(platform.IndividualOwnerService, OwnerEvents, onOwnerListing)
}

var ownerListingStatuses = []string{"DRAFT", "READY_FOR_REVIEW", "PUBLISHED", "PAUSED", "WITHDRAWN", "ARCHIVED"}

// ownerListing is the consumed subset of the owner ListingEvent and
// ListingStateEvent payloads.
type ownerListing struct {
	ListingID  ids.ID    `json:"listing_id"`
	PropertyID ids.ID    `json:"property_id"`
	Status     string    `json:"status"`
	VersionNo  int32     `json:"version_no"`
	OccurredAt time.Time `json:"occurred_at"`
	Snapshot   *struct {
		Title string `json:"title"`
	} `json:"snapshot"`
}

// onOwnerListing projects an owner listing. Order is the immutable listing
// version, then the owner's occurrence time; anything older is stale.
func onOwnerListing(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
	if e.AggregateType != "listing" {
		return events.Permanent(errors.New("unexpected aggregate type " + e.AggregateType))
	}
	var l ownerListing
	if err := e.DecodePayload(&l); err != nil {
		return events.Permanent(err)
	}
	if l.ListingID.IsZero() || l.PropertyID.IsZero() || !slices.Contains(ownerListingStatuses, l.Status) || l.VersionNo < 0 || l.OccurredAt.IsZero() {
		return events.Permanent(errors.New("invalid owner listing payload"))
	}
	title := ""
	if l.Snapshot != nil {
		title = l.Snapshot.Title
	}
	_, err := tx.Exec(ctx, `INSERT INTO owner_listings(listing_id,property_id,title,status,version_no,last_occurred_at) VALUES($1,$2,$3,$4,$5,$6)
		ON CONFLICT (listing_id) DO UPDATE SET status=EXCLUDED.status,version_no=EXCLUDED.version_no,last_occurred_at=EXCLUDED.last_occurred_at,
			title=CASE WHEN EXCLUDED.title<>'' THEN EXCLUDED.title ELSE owner_listings.title END,updated_at=now()
		WHERE EXCLUDED.version_no>owner_listings.version_no OR (EXCLUDED.version_no=owner_listings.version_no AND EXCLUDED.last_occurred_at>owner_listings.last_occurred_at)`,
		l.ListingID, l.PropertyID, title, l.Status, l.VersionNo, l.OccurredAt)
	if err != nil {
		return err
	}
	return market.OnOwnerListing(ctx, tx, e)
}

// ListingReport is a customer's report on an owner listing.
type ListingReport struct {
	ID         ids.ID    `json:"id"`
	ListingID  ids.ID    `json:"listing_id"`
	ReportType string    `json:"report_type"`
	Duplicate  bool      `json:"duplicate"`
	CreatedAt  time.Time `json:"created_at"`
}

var reportTypes = []string{"STALE", "UNAVAILABLE", "DUPLICATE", "MISLEADING", "PRICE_MISMATCH", "FRAUD_SUSPECTED"}

type reportInput struct {
	ReportType string `json:"report_type"`
}

func (s *svc) reportListing(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in reportInput
	s.rt.Command(w, r, "owner_listing.report", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !slices.Contains(reportTypes, in.ReportType) {
			return domainkit.Change{}, apperrors.InvalidRequest("report_type must be one of STALE, UNAVAILABLE, DUPLICATE, MISLEADING, PRICE_MISMATCH, FRAUD_SUSPECTED.")
		}
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM owner_listings WHERE listing_id=$1 FOR UPDATE`, id).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("LISTING_NOT_FOUND", "Listing not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if status != "PUBLISHED" {
			return domainkit.Change{}, apperrors.Conflict("LISTING_NOT_LIVE", "Only a live listing can be reported.")
		}
		customer := domainkit.ActorID(ctx)
		rep := ListingReport{ListingID: id, ReportType: in.ReportType}
		err = tx.QueryRow(ctx, `SELECT id,created_at FROM owner_listing_reports WHERE customer_account_id=$1 AND listing_id=$2 AND report_type=$3 AND created_at>$4 ORDER BY created_at DESC LIMIT 1`,
			customer, id, in.ReportType, s.rt.Now().Add(-ReportDedupeWindow)).Scan(&rep.ID, &rep.CreatedAt)
		if err == nil {
			rep.Duplicate = true
			return domainkit.Change{Body: rep}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, err
		}
		rep.ID = ids.New()
		if err = tx.QueryRow(ctx, `INSERT INTO owner_listing_reports(id,listing_id,customer_account_id,report_type) VALUES($1,$2,$3,$4) RETURNING created_at`, rep.ID, id, customer, in.ReportType).Scan(&rep.CreatedAt); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := s.rt.Event(ctx, "marketplace.listing.reported.v1", "listing_report", rep.ID, map[string]any{"listing_id": id, "report_type": in.ReportType, "report_ref": rep.ID.String()})
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: rep, Events: []events.Envelope{ev},
			Audit: &audit.Event{Action: "listing_report.submitted", TargetType: "listing_report", TargetID: rep.ID, Metadata: map[string]any{"listing_id": id, "report_type": in.ReportType}}}, nil
	})
}
