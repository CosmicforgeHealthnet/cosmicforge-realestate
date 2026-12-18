package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/cfmeet"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type meetingClient struct {
	client     *cfmeet.Client
	principals map[string]ids.ID
}

func (m meetingClient) ready(g communicationGrant) bool {
	return m.client != nil && g.Conversation != nil && g.Principal != nil && *g.Principal == m.principals[g.Domain+":"+g.Actor.String()]
}

func loadMeeting(l *config.Loader) meetingClient {
	if l == nil || l.String("PROVIDER_CFMEET_API_BASE_URL", "") == "" {
		return meetingClient{}
	}
	var principals map[string]ids.ID
	if json.Unmarshal([]byte(l.String("PROVIDER_CFMEET_PRINCIPALS", "")), &principals) != nil {
		return meetingClient{}
	}
	seen := map[ids.ID]bool{}
	for _, id := range principals {
		if id.IsZero() || seen[id] {
			return meetingClient{}
		}
		seen[id] = true
	}
	c, e := cfmeet.NewClient(cfmeet.Config{BaseURL: l.String("PROVIDER_CFMEET_API_BASE_URL", ""), Credential: l.String("PROVIDER_CFMEET_API_CREDENTIAL", ""), ActingPrincipal: l.String("PROVIDER_CFMEET_ACTING_PRINCIPAL_ID", ""),
		Namespace: "cosmicforge-realestate-provider", ContextClass: "TRANSACTION", AllowInsecure: l.Environment() == config.EnvTest,
		HTTP: &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}})
	if e != nil {
		return meetingClient{}
	}
	return meetingClient{client: c, principals: principals}
}

func (s *svc) sweepCommunications(ctx context.Context) error {
	for range 25 {
		g, e := readMember(s.rt.Pool.QueryRow(ctx, `WITH due AS (SELECT id FROM provider_communication_grants
 WHERE state<>'REVOKED' AND next_attempt<=now() AND (lease_until IS NULL OR lease_until<now())
 ORDER BY next_attempt,id LIMIT 1 FOR UPDATE SKIP LOCKED), claimed AS (
 UPDATE provider_communication_grants SET lease_until=now()+interval '60 seconds',version=version+1 WHERE id IN (SELECT id FROM due) RETURNING *)
 SELECT `+memberColumns+` FROM claimed g JOIN provider_communication_contexts c ON c.id=g.context_id`))
		if apperrors.CodeOf(e) == "COMMUNICATION_UNAVAILABLE" {
			return nil
		}
		if e != nil {
			return e
		}
		state, e := s.syncMember(ctx, &g)
		if e != nil {
			return e
		}
		if e = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			tag, e := tx.Exec(ctx, `UPDATE provider_communication_grants SET state=$3,next_attempt=now()+interval '1 minute',lease_until=NULL
 WHERE id=$1 AND version=$2`, g.ID, g.Version, state)
			if e != nil {
				return e
			}
			if tag.RowsAffected() == 0 {
				// A concurrent leave invalidated the lease. Never restore its access.
				_, e = tx.Exec(ctx, `UPDATE provider_communication_grants SET lease_until=NULL WHERE id=$1 AND state='REVOKING' AND version=$2+1`, g.ID, g.Version)
				return e
			}
			if state != g.State {
				return s.contextEvent(ctx, tx, g.ID, state)
			}
			return nil
		}); e != nil {
			return e
		}
	}
	return nil
}

func (s *svc) syncMember(ctx context.Context, g *communicationGrant) (string, error) {
	client := s.meet.client
	principal := s.meet.principals[g.Domain+":"+g.Actor.String()]
	// A withdrawn or replaced grant must be removed under the original
	// principal, even if the configured identity has since changed.
	revoke := s.checkMember(ctx, *g) != nil || g.Principal != nil && *g.Principal != principal
	if revoke {
		if g.Principal == nil || g.Conversation == nil {
			return "REVOKED", nil
		}
		if client == nil || client.SetMember(ctx, g.Conversation.String(), g.Principal.String(), false) != nil {
			return "REVOKING", nil
		}
		return "REVOKED", nil
	}
	if client == nil || principal.IsZero() {
		return "PENDING_AUTHORITY", nil
	}
	if g.Conversation == nil {
		remote, e := client.EnsureContext(ctx, cfmeet.CFMeetContextRequest{ContextID: g.Context})
		if e != nil || remote.State != "ACTIVE" {
			return "PENDING_AUTHORITY", nil
		}
		ref, e := ids.Parse(remote.ConversationRef)
		if e != nil || ref.IsZero() {
			return "PENDING_AUTHORITY", nil
		}
		tag, e := s.rt.Pool.Exec(ctx, `UPDATE provider_communication_contexts SET conversation_ref=$2 WHERE id=$1 AND (conversation_ref IS NULL OR conversation_ref=$2)`, g.Context, ref)
		if e != nil {
			return "", e
		}
		if tag.RowsAffected() != 1 {
			return "PENDING_AUTHORITY", nil
		}
		g.Conversation = &ref
	}
	remote, e := client.ReadContext(ctx, g.Conversation.String())
	if e != nil || remote.State != "ACTIVE" || remote.ConversationRef != g.Conversation.String() {
		return "PENDING_AUTHORITY", nil
	}
	if g.State == "ACTIVE" {
		return "ACTIVE", nil
	}
	// Persist the intended member before sending the request so an ambiguous
	// response or worker crash cannot strand an untracked remote participant.
	tag, e := s.rt.Pool.Exec(ctx, `UPDATE provider_communication_grants SET principal_id=$3 WHERE id=$1 AND version=$2 AND state='PENDING_AUTHORITY' AND expires_at>clock_timestamp()`, g.ID, g.Version, principal)
	if e != nil {
		return "", e
	}
	if tag.RowsAffected() != 1 {
		return "REVOKING", nil
	}
	if e = client.SetMember(ctx, remote.ConversationRef, principal.String(), true); e != nil {
		var status *cfmeet.StatusError
		if errors.As(e, &status) && status.Status == 409 {
			// A duplicate is not an authoritative membership readback. Remove and
			// re-admit on the next attempt to obtain a verified member receipt.
			if client.SetMember(ctx, remote.ConversationRef, principal.String(), false) != nil {
				return "REVOKING", nil
			}
		}
		return "PENDING_AUTHORITY", nil
	}
	if s.checkMember(ctx, *g) != nil {
		return "REVOKING", nil
	}
	return "ACTIVE", nil
}
