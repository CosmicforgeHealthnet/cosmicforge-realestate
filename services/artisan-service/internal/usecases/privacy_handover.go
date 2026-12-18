package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) handoverList(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT h.id,jsonb_build_object('id',h.id,'kind',h.resource_kind,'role',h.role,'state',h.state,'proposed_at',h.proposed_at)
 FROM provider_handover_refs h JOIN provider_workspaces w ON w.id=h.successor AND w.created_by=$1
 WHERE ($2::uuid IS NULL OR h.id<$2) ORDER BY h.id DESC LIMIT 51`)
}

func (s *svc) proposeHandover(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		Kind      string `json:"kind"`
		Resource  ids.ID `json:"resource_id"`
		Successor ids.ID `json:"successor_workspace_id"`
	}
	s.rt.Command(w, r, "closure.handover", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		var role string
		err := tx.QueryRow(ctx, `SELECT c.role FROM provider_privacy_requests p JOIN provider_open_commitments c ON c.workspace_id=p.workspace_id
  WHERE p.id=$1 AND p.owner_id=$2 AND p.state='BLOCKED' AND p.reason='OPEN_COMMITMENTS' AND c.kind=$3 AND c.resource_id=$4 AND p.workspace_id<>$5 AND EXISTS(SELECT FROM provider_workspaces w WHERE w.id=$5 AND w.created_by<>$2 AND w.closed_at IS NULL)
 AND NOT EXISTS(SELECT FROM provider_intake_paused ip WHERE ip.workspace_id=$5 AND ip.role=c.role) AND (p.role='' OR p.role=c.role)
  AND c.kind IN ('JOB','ORDER','RENTAL','TRADE','MANUFACTURING','PROJECT_ORDER','WORKMANSHIP','WARRANTY') FOR SHARE OF p`, id, domainkit.ActorID(ctx), in.Kind, in.Resource, in.Successor).Scan(&role)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, privacyMissing()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = staffRole(ctx, tx, in.Successor, role); err != nil {
			return domainkit.Change{}, err
		}
		ref := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO provider_handover_refs(id,request_id,resource_kind,resource_id,role,successor) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, ref, id, in.Kind, in.Resource, role, in.Successor)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, privacyChanged()
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": ref, "state": "PROPOSED"}, Audit: &audit.Event{Action: "closure.handover_proposed", TargetType: "handover", TargetID: ref}}, nil
	})
}

func (s *svc) decideHandover(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		Accept *bool `json:"accept"`
	}
	s.rt.Command(w, r, "closure.handover_decide", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		actor := domainkit.ActorID(ctx)
		var workspace ids.ID
		var role string
		e := tx.QueryRow(ctx, `SELECT h.successor,h.role FROM provider_handover_refs h JOIN provider_workspaces w ON w.id=h.successor
  JOIN provider_privacy_requests p ON p.id=h.request_id JOIN provider_open_commitments c ON c.workspace_id=p.workspace_id AND c.resource_id=h.resource_id AND c.kind=h.resource_kind
  WHERE h.id=$1 AND w.created_by=$2 AND p.owner_id<>$2 AND h.state='PROPOSED' AND p.state='BLOCKED' AND NOT EXISTS(SELECT FROM provider_intake_paused ip WHERE ip.workspace_id=h.successor AND ip.role=h.role) FOR UPDATE OF h`, id, actor).Scan(&workspace, &role)
		if errors.Is(e, pgx.ErrNoRows) || in.Accept == nil {
			return domainkit.Change{}, privacyMissing()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		state := "DECLINED"
		if *in.Accept {
			if e = staffRole(ctx, tx, workspace, role); e != nil {
				return domainkit.Change{}, e
			}
			state = "ACKNOWLEDGED"
		}
		_, e = tx.Exec(ctx, "UPDATE provider_handover_refs SET state=$2,decided_at=now(),decision_by=$3 WHERE id=$1", id, state, actor)
		return domainkit.Change{Body: map[string]any{"id": id, "state": state}, Audit: &audit.Event{Action: "closure.handover_decided", TargetType: "handover", TargetID: id, Changes: map[string]any{"state": state}}}, e
	})
}
