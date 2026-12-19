package customer

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func (s *svc) bookingList(slots bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.deps.Artisans == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Service calendar unavailable."))
			return
		}
		path := "/internal/v1/vendor-artisan/bookings"
		appointments := &struct {
			Items []domainkit.Appointment `json:"items"`
		}{}
		var data any = appointments
		if slots {
			id, e := pathID(r)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			path = "/internal/v1/vendor-artisan/services/" + id.String() + "/slots"
			data = &struct {
				Items []domainkit.ServiceSlot `json:"items"`
			}{}
		}
		result := struct{ Data any }{data}
		if e := s.sourceRead(r.Context(), httpx.Request{Method: "GET", Path: path}, &result, "bookings", "slots"); e != nil {
			domainkit.Fail(w, r, httpx.ToAppError(e))
			return
		}
		for _, entry := range appointments.Items {
			slot := entry.Terms.Slot
			if entry.Visit.Current != nil {
				slot = *entry.Visit.Current
			}
			if d := entry.Visit.Delay; d != nil && (entry.State != "CONFIRMED" || !d.Valid(entry.Version, entry.Visit.State, slot.Start, slot.End)) {
				domainkit.Fail(w, r, apperrors.Conflict("VISIT_CHANGED", "Refresh the current booking and arrival estimate."))
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		domainkit.Data(w, 200, data)
	}
}

func (s *svc) changeBooking(action string) http.HandlerFunc {
	contractApproval := action == "contract-accept"
	if contractApproval {
		action = "accept"
	}
	return func(w http.ResponseWriter, r *http.Request) {
		var id ids.ID
		path := "/internal/v1/vendor-artisan/bookings/"
		if contractApproval {
			path = contractPath + "/"
		}
		if action != "hold" {
			var e error
			id, e = pathID(r)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			path += id.String() + "/"
		}
		path += action
		var input domainkit.BookingInput
		var response struct{ Data domainkit.Booking }
		pre := func(ctx context.Context) error {
			if s.deps.Artisans == nil {
				return apperrors.Unavailable("Service calendar unavailable.")
			}
			actor := domainkit.ActorID(ctx)
			if input.Maintenance != nil && (!contractApproval || input.Maintenance.ValidateV7() != nil) || contractApproval && len(input.ContractQuote) != 64 || !contractApproval && input.ContractQuote != "" {
				return apperrors.InvalidRequest("Use the service contract path to approve a quoted series.")
			}
			body := domainkit.BuyerBooking{BookingInput: input, Buyer: actor}
			token := security.SHA256Hex([]byte(actor.String() + ":" + path + ":" + r.Header.Get("Idempotency-Key")))
			if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: path, IdempotencyKey: token, Body: body}, &response); e != nil {
				return httpx.ToAppError(e)
			}
			b := response.Data
			raw, e := json.Marshal(b.Terms)
			if e != nil {
				return e
			}
			if (input.Maintenance == nil) != (b.Maintenance == nil) || input.Maintenance != nil && *input.Maintenance != *b.Maintenance || contractApproval && (b.Terms.Contract == nil || *b.Terms.Contract != id || b.Terms.Slot.Schedule == nil) || b.ID.ValidateV7() != nil || b.State != map[string]string{"hold": "HELD", "cancel": "CANCELLED", "accept": "CONFIRMED"}[action] || b.Digest != security.SHA256Hex(raw) ||
				action == "hold" && (b.Terms.Service.ID != input.Service || b.Terms.Service.Version != input.Revision || b.Terms.Slot.ID != input.Slot || b.Terms.Property != input.Property || b.Version != 1) ||
				action != "hold" && (b.ID != id || b.Digest != input.Digest || b.Version != input.Version+1) {
				return apperrors.Conflict("BOOKING_CHANGED", "Refresh your service bookings to check the confirmed terms.")
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, "service_booking."+action, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			return domainkit.Change{Body: response.Data, Audit: &audit.Event{Action: "service_booking." + action, TargetType: "service_booking", TargetID: response.Data.ID}}, nil
		})
	}
}

func (s *svc) visit(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var input domainkit.VisitInput
		var response struct{ Data domainkit.VisitReceipt }
		pre := func(ctx context.Context) error {
			if s.deps.Artisans == nil {
				return apperrors.Unavailable("Visit unavailable.")
			}
			path := "/internal/v1/vendor-artisan/bookings/" + id.String() + "/visit/" + action
			if action == "reschedule" || action == "decline-reschedule" || action == "report-missed" {
				path = "/internal/v1/vendor-artisan/occurrences/" + id.String() + "/" + action
			}
			actor := domainkit.ActorID(ctx)
			key := security.SHA256Hex([]byte(actor.String() + ":" + path + ":" + r.Header.Get("Idempotency-Key")))
			body := domainkit.BuyerVisit{Buyer: actor, VisitInput: input}
			if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: path, IdempotencyKey: key, Body: body}, &response); e != nil {
				return httpx.ToAppError(e)
			}
			d := response.Data
			validDecline := action == "decline-return" && (d.State == "NO_SHOW" || d.State == "ACCESS_DENIED" || d.State == "REWORK")
			if d.ID != id || d.Version != input.Version+1 || action == "raise-cap" && (!input.AuthorizeCap || d.Cap != input.Cap || d.Cap <= input.PreviousCap) || !validDecline && d.State != map[string]string{"reschedule": "SCHEDULED", "decline-reschedule": "SCHEDULED", "report-missed": "NO_SHOW", "accept-return": "SCHEDULED", "authorize": "SCHEDULED", "revoke": "SCHEDULED", "no-show": "NO_SHOW", "accept": "COMPLETED", "rework": "REWORK", "approve-change": "PAUSED", "raise-cap": "PAUSED", "decline-change": "PAUSED"}[action] {
				return apperrors.Conflict("VISIT_CHANGED", "Refresh the appointment.")
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, "visit."+action, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			return domainkit.Change{Body: response.Data, Audit: &audit.Event{Action: "visit." + strings.ReplaceAll(action, "-", "_"), TargetType: "service_booking", TargetID: id}}, nil
		})
	}
}

func (s *svc) workmanshipClaim(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input domainkit.ClaimInput
	var response struct {
		Data struct {
			ID       ids.ID `json:"id"`
			Warranty ids.ID `json:"warranty_id"`
			State    string `json:"state"`
		}
	}
	pre := func(ctx context.Context) error {
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Warranty unavailable.")
		}
		path := "/internal/v1/vendor-artisan/bookings/" + id.String() + "/claims"
		actor := domainkit.ActorID(ctx)
		key := security.SHA256Hex([]byte(actor.String() + ":" + path + ":" + r.Header.Get("Idempotency-Key")))
		body := struct {
			domainkit.ClaimInput
			Buyer ids.ID `json:"buyer_ref"`
		}{input, actor}
		if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: path, IdempotencyKey: key, Body: body}, &response); e != nil {
			return httpx.ToAppError(e)
		}
		d := response.Data
		if d.ID.ValidateV7() != nil || d.Warranty != input.Warranty || d.State != map[string]string{"submit": "SUBMITTED", "accept": "ACCEPTED", "appeal": "APPEALED"}[input.Action] {
			return apperrors.Conflict("CLAIM_CHANGED", "Refresh the warranty.")
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "workmanship.claim", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: response.Data, Audit: &audit.Event{Action: "workmanship.claim", TargetType: "service_booking", TargetID: id}}, nil
	})
}

func (s *svc) visitEvidence(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input domainkit.VisitPhoto
	if e = httpx.DecodeJSON(w, r, &input, 1024); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if s.deps.Artisans == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Visit unavailable."))
		return
	}
	var result struct{ Data domainkit.VisitLink }
	if e = s.deps.Artisans.Do(r.Context(), httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/bookings/" + id.String() + "/evidence", Body: input}, &result); e != nil {
		domainkit.Fail(w, r, httpx.ToAppError(e))
		return
	}
	if !result.Data.Valid(s.rt.Now()) {
		domainkit.Fail(w, r, apperrors.Unavailable("Visit evidence unavailable."))
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, result.Data)
}
