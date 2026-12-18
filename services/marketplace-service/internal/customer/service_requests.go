package customer

import (
	"context"
	"net/http"
	"reflect"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

const demandPath = "/internal/v1/vendor-artisan/job-requests"

func (s *svc) serviceRequests(w http.ResponseWriter, r *http.Request) {
	if s.deps.Artisans == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Service requests unavailable."))
		return
	}
	var out struct {
		Data struct {
			Items []domainkit.JobRequest `json:"items"`
		}
	}
	if e := s.deps.Artisans.Do(r.Context(), httpx.Request{Method: "GET", Path: demandPath}, &out); e != nil {
		domainkit.Fail(w, r, httpx.ToAppError(e))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, 200, out.Data)
}
func (s *svc) serviceDemand(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path := demandPath
		var id ids.ID
		var demand domainkit.JobDemand
		var decision domainkit.JobDecision
		var input any = &demand
		if action != "request" {
			var err error
			id, err = pathID(r)
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			input = &decision
			path += "/" + id.String() + "/" + action
		}
		var result struct{ Data domainkit.JobRequest }
		pre := func(ctx context.Context) error {
			if s.deps.Artisans == nil {
				return apperrors.Unavailable("Service requests unavailable.")
			}
			actor := domainkit.ActorID(ctx)
			var payload any = domainkit.BuyerDemand{Buyer: actor, JobDemand: demand}
			if action != "request" {
				payload = domainkit.BuyerJobDecision{Buyer: actor, JobDecision: decision}
			}
			token := security.SHA256Hex([]byte(actor.String() + ":" + path + ":" + r.Header.Get("Idempotency-Key")))
			if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: path, Body: payload, IdempotencyKey: token}, &result); e != nil {
				return httpx.ToAppError(e)
			}
			j := result.Data
			demand.Deadline = demand.Deadline.UTC()
			observed := j.Demand
			observed.Deadline = observed.Deadline.UTC()
			option, current := j.CurrentOption(decision.Digest)
			if j.ID.ValidateV7() != nil || j.State != map[string]string{"request": "OPEN", "accept": "ACCEPTED", "cancel": "CANCELLED"}[action] ||
				action == "request" && (j.Version != 1 || !reflect.DeepEqual(observed, demand)) ||
				action != "request" && (j.ID != id || j.Version != decision.Version+1) ||
				action == "accept" && (j.Booking == nil || j.Booking.ValidateV7() != nil || !current ||
					((option.OptionGroup != nil || j.AcceptedQuoteDigest != "") && j.AcceptedQuoteDigest != decision.Digest)) {
				return apperrors.Conflict("REQUEST_CHANGED", "Refresh your service requests and check the recorded decision.")
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, "service_request."+action, input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			return domainkit.Change{Body: result.Data, Audit: &audit.Event{Action: "service_request." + action, TargetType: "job_request", TargetID: result.Data.ID}}, nil
		})
	}
}
