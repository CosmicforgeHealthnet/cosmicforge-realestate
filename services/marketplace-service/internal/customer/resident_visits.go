package customer

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

func (s *svc) residentVisits(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	role := r.URL.Query().Get("relationship")
	if role != "TENANT" && role != "GUEST" {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose TENANT or GUEST."))
		return
	}
	unavailable := apperrors.Unavailable("Resident visits are unavailable.")
	if s.deps.Artisans == nil {
		domainkit.Fail(w, r, unavailable)
		return
	}
	path := "/internal/v1/vendor-artisan/resident-visits/" + id.String()
	query := url.Values{"relationship": {role}}
	if r.Method == http.MethodGet {
		if before := r.URL.Query().Get("before"); before != "" {
			if _, e := ids.ParseV7(before); e != nil {
				domainkit.Fail(w, r, apperrors.InvalidRequest("Invalid resident visit cursor."))
				return
			}
			query.Set("before", before)
		}
		var out struct{ Data domainkit.ResidentPage }
		if err = s.deps.Artisans.Do(r.Context(), httpx.Request{Method: "GET", Path: path, Query: query}, &out); err != nil {
			domainkit.Fail(w, r, httpx.ToAppError(err))
			return
		}
		if out.Data.Items == nil || len(out.Data.Items) > 50 || out.Data.Before != nil && out.Data.Before.ValidateV7() != nil {
			domainkit.Fail(w, r, unavailable)
			return
		}
		for _, v := range out.Data.Items {
			if v.Command.ValidateV7() != nil || v.Version < 1 || v.Start.IsZero() || v.Complaints == nil {
				domainkit.Fail(w, r, unavailable)
				return
			}
		}
		domainkit.Data(w, http.StatusOK, out.Data)
		return
	}
	var in domainkit.ResidentComplaint
	var out struct{ Data domainkit.FeedbackReceipt }
	pre := func(ctx context.Context) error {
		body := domainkit.ResidentFeedbackCommand{ResidentComplaint: in}
		kind := "REPORT"
		if v := in.PublicReview; v != nil {
			if in.Reason != "" || in.Appeal != nil || len(in.Evidence) != 0 || !v.Independent || v.Dimensions["quality"] < 1 || v.Dimensions["quality"] > 5 {
				return apperrors.InvalidRequest("Submit an independent rating separately from complaints or appeals.")
			}
			var email string
			e := s.rt.Pool.QueryRow(ctx, "SELECT email FROM domain_accounts WHERE id=$1 AND status='ACTIVE'", domainkit.ActorID(ctx)).Scan(&email)
			if errors.Is(e, pgx.ErrNoRows) || e == nil && strings.TrimSpace(email) == "" {
				return apperrors.PermissionDenied("An active customer account is required.")
			}
			if e != nil {
				return e
			}
			body.EmailHash = security.SHA256Hex([]byte(strings.ToLower(strings.TrimSpace(email))))
			kind = "REVIEW"
		} else if in.Appeal != nil {
			kind = "APPEAL"
		}
		if len(in.Evidence) > 8 {
			return apperrors.InvalidRequest("Choose up to eight evidence files.")
		}
		for i, x := range in.Evidence {
			if slices.Contains(in.Evidence[:i], x) {
				return apperrors.InvalidRequest("Select distinct evidence files.")
			}
			if e := s.customerEvidence(ctx, x, "IMAGE", "VIDEO", "DOCUMENT"); e != nil {
				return e
			}
		}
		key := security.SHA256Hex([]byte(domainkit.ActorID(ctx).String() + ":" + path + ":" + role + ":" + r.Header.Get("Idempotency-Key")))
		if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: path, Query: query, Body: body, IdempotencyKey: key}, &out); e != nil {
			return httpx.ToAppError(e)
		}
		if out.Data.ID.ValidateV7() != nil || out.Data.Kind != kind || out.Data.State != "PENDING" {
			return unavailable
		}
		return nil
	}
	name := "resident.complaint." + role + "." + id.String()
	s.rt.CommandWithPre(w, r, name, &in, pre, func(context.Context, pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Status: http.StatusAccepted, Body: out.Data, Audit: &audit.Event{Action: "resident." + strings.ToLower(out.Data.Kind), TargetType: "feedback", TargetID: out.Data.ID}}, nil
	})
}
