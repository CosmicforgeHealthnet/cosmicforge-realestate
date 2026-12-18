package customer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func (s *svc) manufacturing(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.deps.Artisans == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Manufacturing is unavailable."))
			return
		}
		path := "/internal/v1/vendor-artisan/custom-orders"
		var id ids.ID
		var err error
		if action != "create" && action != "list" {
			id, err = pathID(r)
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			path += "/" + id.String()
		}
		w.Header().Set("Cache-Control", "private, no-store")
		if action == "list" || action == "detail" {
			query := url.Values{}
			if before := r.URL.Query().Get("before"); action == "list" && before != "" {
				cursor, e := ids.ParseV7(before)
				if e != nil {
					domainkit.Fail(w, r, apperrors.InvalidRequest("Invalid order cursor."))
					return
				}
				query.Set("before", cursor.String())
			}
			var result struct{ Data json.RawMessage }
			if e := s.deps.Artisans.Do(r.Context(), httpx.Request{Method: "GET", Path: path, Query: query}, &result); e != nil {
				domainkit.Fail(w, r, httpx.ToAppError(e))
				return
			}
			domainkit.Data(w, 200, result.Data)
			return
		}
		var receipt struct {
			Data domainkit.ManufacturingReceipt
		}
		var body any
		var version int64
		v := &version
		if action == "create" {
			body = new(domainkit.ManufacturingRequest)
		} else {
			path += "/" + action
			switch action {
			case "decide-variation":
				in := new(domainkit.ManufacturingVariationDecision)
				body, v = in, &in.Version
			case "installation":
				in := new(domainkit.ManufacturingInstallation)
				body, v = in, &in.Version
			case "receive":
				in := new(domainkit.ManufacturingHandover)
				body, v = in, &in.Version
			case "cancel", "defects", "claim", "return", "dispute", "resolve":
				in := new(domainkit.ManufacturingDecision)
				body, v = in, &in.Version
			default:
				in := new(domainkit.ManufacturingApproval)
				body, v = in, &in.Version
			}
		}
		pre := func(ctx context.Context) error {
			key := security.SHA256Hex([]byte(domainkit.ActorID(ctx).String() + ":" + path + ":" + r.Header.Get("Idempotency-Key")))
			if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: path, IdempotencyKey: key, Body: body}, &receipt); e != nil {
				return httpx.ToAppError(e)
			}
			d := receipt.Data
			target := map[string]string{"create": "REQUESTED", "approve-design": "APPROVED_DESIGN", "accept": "APPROVED", "inspect": "ACCEPTED", "defects": "REWORK", "cancel": "CANCELLED", "receive": "DELIVERED", "claim": "WARRANTY_CLAIM", "return": "WARRANTY_CLAIM", "dispute": "REMEDY_DISPUTED", "resolve": "DELIVERED", "installation": "DELIVERED"}[action]
			if action == "decide-variation" {
				raw, err := json.Marshal([]any{id, *v + 1, action, body})
				if err != nil || d.Digest != security.SHA256Hex(raw) || (d.State != "IN_PROGRESS" && d.State != "REWORK") {
					return apperrors.Conflict("PRODUCTION_CHANGED", "Refresh the manufacturing variation.")
				}
				target = d.State
			}
			if d.ID.ValidateV7() != nil || action != "create" && d.ID != id || d.Version != *v+1 || len(d.Digest) != 64 || d.State != target && !(action == "cancel" && d.State == "REFUND_PENDING") && !(action == "accept" && d.State == "AWAITING_DEPOSIT") {
				return apperrors.Conflict("PRODUCTION_CHANGED", "Refresh the manufacturing order.")
			}
			return nil
		}
		name := "manufacturing." + strings.ReplaceAll(action, "-", "_")
		s.rt.CommandWithPre(w, r, name, body, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			status := 200
			if action == "create" {
				status = 201
			}
			return domainkit.Change{Status: status, Body: receipt.Data, Audit: &audit.Event{Action: name, TargetType: "custom_order", TargetID: receipt.Data.ID}}, nil
		})
	}
}
