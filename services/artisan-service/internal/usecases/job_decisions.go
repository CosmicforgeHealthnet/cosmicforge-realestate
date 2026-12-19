package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func (s *svc) decideJob(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var input domainkit.BuyerJobDecision
		var checks saleChecks
		var worker ids.ID
		var proposal proposedCrew
		var project *projectScope
		var managed *domainkit.ManagedGrant
		pre := func(ctx context.Context) error {
			if sourceCaller(ctx, "OWNER") || sourceCaller(ctx, "BUSINESS") {
				g, e := s.liveSupply(ctx, id, ids.ID{})
				if e != nil {
					return e
				}
				if action != "accept" || g.Action != domainkit.ManagedService || g.Decision == nil || g.Decision.Action != "ACCEPT_QUOTE" || input.Buyer != id || g.Decision.JobDecision != input.JobDecision {
					return staleManaged()
				}
				managed = &g
			} else if !contractorActor(ctx).IsZero() {
				scope, e := s.projectScope(ctx, id, false)
				if e != nil {
					return e
				}
				if scope.Item.Kind != "TRADE" {
					return missingJob()
				}
				project = &scope
				input.Buyer = id
			} else if input.Buyer == id || !signedBuyer(ctx, input.Buyer) {
				return missingJob()
			}
			if action == "cancel" {
				return nil
			}
			var quoted domainkit.JobQuote
			var service ids.ID
			var revision int64
			e := s.rt.Pool.QueryRow(ctx, `SELECT j.service_id,j.service_version,q.worker_id,q.terms FROM artisan_job_requests j
 JOIN artisan_job_quotes q ON q.request_id=j.id WHERE j.id=$1 AND j.buyer_ref=$2 AND j.state='QUOTED'
 AND q.digest=$3 AND j.version=$4 AND q.valid_until>clock_timestamp()`, id, input.Buyer, input.Digest, input.Version).Scan(&service, &revision, &worker, &quoted)
			if errors.Is(e, pgx.ErrNoRows) {
				return missingJob()
			}
			if e != nil {
				return e
			}
			if quoted.Milestone != "" && (project != nil || managed != nil || quoted.Demand.Urgent != nil || quoted.CrewSize > 0) {
				return jobChanged()
			}
			if project != nil && (!tradeMatches(project.Item, quoted.JobEstimate, quoted.Total, project.Deadline) || quoted.Demand.Description != project.Item.Specification) {
				return staleProject()
			}
			if managed != nil && (quoted.Total > managed.Terms.Amount || quoted.Currency != managed.Terms.Currency || quoted.Demand.Description != managed.Terms.Scope || service != managed.Terms.Listing || revision != managed.Terms.Revision) {
				return staleManaged()
			}
			if quoted.CrewSize > 0 {
				proposal, e = s.reviewQuotedCrew(ctx, quoted)
				if e != nil {
					return e
				}
			}
			v, e := getBookingScope(ctx, s.rt.Pool, service, revision, false)
			if e != nil {
				return e
			}
			checks, e = s.verifyScopes(ctx, saleChecks{[]saleScope{v}, time.Now().AddDate(2, 0, 0)}, Role)
			return e
		}
		s.rt.CommandWithPre(w, r, "job.buyer_"+action, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			j, e := scanJob(tx.QueryRow(ctx, "SELECT "+jobColumns+" FROM artisan_job_requests j WHERE j.id=$1 AND j.buyer_ref=$2 FOR UPDATE OF j", id, input.Buyer))
			if e != nil {
				return domainkit.Change{}, e
			}
			if managed != nil {
				if _, e = verifiedServiceGrant(ctx, tx, id, j.Demand, *managed); e != nil {
					return domainkit.Change{}, e
				}
			}
			if j.Version != input.Version {
				return domainkit.Change{}, jobChanged()
			}
			if action == "cancel" {
				if (j.State != "OPEN" && j.State != "ASSESSED" && j.State != "QUOTED") || !jobText(input.Reason) {
					return domainkit.Change{}, jobChanged()
				}
				j.State, j.Reason = "CANCELLED", input.Reason
				return s.writeJob(ctx, tx, j)
			}
			if e = requireIndependentAward(ctx, tx, "SERVICE_REQUEST", id, nil); e != nil {
				return domainkit.Change{}, e
			}
			q, activeQuote := j.CurrentOption(input.Digest)
			if j.State != "QUOTED" || !activeQuote {
				return domainkit.Change{}, jobChanged()
			}
			end := q.Start.Add(time.Duration(q.Duration) * time.Minute)
			if !checks.validUntil.After(end) || !q.Until.After(s.rt.Now()) {
				return domainkit.Change{}, jobChanged()
			}
			var active ids.ID
			e = tx.QueryRow(ctx, `SELECT a.id FROM domain_accounts a JOIN provider_workspace_memberships m ON m.account_id=a.id
 WHERE a.status='ACTIVE' AND a.id=$1 AND m.workspace_id=$2 AND m.membership='OWNER' FOR UPDATE OF a FOR SHARE OF m`, worker, checks.scopes[0].Workspace).Scan(&active)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, slotChanged()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			scope, e := getBookingScope(ctx, tx, j.Demand.Service, j.Demand.Revision, true)
			if e != nil {
				return domainkit.Change{}, e
			}
			if scope != checks.scopes[0] {
				return domainkit.Change{}, slotChanged()
			}
			item, e := liveJobService(ctx, tx, j.Demand)
			if e != nil {
				return domainkit.Change{}, e
			}
			if e = requireDispatch(ctx, tx, j.Demand, &end); e != nil {
				return domainkit.Change{}, e
			}
			slot := domainkit.ServiceSlot{ID: ids.New(), Region: j.Demand.Region, Start: q.Start, End: end, Zone: q.Zone}
			tag, e := tx.Exec(ctx, `INSERT INTO artisan_service_slots(id,service_id,service_version,worker_id,region,zone,starts_at,ends_at)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8 FROM provider_eligibility_reviews r WHERE r.category_case_id=$9 AND r.expires_at>$8
 AND $10::timestamptz>clock_timestamp() AND NOT EXISTS(SELECT FROM artisan_worker_shifts sh JOIN artisan_worker_checks wc ON wc.id=sh.qualification_id JOIN provider_staff ps ON ps.id=wc.membership_id
 WHERE ps.account_id=$4 AND ps.state='ACTIVE' AND sh.withdrawn_at IS NULL AND sh.starts_at<$8 AND sh.ends_at>$7)
 AND NOT EXISTS(SELECT FROM artisan_worker_leave WHERE worker_id=$4 AND cancelled_at IS NULL AND starts_at<$8 AND ends_at>$7)
 AND NOT EXISTS(SELECT FROM artisan_service_slots WHERE worker_id=$4 AND closed_at IS NULL AND starts_at<$8 AND ends_at>$7)`,
				slot.ID, item.ID, item.Version, active, slot.Region, slot.Zone, slot.Start, end, scope.Category, q.Until)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, slotChanged()
			}
			terms := domainkit.BookingTerms{Service: item, Slot: slot, Property: j.Demand.Property, Quote: &q}
			raw, e := json.Marshal(terms)
			if e != nil {
				return domainkit.Change{}, e
			}
			b := domainkit.Booking{ID: ids.New(), Version: 1, Terms: terms, Digest: security.SHA256Hex(raw), State: "CONFIRMED"}
			_, e = tx.Exec(ctx, `INSERT INTO artisan_service_bookings(id,slot_id,buyer_ref,snapshot,digest,state,expires_at,accepted_at)
 VALUES($1,$2,$3,$4,$5,'CONFIRMED',$6,clock_timestamp())`, b.ID, slot.ID, input.Buyer, raw, b.Digest, q.Until)
			if e != nil {
				return domainkit.Change{}, e
			}
			if q.CrewSize > 0 || item.Crew > 1 {
				if e = proposal.assign(ctx, tx, q, b.ID, active, slot.ID, item.Crew); e != nil {
					return domainkit.Change{}, e
				}
				if e = s.emit(ctx, tx, "artisan.crew.changed.v1", "service_booking", b.ID, map[string]any{"id": b.ID, "version": b.Version, "crew_size": max(q.CrewSize, item.Crew), "action": "ASSIGNED"}); e != nil {
					return domainkit.Change{}, e
				}
			}
			if e = s.bookingEvent(ctx, tx, b); e != nil {
				return domainkit.Change{}, e
			}
			if project != nil {
				tag, e := tx.Exec(ctx, `UPDATE project_supply_requests SET committed=$2,allocated=qty,version=version+1 WHERE id=$1 AND job_id=$1 AND digest=$3 AND committed=0 AND deadline>= $4 AND deadline>clock_timestamp() AND ceiling>=$2`, id, q.Total, project.Digest, end)
				if e != nil {
					return domainkit.Change{}, e
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, staleProject()
				}
				if e = requireIndependentAward(ctx, tx, "PROJECT_REQUEST", id, nil); e != nil {
					return domainkit.Change{}, e
				}
				if e = s.supplyEvent(ctx, tx, id, "trade_awarded", 2); e != nil {
					return domainkit.Change{}, e
				}
			}
			if managed != nil {
				if !managed.Terms.Deadline.After(s.rt.Now()) {
					return domainkit.Change{}, staleManaged()
				}
				if _, e = s.supplyChange(ctx, tx, id, managed.Command, j.Version+1, "ACCEPTED"); e != nil {
					return domainkit.Change{}, e
				}
			}
			j.State, j.Booking, j.AcceptedQuoteDigest = "ACCEPTED", &b.ID, q.Digest
			return s.writeJob(ctx, tx, j)
		})
	}
}
