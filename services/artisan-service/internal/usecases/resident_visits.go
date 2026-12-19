package usecases

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func (s *svc) residentAuthority(ctx context.Context, id ids.ID, role, before string, command *ids.ID) (domainkit.ResidentAuthority, error) {
	var out struct{ Data domainkit.ResidentAuthority }
	actor := domainkit.ActorID(ctx)
	if !signedBuyer(ctx, actor) || role != "TENANT" && role != "GUEST" {
		return out.Data, feedbackMissing()
	}
	if s.rt.Owner == nil {
		return out.Data, apperrors.Unavailable("Resident authority unavailable.")
	}
	q := url.Values{"relationship": {role}}
	if command != nil {
		q.Set("command_id", command.String())
	}
	if before != "" {
		if _, e := ids.ParseV7(before); e != nil || command != nil {
			return out.Data, apperrors.InvalidRequest("Invalid resident visit cursor.")
		}
		q.Set("before", before)
	}
	if e := s.rt.Owner.Do(ctx, httpx.Request{Method: "GET", Path: domainkit.OwnerPrefix + "/resident-visits/" + id.String() + "/authority", Query: q}, &out); e != nil {
		return out.Data, httpx.ToAppError(e)
	}
	v := out.Data
	if v.Occupancy != id || v.Actor != actor || v.Relationship != role || v.Version < 1 || v.Start.IsZero() || !v.Start.Before(v.Until) || v.Until.After(time.Now().Add(time.Minute)) || len(v.Orders) > 50 ||
		v.Before != nil && (len(v.Orders) != 50 || *v.Before != v.Orders[49].Command) || command != nil && (len(v.Orders) != 1 || v.Orders[0].Command != *command) {
		return out.Data, feedbackMissing()
	}
	last := before
	for _, o := range v.Orders {
		if _, e := hex.DecodeString(o.Digest); e != nil || len(o.Digest) != 64 || o.Command.ValidateV7() != nil || last != "" && o.Command.String() >= last {
			return out.Data, feedbackMissing()
		}
		last = o.Command.String()
	}
	return v, nil
}

func residentScope(v domainkit.ResidentAuthority) string {
	return security.SHA256Hex([]byte(v.Relationship + ":" + v.Occupancy.String() + ":" + v.Actor.String()))
}

// An occupancy by itself is insufficient. The Owner grant must describe
// this exact service and the visit must have a recorded arrival within it.
const residentVisitFrom = ` FROM jsonb_to_recordset($1::jsonb) ord(command_id uuid,digest text)
 JOIN managed_supply_requests p ON p.command_id=ord.command_id AND p.digest=ord.digest
 JOIN artisan_job_requests j ON j.id=p.job_id AND j.buyer_ref=p.id AND j.state='ACCEPTED'
 JOIN artisan_service_bookings b ON b.id=j.booking_id AND b.buyer_ref=p.id AND b.state='CONFIRMED'
 JOIN artisan_service_slots t ON t.id=b.slot_id
 WHERE p.mandate_source='OWNER' AND p.organisation_id IS NULL AND p.action='SUPPLY_SERVICE'
 AND EXISTS(SELECT FROM artisan_visit_history h WHERE h.booking_id=b.id AND h.action='check-in' AND h.created_at>=$2 AND h.created_at<$3)`

func (s *svc) residentVisits(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	role := r.URL.Query().Get("relationship")
	if r.Method == http.MethodGet {
		v, e := s.residentAuthority(r.Context(), id, role, r.URL.Query().Get("before"), nil)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		rows, e := s.rt.Pool.Query(r.Context(), `SELECT p.command_id,b.version,t.starts_at,b.visit_state,
 coalesce((SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object('id',f.id,'kind',CASE f.kind WHEN 'REPORT' THEN 'COMPLAINT' ELSE f.kind END,
 'state',coalesce(f.effective_decision,'PENDING'),'reason',f.signal,'parent_id',f.parent_id,'admin_case_id',f.admin_case,'created_at',f.created_at,'decided_at',f.decided_at))
 ORDER BY f.id DESC) FROM provider_feedback_status f WHERE f.author_ref=$4 AND f.author_role='BUYER' AND f.source_kind='BOOKING'
 AND f.source_id=b.id AND f.buyer_ref=p.id AND f.provenance->>'resident_scope'=$5),'[]'::jsonb)`+residentVisitFrom+` ORDER BY p.command_id DESC`, v.Orders, v.Start, v.Until, v.Actor, residentScope(v))
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		items, e := pgx.CollectRows(rows, pgx.RowToStructByPos[domainkit.ResidentVisit])
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		domainkit.Data(w, http.StatusOK, domainkit.ResidentPage{Items: items, Before: v.Before})
		return
	}
	var in domainkit.ResidentComplaint
	var v domainkit.ResidentAuthority
	pre := func(ctx context.Context) error {
		if in.Command.ValidateV7() != nil || in.Version < 1 || !jobText(in.Detail) || len(in.Evidence) > 8 {
			return apperrors.InvalidRequest("Choose a visit and provide details.")
		}
		for i, x := range in.Evidence {
			if x.ValidateV7() != nil || slices.Contains(in.Evidence[:i], x) {
				return apperrors.InvalidRequest("Choose distinct evidence files.")
			}
		}
		if in.Appeal != nil {
			if in.Appeal.ValidateV7() != nil || in.Reason != "" || len(strings.TrimSpace(in.Detail)) < 10 {
				return apperrors.InvalidRequest("Supply the original complaint and grounds for appeal.")
			}
		} else if !slices.Contains([]string{"QUALITY", "DELIVERY", "PAYMENT", "WARRANTY", "FRAUD", "REVIEW", "PRIVACY", "CONTRACT", "UNSAFE_WORK", "WORKMANSHIP", "ABUSE", "COUNTERFEIT", "INSURANCE", "EMERGENCY", "MIXED"}, in.Reason) {
			return apperrors.InvalidRequest("Choose a supported complaint reason.")
		}
		var e error
		v, e = s.residentAuthority(ctx, id, role, "", &in.Command)
		return e
	}
	s.rt.CommandWithPre(w, r, "resident.complaint."+role+"."+id.String(), &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var booking, request ids.ID
		var version int64
		e := tx.QueryRow(ctx, `SELECT b.id,p.id,b.version`+residentVisitFrom+` FOR SHARE OF b,j,p`, v.Orders, v.Start, v.Until).Scan(&booking, &request, &version)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, feedbackMissing()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if version != in.Version {
			return domainkit.Change{}, feedbackChanged()
		}
		key := residentScope(v)
		kind := "REPORT"
		if in.Appeal != nil {
			var allowed bool
			e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_feedback_status WHERE id=$1 AND source_id=$2 AND buyer_ref=$3 AND author_ref=$4
 AND provenance->>'resident_scope'=$5 AND kind='REPORT' AND decision='CLEARED' AND appeal_id IS NULL)`, *in.Appeal, booking, request, v.Actor, key).Scan(&allowed)
			if e != nil {
				return domainkit.Change{}, e
			}
			if !allowed {
				return domainkit.Change{}, feedbackMissing()
			}
			kind = "APPEAL"
		}
		body := domainkit.FeedbackInput{Source: "BOOKING", SourceID: booking, Detail: in.Detail, Signal: in.Reason, Evidence: in.Evidence}
		scope, e := feedbackSubject(ctx, tx, domainkit.BuyerFeedback{FeedbackInput: body, Buyer: request}, true)
		if e != nil {
			return domainkit.Change{}, e
		}
		var proof map[string]any
		if e = json.Unmarshal(scope.Proof, &proof); e != nil {
			return domainkit.Change{}, e
		}
		proof["family"], proof["author_role"], proof["resident_scope"], proof["occupancy_version"] = "COMPLAINT", role, key, v.Version
		proof["supply_request"], proof["source_domain"], proof["command_id"], proof["source_digest"], proof["visit_version"] = request, "marketplace", in.Command, v.Orders[0].Digest, version
		if in.Reason == "UNSAFE_WORK" || in.Reason == "ABUSE" || in.Reason == "EMERGENCY" {
			proof["severity"] = "URGENT"
		}
		scope.Proof, e = json.Marshal(proof)
		if e != nil {
			return domainkit.Change{}, e
		}
		return s.storeFeedback(ctx, tx, scope, kind, "BUYER", in.Appeal, body)
	})
}
