package customer

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

const personalBookings = "/customer-shortlet-bookings"

type personalStay struct {
	Listing  ids.ID `json:"listing_id"`
	CheckIn  string `json:"check_in"`
	CheckOut string `json:"check_out"`
	Guests   int32  `json:"guests"`
}

type stayPrice struct {
	Version  ids.ID `json:"pricing_version_id"`
	Currency string `json:"currency"`
	Total    int64  `json:"total_minor"`
}

type personalQuote struct {
	personalStay
	ID      ids.ID    `json:"quote_id"`
	Source  string    `json:"source"`
	Price   stayPrice `json:"expected_price"`
	Expires time.Time `json:"expires_at"`
}

// Only the canonical transport routes to the source with the atomic
// expected_price check. Never downgrade to a legacy Owner or Business route.
func (s *svc) personalShortlet(h http.HandlerFunc) http.HandlerFunc {
	return listingOperation("OWNER", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if !s.deps.personalStays || s.rt.Owner == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Personal stay booking requires Property Operations."))
			return
		}
		h(w, r)
	})
}

func (s *svc) quoteStay(w http.ResponseWriter, r *http.Request) {
	var in personalStay
	var offer personalQuote
	pre := func(ctx context.Context) error {
		from, e1 := time.Parse(time.DateOnly, in.CheckIn)
		to, e2 := time.Parse(time.DateOnly, in.CheckOut)
		if e1 != nil || e2 != nil || !to.After(from) || to.Sub(from) > 366*24*time.Hour || in.Guests < 1 || in.Guests > 100 || in.Listing.ValidateV7() != nil {
			return apperrors.InvalidRequest("Choose a listing, 1–100 guests and a stay of 1–366 nights.")
		}
		actor := domainkit.ActorID(ctx)
		days := int(to.Sub(from) / (24 * time.Hour))
		path := "/listings/" + in.Listing.String()
		var calendar []struct{ Day, Status string }
		// The Owner range is inclusive. Checkout day is not an occupied night.
		query := path + "/shortlet/customer-calendar?from=" + in.CheckIn + "&to=" + to.AddDate(0, 0, -1).Format(time.DateOnly)
		if err := s.rt.CallOwner(ctx, actor, http.MethodGet, query, "", nil, &calendar); err != nil {
			return err
		}
		if len(calendar) != days {
			return apperrors.Unavailable("Owner returned incomplete stay availability.")
		}
		for i, day := range calendar {
			if day.Day != from.AddDate(0, 0, i).Format(time.DateOnly) {
				return apperrors.Unavailable("Owner returned inconsistent stay dates.")
			}
			if day.Status != "AVAILABLE" {
				return apperrors.Conflict("DATES_UNAVAILABLE", "Those nights are not available.")
			}
		}
		var preview struct {
			Listing ids.ID `json:"listing_id"`
			Version ids.ID `json:"pricing_version_id"`
			Cost    struct {
				Transaction string `json:"transaction_type"`
				Currency    string `json:"currency"`
				Total       int64  `json:"upfront_total_minor"`
				Nights      int    `json:"nights"`
			} `json:"cost"`
		}
		if err := s.rt.CallOwner(ctx, actor, http.MethodPost, path+"/cost-preview", "", map[string]any{"check_in": from, "check_out": to}, &preview); err != nil {
			return err
		}
		c := preview.Cost
		if preview.Listing != in.Listing || preview.Version.ValidateV7() != nil || c.Transaction != "SHORT_LET" || c.Nights != days || len(c.Currency) != 3 || c.Total < 1 {
			return apperrors.Unavailable("Owner returned an inconsistent stay price.")
		}
		offer = personalQuote{personalStay: in, ID: ids.New(), Source: "OWNER", Price: stayPrice{preview.Version, c.Currency, c.Total}, Expires: s.rt.Now().UTC().Add(10 * time.Minute)}
		return nil
	}
	s.rt.CommandWithPre(w, r, "personal_stay.quote", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		_, err := tx.Exec(ctx, `INSERT INTO personal_stay_quotes(id,account_id,listing_id,check_in,check_out,guests,pricing_version_id,currency,total_minor,expires_at)
 VALUES($1,$2,$3,$4::date,$5::date,$6,$7,$8,$9,$10)`, offer.ID, domainkit.ActorID(ctx), in.Listing, in.CheckIn, in.CheckOut, in.Guests, offer.Price.Version, offer.Price.Currency, offer.Price.Total, offer.Expires)
		return domainkit.Change{Status: http.StatusCreated, Body: offer, Audit: &audit.Event{Action: "personal_stay.quote", TargetType: "personal_stay_quote", TargetID: offer.ID}}, err
	})
}

// Omit other guests, verification references, access grants, internal IDs
// and collection details. Owner alone decides holds, approval and refunds.
type personalBooking struct {
	personalStay
	stayPrice
	ID          ids.ID `json:"id"`
	Source      string `json:"source"`
	Status      string `json:"status"`
	Collection  string `json:"payment_collection"`
	CancelledBy string `json:"cancelled_by,omitempty"`
	Revision    int64  `json:"version"`
}

type stayReceipt struct {
	personalBooking
	Guest ids.ID `json:"customer_ref_id"`
}

func (b stayReceipt) checked(actor, booking ids.ID) (personalBooking, error) {
	if b.Guest != actor || (!booking.IsZero() && b.ID != booking) {
		return personalBooking{}, apperrors.NotFound("BOOKING_NOT_FOUND", "No such personal booking.")
	}
	if b.ID.ValidateV7() != nil || b.Revision < 1 || b.Listing.ValidateV7() != nil || b.Version.ValidateV7() != nil || b.Status == "" || (b.Collection != "PLATFORM" && b.Collection != "OFF_PLATFORM") || b.Total < 1 || len(b.Currency) != 3 {
		return personalBooking{}, apperrors.Unavailable("Owner returned an invalid booking receipt.")
	}
	b.Source = "OWNER"
	return b.personalBooking, nil
}

func (s *svc) requestStay(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Quote ids.ID `json:"quote_id"`
	}
	var booked personalBooking
	pre := func(ctx context.Context) error {
		if in.Quote.ValidateV7() != nil {
			return apperrors.InvalidRequest("Choose your personal stay quote.")
		}
		a, ok := domainkit.AccountFrom(ctx)
		if !ok || a.ID != domainkit.ActorID(ctx) || strings.TrimSpace(a.DisplayName) == "" {
			return apperrors.PermissionDenied("A guest profile is required.")
		}
		var q personalQuote
		var used bool
		err := s.rt.Pool.QueryRow(ctx, `SELECT listing_id,check_in::text,check_out::text,guests,pricing_version_id,currency,total_minor,expires_at,booking_id IS NOT NULL
 FROM personal_stay_quotes WHERE id=$1 AND account_id=$2`, in.Quote, a.ID).Scan(&q.Listing, &q.CheckIn, &q.CheckOut, &q.Guests, &q.Price.Version, &q.Price.Currency, &q.Price.Total, &q.Expires, &used)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.NotFound("QUOTE_NOT_FOUND", "No such personal stay quote.")
		}
		if err != nil {
			return err
		}
		if used {
			return apperrors.Conflict("QUOTE_ALREADY_BOOKED", "This quote already created a booking.")
		}
		if !q.Expires.After(s.rt.Now()) {
			return apperrors.Conflict("QUOTE_EXPIRED", "Request a new stay quote.")
		}
		// All retries, including a different outer request key, carry the same
		// source key and external reference. Owner serializes the date claim.
		key := security.SHA256Hex([]byte(a.ID.String() + ":" + personalBookings + ":" + in.Quote.String()))
		body := map[string]any{"listing_id": q.Listing, "check_in": q.CheckIn, "check_out": q.CheckOut, "guests": q.Guests,
			"guest_list":     []map[string]any{{"display_name": a.DisplayName, "customer_ref_id": a.ID, "primary": true}},
			"expected_price": q.Price, "external_ref": "marketplace:" + in.Quote.String()}
		var b stayReceipt
		if err = s.rt.CallOwner(ctx, a.ID, http.MethodPost, personalBookings, key, body, &b); err != nil {
			return err
		}
		booked, err = b.checked(a.ID, ids.Nil)
		if err != nil {
			return err
		}
		if booked.personalStay != q.personalStay || booked.stayPrice != q.Price {
			return apperrors.Unavailable("Owner booking does not match the quoted stay.")
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "personal_stay.book", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		tag, err := tx.Exec(ctx, `UPDATE personal_stay_quotes SET booking_id=$1 WHERE id=$2 AND account_id=$3 AND booking_id IS NULL`, booked.ID, in.Quote, domainkit.ActorID(ctx))
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.Conflict("QUOTE_ALREADY_BOOKED", "This quote already created a booking.")
		}
		return domainkit.Change{Status: http.StatusCreated, Body: booked, Audit: &audit.Event{Action: "personal_stay.book", TargetType: "shortlet_booking", TargetID: booked.ID}}, nil
	})
}

func (s *svc) readStay(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var b stayReceipt
	ctx := r.Context()
	actor := domainkit.ActorID(ctx)
	if err = s.rt.CallOwner(ctx, actor, http.MethodGet, personalBookings+"/"+id.String(), "", nil, &b); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	receipt, err := b.checked(actor, id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, receipt)
}

func (s *svc) cancelStay(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var receipt personalBooking
	pre := func(ctx context.Context) error {
		actor := domainkit.ActorID(ctx)
		path := personalBookings + "/" + id.String() + "/action"
		key := security.SHA256Hex([]byte(actor.String() + ":" + path + ":CANCEL"))
		var b stayReceipt
		if err := s.rt.CallOwner(ctx, actor, http.MethodPost, path, key, map[string]string{"action": "CANCEL"}, &b); err != nil {
			return err
		}
		receipt, err = b.checked(actor, id)
		if err != nil {
			return err
		}
		if receipt.Status != "CANCELLED" || receipt.CancelledBy != "GUEST" {
			return apperrors.Unavailable("Owner did not confirm guest cancellation.")
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "personal_stay.cancel", &struct{}{}, pre, func(context.Context, pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: receipt, Audit: &audit.Event{Action: "personal_stay.cancel", TargetType: "shortlet_booking", TargetID: id}}, nil
	})
}

func (s *svc) expireStayQuotes(ctx context.Context) error {
	_, err := s.rt.Pool.Exec(ctx, `DELETE FROM personal_stay_quotes WHERE id IN (SELECT id FROM personal_stay_quotes
 WHERE expires_at<now()-interval '24 hours' ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED)`)
	return err
}
