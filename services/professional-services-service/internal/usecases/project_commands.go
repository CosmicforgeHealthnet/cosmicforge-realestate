package usecases

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// Keep the cross-service command key stable through a lost response. The
// Provider authorizes the delegated account against its immutable request
// and obtains a fresh source decision before committing supply changes.
func (s *svc) supplyCommand(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.provider == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Vendor and Artisan supply is unavailable."))
			return
		}
		var input any
		var id ids.ID
		var e error
		status := 200
		base := "/internal/v1/vendor-artisan/project-supply"
		path := base
		if action == "requests" || action == "work-packages" {
			input = &domainkit.ProjectRequest{}
			status = 201
			path += "/requests"
			if action == "work-packages" {
				path = "/internal/v1/vendor-artisan/artisan/work-packages/requests"
			}
		} else {
			id, e = pathID(r, "id")
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			path += "/" + id.String()
			if action != "read" {
				path += "/" + action
			}
			if action == "awards" {
				status = 201
			}
			switch {
			case action == "accept" || action == "cancel":
				input = &domainkit.JobDecision{}
			case strings.HasPrefix(action, "visit/"):
				input = &domainkit.VisitInput{}
			case action == "declarations":
				input = &domainkit.ConflictDeclaration{}
				status = http.StatusCreated
			case action == "match-invoice":
				input = &domainkit.ProjectMatchInput{}
			case action != "read":
				input = &domainkit.ProjectAction{}
			}
		}
		var env struct{ Data json.RawMessage }
		if action == "read" {
			e = s.provider.Do(r.Context(), httpx.Request{Method: "GET", Path: path}, &env)
			if e != nil {
				domainkit.Fail(w, r, httpx.ToAppError(e))
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			domainkit.Data(w, 200, env.Data)
			return
		}
		name := "project_supply." + strings.ReplaceAll(strings.ReplaceAll(action, "/", "_"), "-", "_")
		pre := func(ctx context.Context) error {
			actor := domainkit.ActorID(ctx)
			if p, ok := input.(*domainkit.ProjectRequest); ok {
				var valid bool
				e := s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM professional_supply_contracts c JOIN professional_supply_boq b ON b.contract_id=c.id AND b.revision=c.boq_version
 WHERE c.id=$1 AND c.contractor=$2 AND c.state='APPROVED' AND b.digest=$3 AND c.expires_at>clock_timestamp())`, p.Contract, actor, p.Digest).Scan(&valid)
				if e != nil {
					return e
				}
				if !valid {
					return projectDenied()
				}
			}
			key := "professional-supply:" + security.SHA256Hex([]byte(actor.String()+":"+path+":"+r.Header.Get(requestcontext.HeaderIdempotencyKey)))
			if err := s.provider.Do(ctx, httpx.Request{Method: "POST", Path: path, IdempotencyKey: key, Body: input}, &env); err != nil {
				return httpx.ToAppError(err)
			}
			if statement, ok := input.(*domainkit.ConflictDeclaration); ok {
				var receipt domainkit.ConflictReceipt
				if json.Unmarshal(env.Data, &receipt) != nil || receipt.ConflictDeclaration != *statement || receipt.Recorded.IsZero() || receipt.ID.ValidateV7() != nil || (receipt.Party != "CONTRACTOR" && receipt.Party != "INSPECTOR") || receipt.Blocked != (statement.Relationship != "NONE") {
					return projectChanged()
				}
				encoded, err := json.Marshal(receipt)
				if err != nil {
					return err
				}
				env.Data = encoded
			}
			if id.IsZero() {
				var created struct {
					ID ids.ID `json:"id"`
				}
				if json.Unmarshal(env.Data, &created) != nil || created.ID.ValidateV7() != nil {
					return projectChanged()
				}
				id = created.ID
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, name, input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			return domainkit.Change{Status: status, Body: env.Data, Audit: &audit.Event{Action: name, TargetType: "project_supply", TargetID: id}}, nil
		})
	}
}
