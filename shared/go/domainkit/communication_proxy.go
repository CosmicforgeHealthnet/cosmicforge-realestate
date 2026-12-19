package domainkit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// CommunicationConsent scopes preferences to one pair of grants, never a user directory.
type CommunicationConsent struct {
	Grant   ids.ID `json:"grant_id"`
	Peer    ids.ID `json:"peer_grant_id"`
	Version *int64 `json:"consent_version"`
	Voice   bool   `json:"voice"`
	Video   bool   `json:"video"`
	Direct  bool   `json:"direct_exchange"`
}

// CommunicationHandler forwards only the authenticated account and the
// requested resource. Provider determines membership, purpose and expiry.
func (rt *Runtime) CommunicationHandler(provider *httpx.Client, op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if provider == nil {
			Fail(w, r, apperrors.Unavailable("Communication authority unavailable."))
			return
		}
		path := "/internal/v1/vendor-artisan/communications/contexts"
		var input any
		var env struct{ Data json.RawMessage }
		if op != "history" && op != "request" {
			id, e := ids.ParseV7(chi.URLParam(r, "id"))
			if e != nil {
				Fail(w, r, apperrors.InvalidRequest("Choose a communication context."))
				return
			}
			path += "/" + id.String()
		}
		switch op {
		case "read", "history":
			query := url.Values{}
			if cursor := r.URL.Query().Get("before"); op == "history" && cursor != "" {
				id, e := ids.ParseV7(cursor)
				if e != nil {
					Fail(w, r, apperrors.InvalidRequest("Choose a valid cursor."))
					return
				}
				query.Set("before", id.String())
			}
			if e := provider.Do(r.Context(), httpx.Request{Method: "GET", Path: path, Query: query}, &env); e != nil {
				Fail(w, r, httpx.ToAppError(e))
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			Data(w, 200, env.Data)
			return
		case "request":
			input = &struct {
				Kind string `json:"resource_type"`
				ID   ids.ID `json:"resource_id"`
			}{}
		case "leave":
			path += "/participants/revoke"
			input = &struct {
				Grant ids.ID `json:"grant_id"`
			}{}
		case "consent":
			path += "/consent"
			input = &CommunicationConsent{}
		default:
			Fail(w, r, apperrors.InvalidRequest("Choose a communication action."))
			return
		}
		pre := func(ctx context.Context) error {
			key := security.SHA256Hex([]byte(ActorID(ctx).String() + ":" + path + ":" + r.Header.Get("Idempotency-Key")))
			if e := provider.Do(ctx, httpx.Request{Method: "POST", Path: path, Body: input, IdempotencyKey: key}, &env); e != nil {
				return httpx.ToAppError(e)
			}
			return nil
		}
		rt.CommandWithPre(w, r, "communications."+op, input, pre, func(context.Context, pgx.Tx) (Change, error) { return Change{Status: 202, Body: env.Data}, nil })
	}
}
