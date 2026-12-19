package customer

import (
	"context"
	"github.com/go-chi/chi/v5"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

const contractPath = "/internal/v1/vendor-artisan/contracts"

func (s *svc) contractQuote(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if s.deps.Artisans == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Service calendar unavailable."))
		return
	}
	var out struct{ Data domainkit.ContractQuote }
	if e = s.deps.Artisans.Do(r.Context(), httpx.Request{Method: "GET", Path: contractPath + "/" + id.String() + "/quote"}, &out); e != nil {
		domainkit.Fail(w, r, httpx.ToAppError(e))
		return
	}
	if !out.Data.Matches(id) {
		domainkit.Fail(w, r, apperrors.Conflict("CONTRACT_CHANGED", "Refresh the quoted schedule."))
		return
	}
	domainkit.Data(w, http.StatusOK, out.Data)
}

func (s *svc) contractList(w http.ResponseWriter, r *http.Request) {
	if s.deps.Artisans == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Service calendar unavailable."))
		return
	}
	path := contractPath
	if chi.URLParam(r, "id") != "" {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		path += "/" + id.String() + "/occurrences"
	}
	var response struct{ Data domainkit.ServiceContracts }
	if e := s.deps.Artisans.Do(r.Context(), httpx.Request{Method: "GET", Path: path}, &response); e != nil {
		domainkit.Fail(w, r, httpx.ToAppError(e))
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	for _, item := range response.Data.Items {
		if item.Approval != nil && (!item.Approval.Matches(item.ID) || item.Approval.Terms.Digest != item.Digest) {
			domainkit.Fail(w, r, apperrors.Conflict("CONTRACT_CHANGED", "Refresh the approved schedule."))
			return
		}
	}
	domainkit.Data(w, 200, response.Data)
}

func (s *svc) manageContract(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		path := contractPath + "/" + id.String() + "/" + action
		var input domainkit.ContractAction
		var response struct{ Data domainkit.ContractStatus }
		pre := func(ctx context.Context) error {
			if s.deps.Artisans == nil {
				return apperrors.Unavailable("Service calendar unavailable.")
			}
			actor := domainkit.ActorID(ctx)
			body := domainkit.ContractDecision{Buyer: actor, ContractAction: input}
			token := security.SHA256Hex([]byte(actor.String() + ":" + path + ":" + r.Header.Get("Idempotency-Key")))
			if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: path, IdempotencyKey: token, Body: body}, &response); e != nil {
				return httpx.ToAppError(e)
			}
			state := "ACTIVE"
			if action == "pause" {
				state = "PAUSED"
			} else if action == "terminate" {
				state = "TERMINATED"
			}
			if response.Data.ID != id || response.Data.Version != input.Version+1 || response.Data.State != state {
				return apperrors.Conflict("CONTRACT_CHANGED", "Refresh your service agreement before continuing.")
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, "service_contract."+action, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			return domainkit.Change{Body: response.Data, Audit: &audit.Event{Action: "service_contract." + action, TargetType: "service_contract", TargetID: id}}, nil
		})
	}
}
