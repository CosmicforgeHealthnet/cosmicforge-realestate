package usecases

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func providerPrivacy(in intakeInput, caller string) bool {
	if in.Kind != "PRIVACY_REQUEST" || caller != string(platform.ArtisanService) {
		return false
	}
	id, ok := strings.CutPrefix(in.SourceReference, "provider-privacy:")
	if !ok {
		return false
	}
	if _, err := ids.ParseV7(id); err != nil {
		return false
	}
	digest, _ := in.Attributes["digest"].(string)
	subject, _ := in.Attributes["subject_ref"].(string)
	policy, _ := in.Attributes["policy"].(string)
	action, _ := in.Attributes["action"].(string)
	role, _ := in.Attributes["role"].(string)
	_, dErr := hex.DecodeString(digest)
	_, sErr := hex.DecodeString(subject)
	return len(digest) == 64 && dErr == nil && len(subject) == 64 && sErr == nil && policy == "PROVIDER_MINIMIZATION_V1" &&
		((action == "WITHDRAW" && (role == "VENDOR" || role == "ARTISAN")) || (role == "" && slices.Contains([]string{"CLOSE", "ACCESS", "EXPORT", "CORRECT", "RESTRICT", "ERASE"}, action)))
}

func (s *svc) proposeProviderHold(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct {
		Reason string    `json:"reason"`
		Policy string    `json:"policy_ref"`
		End    time.Time `json:"expires_at"`
	}
	s.rt.Command(w, r, "provider_hold.propose", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		c, e := s.loadCase(ctx, tx, id, true)
		if e != nil {
			return domainkit.Change{}, e
		}
		subject, _ := c.Attributes["subject_ref"].(string)
		if c.SourceService != string(platform.ArtisanService) || c.Kind != "PRIVACY_REQUEST" || len(subject) != 64 || len(strings.TrimSpace(in.Reason)) < 10 || len(in.Reason) > 1000 || len(strings.TrimSpace(in.Policy)) < 3 || len(in.Policy) > 160 || !in.End.After(s.rt.Now()) {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a Provider privacy case, policy, reason and future deadline.")
		}
		hold := ids.New()
		_, e = tx.Exec(ctx, `INSERT INTO admin_provider_holds(id,case_id,subject_ref,policy_ref,reason,proposed_by,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, hold, id, subject, in.Policy, in.Reason, domainkit.ActorID(ctx), in.End)
		return domainkit.Change{Status: 201, Body: map[string]any{"id": hold, "state": "PROPOSED", "version": 1}, Audit: &audit.Event{Action: "provider_hold.proposed", TargetType: "provider_hold", TargetID: hold}}, e
	})
}

func (s *svc) decideProviderHold(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct {
		Version  int64  `json:"version"`
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	pre := func(ctx context.Context) error { return s.stepUp(ctx, r) }
	s.rt.CommandWithPre(w, r, "provider_hold.decide", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if len(strings.TrimSpace(in.Reason)) < 10 || len(in.Reason) > 1000 {
			return domainkit.Change{}, apperrors.InvalidRequest("Record the decision reason.")
		}
		actor := domainkit.ActorID(ctx)
		var version int64
		err := tx.QueryRow(ctx, `UPDATE admin_provider_holds SET state=$3,note=$4,decided_by=$5,decided_at=now(),version=version+1
   WHERE id=$1 AND version=$2 AND expires_at>now() AND proposed_by<>$5 AND
   ((state='PROPOSED' AND $3 IN ('ACTIVE','REJECTED')) OR (state='ACTIVE' AND $3='LIFTED')) RETURNING version`, id, in.Version, in.Decision, in.Reason, actor).Scan(&version)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.Conflict("HOLD_CHANGED", "Check the current hold version, expiry and independent reviewer.")
		}
		return domainkit.Change{Body: map[string]any{"id": id, "version": version, "state": in.Decision}, Audit: &audit.Event{Action: "provider_hold.decided", TargetType: "provider_hold", TargetID: id, Changes: map[string]any{"state": in.Decision, "reason": in.Reason}}}, err
	})
}

// A proposal pauses destructive work for up to 24 hours pending the checker.
// An approved hold is effective until explicitly lifted or its deadline.
func (s *svc) providerHolds(w http.ResponseWriter, r *http.Request) {
	if _, err := domainkit.RequireCaller(r.Context(), platform.ArtisanService); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	subject := r.URL.Query().Get("subject_ref")
	if len(subject) != 64 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Provide the pseudonymous subject reference."))
		return
	}
	var held bool
	err := s.rt.Pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT FROM admin_provider_holds WHERE subject_ref=$1 AND expires_at>now() AND (state='ACTIVE' OR state='PROPOSED' AND created_at>now()-interval '24 hours'))`, subject).Scan(&held)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, map[string]any{"subject_ref": subject, "held": held})
}

func (s *svc) listProviderHolds(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT id,version,state,expires_at,policy_ref,reason,note,proposed_by,decided_by FROM admin_provider_holds WHERE case_id=$1 ORDER BY id DESC LIMIT 50`, id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, map[string]any{"items": items})
}
