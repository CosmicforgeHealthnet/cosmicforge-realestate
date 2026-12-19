package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func visitChanged() error {
	return apperrors.Conflict("VISIT_CHANGED", "Check the appointment time, worker, code and latest visit status.")
}

const visitScope = ` FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id
 JOIN artisan_services s ON s.id=t.service_id JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id AND m.account_id=t.worker_id AND m.membership='OWNER'
 JOIN domain_accounts a ON a.id=t.worker_id AND a.status='ACTIVE'
 WHERE b.id=$1 AND b.state='CONFIRMED' AND t.closed_at IS NULL AND `

// Work remains tied to the accepted revision even after a listing is edited.
func visitProof(ctx context.Context, db querier, id ids.ID, lock bool) (saleScope, error) {
	sql := `SELECT t.service_id,s.workspace_id,c.id,l.id,c.verification_id,l.verification_id,l.subject_id,v.policy_id,l.requirement_key,c.category_key
 FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id
 JOIN artisan_service_reviews v ON v.service_id=t.service_id AND v.version=t.service_version AND v.decision='KEEP'
 JOIN provider_category_verification_cases c ON c.id=v.category_case_id AND c.workspace_id=s.workspace_id AND c.provider_role='ARTISAN'
 JOIN provider_eligibility_reviews r ON r.category_case_id=c.id AND r.category_verification_id=c.verification_id AND r.state='APPROVED' AND r.expires_at>clock_timestamp()
 JOIN provider_workspace_verification_cases l ON l.id=r.legal_case_id AND l.workspace_id=s.workspace_id AND l.verification_id=r.legal_verification_id
 JOIN provider_category_grants cg ON cg.category_case_id=c.id AND cg.state='ACTIVE'
 JOIN provider_role_grants g ON g.id=cg.role_id AND g.role='ARTISAN' AND g.state='ACTIVE' AND g.workspace_id=s.workspace_id WHERE b.id=$1`
	if lock {
		sql += " FOR SHARE OF g,cg,c,l,r,v"
	}
	var v saleScope
	e := db.QueryRow(ctx, sql, id).Scan(&v.Product, &v.Workspace, &v.Category, &v.Legal, &v.CategoryProof, &v.LegalProof, &v.Subject, &v.Policy, &v.Requirement, &v.Key)
	if errors.Is(e, pgx.ErrNoRows) {
		return v, visitChanged()
	}
	return v, e
}
func (s *svc) visitPhotos(ctx context.Context, id, workspace ids.ID, action string, files []ids.ID) error {
	purpose := map[string]string{"start": "SERVICE_BEFORE", "progress": "SERVICE_DURING", "submit": "SERVICE_AFTER", "propose-change": "SERVICE_CHANGE"}[action]
	if purpose == "" && len(files) == 0 {
		return nil
	}
	if purpose == "" || len(files) < 1 || len(files) > 8 {
		return apperrors.InvalidRequest("Attach one to eight scanned visit photographs.")
	}
	var legal string
	e := s.rt.Pool.QueryRow(ctx, "SELECT w.legal_type FROM provider_workspaces w WHERE w.id=$1 AND (w.created_by=$2 OR (w.legal_type='BUSINESS' AND EXISTS(SELECT 1 "+strings.Replace(visitScope, "b.id=$1", "b.id=$3", 1)+"s.workspace_id=w.id AND "+currentLead+"=$2)))", workspace, domainkit.ActorID(ctx), id).Scan(&legal)
	if e != nil {
		return e
	}
	owner, kind := domainkit.ActorID(ctx), "USER"
	if legal == "BUSINESS" {
		owner, kind = workspace, "BUSINESS"
	}
	seen := map[ids.ID]bool{}
	for _, media := range files {
		if media.ValidateV7() != nil || seen[media] {
			return visitChanged()
		}
		seen[media] = true
		var valid bool
		e = s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_product_uploads u WHERE u.media_id=$1 AND u.booking_id=$2 AND u.workspace_id=$3 AND coalesce(u.field_actor,u.created_by)=$4 AND purpose=$5
 AND NOT EXISTS(SELECT FROM artisan_visit_evidence WHERE media_id=u.media_id))`, media, id, workspace, domainkit.ActorID(ctx), purpose).Scan(&valid)
		if e != nil {
			return e
		}
		if !valid {
			return visitChanged()
		}
		f, e := s.rt.MediaMetadata(ctx, media)
		if e != nil {
			return e
		}
		if f.ID != media || f.OwnerID != owner || f.OwnerType != kind || f.OwnerDomain != string(platform.DomainArtisan) || f.Status != "READY" || f.Classification != "DOMAIN_RESTRICTED" || f.Class != "IMAGE" || f.ScanStatus != "CLEAN" {
			return visitChanged()
		}
	}
	return nil
}
func (s *svc) visitAction(action string, buyer bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var input domainkit.BuyerVisit
		var body any = &input.VisitInput
		match := currentLead + "=$2"
		if buyer {
			body = &input
			match = "b.buyer_ref=$2" + marketplaceBooking
		}
		reschedule := strings.HasSuffix(action, "-reschedule")
		rebook := action == "propose-return" || action == "accept-return" || action == "propose-reschedule" || action == "accept-reschedule"
		needsGrant := rebook || action == "raise-cap" || action == "progress" || action == "authorize" || action == "check-in" || action == "start" || action == "resume" || action == "approve-change" || action == "propose-change"
		var checks saleChecks
		var assigned []workerCheck
		var projectVisit bool
		var managedDomain string
		pre := func(ctx context.Context) error {
			if action != "raise-cap" && (input.AuthorizeCap || input.Cap != 0 || input.PreviousCap != 0) {
				return visitChanged()
			}
			var authErr error
			projectVisit, authErr = s.checkProjectVisit(ctx, id, action, buyer)
			if authErr != nil {
				return authErr
			}
			if buyer && (sourceCaller(ctx, "BUSINESS") || sourceCaller(ctx, "OWNER")) {
				v, domain, e := s.managedVisit(ctx, id)
				if e != nil {
					return e
				}
				if input.Buyer != v.Request || projectVisit {
					return missingBooking()
				}
				managedDomain = domain
				match = "EXISTS(SELECT FROM managed_supply_requests ms JOIN artisan_job_requests j ON j.id=ms.job_id WHERE j.booking_id=b.id AND j.state='ACCEPTED' AND b.buyer_ref=ms.id AND $2::uuid IS NOT NULL)"
			} else if projectVisit && buyer {
				match = "EXISTS(SELECT FROM project_supply_requests ps JOIN artisan_job_requests j ON j.id=ps.job_id WHERE j.booking_id=b.id AND b.buyer_ref=ps.id AND (ps.contractor=$2 OR ps.inspector=$2))"
			} else if buyer && !signedBuyer(ctx, input.Buyer) {
				return missingBooking()
			}
			if !domainkit.ValidSiteEntry(managedDomain != "" && action == "authorize", input.Code, input.Directions, input.ContactRole) {
				return apperrors.InvalidRequest("Only the current property authority may share short on-site directions and a contact role with the entry code.")
			}
			var workspace ids.ID
			e := s.rt.Pool.QueryRow(ctx, "SELECT s.workspace_id"+visitScope+match, id, domainkit.ActorID(ctx)).Scan(&workspace)
			if errors.Is(e, pgx.ErrNoRows) {
				return missingBooking()
			}
			if e != nil {
				return e
			}
			if (buyer && len(input.Media) > 0) || (input.Work != nil && action != "progress" && action != "submit") {
				return visitChanged()
			}
			if !buyer {
				if action == "propose-change" || action == "propose-return" {
					var managed bool
					if e = s.rt.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM managed_supply_requests ms JOIN artisan_job_requests j ON j.id=ms.job_id WHERE j.booking_id=$1)", id).Scan(&managed); e != nil {
						return e
					}
					if managed {
						return staleManaged()
					}
				}
				if e = s.visitPhotos(ctx, id, workspace, action, input.Media); e != nil {
					return e
				}
			}
			if needsGrant {
				if !projectVisit {
					if e = s.checkManagedEntry(ctx, id); e != nil {
						return e
					}
				}
				assigned, e = s.liveCrew(ctx, id)
				if e != nil {
					return e
				}
				v, e := visitProof(ctx, s.rt.Pool, id, false)
				if e != nil {
					return e
				}
				checks, e = s.verifyScopes(ctx, saleChecks{[]saleScope{v}, s.rt.Now().AddDate(10, 0, 0)}, Role)
				if e != nil {
					return e
				}
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, "visit."+action, body, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			actor := domainkit.ActorID(ctx)
			var state, report string
			var version int64
			var during, ended bool
			lock := " FOR UPDATE OF b FOR SHARE OF t,a,m"
			if action == "accept-return" || action == "accept-reschedule" {
				lock = " FOR UPDATE OF b,a FOR SHARE OF t,m"
			}
			e := tx.QueryRow(ctx, `SELECT b.visit_state,b.version,coalesce(b.report_digest,''),clock_timestamp()>=t.starts_at AND clock_timestamp()<t.ends_at,clock_timestamp()>=t.ends_at`+visitScope+match+lock, id, actor).Scan(&state, &version, &report, &during, &ended)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, missingBooking()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if state == "SCHEDULED" && action != "revoke" {
				if e = installationFrozen(ctx, tx, id); e != nil {
					return domainkit.Change{}, e
				}
			}
			if state == "SCHEDULED" && (action == "authorize" || action == "check-in") {
				var contract string
				err := tx.QueryRow(ctx, "SELECT c.state FROM artisan_service_contracts c JOIN artisan_service_bookings b ON b.contract_id=c.id WHERE b.id=$1 FOR SHARE OF c", id).Scan(&contract)
				if err != nil && !errors.Is(err, pgx.ErrNoRows) {
					return domainkit.Change{}, err
				}
				if contract == "PAUSED" {
					return domainkit.Change{}, visitChanged()
				}
			}
			if action == "start" || action == "check-in" {
				var pending bool
				if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_mixed_checkouts x JOIN vendor_seller_orders o ON o.id=x.order_id WHERE x.booking_id=$1 AND o.state<>'COLLECTED')`, id).Scan(&pending); e != nil {
					return domainkit.Change{}, e
				}
				if pending {
					return domainkit.Change{}, mixedChanged()
				}
			}
			if needsGrant || action == "submit" || action == "accept" {
				if e = requireClearance(ctx, tx, id, action); e != nil {
					return domainkit.Change{}, e
				}
			}
			if version != input.Version {
				return domainkit.Change{}, visitChanged()
			}
			if needsGrant {
				if e = lockCrew(ctx, tx, id, assigned); e != nil {
					return domainkit.Change{}, e
				}
				v, e := visitProof(ctx, tx, id, true)
				if e != nil {
					return domainkit.Change{}, e
				}
				if (!during && !rebook) || v != checks.scopes[0] || !s.rt.Now().Before(checks.validUntil) {
					return domainkit.Change{}, visitChanged()
				}
			}
			detail := strings.TrimSpace(input.Detail)
			if action != "authorize" && action != "revoke" && action != "check-in" && !jobText(detail) {
				return domainkit.Change{}, apperrors.InvalidRequest("Record the visit details or reason in 3 to 1500 bytes.")
			}
			switch {
			case reschedule && state == "SCHEDULED" && !during && !ended:
				e = s.moveOccurrence(ctx, tx, id, input.VisitInput, action, checks.validUntil)
			case ended && (state == "NO_SHOW" || state == "ACCESS_DENIED" || state == "REWORK") && ((!buyer && action == "propose-return") || (buyer && (action == "accept-return" || action == "decline-return"))):
				e = returnVisit(ctx, tx, id, input.VisitInput, action, checks.validUntil)
				if action == "accept-return" {
					state = "SCHEDULED"
					report = ""
				}
			case buyer && state == "SCHEDULED" && (action == "authorize" || action == "revoke"):
				detail = ""
				_, e = tx.Exec(ctx, `UPDATE artisan_visit_codes SET revoked_at=clock_timestamp() WHERE booking_id=$1 AND used_at IS NULL AND revoked_at IS NULL`, id)
				if e == nil && action == "authorize" {
					if !pickupCode.MatchString(input.Code) {
						return domainkit.Change{}, visitChanged()
					}
					tag, err := tx.Exec(ctx, `INSERT INTO artisan_visit_codes(digest,booking_id,expires_at,entry_directions,contact_role)
 SELECT $1,b.id,least(t.ends_at,clock_timestamp()+interval '10 minutes'),nullif($3,''),nullif($4,'')
 FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id WHERE b.id=$2 ON CONFLICT DO NOTHING`, hashCode("visit:"+input.Code), id, input.Directions, input.ContactRole)
					if err != nil {
						return domainkit.Change{}, err
					}
					if tag.RowsAffected() != 1 {
						return domainkit.Change{}, visitChanged()
					}
				}
			case !buyer && state == "SCHEDULED" && action == "check-in":
				detail = ""
				tag, err := tx.Exec(ctx, `UPDATE artisan_visit_codes SET used_at=clock_timestamp() WHERE digest=$1 AND booking_id=$2 AND revoked_at IS NULL AND used_at IS NULL AND expires_at>clock_timestamp()`, hashCode("visit:"+input.Code), id)
				if err != nil {
					return domainkit.Change{}, err
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, visitChanged()
				}
				state = "CHECKED_IN"
			case !buyer && state == "SCHEDULED" && action == "access-denied" && during:
				state = "ACCESS_DENIED"
			case buyer && state == "SCHEDULED" && (action == "no-show" || action == "report-missed") && ended:
				if action == "report-missed" {
					var series bool
					if e = tx.QueryRow(ctx, "SELECT contract_id IS NOT NULL FROM artisan_service_bookings WHERE id=$1", id).Scan(&series); e != nil {
						return domainkit.Change{}, e
					}
					if !series {
						return domainkit.Change{}, visitChanged()
					}
				}
				state = "NO_SHOW"
			case !buyer && (state == "CHECKED_IN" || state == "REWORK") && action == "start":
				if state == "REWORK" {
					// Only the worker admitted for the last intervention can
					// continue on site. A company taking over a departed lead
					// needs a return appointment with fresh access.
					var admitted bool
					e = tx.QueryRow(ctx, `SELECT coalesce((SELECT actor_ref=$2 FROM artisan_visit_history
 WHERE booking_id=$1 AND action='check-in' ORDER BY version DESC LIMIT 1),false)`, id, actor).Scan(&admitted)
					if e != nil {
						return domainkit.Change{}, e
					}
					if !admitted {
						return domainkit.Change{}, visitChanged()
					}
				}
				state = "WORKING"
				report = ""
			case !buyer && state == "WORKING" && action == "pause":
				state = "PAUSED"
			case buyer && state == "PAUSED" && action == "raise-cap":
				if e = raiseEmergencyLimit(ctx, tx, id, input); e != nil {
					return domainkit.Change{}, e
				}
			case !buyer && state == "PAUSED" && action == "propose-change":
				if input.Amount < 1 || input.Amount > 9000000000000000 {
					return domainkit.Change{}, visitChanged()
				}
				var base, capMinor int64
				e = tx.QueryRow(ctx, `SELECT coalesce((snapshot->'quote'->>'total_minor')::bigint,(snapshot->'service'->>'rate_minor')::bigint)+
 (SELECT coalesce(sum(addition_minor),0) FROM artisan_job_changes WHERE booking_id=$1 AND state='APPROVED')
 ,`+emergencyLimit+` * CASE WHEN snapshot->'quote'->'demand' ? 'urgent' THEN 1 ELSE 0 END
 FROM artisan_service_bookings b WHERE b.id=$1`, id).Scan(&base, &capMinor)
				if e != nil {
					return domainkit.Change{}, e
				}
				if base < 1 || base > 9000000000000000-input.Amount || (capMinor > 0 && base+input.Amount > capMinor) {
					return domainkit.Change{}, visitChanged()
				}
				raw, err := json.Marshal([]any{id, version + 1, detail, input.Media, base, input.Amount})
				if err != nil {
					return domainkit.Change{}, err
				}
				tag, err := tx.Exec(ctx, `INSERT INTO artisan_job_changes(id,booking_id,version,description,addition_minor,revised_minor,digest,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,'PENDING') ON CONFLICT DO NOTHING`, ids.New(), id, version+1, detail, input.Amount, base+input.Amount, security.SHA256Hex(raw))
				if err != nil {
					return domainkit.Change{}, err
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, visitChanged()
				}
			case state == "PAUSED" && ((buyer && (action == "approve-change" || action == "decline-change")) || (!buyer && action == "withdraw-change")):
				decision := map[string]string{"approve-change": "APPROVED", "decline-change": "DECLINED", "withdraw-change": "WITHDRAWN"}[action]
				tag, err := tx.Exec(ctx, `UPDATE artisan_job_changes SET state=$3,decision_at=clock_timestamp(),decision_note=$4 WHERE booking_id=$1 AND digest=$2 AND state='PENDING'`, id, input.Digest, decision, detail)
				if err != nil {
					return domainkit.Change{}, err
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, visitChanged()
				}
			case !buyer && state == "PAUSED" && action == "resume":
				var pending bool
				if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM artisan_job_changes WHERE booking_id=$1 AND state='PENDING')", id).Scan(&pending); err != nil {
					return domainkit.Change{}, err
				}
				if pending {
					return domainkit.Change{}, visitChanged()
				}
				state = "WORKING"
			case !buyer && state == "WORKING" && (action == "submit" || action == "progress"):
				report, e = workDigest(ctx, tx, id, input.VisitInput, action == "submit")
				if e != nil {
					return domainkit.Change{}, e
				}
				if action == "submit" {
					state = "SUBMITTED"
				}
			case buyer && state == "SUBMITTED" && report != "" && report == input.Digest && (action == "accept" || action == "rework"):
				state = map[string]string{"accept": "COMPLETED", "rework": "REWORK"}[action]
			default:
				return domainkit.Change{}, visitChanged()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if action == "check-in" {
				if _, e = tx.Exec(ctx, "UPDATE artisan_crew_assignments SET arrived_at=clock_timestamp() WHERE booking_id=$1 AND lead_worker AND released_at IS NULL AND arrived_at IS NULL", id); e != nil {
					return domainkit.Change{}, e
				}
			}
			if action == "submit" {
				if _, e = tx.Exec(ctx, "UPDATE artisan_crew_assignments SET departed_at=clock_timestamp() WHERE booking_id=$1 AND released_at IS NULL AND arrived_at IS NOT NULL AND departed_at IS NULL", id); e != nil {
					return domainkit.Change{}, e
				}
			}
			if action == "submit" || action == "check-in" {
				kind := "CHECK_OUT"
				if action == "check-in" {
					kind = "CHECK_IN"
				}
				if e = s.matchAttendance(ctx, tx, id, nil, kind); e != nil {
					return domainkit.Change{}, e
				}
			}
			if state == "NO_SHOW" || state == "ACCESS_DENIED" || state == "REWORK" {
				if e = releaseCrew(ctx, tx, id, state); e != nil {
					return domainkit.Change{}, e
				}
			}
			if state == "ACCESS_DENIED" {
				if _, e = tx.Exec(ctx, `UPDATE artisan_visit_codes SET revoked_at=now() WHERE booking_id=$1 AND used_at IS NULL AND revoked_at IS NULL`, id); e != nil {
					return domainkit.Change{}, e
				}
			}
			version++
			_, e = tx.Exec(ctx, `UPDATE artisan_service_bookings SET visit_state=$2,version=$3,report_digest=nullif($4,'') WHERE id=$1`, id, state, version, report)
			if e != nil {
				return domainkit.Change{}, e
			}
			domain := string(platform.DomainArtisan)
			if buyer {
				domain = string(platform.DomainMarketplace)
				if managedDomain != "" {
					domain = managedDomain
				} else if projectVisit {
					domain = string(platform.DomainProfessionalServices)
				}
			}
			_, e = tx.Exec(ctx, `INSERT INTO artisan_visit_history(booking_id,version,state,action,detail,actor_domain,actor_ref,digest) VALUES($1,$2,$3,$4,$5,$6,$7,nullif($8,''))`, id, version, state, action, detail, domain, actor, report)
			if e != nil {
				return domainkit.Change{}, e
			}
			for _, media := range input.Media {
				if _, e = tx.Exec(ctx, "INSERT INTO artisan_visit_evidence(media_id,booking_id,version) VALUES($1,$2,$3)", media, id, version); e != nil {
					return domainkit.Change{}, e
				}
			}
			if input.Work != nil {
				if _, e = tx.Exec(ctx, "INSERT INTO artisan_visit_work(booking_id,version,report) VALUES($1,$2,$3)", id, version, input.Work); e != nil {
					return domainkit.Change{}, e
				}
			}
			if state == "COMPLETED" {
				if e = issueWorkRecord(ctx, tx, id, version); e != nil {
					return domainkit.Change{}, e
				}
				if e = s.issueWorkmanship(ctx, tx, id); e != nil {
					return domainkit.Change{}, e
				}
			}
			if action == "raise-cap" {
				if e = s.emit(ctx, tx, "artisan.emergency_cap.raised.v1", "service_visit", id, map[string]any{"booking_id": id, "version": version}); e != nil {
					return domainkit.Change{}, e
				}
			}
			if strings.HasSuffix(action, "-change") {
				if e = s.emit(ctx, tx, "artisan.variation.changed.v1", "service_visit", id, map[string]any{"booking_id": id, "version": version, "action": action}); e != nil {
					return domainkit.Change{}, e
				}
			}
			if e = s.emit(ctx, tx, "artisan.visit.changed.v1", "service_visit", id, map[string]any{"id": id, "version": version, "state": state}); e != nil {
				return domainkit.Change{}, e
			}
			return domainkit.Change{Body: domainkit.VisitReceipt{ID: id, Version: version, State: state, Cap: input.Cap}, Audit: &audit.Event{Action: "visit." + strings.ReplaceAll(action, "-", "_"), TargetType: "service_booking", TargetID: id}}, nil
		})
	}
}

// An arrival observation cannot consume an access code or change the booking.
func (s *svc) reportArrival(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Version  int64     `json:"version"`
		Observed time.Time `json:"observed_at"`
	}
	s.rt.Command(w, r, "visit.report_arrival", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		var valid bool
		err := tx.QueryRow(ctx, `SELECT b.version=$3 AND b.visit_state='SCHEDULED' AND $4::timestamptz>=t.starts_at AND $4<t.ends_at AND $4<=clock_timestamp() AND clock_timestamp()<t.ends_at`+visitScope+currentLead+"=$2 FOR UPDATE OF b FOR SHARE OF t,a,m", id, actor, input.Version, input.Observed).Scan(&valid)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, missingBooking()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if !valid {
			return domainkit.Change{}, visitChanged()
		}
		if err = installationFrozen(ctx, tx, id); err != nil {
			return domainkit.Change{}, err
		}
		var report domainkit.ArrivalReport
		ref := ids.New()
		report.Status = "PENDING"
		err = tx.QueryRow(ctx, `INSERT INTO artisan_arrival_reports(booking_id,worker_id,booking_version,observed_at,slot_id,report_id,assignment_id)
 SELECT b.id,$2,$3,$4,b.slot_id,$5,(SELECT ca.id FROM artisan_crew_assignments ca WHERE ca.booking_id=b.id AND ca.slot_id=b.slot_id AND ca.lead_worker AND ca.released_at IS NULL)
 FROM artisan_service_bookings b WHERE b.id=$1 ON CONFLICT DO NOTHING RETURNING observed_at,received_at`, id, actor, input.Version, input.Observed, ref).Scan(&report.Observed, &report.Received)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, visitChanged()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = s.fieldEvent(ctx, tx, ref, "PENDING"); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: report, Audit: &audit.Event{Action: "visit.report_arrival", TargetType: "service_booking", TargetID: id}}, nil
	})
}
