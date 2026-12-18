package domainkit

import (
	"context"
	"encoding/json"
	"net/http"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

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
		if op == "request" {
			input = &struct {
				Kind string `json:"resource_type"`
				ID   ids.ID `json:"resource_id"`
			}{}
		} else {
			id, e := ids.ParseV7(chi.URLParam(r, "id"))
			if e != nil {
				Fail(w, r, apperrors.InvalidRequest("Choose a communication context."))
				return
			}
			path += "/" + id.String()
			if op == "read" {
				if e := provider.Do(r.Context(), httpx.Request{Method: "GET", Path: path}, &env); e != nil {
					Fail(w, r, httpx.ToAppError(e))
					return
				}
				w.Header().Set("Cache-Control", "private, no-store")
				Data(w, 200, env.Data)
				return
			}
			path += "/participants/revoke"
			input = &struct {
				Grant ids.ID `json:"grant_id"`
			}{}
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
