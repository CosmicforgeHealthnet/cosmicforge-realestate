package owner

import (
	"context"
	"net/http"
	"time"

	ownerHTTP "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/http"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// The account routes that canonical sign-in may call. The value says whether the
// route needs a session. Refresh, sign-out and removing a second factor are not
// among them.
var signInRoutes = map[string]bool{
	"/auth/register":                 false,
	"/auth/login":                    false,
	"/auth/otp/verify":               false,
	"/auth/mfa/send":                 false,
	"/auth/mfa/verify":               false,
	"/auth/step-up":                  true,
	"/auth/step-up/challenge":        true,
	"/me/email/verification":         true,
	"/me/email/verification/confirm": true,
	"/me/email/change":               true,
	"/me/phone/verification":         true,
	"/me/phone/verification/confirm": true,
	"/me/mfa/totp/setup":             true,
	"/me/mfa/totp/confirm":           true,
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

// Known reports whether an open account has this address.
func (o *Origin) Known(ctx context.Context, email string) (bool, error) {
	return o.app.Service.Known(ctx, email)
}

// Provision prepares the account of a person who so far only had a company
// sign-in with this address.
func (o *Origin) Provision(r *http.Request, email, name string) error {
	return o.app.Service.Provision(r.Context(), email, name, ownerHTTP.ClientInfo(r))
}

// Contact returns the person's verified address and their name.
func (o *Origin) Contact(ctx context.Context, account ids.ID) (email, name string, err error) {
	return o.app.Service.Contact(ctx, account)
}

func (o *Origin) StartCompanyLink(ctx context.Context, account, session ids.ID, email string, known bool, about map[string]any) (any, error) {
	return o.app.Service.StartCompanyLink(ctx, account, session, email, known, about)
}

func (o *Origin) ConfirmCompanyLink(ctx context.Context, account, session, challenge ids.ID, code string) (map[string]any, error) {
	return o.app.Service.ConfirmCompanyLink(ctx, account, session, challenge, code)
}

// Access issues a short access token for one live session. It cannot be
// refreshed: it ends with the canonical session.
func (o *Origin) Access(ctx context.Context, account, session ids.ID) (string, time.Time, error) {
	return o.app.Service.Access(ctx, account, session)
}

func (o *Origin) CloseManaged(r *http.Request, account ids.ID, sessions []ids.ID) error {
	return o.app.Service.CloseManaged(r.Context(), account, sessions, ownerHTTP.ClientInfo(r))
}
