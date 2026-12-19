package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/artisan/emergency"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func jobChanged() error {
	return apperrors.Conflict("REQUEST_CHANGED", "Refresh the request and check its terms and deadline.")
}
func missingJob() error {
	return apperrors.NotFound("JOB_REQUEST_NOT_FOUND", "Service request not found.")
}
func jobText(s string) bool { return len(strings.TrimSpace(s)) >= 3 && len(s) <= 1500 }

const jobColumns = ` j.id,j.state,j.version,j.demand,coalesce(j.assessment,''),coalesce(j.reason,''),j.booking_id,
 coalesce((SELECT b.snapshot->'quote'->>'digest' FROM artisan_service_bookings b WHERE b.id=j.booking_id),''),
 (SELECT jsonb_agg(q.terms ORDER BY q.revision DESC) FROM artisan_job_quotes q WHERE q.request_id=j.id) ` + dispatchColumn
const providerJobs = ` FROM artisan_job_requests j JOIN artisan_services s ON s.id=j.service_id
 JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id WHERE m.account_id=$1 AND m.membership='OWNER'`

func scanJob(row pgx.Row) (domainkit.JobRequest, error) {
	var j domainkit.JobRequest
	err := row.Scan(&j.ID, &j.State, &j.Version, &j.Demand, &j.Assessment, &j.Reason, &j.Booking, &j.AcceptedQuoteDigest, &j.Quotes, &j.Dispatch)
	if err == nil {
		emergency.DescribeDispatch(&j, time.Now().UTC())
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return j, missingJob()
	}
	return j, err
}
func (s *svc) listJobRequests(provider bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		actor := domainkit.ActorID(ctx)
		query := "SELECT " + jobColumns + " FROM artisan_job_requests j WHERE buyer_ref=$1 AND j.buyer_ref<>j.id"
		args := []any{actor}
		if provider {
			workspace, e := ids.ParseV7(r.URL.Query().Get("workspace_id"))
			if e != nil {
				domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
				return
			}
			query = "SELECT " + jobColumns + providerJobs + " AND s.workspace_id=$2"
			args = append(args, workspace)
			filter, values, e := jobFilters(r.URL.Query())
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			query += filter
			args = append(args, values...)
		} else if !signedBuyer(ctx, actor) {
			domainkit.Fail(w, r, missingJob())
			return
		}
		rows, e := s.rt.Pool.Query(ctx, query+" ORDER BY (j.demand ? 'urgent' AND j.state IN ('OPEN','ASSESSED','QUOTED')) DESC,j.id DESC LIMIT 50", args...)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		list, e := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domainkit.JobRequest, error) { return scanJob(row) })
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if provider {
			for i := range list {
				omitJobAccess(&list[i])
			}
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, 200, map[string]any{"items": list})
	}
}

func (s *svc) invitationEvent(ctx context.Context, tx pgx.Tx, id ids.ID, state string, version int64) error {
	return s.emit(ctx, tx, "artisan.invitation.changed.v1", "job_request", id, map[string]any{"id": id, "version": version, "state": state})
}

func (s *svc) jobEvent(ctx context.Context, tx pgx.Tx, id ids.ID, state string, version int64) error {
	if state == "OPEN" && version == 1 || state == "DECLINED" || state == "EXPIRED" || state == "WITHDRAWN" || state == "CANCELLED" {
		if err := s.invitationEvent(ctx, tx, id, state, version); err != nil {
			return err
		}
	}
	return s.emit(ctx, tx, "artisan.job_request.changed.v1", "job_request", id, map[string]any{"id": id, "version": version, "state": state})
}
func (s *svc) writeJob(ctx context.Context, tx pgx.Tx, j domainkit.JobRequest) (domainkit.Change, error) {
	if j.Version > 0 {
		tag, e := tx.Exec(ctx, `UPDATE artisan_job_requests SET state=$2,version=version+1,assessment=nullif($3,''),reason=nullif($4,''),booking_id=$5 WHERE id=$1 AND version=$6`, j.ID, j.State, j.Assessment, j.Reason, j.Booking, j.Version)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, jobChanged()
		}
	}
	j.Version++
	if j.Demand.Urgent != nil {
		var err error
		j, err = scanJob(tx.QueryRow(ctx, "SELECT "+jobColumns+" FROM artisan_job_requests j WHERE j.id=$1", j.ID))
		if err != nil {
			return domainkit.Change{}, err
		}
		if e := s.emit(ctx, tx, "artisan.emergency.changed.v1", "job_request", j.ID, map[string]any{"id": j.ID, "state": j.State, "version": j.Version}); e != nil {
			return domainkit.Change{}, e
		}
	}
	if e := s.jobEvent(ctx, tx, j.ID, j.State, j.Version); e != nil {
		return domainkit.Change{}, e
	}
	if j.State == "ASSESSED" || j.State == "QUOTED" || j.State == "DECLINED" || j.State == "WITHDRAWN" {
		omitJobAccess(&j)
	}
	return domainkit.Change{Body: j, Audit: &audit.Event{Action: "job_request." + strings.ToLower(j.State), TargetType: "job_request", TargetID: j.ID}}, nil
}

func liveJobService(ctx context.Context, tx pgx.Tx, d domainkit.JobDemand) (domainkit.PublicService, error) {
	rows, e := tx.Query(ctx, publicOfferings+" AND s.id=$1 AND s.version=$2 FOR SHARE OF g,cg,c,l,r,w,a,draft,s,rev", d.Service, d.Revision)
	if e != nil {
		return domainkit.PublicService{}, e
	}
	item, e := pgx.CollectExactlyOneRow(rows, scanPublicService)
	if errors.Is(e, pgx.ErrNoRows) {
		return item, changedService()
	}
	if e != nil {
		return item, e
	}
	if !matchesDemand(item, d) || !slices.Contains(item.Areas, d.Region) || !slices.Contains(item.PropertyTypes, d.Property) || item.Crew > 20 {
		return item, changedService()
	}
	return item, requireDispatch(ctx, tx, d, nil)
}
func (s *svc) requestJob(w http.ResponseWriter, r *http.Request) {
	var in domainkit.BuyerDemand
	var summary *domainkit.JobTriageSummary
	pre := func(ctx context.Context) error {
		if !signedBuyer(ctx, in.Buyer) {
			return missingJob()
		}
		if e := in.Urgent.ValidateSafety(); e != nil {
			return e
		}
		if in.Triage != nil {
			return apperrors.InvalidRequest("Supply request triage details only.")
		}
		var err error
		summary, err = in.Intake.Summary(in.Buyer, in.Urgent != nil)
		if err != nil {
			return err
		}
		if in.Intake != nil {
			for _, media := range in.Intake.Files {
				if err = s.checkTriageMedia(ctx, in.Buyer, media); err != nil {
					return err
				}
			}
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "job.request", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		in.Triage = summary
		if !jobText(in.Description) || !jobText(in.Access) || in.Budget < 0 || in.Budget > 9000000000000000 || !in.Deadline.After(s.rt.Now()) || in.Deadline.After(s.rt.Now().AddDate(1, 0, 0)) {
			return domainkit.Change{}, apperrors.InvalidRequest("Describe the work and access requirements, and choose a future deadline within a year.")
		}
		if in.Urgent != nil && in.Deadline.After(s.rt.Now().Add(24*time.Hour)) {
			return domainkit.Change{}, jobChanged()
		}
		if e := lockEmergencyFollowUp(ctx, tx, in); e != nil {
			return domainkit.Change{}, e
		}
		if _, e := liveJobService(ctx, tx, in.JobDemand); e != nil {
			return domainkit.Change{}, e
		}
		j := domainkit.JobRequest{ID: ids.New(), State: "OPEN", Demand: in.JobDemand}
		_, e := tx.Exec(ctx, `INSERT INTO artisan_job_requests(id,buyer_ref,service_id,service_version,demand,state) VALUES($1,$2,$3,$4,$5,'OPEN')`, j.ID, in.Buyer, in.Service, in.Revision, j.Demand)
		if e != nil {
			return domainkit.Change{}, e
		}
		if e = saveTriage(ctx, tx, j.ID, summary, in.Intake); e != nil {
			return domainkit.Change{}, e
		}
		if e = queueRequestAlerts(ctx, tx, j.ID); e != nil {
			return domainkit.Change{}, e
		}
		return s.writeJob(ctx, tx, j)
	})
}

func estimateTotal(q domainkit.JobEstimate) (int64, error) {
	invalid := apperrors.InvalidRequest("Itemize labour and any materials, equipment, transport or discount. Use positive quantities and rates.")
	if q.Milestone != "" && (!jobText(q.Milestone) || len(q.Milestone) > 160 || directContact.MatchString(q.Milestone) || len(q.Steps) == 0) {
		return 0, apperrors.InvalidRequest("Describe the milestone and list its acceptance steps.")
	}
	if !validStepNames(q.Steps) || q.WarrantyDays < 0 || q.WarrantyDays > 36500 || len(q.Lines) == 0 || len(q.Lines) > 40 || !jobText(q.Scope) || !jobText(q.Warranty) || !jobText(q.Exclusions) || q.Duration <= 0 || q.Duration > 10080 {
		return 0, invalid
	}
	if _, e := time.LoadLocation(q.Zone); e != nil || q.Zone == "" || q.Zone == "Local" {
		return 0, invalid
	}
	const limit int64 = 9000000000000000
	var gross, discount int64
	labour := false
	for _, l := range q.Lines {
		if !jobText(l.Description) || len(l.Description) > 250 || strings.TrimSpace(l.Unit) == "" || len(l.Unit) > 30 || l.Quantity < 1 || l.Rate < 1 || l.Rate > limit/l.Quantity {
			return 0, invalid
		}
		if q.Milestone != "" && l.Kind != "LABOUR" && l.Kind != "MATERIAL" {
			return 0, invalid
		}
		switch l.Kind {
		case "LABOUR":
			labour = true
		case "MATERIAL":
			if strings.TrimSpace(l.Brand) == "" || strings.TrimSpace(l.Grade) == "" || len(l.Brand) > 80 || len(l.Grade) > 80 {
				return 0, invalid
			}
		case "EQUIPMENT", "TRANSPORT", "CALL_OUT":
		case "DISCOUNT":
			discount += l.Quantity * l.Rate
			continue
		default:
			return 0, invalid
		}
		gross += l.Quantity * l.Rate
	}
	if !labour || gross <= discount || gross > limit {
		return 0, invalid
	}
	return gross - discount, nil
}

func (s *svc) respondJob(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var input struct {
			Version      int64                   `json:"version"`
			Detail       string                  `json:"detail"`
			Shifts       []ids.ID                `json:"shift_ids,omitempty"`
			Estimate     domainkit.JobEstimate   `json:"estimate"`
			Alternatives []domainkit.JobEstimate `json:"alternatives,omitempty"`
			Addons       []jobAddon              `json:"add_ons,omitempty"`
		}
		// Withdrawal and decline must remain possible if a mandate lapses.
		pre := func(ctx context.Context) error {
			if len(input.Addons) > 0 && (action != "quotes" || len(input.Alternatives) > 0 || len(input.Shifts) > 0 || manpowerPath(r)) {
				return apperrors.InvalidRequest("Offer service add-ons separately from staffing or alternative quotes.")
			}
			if action != "assess" && action != "quotes" {
				return nil
			}
			v, e := s.verifyJobOrigin(ctx, id, false)
			if e != nil {
				return e
			}
			if v.Version != input.Version {
				return jobChanged()
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, "job."+action, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			actor := domainkit.ActorID(ctx)
			j, e := scanJob(tx.QueryRow(ctx, "SELECT "+jobColumns+providerJobs+" AND j.id=$2 FOR UPDATE OF j FOR SHARE OF m", actor, id))
			if e != nil {
				return domainkit.Change{}, e
			}
			if j.Version != input.Version || !j.Demand.Deadline.After(s.rt.Now()) || j.State == "OPEN" && j.Dispatch != nil && !j.Dispatch.RespondBy.After(s.rt.Now()) {
				return domainkit.Change{}, jobChanged()
			}
			switch {
			case action == "decline" && (j.State == "OPEN" || j.State == "ASSESSED") && jobText(input.Detail):
				j.State, j.Reason = "DECLINED", input.Detail
			case action == "withdraw" && j.State == "QUOTED" && jobText(input.Detail):
				j.State, j.Reason = "WITHDRAWN", input.Detail
			case action == "assess" && j.State == "OPEN" && jobText(input.Detail):
				if _, e = liveJobService(ctx, tx, j.Demand); e != nil {
					return domainkit.Change{}, e
				}
				j.Assessment, j.State = input.Detail, "ASSESSED"
			case action == "quotes" && (j.State == "ASSESSED" || j.State == "QUOTED"):
				offer, e := liveJobService(ctx, tx, j.Demand)
				if e != nil {
					return domainkit.Change{}, e
				}
				if manpowerPath(r) && (offer.Crew < 1 || offer.Crew > 20 || len(input.Shifts) > offer.Crew) {
					return domainkit.Change{}, workerChanged()
				}
				if len(input.Shifts) > 20 || offer.Crew > 1 && len(input.Shifts) != offer.Crew {
					return domainkit.Change{}, workerChanged()
				}
				var options []domainkit.JobEstimate
				var group *ids.ID
				if len(input.Addons) > 0 {
					options, group, e = addonOptions(ctx, tx, j, input.Estimate, input.Addons)
				} else {
					options, group, e = quoteOptions(ctx, tx, j, input.Estimate, input.Alternatives)
				}
				if e != nil {
					return domainkit.Change{}, e
				}
				for i := len(options) - 1; i >= 0; i-- {
					estimate := options[i]
					total, e := estimateTotal(estimate)
					if e != nil {
						return domainkit.Change{}, e
					}
					if estimate.Milestone != "" {
						if j.Demand.Urgent != nil || offer.Model != "QUOTE_ONLY" || offer.Crew > 1 || len(input.Shifts) > 0 || manpowerPath(r) {
							return domainkit.Change{}, jobChanged()
						}
						var allowed bool
						e = tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM managed_supply_requests WHERE job_id=$1)
 AND NOT EXISTS(SELECT FROM project_supply_requests WHERE job_id=$1)
 AND EXISTS(SELECT FROM artisan_service_versions WHERE service_id=$2 AND version=$3 AND NOT coalesce(payload->'attributes' ? 'headcount',false))`, id, j.Demand.Service, j.Demand.Revision).Scan(&allowed)
						if e != nil {
							return domainkit.Change{}, e
						}
						if !allowed {
							return domainkit.Change{}, jobChanged()
						}
					}
					var item domainkit.ProjectLine
					var deadline time.Time
					e = tx.QueryRow(ctx, "SELECT item,deadline FROM project_supply_requests WHERE job_id=$1", id).Scan(&item, &deadline)
					if e == nil && !tradeMatches(item, estimate, total, deadline) {
						return domainkit.Change{}, staleProject()
					}
					if e != nil && !errors.Is(e, pgx.ErrNoRows) {
						return domainkit.Change{}, e
					}
					if j.Demand.Urgent != nil && !emergency.ValidCallout(j.Demand, estimate, total, s.rt.Now()) {
						return domainkit.Change{}, jobChanged()
					}
					if !estimate.Until.After(s.rt.Now()) || !estimate.Start.After(estimate.Until) || estimate.Start.Add(time.Duration(estimate.Duration)*time.Minute).After(j.Demand.Deadline) || len(j.Quotes) >= 20 {
						return domainkit.Change{}, jobChanged()
					}
					end := estimate.Start.Add(time.Duration(estimate.Duration) * time.Minute)
					if e = requireDispatch(ctx, tx, j.Demand, &end); e != nil {
						return domainkit.Change{}, e
					}
					q := domainkit.JobQuote{CrewSize: len(input.Shifts), ID: ids.New(), JobEstimate: estimate, Revision: int64(len(j.Quotes) + 1), Request: id, Demand: j.Demand, Assessment: j.Assessment, Total: total, Currency: "NGN"}
					if group != nil {
						q.OptionGroup = group
						q.OptionNumber = i + 1
						for index, x := range input.Addons {
							if i&(1<<index) != 0 {
								q.Addons = append(q.Addons, x.Name)
							}
						}
					}
					raw, e := json.Marshal(q)
					if e != nil {
						return domainkit.Change{}, e
					}
					q.Digest = security.SHA256Hex(raw)
					_, e = tx.Exec(ctx, `INSERT INTO artisan_job_quotes(id,request_id,revision,worker_id,terms,digest,valid_until) VALUES($1,$2,$3,$4,$5,$6,$7)`, q.ID, id, q.Revision, actor, q, q.Digest, q.Until)
					if e != nil {
						return domainkit.Change{}, e
					}
					if len(input.Shifts) > 0 {
						if e = requireStaffStepUp(ctx, tx); e != nil {
							return domainkit.Change{}, e
						}
						crew, err := quotedJob(ctx, tx, q)
						if err != nil {
							return domainkit.Change{}, err
						}
						if _, err = crewCandidates(ctx, tx, input.Shifts, crew, true); err != nil {
							return domainkit.Change{}, err
						}
						for i, shift := range input.Shifts {
							if _, err = tx.Exec(ctx, "INSERT INTO artisan_quoted_shifts(quote_id,position,shift_id) VALUES($1,$2,$3)", q.ID, i+1, shift); err != nil {
								return domainkit.Change{}, err
							}
						}
					}
					j.Quotes = append([]domainkit.JobQuote{q}, j.Quotes...)
				}
				j.State = "QUOTED"
			default:
				return domainkit.Change{}, jobChanged()
			}
			return s.writeJob(ctx, tx, j)
		})
	}
}

func (s *svc) expireRequests(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `WITH due AS (SELECT id FROM artisan_job_requests j WHERE
 (state IN ('OPEN','ASSESSED') AND (demand->>'deadline')::timestamptz<=now()) OR
 (state='OPEN' AND demand ? 'urgent' AND created_at<=now()-interval '15 minutes') OR
 (state='QUOTED' AND (SELECT valid_until FROM artisan_job_quotes WHERE request_id=j.id ORDER BY revision DESC LIMIT 1)<=now())
 ORDER BY id LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE artisan_job_requests j SET state='EXPIRED',version=version+1 FROM due WHERE j.id=due.id RETURNING j.id,j.version,j.demand ? 'urgent'`)
		if e != nil {
			return e
		}
		type expired struct {
			ID      ids.ID
			Version int64
			Urgent  bool
		}
		list, e := pgx.CollectRows(rows, pgx.RowToStructByPos[expired])
		if e != nil {
			return e
		}
		for _, item := range list {
			if item.Urgent {
				if e = s.emit(ctx, tx, "artisan.emergency.changed.v1", "job_request", item.ID, map[string]any{"id": item.ID, "state": "EXPIRED", "version": item.Version}); e != nil {
					return e
				}
			}
			if e = s.jobEvent(ctx, tx, item.ID, "EXPIRED", item.Version); e != nil {
				return e
			}
		}
		return nil
	})
}
