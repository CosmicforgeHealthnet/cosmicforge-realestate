package usecases

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

const conversationBuyer = ` FROM artisan_job_requests j WHERE j.buyer_ref=$1 AND j.id=$2 AND j.buyer_ref<>j.id`
const conversationArtisan = providerJobs + ` AND j.id=$2 AND j.buyer_ref<>j.id`

var directContact = regexp.MustCompile(`(?i)@|https?://|www\.|(?:\d[ ()+.-]*){8}`)

// A request permits scope questions only. The buyer's access requirements
// are intentionally absent from every clarification and invitation receipt.
func jobExchangeKind(in domainkit.JobClarification, action string) (string, error) {
	if in.Version < 1 {
		return "", jobChanged()
	}
	if action == "INTEREST" || action == "INVITATION_ACCEPTED" {
		if in.Topic == "" && in.Detail == "" && in.Question == nil {
			return action, nil
		}
	} else if slices.Contains([]string{"SCOPE", "MATERIALS", "EQUIPMENT", "WARRANTY", "TIMING", "DIMENSIONS"}, in.Topic) && jobText(in.Detail) && len(in.Detail) <= 500 && !directContact.MatchString(in.Detail) {
		if in.Question == nil {
			return "QUESTION", nil
		}
		if in.Question.ValidateV7() == nil {
			return "ANSWER", nil
		}
	}
	return "", apperrors.InvalidRequest("Use a supported scope topic and a brief clarification without private contact details.")
}

func (s *svc) clarifyJob(buyer bool, action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		actor := domainkit.ActorID(r.Context())
		role, from := "ARTISAN", conversationArtisan
		if buyer {
			if !signedBuyer(r.Context(), actor) {
				domainkit.Fail(w, r, missingJob())
				return
			}
			role, from = "BUYER", conversationBuyer
		}
		w.Header().Set("Cache-Control", "private, no-store")
		var in domainkit.JobClarification
		var proof saleChecks
		var kind string
		pre := func(ctx context.Context) error {
			in.Detail = strings.TrimSpace(in.Detail)
			var e error
			if kind, e = jobExchangeKind(in, action); e != nil {
				return e
			}
			var service ids.ID
			var revision int64
			e = s.rt.Pool.QueryRow(ctx, "SELECT j.service_id,j.service_version"+from, actor, id).Scan(&service, &revision)
			if errors.Is(e, pgx.ErrNoRows) {
				return missingJob()
			}
			if e != nil {
				return e
			}
			scope, e := getBookingScope(ctx, s.rt.Pool, service, revision, false)
			if e != nil {
				return e
			}
			proof, e = s.verifyScopes(ctx, saleChecks{[]saleScope{scope}, s.rt.Now().Add(time.Hour)}, Role)
			return e
		}
		s.rt.CommandWithPre(w, r, "job."+role+"."+action, &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			j, e := scanJob(tx.QueryRow(ctx, "SELECT "+jobColumns+from+" FOR UPDATE OF j", actor, id))
			if e != nil {
				return domainkit.Change{}, e
			}
			now := s.rt.Now()
			if j.Version != in.Version || !j.Demand.Deadline.After(now) ||
				!slices.Contains([]string{"OPEN", "ASSESSED", "QUOTED"}, j.State) ||
				j.State == "OPEN" && j.Dispatch != nil && !j.Dispatch.RespondBy.After(now) ||
				j.State == "QUOTED" && (len(j.Quotes) == 0 || !j.Quotes[0].Until.After(now)) ||
				action != "CLARIFY" && j.State != "OPEN" {
				return domainkit.Change{}, jobChanged()
			}
			scope, e := getBookingScope(ctx, tx, j.Demand.Service, j.Demand.Revision, true)
			if e != nil {
				return domainkit.Change{}, e
			}
			if scope != proof.scopes[0] || !proof.validUntil.After(now) {
				return domainkit.Change{}, jobChanged()
			}
			offer, e := liveJobService(ctx, tx, j.Demand)
			if e != nil {
				return domainkit.Change{}, e
			}
			if manpowerPath(r) && (offer.Crew < 1 || offer.Crew > 20) {
				return domainkit.Change{}, workerChanged()
			}
			out := domainkit.JobClarificationRecord{JobClarification: in, ID: ids.New(), Request: id, Author: role, Kind: kind}
			out.Version++
			e = tx.QueryRow(ctx, `INSERT INTO artisan_job_clarifications(id,request_id,request_version,actor_role,actor_ref,kind,topic,detail,question_id)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9
 WHERE (SELECT count(*) FROM artisan_job_clarifications WHERE request_id=$2)<42
 AND ($9::uuid IS NULL OR EXISTS(SELECT FROM artisan_job_clarifications WHERE id=$9 AND request_id=$2 AND actor_role<>$4 AND kind='QUESTION' AND topic=$7))
 AND ($6<>'INTEREST' OR NOT EXISTS(SELECT FROM artisan_job_clarifications WHERE request_id=$2 AND kind='INVITATION_ACCEPTED'))
 ON CONFLICT DO NOTHING RETURNING created_at`, out.ID, id, out.Version, role, actor, kind, in.Topic, in.Detail, in.Question).Scan(&out.At)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, jobChanged()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if _, e = s.writeJob(ctx, tx, j); e != nil {
				return domainkit.Change{}, e
			}
			if kind == "INTEREST" || kind == "INVITATION_ACCEPTED" {
				if e = s.invitationEvent(ctx, tx, id, kind, out.Version); e != nil {
					return domainkit.Change{}, e
				}
			}
			return domainkit.Change{Body: out, Audit: &audit.Event{Action: "job." + strings.ToLower(kind), TargetType: "job_request", TargetID: id}}, nil
		})
	}
}

func (s *svc) readJobClarifications(buyer bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		ctx := r.Context()
		actor := domainkit.ActorID(ctx)
		from := conversationArtisan
		if buyer {
			if !signedBuyer(ctx, actor) {
				domainkit.Fail(w, r, missingJob())
				return
			}
			from = conversationBuyer
		}
		var list []domainkit.JobClarificationRecord
		e = s.rt.Pool.QueryRow(ctx, `SELECT coalesce((SELECT jsonb_agg(jsonb_build_object('id',c.id,'request_id',j.id,'author_role',c.actor_role,'kind',c.kind,'version',c.request_version,
    'topic',c.topic,'detail',c.detail,'question_id',c.question_id,'created_at',c.created_at) ORDER BY c.request_version)
 FROM artisan_job_clarifications c WHERE c.request_id=j.id),'[]'::jsonb)`+from, actor, id).Scan(&list)
		if errors.Is(e, pgx.ErrNoRows) {
			e = missingJob()
		}
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, http.StatusOK, map[string]any{"items": list})
	}
}
