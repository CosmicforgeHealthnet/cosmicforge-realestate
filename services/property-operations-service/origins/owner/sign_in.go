package owner

import (
	"context"
	"net/http"
	"time"

	ownerHTTP "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/http"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// The owner's own account routes that canonical sign-in may call. The value
// says whether the route needs a session. Refresh, sign-out, contact changes
// and removing a second factor are not among them.
var signInRoutes = map[string]bool{
	"/auth/register":                 false,
	"/auth/login":                    false,
	"/auth/mfa/send":                 false,
	"/auth/mfa/verify":               false,
	"/auth/password/forgot":          false,
	"/auth/password/reset":           false,
	"/auth/step-up":                  true,
	"/auth/step-up/challenge":        true,
	"/me/email/verification":         true,
	"/me/email/verification/confirm": true,
	"/me/mfa/totp/setup":             true,
	"/me/mfa/totp/confirm":           true,
	"/me/password":                   true,
}

// ServeSignIn runs one account route for the parent, which keeps any token in
// the answer to itself.
func (o *Origin) ServeSignIn(w http.ResponseWriter, r *http.Request, path string, account, session ids.ID) {
	needs, known := signInRoutes[path]
	if !known || r.Method != http.MethodPost || needs == session.IsZero() {
		httpx.NotFoundHandler().ServeHTTP(w, r)
		return
	}
	r.URL.Path, r.URL.RawPath, r.URL.RawQuery = "/api/v1/owner"+path, "", ""
	r.RequestURI = r.URL.RequestURI()
	o.ServeHTTP(w, r.WithContext(ownerHTTP.WithCanonicalSignIn(r.Context(), account, session)))
}

func (o *Origin) PasswordMatches(ctx context.Context, email, password string) (bool, error) {
	return o.app.Service.PasswordMatches(ctx, email, password)
}

// OpenManaged opens the personal session of a linked identity.
func (o *Origin) OpenManaged(r *http.Request, account ids.ID, method string, at, expires time.Time) (ids.ID, error) {
	return o.app.Service.OpenManaged(r.Context(), account, method, at, expires, ownerHTTP.ClientInfo(r))
}

func (o *Origin) CloseManaged(r *http.Request, account ids.ID, sessions []ids.ID) error {
	return o.app.Service.CloseManaged(r.Context(), account, sessions, ownerHTTP.ClientInfo(r))
}
