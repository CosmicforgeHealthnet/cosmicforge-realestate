package usecases

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

// The surrounding query already restricts rows to the buyer's own
// feedback and responses to that buyer. GET and POST use identical outcomes.
const appealableDecision = `f.appeal_id IS NULL AND
 ((f.kind='REPORT' AND f.decision='CLEARED') OR (f.kind='REVIEW' AND f.decision='REMOVE') OR (f.kind='RESPONSE' AND f.decision='KEEP'))`

func managedFeedbackReceipt(v domainkit.SupplyVisit) domainkit.SupplyFeedbackReceipt {
	return domainkit.SupplyFeedbackReceipt{Version: v.Version, Report: v.Report, Command: v.Command, Request: v.Request, Booking: v.Booking, Digest: v.SourceDigest, Items: []domainkit.SupplyFeedbackItem{}}
}

// Bind claimants to the signed source and the actual actor behind the order.
// Other staff with billing access have no automatic right to their complaint.
func managedFeedbackItems(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, v domainkit.SupplyVisit, one *ids.ID) (domainkit.SupplyFeedbackReceipt, error) {
	out := managedFeedbackReceipt(v)
	rows, err := db.Query(ctx, `SELECT f.id,CASE WHEN f.kind='REPORT' THEN 'COMPLAINT' ELSE f.kind END,
 coalesce(f.effective_decision,'PENDING'),f.signal,f.parent_id,f.admin_case,f.created_at,f.decided_at,coalesce((`+appealableDecision+`),false)
 FROM provider_feedback_status f WHERE f.source_kind='BOOKING' AND f.source_id=$1 AND f.buyer_ref=$2
 AND f.provenance->>'supply_request'=$2::uuid::text AND f.provenance->>'source_domain'=$5
 AND ((f.author_role='BUYER' AND f.author_ref=$3)
 OR (f.kind='RESPONSE' AND f.effective_decision='KEEP' AND EXISTS(
 SELECT FROM provider_feedback p WHERE p.id=f.parent_id AND p.author_ref=$3 AND p.author_role='BUYER')))
 AND ($4::uuid IS NULL OR f.id=$4) ORDER BY f.id DESC LIMIT 100`, v.Booking, v.Request, domainkit.ActorID(ctx), one, requestcontext.From(ctx).Actor.Domain)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var item domainkit.SupplyFeedbackItem
		if err = rows.Scan(&item.ID, &item.Kind, &item.State, &item.Reason, &item.Parent, &item.Case, &item.Created, &item.Decided, &item.CanAppeal); err != nil {
			return out, err
		}
		if requestcontext.From(ctx).Actor.Domain != string(platform.DomainPropertyManager) {
			item.CanAppeal = false
		}
		out.Items = append(out.Items, item)
	}
	return out, rows.Err()
}

func (s *svc) managedFeedback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	booking, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	v, source, err := s.managedVisit(r.Context(), booking)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.applyVisitFeedback(w, r, v, source)
}
func (s *svc) applyVisitFeedback(w http.ResponseWriter, r *http.Request, v domainkit.SupplyVisit, source string) {
	booking := v.Booking
	if r.Method == "GET" {
		receipt, e := managedFeedbackItems(r.Context(), s.rt.Pool, v, nil)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if source == string(platform.DomainPropertyManager) {
			receipt.VisitState = v.State
			// A booking has a single buyer review. Never return another
			// buyer's feedback, case identifiers or authorship to a manager.
			if v.State == "COMPLETED" && len(v.Report) == 64 {
				e = s.rt.Pool.QueryRow(r.Context(), `SELECT NOT EXISTS(SELECT FROM provider_feedback WHERE source_kind='BOOKING' AND source_id=$1 AND kind='REVIEW')`, booking).Scan(&receipt.CanReview)
				if e != nil {
					domainkit.Fail(w, r, e)
					return
				}
			}
		}
		domainkit.Data(w, http.StatusOK, receipt)
		return
	}
	var c domainkit.SupplyFeedbackCommand
	s.rt.Command(w, r, "supply.feedback."+v.Request.String(), &c, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		in := c.Input
		actor := domainkit.ActorID(ctx)
		if _, e := hex.DecodeString(c.EmailHash); e != nil || len(c.EmailHash) != 64 || c.Command != v.Command || c.Request != v.Request || c.Digest != v.SourceDigest || actor.ValidateV7() != nil {
			return domainkit.Change{}, feedbackMissing()
		}
		if !jobText(in.Detail) || (in.Parent != nil) != (in.Kind == "APPEAL") || in.Kind != "REVIEW" && (len(in.Scores) != 0 || in.Independent) || in.Kind != "COMPLAINT" && in.Reason != "" {
			return domainkit.Change{}, apperrors.InvalidRequest("Provide only fields for this feedback type.")
		}
		// The actor and pending report can both change during an inspection.
		// Lock the booking before trusting the submitted version or its evidence.
		var version int64
		var digest string
		err := tx.QueryRow(ctx, `SELECT version,coalesce(report_digest,'') FROM artisan_service_bookings WHERE id=$1 AND buyer_ref=$2 AND state='CONFIRMED' FOR SHARE`, booking, v.Request).Scan(&version, &digest)
		if err != nil {
			return domainkit.Change{}, err
		}
		if in.Version != version || in.Report != v.Report || v.Report != "" && digest != v.Report {
			return domainkit.Change{}, feedbackChanged()
		}
		scope, err := feedbackSubject(ctx, tx, domainkit.BuyerFeedback{FeedbackInput: domainkit.FeedbackInput{Source: "BOOKING", SourceID: booking, Detail: in.Detail, Signal: in.Reason}, Buyer: v.Request, EmailHash: c.EmailHash}, in.Kind != "REVIEW")
		if err != nil {
			return domainkit.Change{}, err
		}
		var proof map[string]any
		if err = json.Unmarshal(scope.Proof, &proof); err != nil {
			return domainkit.Change{}, err
		}
		proof["supply_request"], proof["source_domain"], proof["command_id"], proof["source_digest"], proof["visit_version"] = v.Request, source, v.Command, v.SourceDigest, version
		kind := in.Kind
		body := domainkit.FeedbackInput{Dimensions: in.Scores, Detail: in.Detail, Signal: in.Reason}
		switch in.Kind {
		case "REVIEW":
			if v.State != "COMPLETED" || len(digest) != 64 || !in.Independent || in.Scores["quality"] == 0 {
				return domainkit.Change{}, apperrors.InvalidRequest("Confirm an independent review of completed work.")
			}
			for key, score := range in.Scores {
				if !reviewDimension("ARTISAN", key, score) {
					return domainkit.Change{}, apperrors.InvalidRequest("Use applicable dimensions scored from one through five.")
				}
			}
		case "COMPLAINT":
			if !slices.Contains([]string{"QUALITY", "DELIVERY", "PAYMENT", "WARRANTY", "FRAUD", "REVIEW", "PRIVACY", "CONTRACT", "UNSAFE_WORK", "WORKMANSHIP", "ABUSE", "COUNTERFEIT"}, in.Reason) {
				return domainkit.Change{}, apperrors.InvalidRequest("Choose a supported complaint reason.")
			}
			kind = "REPORT"
			proof["family"], proof["severity"], proof["author_role"] = "COMPLAINT", "STANDARD", "BUYER"
			if in.Reason == "UNSAFE_WORK" || in.Reason == "ABUSE" {
				proof["severity"] = "URGENT"
			}
			// Only the exact submitted report can provide supporting photographs.
			if v.Report != "" {
				err = tx.QueryRow(ctx, `SELECT ARRAY(SELECT e.media_id FROM artisan_visit_history h JOIN artisan_visit_evidence e ON e.booking_id=h.booking_id AND e.version=h.version WHERE h.booking_id=$1 AND h.action='submit' AND h.digest=$2 ORDER BY e.media_id LIMIT 8)`, booking, v.Report).Scan(&body.Evidence)
				if err != nil {
					return domainkit.Change{}, err
				}
			}
		case "APPEAL":
			var allowed bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_feedback_status f WHERE f.id=$1 AND f.source_id=$2 AND f.source_kind='BOOKING'
    AND f.buyer_ref=$3 AND f.provenance->>'supply_request'=$3::uuid::text AND (`+appealableDecision+`) AND f.provenance->>'source_domain'=$5
    AND ((f.author_ref=$4 AND f.author_role='BUYER' AND f.kind IN ('REPORT','REVIEW'))
      OR (f.kind='RESPONSE' AND f.decision='KEEP' AND EXISTS(SELECT FROM provider_feedback p WHERE p.id=f.parent_id AND p.author_ref=$4 AND p.author_role='BUYER'))))`, *in.Parent, booking, v.Request, actor, source).Scan(&allowed)
			if err != nil {
				return domainkit.Change{}, err
			}
			if !allowed || len(strings.TrimSpace(in.Detail)) < 10 {
				return domainkit.Change{}, feedbackMissing()
			}
		default:
			return domainkit.Change{}, apperrors.InvalidRequest("Choose review, complaint or appeal.")
		}
		scope.Proof, err = json.Marshal(proof)
		if err != nil {
			return domainkit.Change{}, err
		}
		ch, err := s.storeFeedback(ctx, tx, scope, kind, "BUYER", in.Parent, body)
		if err != nil {
			return ch, err
		}
		receipt, err := managedFeedbackItems(ctx, tx, v, &ch.Audit.TargetID)
		if err == nil && len(receipt.Items) != 1 {
			return domainkit.Change{}, feedbackChanged()
		}
		ch.Body = receipt
		return ch, err
	})
}
