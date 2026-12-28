package business

import (
	"context"
	"net/http"
	"time"

	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// The company account routes that canonical sign-in may call. The value says
// whether the route needs a session: "" either way, "NO" or "YES".
var signInRoutes = map[string]string{
	"/auth/register":            "NO",
	"/auth/login":               "NO",
	"/auth/mfa/verify":          "",
	"/auth/mfa/challenge":       "YES",
	"/auth/mfa/enrol":           "YES",
	"/auth/mfa/confirm":         "YES",
	"/auth/password/change":     "YES",
	"/staff/invitations/accept": "",
}

// ServeSignIn runs one account route for the parent, which keeps any token in
// the answer to itself.
func (a *API) ServeSignIn(w http.ResponseWriter, r *http.Request, path string, account, session ids.ID) {
	needs, known := signInRoutes[path]
	if !known || r.Method != http.MethodPost || needs == "YES" && session.IsZero() || needs == "NO" && !session.IsZero() {
		httpx.NotFoundHandler().ServeHTTP(w, r)
		return
	}
	r.URL.Path, r.URL.RawPath, r.URL.RawQuery = "/api/v1/business"+path, "", ""
	r.RequestURI = r.URL.RequestURI()
	ctx, ok := businessauth.BindSignIn(r, account, session)
	a.dispatch(w, r, ctx, ok)
}

// OpenManaged opens a session for each company of a person whom canonical
// sign-in authenticated, and returns them by company.
func (a *API) OpenManaged(ctx context.Context, account ids.ID, companies []ids.ID, at time.Time, sameIdentity bool, expires time.Time) (map[ids.ID]ids.ID, error) {
	return a.accounts.OpenManaged(ctx, account, companies, at, sameIdentity, expires)
}

func (a *API) CloseManaged(ctx context.Context, account ids.ID, sessions []ids.ID) error {
	return a.accounts.CloseManaged(ctx, account, sessions)
}
