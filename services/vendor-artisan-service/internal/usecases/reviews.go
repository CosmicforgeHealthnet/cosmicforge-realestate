package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func feedbackMissing() error {
	return apperrors.NotFound("RELATIONSHIP_NOT_FOUND", "No matching eligible relationship.")
}
func feedbackChanged() error {
	return apperrors.Conflict("FEEDBACK_CHANGED", "Check the current feedback status and existing submissions.")
}

type feedbackScope struct {
	Workspace, Category, Listing, Buyer, SourceID ids.ID
	Role, Source                                  string
	Proof                                         json.RawMessage
}

// Bind every decision to the originating purchase or booking and the listing
// version actually supplied. Never accept a buyer-provided seller identity.
func feedbackSubject(ctx context.Context, tx pgx.Tx, in domainkit.BuyerFeedback, report bool) (feedbackScope, error) {
	scope := feedbackScope{Buyer: in.Buyer, Source: in.Source, SourceID: in.SourceID, Role: "VENDOR"}
	var sql string
	switch in.Source {
	case "BOOKING":
		scope.Role = "ARTISAN"
		sql = `SELECT s.workspace_id,v.category_case_id,s.id,jsonb_build_object('service_version',t.service_version,'report_digest',b.report_digest,'visit_state',b.visit_state,'slot_id',t.id)
 FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id
 JOIN artisan_service_reviews v ON v.service_id=t.service_id AND v.version=t.service_version
 WHERE b.id=$1 AND b.buyer_ref=$2 AND (b.state='CONFIRMED' AND b.visit_state='COMPLETED' OR $3 AND b.accepted_at IS NOT NULL)`
		if signedBuyer(ctx, in.Buyer) {
			sql += marketplaceBooking
		}
		sql += " FOR SHARE OF b"
	case "RENTAL":
		sql = `SELECT e.workspace_id,v.category_case_id,e.product_id,jsonb_build_object('product_version',e.product_version,'serial_digest',encode(sha256(convert_to(e.serial,'UTF8')),'hex'),'equipment_id',e.id,'payment_quote',b.payment_quote,'agreement_digest',b.agreement->>'digest')
 FROM vendor_rentals b JOIN vendor_equipment e ON e.id=b.equipment_id
 JOIN vendor_publication_reviews v ON v.product_id=e.product_id AND v.version=e.product_version
 WHERE b.id=$1 AND b.buyer_ref=$2 AND b.continuation_of IS NULL AND (b.state='CLOSED' OR $3 AND b.state NOT IN ('QUOTED','EXPIRED')) FOR SHARE OF b`
	case "CUSTOM_ORDER":
		sql = `SELECT b.workspace_id,v.category_case_id,b.product_id,jsonb_build_object('product_version',b.product_version,'sku_id',b.sku_id,'balance_id',b.balance_id)
 FROM vendor_custom_orders b JOIN vendor_publication_reviews v ON v.product_id=b.product_id AND v.version=b.product_version
 WHERE b.id=$1 AND b.buyer_ref=$2 AND (b.state IN ('DELIVERED','WARRANTY_CLAIM','REMEDY_PROPOSED','REMEDY_DISPUTED') OR $3) FOR SHARE OF b`
	case "ORDER_LINE":
		sql = `SELECT o.workspace_id,v.category_case_id,sku.product_id,jsonb_build_object('order_id',o.id,'sku_id',l.sku_id,'product_version',v.version,
 'payment_quote',o.acceptance_ref,'batches',(SELECT jsonb_agg(DISTINCT stock.batch) FROM vendor_shipments sh JOIN vendor_manifest_lots ml ON ml.shipment_id=sh.id
 JOIN vendor_stock_reservations res ON res.id=ml.reservation_id JOIN vendor_stock_lots stock ON stock.id=res.lot_id WHERE sh.line_id=l.id AND sh.state='ACCEPTED'))
 FROM vendor_order_lines l JOIN vendor_seller_orders o ON o.id=l.order_id
 JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 JOIN vendor_product_skus sku ON sku.variant_id=l.sku_id AND sku.workspace_id=o.workspace_id
 JOIN vendor_publication_reviews v ON v.product_id=sku.product_id AND v.version=(l.snapshot->>'product_version')::bigint
 WHERE l.id=$1 AND q.buyer_ref=$2 AND ($3 OR (o.state='COLLECTED' AND ` + verifiedReviewPayment + `
 AND EXISTS(SELECT FROM vendor_shipments sh WHERE sh.line_id=l.id AND sh.state='ACCEPTED'))) FOR SHARE OF o`
	default:
		return scope, feedbackMissing()
	}
	err := tx.QueryRow(ctx, sql, in.SourceID, in.Buyer, report).Scan(&scope.Workspace, &scope.Category, &scope.Listing, &scope.Proof)
	if errors.Is(err, pgx.ErrNoRows) {
		return scope, feedbackMissing()
	}
	if err != nil {
		return scope, err
	}
	// A transient hash flags direct owner/staff conflicts without storing a
	// Marketplace address or linking identities across domains.
	var related bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM domain_accounts a WHERE (a.id=$2 OR encode(sha256(convert_to(lower(trim(a.email)),'UTF8')),'hex')=$3)
 AND (EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=$1 AND m.account_id=a.id)
 OR EXISTS(SELECT FROM provider_staff g WHERE g.workspace_id=$1 AND g.account_id=a.id)))`, scope.Workspace, in.Buyer, in.EmailHash).Scan(&related)
	if err != nil {
		return scope, err
	}
	if related && !report {
		return scope, apperrors.PermissionDenied("A related party cannot review this provider.")
	}
	// Keep evidence and machine-observed warning signs distinct from an
	// allegation. They guide human review and never set grant state here.
	if err = tx.QueryRow(ctx, `SELECT $1::jsonb||jsonb_build_object('signals',jsonb_strip_nulls(jsonb_build_object(
 'related_account',CASE WHEN $2::boolean THEN true END,
 'same_buyer_reused_text',CASE WHEN EXISTS(SELECT FROM provider_feedback f WHERE f.buyer_ref=$3 AND f.source_id<>$4 AND lower(f.detail)=lower(trim($5::text))) THEN true END,
 'same_listing_repeated_signal',CASE WHEN $6::text<>'' AND EXISTS(SELECT FROM provider_feedback f WHERE f.listing_id=$7 AND f.signal=$6 AND f.buyer_ref<>$3) THEN true END,
 'prior_evidence_reused',CASE WHEN EXISTS(SELECT FROM provider_feedback f WHERE f.source_id<>$4 AND f.evidence && $8::uuid[]) THEN true END,
 'open_or_confirmed_recall',CASE WHEN EXISTS(SELECT FROM vendor_recall_cases c WHERE c.product_id=$7 AND c.state IN ('PENDING','RECALLED')) THEN true END)))`,
		scope.Proof, related, in.Buyer, in.SourceID, in.Detail, in.Signal, scope.Listing, in.Evidence).Scan(&scope.Proof); err != nil {
		return scope, err
	}
	err = recordInvestigationFacts(ctx, tx, &scope)
	return scope, err
}

func (s *svc) submitFeedback(report bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in domainkit.BuyerFeedback
		kind := "REVIEW"
		if report {
			kind = "REPORT"
		}
		s.rt.Command(w, r, "feedback."+strings.ToLower(kind), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if !signedBuyer(ctx, in.Buyer) || len(in.EmailHash) != 64 || in.SourceID.ValidateV7() != nil {
				return domainkit.Change{}, feedbackMissing()
			}
			if !jobText(in.Detail) || len(in.Evidence) > 8 {
				return domainkit.Change{}, apperrors.InvalidRequest("Provide details and at most eight evidence files.")
			}
			scope, e := feedbackSubject(ctx, tx, in, report)
			if e != nil {
				return domainkit.Change{}, e
			}
			if report {
				for i, media := range in.Evidence {
					if media.ValidateV7() != nil || slices.Contains(in.Evidence[:i], media) {
						return domainkit.Change{}, apperrors.InvalidRequest("Choose distinct evidence files.")
					}
				}
				if len(in.Dimensions) != 0 || !slices.Contains([]string{"FAKE_VENDOR", "COUNTERFEIT", "UNSAFE", "FALSE_STOCK", "PRICE", "INFLATED_QUOTE", "FALSE_CREDENTIALS", "FALSE_EVIDENCE", "FALSE_PROGRESS", "PAYMENT_DIVERSION", "SUBSTITUTION", "FAKE_REVIEW", "DUPLICATE_REFUND", "ACCOUNT_TAKEOVER"}, in.Signal) {
					return domainkit.Change{}, apperrors.InvalidRequest("Choose a supported investigation reason.")
				}
			} else {
				if !in.Independent || in.Signal != "" || len(in.Evidence) > 0 || in.Dimensions["quality"] == 0 {
					return domainkit.Change{}, apperrors.InvalidRequest("Provide a quality score and attest to an independent, unpaid review.")
				}
				for k, v := range in.Dimensions {
					if !reviewDimension(scope.Role, k, v) {
						return domainkit.Change{}, apperrors.InvalidRequest("Use applicable dimensions scored from one through five.")
					}
				}
			}
			return s.storeFeedback(ctx, tx, scope, kind, "BUYER", nil, in.FeedbackInput)
		})
	}
}

// Response is a scored aspect of the service, independent from a
// provider's later public reply. Older reviews need only the quality score.
func reviewDimension(role, key string, score int) bool {
	if score < 1 || score > 5 {
		return false
	}
	switch key {
	case "quality", "cost_accuracy", "punctuality", "communication", "safety", "warranty":
		return true
	case "authenticity":
		return role == "VENDOR"
	case "response", "cleanliness", "workmanship":
		return role == "ARTISAN"
	default:
		return false
	}
}

func (s *svc) storeFeedback(ctx context.Context, tx pgx.Tx, scope feedbackScope, kind, author string, parent *ids.ID, in domainkit.FeedbackInput) (domainkit.Change, error) {
	if in.Dimensions == nil {
		in.Dimensions = map[string]int{}
	}
	if in.Evidence == nil {
		in.Evidence = []ids.ID{}
	}
	id := ids.New()
	tag, e := tx.Exec(ctx, `INSERT INTO provider_feedback(id,kind,parent_id,workspace_id,role,category_case_id,listing_id,source_kind,source_id,buyer_ref,author_role,author_ref,dimensions,detail,signal,evidence,provenance)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,
 $17::jsonb||jsonb_build_object('legal_type',w.legal_type,'category_key',c.category_key,
 'mixed',CASE $8::text WHEN 'BOOKING' THEN EXISTS(SELECT FROM provider_mixed_checkouts WHERE booking_id=$9)
 WHEN 'ORDER_LINE' THEN EXISTS(SELECT FROM provider_mixed_checkouts m JOIN vendor_order_lines l ON l.order_id=m.order_id WHERE l.id=$9)
 ELSE false END,'emergency',$8='BOOKING' AND EXISTS(SELECT FROM artisan_service_bookings b WHERE b.id=$9 AND b.snapshot->'quote'->'demand' ? 'urgent'))
 FROM provider_workspaces w JOIN provider_category_verification_cases c ON c.workspace_id=w.id AND c.id=$6
 WHERE w.id=$4 AND c.provider_role=$5 ON CONFLICT DO NOTHING`, id, kind, parent, scope.Workspace, scope.Role, scope.Category, scope.Listing, scope.Source, scope.SourceID, scope.Buyer, author, domainkit.ActorID(ctx), in.Dimensions, strings.TrimSpace(in.Detail), in.Signal, in.Evidence, scope.Proof)
	if e != nil {
		return domainkit.Change{}, e
	}
	if tag.RowsAffected() != 1 {
		return domainkit.Change{}, feedbackChanged()
	}
	if _, e = tx.Exec(ctx, "INSERT INTO provider_feedback_cases(feedback_id) VALUES($1)", id); e != nil {
		return domainkit.Change{}, e
	}
	event := "artisan.review.submitted.v1"
	if kind == "REPORT" {
		event = "artisan.fraud.flagged.v1"
		var classification struct {
			Family string `json:"family"`
		}
		if err := json.Unmarshal(scope.Proof, &classification); err != nil {
			return domainkit.Change{}, err
		}
		if classification.Family == "COMPLAINT" || classification.Family == "INCIDENT" {
			event = "artisan.complaint.filed.v1"
		}
	}
	if e = s.emit(ctx, tx, event, "feedback", id, map[string]any{"id": id, "kind": kind, "role": scope.Role}); e != nil {
		return domainkit.Change{}, e
	}
	return domainkit.Change{Status: 202, Body: domainkit.FeedbackReceipt{ID: id, Kind: kind, State: "PENDING"}, Audit: &audit.Event{Action: "feedback." + strings.ToLower(kind), TargetType: "feedback", TargetID: id}}, nil
}

func (s *svc) feedbackReply(role string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var input struct {
			Detail string `json:"detail"`
		}
		author := "PROVIDER"
		predicate := "(EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=f.workspace_id AND m.account_id=$2 AND m.membership='OWNER') OR f.kind='REPORT' AND f.author_role='PROVIDER' AND f.author_ref=$2 AND f.effective_decision='CLEARED')"
		if role == "BUYER" {
			author = "BUYER"
			predicate = "f.buyer_ref=$2 AND NOT f.provenance ? 'supply_request'"
		}
		kind := "APPEAL"
		if role == "ARTISAN" || role == "VENDOR" {
			kind = "RESPONSE"
		}
		s.rt.Command(w, r, "feedback."+strings.ToLower(kind), &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if !jobText(input.Detail) || len(strings.TrimSpace(input.Detail)) < 10 {
				return domainkit.Change{}, apperrors.InvalidRequest("Provide 10 to 1500 characters of context.")
			}
			actor := domainkit.ActorID(ctx)
			if author == "BUYER" && !signedBuyer(ctx, actor) {
				return domainkit.Change{}, feedbackMissing()
			}
			var scope feedbackScope
			var parent, decision, originalRole string
			var original ids.ID
			e := tx.QueryRow(ctx, `SELECT f.workspace_id,f.category_case_id,f.listing_id,f.role,f.buyer_ref,f.source_kind,f.source_id,f.provenance,f.kind,f.effective_decision,f.author_role,f.author_ref
 FROM provider_feedback_status f WHERE f.id=$1 AND f.decision IS NOT NULL AND f.kind<>'APPEAL' AND `+predicate, id, actor).Scan(&scope.Workspace, &scope.Category, &scope.Listing, &scope.Role, &scope.Buyer, &scope.Source, &scope.SourceID, &scope.Proof, &parent, &decision, &originalRole, &original)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, feedbackMissing()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if kind == "RESPONSE" {
				if parent != "REVIEW" || decision != "KEEP" || scope.Role != role {
					return domainkit.Change{}, feedbackMissing()
				}
			} else {
				// Only the adversely affected party may consume the single appeal.
				buyerCan := parent == "REPORT" && decision == "CLEARED" || parent == "REVIEW" && decision == "REMOVE" || parent == "RESPONSE" && decision == "KEEP"
				if parent == "REPORT" && decision == "CLEARED" {
					if originalRole != author || original != actor {
						return domainkit.Change{}, feedbackMissing()
					}
				} else if buyerCan != (author == "BUYER") {
					return domainkit.Change{}, feedbackMissing()
				}
			}
			return s.storeFeedback(ctx, tx, scope, kind, author, &id, domainkit.FeedbackInput{Detail: input.Detail})
		})
	}
}
