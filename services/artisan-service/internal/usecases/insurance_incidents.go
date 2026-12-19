package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) caseFiles(ctx context.Context, buyer bool, files []ids.ID) error {
	actor := domainkit.ActorID(ctx)
	if buyer && !signedBuyer(ctx, actor) {
		return feedbackMissing()
	}
	if len(files) > 8 {
		return apperrors.InvalidRequest("Choose at most eight evidence files.")
	}
	for i, id := range files {
		if id.ValidateV7() != nil || slices.Contains(files[:i], id) {
			return apperrors.InvalidRequest("Choose distinct evidence files.")
		}
		if buyer {
			continue
		} // Marketplace verifies the delegated user's private assets.
		f, err := s.rt.MediaMetadata(ctx, id)
		if err != nil {
			return err
		}
		if f.ID != id || f.OwnerID != actor || f.OwnerDomain != "artisan" || f.OwnerType != "USER" || f.Status != "READY" || f.ScanStatus != "CLEAN" || f.Classification != "DOMAIN_RESTRICTED" || !slices.Contains([]string{"IMAGE", "DOCUMENT", "VIDEO"}, f.Class) {
			return apperrors.PermissionDenied("Choose private, scanned evidence belonging to this account.")
		}
	}
	return nil
}

// Resolve both parties and the earliest reportable time from the original
// transaction. Staff may only file against a job actually assigned to them.
func incidentScope(ctx context.Context, tx pgx.Tx, in domainkit.IncidentReport, buyer bool) (feedbackScope, *ids.ID, error) {
	var empty feedbackScope
	sql := map[string]string{
		"BOOKING":      "SELECT buyer_ref,accepted_at FROM artisan_service_bookings WHERE id=$1 AND accepted_at IS NOT NULL",
		"RENTAL":       "SELECT buyer_ref,confirmed_at FROM vendor_rentals WHERE id=$1 AND confirmed_at IS NOT NULL",
		"CUSTOM_ORDER": "SELECT buyer_ref,created_at FROM vendor_custom_orders WHERE id=$1 AND buyer_ref IS NOT NULL",
		"ORDER_LINE": `SELECT q.buyer_ref,o.created_at FROM vendor_order_lines l JOIN vendor_seller_orders o ON o.id=l.order_id
 JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id WHERE l.id=$1`,
	}[in.Source]
	if sql == "" {
		return empty, nil, feedbackMissing()
	}
	var customer ids.ID
	var start time.Time
	actor := domainkit.ActorID(ctx)
	err := tx.QueryRow(ctx, sql, in.SourceID).Scan(&customer, &start)
	if errors.Is(err, pgx.ErrNoRows) {
		return empty, nil, feedbackMissing()
	}
	if err != nil {
		return empty, nil, err
	}
	if buyer && actor != customer || in.Occurred != nil && in.Occurred.Before(start) {
		return empty, nil, feedbackMissing()
	}
	scope, err := feedbackSubject(ctx, tx, domainkit.BuyerFeedback{Buyer: customer, FeedbackInput: domainkit.FeedbackInput{Source: in.Source, SourceID: in.SourceID, Detail: in.Detail, Signal: in.Reason, Evidence: in.Files}}, true)
	if err != nil || buyer {
		return scope, nil, err
	}
	var owner ids.ID
	err = tx.QueryRow(ctx, "SELECT created_by FROM provider_workspaces WHERE id=$1 FOR SHARE", scope.Workspace).Scan(&owner)
	if err != nil || actor == owner {
		return scope, nil, err
	}
	if in.Source != "BOOKING" {
		return empty, nil, feedbackMissing()
	}
	var member ids.ID
	err = tx.QueryRow(ctx, `SELECT g.id FROM artisan_crew_assignments ca JOIN artisan_worker_shifts sh ON sh.id=ca.shift_id
 JOIN artisan_worker_checks q ON q.id=sh.qualification_id JOIN provider_staff g ON g.id=q.membership_id
 WHERE ca.booking_id=$1 AND g.workspace_id=$2 AND g.account_id=$3 AND g.state='ACTIVE' AND 'ARTISAN_FIELD'=ANY(g.permissions) AND ca.released_at IS NULL
 FOR SHARE OF g,ca`, in.SourceID, scope.Workspace, actor).Scan(&member)
	if errors.Is(err, pgx.ErrNoRows) {
		err = feedbackMissing()
	}
	return scope, &member, err
}

func (s *svc) reportCase(buyer, incident, job bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in domainkit.IncidentReport
		action := "complaint.open"
		author := "PROVIDER"
		if buyer {
			author = "BUYER"
		}
		if incident {
			action = "incident.report"
		}
		pre := func(ctx context.Context) error {
			if job {
				id, e := pathID(r)
				if e != nil {
					return e
				}
				if in.Source != "" && in.Source != "BOOKING" || in.SourceID != ids.Nil && in.SourceID != id {
					return feedbackMissing()
				}
				in.Source, in.SourceID = "BOOKING", id
			}
			reasons := []string{"QUALITY", "DELIVERY", "PAYMENT", "WARRANTY", "COUNTERFEIT", "FRAUD", "REVIEW", "PRIVACY", "CONTRACT", "INSURANCE", "EMERGENCY", "WORKMANSHIP", "RETURN", "ABUSE", "MIXED"}
			if incident {
				reasons = []string{"ACCIDENT", "INJURY", "PROPERTY_DAMAGE", "LOSS", "UNSAFE_WORK"}
				if in.Occurred == nil || in.Occurred.After(s.rt.Now()) || len(in.Files) == 0 {
					return apperrors.InvalidRequest("Provide the incident time and supporting evidence.")
				}
			}
			if !slices.Contains(reasons, in.Reason) || !jobText(in.Detail) || !incident && in.Occurred != nil {
				return apperrors.InvalidRequest("Provide a supported reason and details.")
			}
			return s.caseFiles(ctx, buyer, in.Files)
		}
		s.rt.CommandWithPre(w, r, action, &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			scope, member, err := incidentScope(ctx, tx, in, buyer)
			if err != nil {
				return domainkit.Change{}, err
			}
			severity := "STANDARD"
			if incident || in.Reason == "ABUSE" || in.Reason == "EMERGENCY" {
				severity = "URGENT"
			}
			family := "COMPLAINT"
			if incident {
				family = "INCIDENT"
			}
			var proof map[string]any
			if err = json.Unmarshal(scope.Proof, &proof); err != nil {
				return domainkit.Change{}, err
			}
			proof["family"], proof["severity"], proof["occurred_at"], proof["membership_id"], proof["author_role"] = family, severity, in.Occurred, member, author
			scope.Proof, err = json.Marshal(proof)
			if err != nil {
				return domainkit.Change{}, err
			}
			ch, err := s.storeFeedback(ctx, tx, scope, "REPORT", author, nil, domainkit.FeedbackInput{Detail: in.Detail, Signal: in.Reason, Evidence: in.Files})
			if err != nil {
				return ch, err
			}
			id := ch.Audit.TargetID
			if incident {
				if _, err = tx.Exec(ctx, "INSERT INTO provider_incidents(id,occurred_at,membership_id) VALUES($1,$2,$3)", id, in.Occurred, member); err != nil {
					return ch, err
				}
				if in.Reason == "UNSAFE_WORK" || in.Reason == "ACCIDENT" || in.Reason == "INJURY" {
					var booking *ids.ID
					switch in.Source {
					case "BOOKING":
						booking = &in.SourceID
					case "RENTAL":
						// Only the confirmed, still active agreement can stop its linked
						// operator. Do not copy private incident evidence into field records.
						err = tx.QueryRow(ctx, `SELECT operator_booking FROM vendor_rentals WHERE id=$1
						  AND state IN ('CONFIRMED','OUT','BREAKDOWN','OVERDUE') AND operator_booking IS NOT NULL FOR SHARE`, in.SourceID).Scan(&booking)
						if err != nil && !errors.Is(err, pgx.ErrNoRows) {
							return ch, err
						}
					}
					if booking != nil {
						if _, err = s.stopField(ctx, tx, *booking, in.Reason, &id); err != nil {
							return ch, err
						}
					}
				}
				if err = s.emit(ctx, tx, "artisan.incident.reported.v1", "incident", id, map[string]any{"id": id, "role": scope.Role}); err != nil {
					return ch, err
				}
			}
			ch.Audit.Action = action
			ch.Body = domainkit.ClaimReceipt{ID: id, Version: 1, State: "PENDING"}
			return ch, nil
		})
	}
}

const eligibleIncidentCover = ` FROM provider_cover_versions p JOIN provider_cover_checks c ON c.policy_id=p.id
 WHERE p.category_case_id=f.category_case_id AND p.role=f.role AND p.workspace_id=f.workspace_id
 AND (p.membership_id IS NULL OR p.membership_id=i.membership_id)
 AND NOT EXISTS(SELECT FROM provider_evidence_signals sig WHERE sig.source_kind='media' AND sig.source_id=p.evidence AND sig.precedence>=3)
 AND p.starts_at<=i.occurred_at AND p.ends_at>i.occurred_at AND c.status IN ('VERIFIED','EXPIRED') AND c.valid_until>i.occurred_at `

func (s *svc) ownReports(buyer bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		author := "PROVIDER"
		if buyer {
			if !signedBuyer(r.Context(), domainkit.ActorID(r.Context())) {
				domainkit.Fail(w, r, feedbackMissing())
				return
			}
			author = "BUYER"
		}
		s.privatePage(w, r, `SELECT f.id,jsonb_build_object('id',f.id,'source_kind',f.source_kind,'source_id',f.source_id,'reason',f.signal,'detail',f.detail,
  'state',coalesce(f.effective_decision,'PENDING'),'admin_case_id',f.admin_case,'decided_at',f.decided_at,'appeal_id',f.appeal_id,
  'created_at',f.created_at,'occurred_at',i.occurred_at,'severity',f.provenance->>'severity','coverage',coalesce((SELECT jsonb_agg(jsonb_build_object(
   'id',p.id,'kind',p.kind,'issuer',p.terms->>'issuer','limit_minor',p.terms->'limit_minor','currency',p.terms->>'currency','exclusions',p.terms->>'exclusions'))`+eligibleIncidentCover+`),'[]'::jsonb))
 FROM provider_feedback_status f LEFT JOIN provider_incidents i ON i.id=f.id
 WHERE f.author_ref=$1 AND f.author_role=$3 AND f.kind='REPORT' AND NOT f.provenance ? 'supply_request' AND ($2::uuid IS NULL OR f.id<$2) ORDER BY f.id DESC LIMIT 51`, author)
	}
}
