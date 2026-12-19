package usecases

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

type communicationChoice struct {
	Version int64   `json:"consent_version"`
	Peer    *ids.ID `json:"peer_grant_id,omitempty"`
	Voice   bool    `json:"voice"`
	Video   bool    `json:"video"`
	Direct  bool    `json:"direct_exchange"`
}

const communicationMembers = "SELECT " + memberColumns + ` FROM provider_communication_grants g
 JOIN provider_communication_contexts c ON c.id=g.context_id `

// History is a cursor over the caller's grants. Message bodies and actual
// conversation history remain at CF Meet. Obtain a fresh reference via detail.
func (s *svc) communicationHistory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a := requestcontext.From(ctx).Actor
	var before *ids.ID
	if cursor := r.URL.Query().Get("before"); cursor != "" {
		id, e := ids.ParseV7(cursor)
		if e != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a valid cursor."))
			return
		}
		before = &id
	}
	rows, e := s.rt.Pool.Query(ctx, communicationMembers+`WHERE g.member_domain=$1 AND g.member_id=$2
 AND g.state IN ('PENDING_AUTHORITY','ACTIVE') AND g.expires_at>clock_timestamp()
 AND ($3::uuid IS NULL OR g.id<$3) ORDER BY g.id DESC LIMIT 21`, a.Domain, a.ID, before)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	grants, e := pgx.CollectRows(rows, func(row pgx.CollectableRow) (communicationGrant, error) { return readMember(row) })
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	items := make([]map[string]any, 0, len(grants))
	result := map[string]any{}
	if len(grants) > 20 {
		result["next_before"] = grants[19].ID
		grants = grants[:20]
	}
	for _, g := range grants {
		if s.checkMember(ctx, g) != nil {
			continue
		}
		items = append(items, map[string]any{"id": g.Context, "grant_id": g.ID, "resource_type": g.Kind, "resource_id": g.Resource, "state": g.State, "expires_at": g.Expires})
	}
	result["items"] = items
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, result)
}

// A call or direct exchange is never implied by joining a group. Exclude
// pending and revoking third parties as well as other active members.
const communicationPair = communicationMembers + `WHERE c.id=$1 AND g.id<>$2 AND g.member_domain<>$3
 AND g.state='ACTIVE' AND g.expires_at>clock_timestamp()
 AND NOT EXISTS(SELECT FROM provider_communication_grants other
 WHERE other.context_id=c.id AND other.id NOT IN ($2,g.id) AND other.state<>'REVOKED')`

func (s *svc) communicationPeer(ctx context.Context, g communicationGrant) (communicationGrant, error) {
	peer, e := readMember(s.rt.Pool.QueryRow(ctx, communicationPair, g.Context, g.ID, g.Domain))
	if e != nil {
		return peer, e
	}
	if !s.meet.ready(peer) {
		return peer, contextMissing()
	}
	return peer, s.checkMember(ctx, peer)
}

func (s *svc) liveConversation(ctx context.Context, g communicationGrant) error {
	if !s.meet.ready(g) {
		return apperrors.Unavailable("Communication authority unavailable.")
	}
	remote, e := s.meet.client.ReadContext(ctx, g.Conversation.String())
	if e != nil || remote.State != "ACTIVE" || remote.ConversationRef != g.Conversation.String() {
		return apperrors.Unavailable("Communication authority unavailable.")
	}
	return nil
}

func (s *svc) communicationOptions(ctx context.Context, g communicationGrant, result map[string]any) error {
	if e := s.liveConversation(ctx, g); e != nil {
		return e
	}
	peer, e := s.communicationPeer(ctx, g)
	hasPeer := e == nil
	if e != nil && apperrors.CodeOf(e) != "COMMUNICATION_UNAVAILABLE" {
		return e
	}
	// Check again after all network reads to avoid returning an expired or
	// revoked conversation reference on a delayed authority response.
	current, e := readMember(s.rt.Pool.QueryRow(ctx, communicationMembers+`WHERE g.id=$1 AND g.state='ACTIVE'
 AND g.expires_at>clock_timestamp() AND g.principal_id=$2 AND c.conversation_ref=$3`, g.ID, g.Principal, g.Conversation))
	if e != nil {
		return e
	}
	if e = current.allowed(ctx, s.rt.Pool); e != nil {
		return e
	}
	result["conversation_ref"] = current.Conversation
	result["history_authority"] = "CF_MEET"
	result["preferences"] = current.Consent
	result["voice_permitted"] = false
	result["video_permitted"] = false
	if !hasPeer {
		return nil
	}
	// Re-check the peer's grant, version and expiry before mutual consent is exposed.
	fresh, e := readMember(s.rt.Pool.QueryRow(ctx, communicationPair+` AND g.id=$4 AND g.consent_version=$5 AND g.principal_id=$6`, g.Context, g.ID, g.Domain, peer.ID, peer.Consent.Version, peer.Principal))
	if apperrors.CodeOf(e) == "COMMUNICATION_UNAVAILABLE" {
		return nil
	}
	if e != nil {
		return e
	}
	if fresh.allowed(ctx, s.rt.Pool) != nil {
		return nil
	}
	result["peer_grant_id"] = fresh.ID
	mine, theirs := current.Consent, fresh.Consent
	if mine.Peer == nil || *mine.Peer != fresh.ID || theirs.Peer == nil || *theirs.Peer != current.ID {
		return nil
	}
	result["voice_permitted"] = mine.Voice && theirs.Voice
	result["video_permitted"] = mine.Video && theirs.Video
	if mine.Direct && theirs.Direct {
		result["contact_mode"] = "EXCHANGE_IN_CF_MEET"
	}
	return nil
}

func (s *svc) communicationConsent(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	actor := requestcontext.From(r.Context()).Actor
	var in domainkit.CommunicationConsent
	var enable bool
	pre := func(ctx context.Context) error {
		if in.Version == nil || *in.Version < 0 || in.Grant.ValidateV7() != nil || in.Peer.ValidateV7() != nil || in.Grant == in.Peer {
			return apperrors.InvalidRequest("Choose the current grant pair and consent version.")
		}
		enable = in.Voice || in.Video || in.Direct
		// Removing all preferences never depends on a working remote or peer.
		if !enable {
			return nil
		}
		g, e := readMember(s.rt.Pool.QueryRow(ctx, communicationMembers+`WHERE c.id=$1 AND g.id=$2 AND g.member_domain=$3 AND g.member_id=$4 AND g.state='ACTIVE'`, id, in.Grant, actor.Domain, actor.ID))
		if e != nil {
			return e
		}
		if e = s.checkMember(ctx, g); e != nil {
			return e
		}
		peer, e := s.communicationPeer(ctx, g)
		if e != nil {
			return e
		}
		if peer.ID != in.Peer {
			return contextMissing()
		}
		return s.liveConversation(ctx, g)
	}
	s.rt.CommandWithPre(w, r, "communications.consent", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if _, e := tx.Exec(ctx, `SELECT id FROM provider_communication_contexts WHERE id=$1 FOR UPDATE`, id); e != nil {
			return domainkit.Change{}, e
		}
		g, e := readMember(tx.QueryRow(ctx, communicationMembers+`WHERE c.id=$1 AND g.id=$2 AND g.member_domain=$3 AND g.member_id=$4
 AND g.state IN ('ACTIVE','PENDING_AUTHORITY') AND g.expires_at>clock_timestamp() FOR UPDATE OF g`, id, in.Grant, actor.Domain, actor.ID))
		if e != nil {
			return domainkit.Change{}, e
		}
		if g.Consent.Version != *in.Version {
			return domainkit.Change{}, apperrors.Conflict("CONSENT_CHANGED", "Read the current consent version.")
		}
		var peerID *ids.ID
		if enable {
			if g.State != "ACTIVE" || !s.meet.ready(g) {
				return domainkit.Change{}, contextMissing()
			}
			if e = g.allowed(ctx, tx); e != nil {
				return domainkit.Change{}, e
			}
			peer, e := readMember(tx.QueryRow(ctx, communicationPair+` AND g.id=$4 FOR UPDATE OF g`, g.Context, g.ID, g.Domain, in.Peer))
			if e != nil {
				return domainkit.Change{}, e
			}
			if !s.meet.ready(peer) {
				return domainkit.Change{}, contextMissing()
			}
			if e = peer.allowed(ctx, tx); e != nil {
				return domainkit.Change{}, e
			}
			peerID = &in.Peer
		} else if g.Consent.Peer == nil || *g.Consent.Peer != in.Peer {
			return domainkit.Change{}, contextMissing()
		}
		_, e = tx.Exec(ctx, `UPDATE provider_communication_grants SET peer_grant_id=$2,consent_version=consent_version+1,consent_voice=$3,consent_video=$4,consent_direct=$5 WHERE id=$1`, g.ID, peerID, in.Voice, in.Video, in.Direct)
		if e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Status: 202, Body: map[string]any{"id": id, "grant_id": g.ID, "consent_version": *in.Version + 1}, Audit: &audit.Event{Action: "communication.consent", TargetType: "communication_grant", TargetID: g.ID}}, nil
	})
}
