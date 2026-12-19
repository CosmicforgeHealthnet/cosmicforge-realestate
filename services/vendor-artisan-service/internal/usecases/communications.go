package usecases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

func contextMissing() error {
	return apperrors.NotFound("COMMUNICATION_UNAVAILABLE", "No matching communication grant.")
}

// Return the precise assignment, if any, so a replacement shift does not
// silently inherit an earlier grant.
const memberAuthority = `SELECT field.id
 FROM provider_communication_resources r JOIN provider_workspaces w ON w.id=r.workspace_id JOIN domain_accounts owner ON owner.id=w.created_by AND owner.status='ACTIVE'
 LEFT JOIN LATERAL (
 SELECT ca.id FROM artisan_crew_assignments ca JOIN artisan_service_bookings b ON b.id=ca.booking_id AND ca.slot_id=b.slot_id
 JOIN artisan_worker_shifts sh ON sh.id=ca.shift_id AND sh.withdrawn_at IS NULL AND sh.ends_at>clock_timestamp() AND sh.eligible_until>clock_timestamp()
 JOIN artisan_worker_checks q ON q.id=sh.qualification_id JOIN provider_staff st ON st.id=q.membership_id AND st.state='ACTIVE'
 JOIN domain_accounts a ON a.id=st.account_id AND a.status='ACTIVE'
 WHERE ca.booking_id=r.booking_id AND ca.released_at IS NULL AND ca.departed_at IS NULL AND st.workspace_id=r.workspace_id
 AND 'ARTISAN_FIELD'=ANY(st.permissions) AND st.account_id=$4 AND $3='artisan' LIMIT 1
 ) field ON true
 WHERE r.kind=$1 AND r.resource_id=$2
 AND ($3<>'marketplace' OR r.kind NOT IN ('JOB','WORKMANSHIP') OR NOT EXISTS(
 SELECT FROM artisan_job_requests j WHERE j.id=r.buyer_ref AND j.buyer_ref=j.id))
 AND (($3='artisan' AND (w.created_by=$4 OR field.id IS NOT NULL)) OR (r.buyer_domain=$3 AND r.buyer_ref=$4))`

type communicationResource struct {
	Kind     string `json:"resource_type"`
	Resource ids.ID `json:"resource_id"`
}

type communicationGrant struct {
	communicationResource
	ID, Context, Actor                  ids.ID
	Domain, State                       string
	Principal, Conversation, Assignment *ids.ID
	Expires                             time.Time
	Version                             int64
	Consent                             communicationChoice
}

const memberColumns = `c.kind,c.resource_id,g.id,g.context_id,g.member_id,g.member_domain,g.state,g.principal_id,c.conversation_ref,g.assignment_id,g.expires_at,g.version,g.consent_version,g.peer_grant_id,g.consent_voice,g.consent_video,g.consent_direct`

func readMember(row pgx.Row) (communicationGrant, error) {
	var g communicationGrant
	e := row.Scan(&g.Kind, &g.Resource, &g.ID, &g.Context, &g.Actor, &g.Domain, &g.State, &g.Principal, &g.Conversation, &g.Assignment, &g.Expires, &g.Version, &g.Consent.Version, &g.Consent.Peer, &g.Consent.Voice, &g.Consent.Video, &g.Consent.Direct)
	if errors.Is(e, pgx.ErrNoRows) {
		e = contextMissing()
	}
	return g, e
}
func (g communicationGrant) allowed(ctx context.Context, db querier) error {
	var assignment *ids.ID
	e := db.QueryRow(ctx, memberAuthority, g.Kind, g.Resource, g.Domain, g.Actor).Scan(&assignment)
	if errors.Is(e, pgx.ErrNoRows) {
		return contextMissing()
	}
	if e != nil {
		return e
	}
	if (assignment == nil) != (g.Assignment == nil) || assignment != nil && *assignment != *g.Assignment {
		return contextMissing()
	}
	return nil
}
func (s *svc) checkMember(ctx context.Context, g communicationGrant) error {
	if !s.rt.Now().Before(g.Expires) || g.State == "REVOKING" || g.State == "REVOKED" {
		return contextMissing()
	}
	if e := g.allowed(ctx, s.rt.Pool); e != nil {
		return e
	}
	if g.Kind == "TRADE" {
		_, e := s.checkProjectVisit(ctx, g.Resource, "communications", false)
		if e != nil {
			return e
		}
	}
	if g.Assignment != nil {
		if _, e := s.liveCrew(ctx, g.Resource); e != nil {
			return e
		}
	}
	return nil
}
func (s *svc) contextEvent(ctx context.Context, tx pgx.Tx, id ids.ID, state string) error {
	return s.emit(ctx, tx, "artisan.communication.changed.v1", "communication_grant", id, map[string]any{"id": id, "state": state})
}
func memberChange(g communicationGrant) domainkit.Change {
	return domainkit.Change{Status: 202, Body: map[string]any{"id": g.Context, "grant_id": g.ID, "state": g.State, "expires_at": g.Expires}, Audit: &audit.Event{Action: "communication.request", TargetType: "communication_grant", TargetID: g.ID}}
}

func (s *svc) openCommunication(w http.ResponseWriter, r *http.Request) {
	actor := requestcontext.From(r.Context()).Actor
	var input communicationResource
	g := communicationGrant{Domain: actor.Domain, Actor: actor.ID, State: "PENDING_AUTHORITY", ID: ids.New(), Expires: s.rt.Now().Add(24 * time.Hour)}
	pre := func(ctx context.Context) error {
		g.communicationResource = input
		if g.Resource.ValidateV7() != nil || g.Actor.ValidateV7() != nil {
			return contextMissing()
		}
		e := s.rt.Pool.QueryRow(ctx, memberAuthority, g.Kind, g.Resource, g.Domain, g.Actor).Scan(&g.Assignment)
		if errors.Is(e, pgx.ErrNoRows) {
			return contextMissing()
		}
		if e != nil {
			return e
		}
		return s.checkMember(ctx, g)
	}
	s.rt.CommandWithPre(w, r, "communications.request", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := g.allowed(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		e := tx.QueryRow(ctx, `INSERT INTO provider_communication_contexts(id,kind,resource_id) VALUES($1,$2,$3)
 ON CONFLICT(kind,resource_id) DO UPDATE SET kind=excluded.kind RETURNING id`, ids.New(), g.Kind, g.Resource).Scan(&g.Context)
		if e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, `INSERT INTO provider_communication_grants(id,context_id,member_domain,member_id,assignment_id,state,expires_at)
 VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, g.ID, g.Context, g.Domain, g.Actor, g.Assignment, g.State, g.Expires)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() == 0 {
			existing, e := readMember(tx.QueryRow(ctx, "SELECT "+memberColumns+` FROM provider_communication_grants g JOIN provider_communication_contexts c ON c.id=g.context_id
 WHERE c.id=$1 AND g.member_domain=$2 AND g.member_id=$3 AND g.state IN ('PENDING_AUTHORITY','ACTIVE') AND g.expires_at>now() AND g.assignment_id IS NOT DISTINCT FROM $4::uuid`, g.Context, g.Domain, g.Actor, g.Assignment))
			if e != nil {
				return domainkit.Change{}, e
			}
			result := memberChange(existing)
			result.Audit = nil
			return result, nil
		}
		// New membership invalidates every prior exchange agreement, even if the new
		// member later leaves. A retry of an existing grant never resets it.
		if _, e = tx.Exec(ctx, `UPDATE provider_communication_grants SET peer_grant_id=NULL, consent_version=consent_version+1, consent_voice=false,consent_video=false,consent_direct=false
 WHERE context_id=$1 AND peer_grant_id IS NOT NULL`, g.Context); e != nil {
			return domainkit.Change{}, e
		}
		return memberChange(g), s.contextEvent(ctx, tx, g.ID, g.State)
	})
}

func (s *svc) getCommunication(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	ctx := r.Context()
	a := requestcontext.From(ctx).Actor
	g, e := readMember(s.rt.Pool.QueryRow(ctx, "SELECT "+memberColumns+` FROM provider_communication_grants g JOIN provider_communication_contexts c ON c.id=g.context_id
 WHERE c.id=$1 AND g.member_domain=$2 AND g.member_id=$3 AND g.state IN ('PENDING_AUTHORITY','ACTIVE')`, id, a.Domain, a.ID))
	if e == nil {
		e = s.checkMember(ctx, g)
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	result := map[string]any{"id": g.Context, "grant_id": g.ID, "state": g.State, "expires_at": g.Expires, "resource_type": g.Kind, "resource_id": g.Resource, "contact_mode": "MASKED"}
	display, err := s.communicationProfile(ctx, g)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if display != nil {
		result["provider_display"] = display
	}
	if g.State == "ACTIVE" {
		if err := s.communicationOptions(ctx, g, result); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, result)
}

func (s *svc) leaveCommunication(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Grant ids.ID `json:"grant_id"`
	}
	s.rt.Command(w, r, "communications.leave", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		a := requestcontext.From(ctx).Actor
		tag, e := tx.Exec(ctx, `UPDATE provider_communication_grants SET state='REVOKING',version=version+1,next_attempt=now()
 WHERE context_id=$1 AND id=$2 AND member_domain=$3 AND member_id=$4 AND state IN ('PENDING_AUTHORITY','ACTIVE')`, id, input.Grant, a.Domain, a.ID)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, contextMissing()
		}
		return domainkit.Change{Status: 202, Body: map[string]any{"id": id, "state": "REVOKING"}, Audit: &audit.Event{Action: "communication.leave", TargetType: "communication_grant", TargetID: input.Grant}}, s.contextEvent(ctx, tx, input.Grant, "REVOKING")
	})
}

// Internal callers can delegate only their own account domain.
func communicationBuyer(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		p, e := domainkit.RequireCaller(ctx, platform.MarketplaceService, platform.ProfessionalServicesService)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		d, ok := platform.DomainForService(p.Service)
		if !ok || string(d) != requestcontext.From(ctx).Actor.Domain {
			domainkit.Fail(w, r, contextMissing())
			return
		}
		next(w, r)
	}
}
