package customer

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func validClarification(c domainkit.JobClarificationRecord, id ids.ID) bool {
	return c.Request == id && c.ID.ValidateV7() == nil && c.Version > 1 && !c.At.IsZero() &&
		slices.Contains([]string{"ARTISAN", "BUYER"}, c.Author) &&
		((c.Kind == "QUESTION" && c.Question == nil) || (c.Kind == "ANSWER" && c.Question != nil && c.Question.ValidateV7() == nil) ||
			(c.Author == "ARTISAN" && c.Topic == "" && c.Detail == "" && c.Question == nil && (c.Kind == "INTEREST" || c.Kind == "INVITATION_ACCEPTED")))
}

func (s *svc) jobClarifications(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if s.deps.Artisans == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Service requests unavailable."))
		return
	}
	path := demandPath + "/" + id.String()
	mismatch := apperrors.Conflict("REQUEST_CHANGED", "Refresh the service request before continuing.")
	if r.Method == "GET" {
		var out struct {
			Data struct {
				Items []domainkit.JobClarificationRecord `json:"items"`
			}
		}
		if e = s.deps.Artisans.Do(r.Context(), httpx.Request{Method: "GET", Path: path + "/clarifications"}, &out); e != nil {
			domainkit.Fail(w, r, httpx.ToAppError(e))
			return
		}
		var previous int64
		for _, item := range out.Data.Items {
			if !validClarification(item, id) || item.Version <= previous {
				domainkit.Fail(w, r, mismatch)
				return
			}
			previous = item.Version
		}
		domainkit.Data(w, http.StatusOK, out.Data)
		return
	}
	var in domainkit.JobClarification
	var out struct {
		Data domainkit.JobClarificationRecord
	}
	pre := func(ctx context.Context) error {
		in.Detail = strings.TrimSpace(in.Detail)
		key := security.SHA256Hex([]byte(domainkit.ActorID(ctx).String() + ":" + path + "/clarify:" + r.Header.Get("Idempotency-Key")))
		if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: path + "/clarify", Body: in, IdempotencyKey: key}, &out); e != nil {
			return httpx.ToAppError(e)
		}
		expected := in
		expected.Version++
		if !validClarification(out.Data, id) || out.Data.Author != "BUYER" || !reflect.DeepEqual(out.Data.JobClarification, expected) {
			return mismatch
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "service_request.clarify", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "service_request.clarify", TargetType: "job_request", TargetID: id}}, nil
	})
}
