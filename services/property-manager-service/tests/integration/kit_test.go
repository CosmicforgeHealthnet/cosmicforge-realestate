package integration

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity/identitytest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// kit is the shared domain test kit with PM's passwordless sign-in: Account
// signs up through register → emailed code → verify, and Actor calls with
// the manager's own access token (re-verified against the live session).
type kit struct {
	*domaintest.Kit
	Mail   *identitytest.Capture
	Tokens map[ids.ID]map[string]any
}

func newKit(t *testing.T) *kit {
	return newKitWith(t, identity.Deps{})
}

func newKitWith(t *testing.T, deps identity.Deps) *kit {
	mail := &identitytest.Capture{}
	if deps.Mailer == nil {
		deps.Mailer = mail
	}
	return build(t, app.Deps{Identity: deps}, mail, nil)
}

// newKitWithoutMail composes the service with no mail delivery configured.
func newKitWithoutMail(t *testing.T) *kit {
	return build(t, app.Deps{}, &identitytest.Capture{}, nil)
}

// newKitWithVerification composes the service with a verification-service
// client built from the test runtime.
func newKitWithVerification(t *testing.T, client func(rt *domainkit.Runtime) verification.Client) *kit {
	mail := &identitytest.Capture{}
	return build(t, app.Deps{Identity: identity.Deps{Mailer: mail}}, mail, client)
}

func build(t *testing.T, deps app.Deps, mail *identitytest.Capture, verify func(rt *domainkit.Runtime) verification.Client) *kit {
	k := &kit{Mail: mail, Tokens: map[ids.ID]map[string]any{}}
	if deps.Firms.InvitationURL == "" {
		deps.Firms.InvitationURL = "https://manager.cosmicforge.test/invitations/accept"
	}
	k.Kit = domaintest.New(t, platform.PropertyManagerService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		if verify != nil {
			deps.Verification = verify(rt)
		}
		return app.NewWith(rt, deps)
	})
	return k
}

// Public calls a public route (no actor).
func (k *kit) Public(method, path string, body any, headers map[string]string) domaintest.Response {
	k.T.Helper()
	return k.Kit.ActorWithHeaders(ids.Nil, method, path, "", body, headers)
}

// SignUp registers email with accountType and returns the verified tokens.
func (k *kit) SignUp(email, accountType string) map[string]any {
	k.T.Helper()
	mailbox := strings.ToLower(strings.TrimSpace(email))
	n := len(k.Mail.Messages(mailbox, identity.TemplateVerificationCode))
	r := k.Public("POST", "/auth/register", map[string]any{"email": email, "phone": domaintest.Phone(email), "display_name": "Test Manager", "account_type": accountType}, nil)
	if r.Status != 202 {
		k.T.Fatalf("register %s: %d %s", email, r.Status, r.Raw)
	}
	code := k.Mail.Code(k.T, mailbox, n+1)
	v := k.Public("POST", "/auth/otp/verify", map[string]any{"challenge_id": r.Data()["challenge_id"], "code": code}, nil)
	if v.Status != 200 {
		k.T.Fatalf("verify %s: %d %s", email, v.Status, v.Raw)
	}
	return v.Data()
}

// Account signs up an independent manager and returns its id.
func (k *kit) Account(email string) ids.ID {
	k.T.Helper()
	tok := k.SignUp(email, identity.TypeIndependent)
	id, err := ids.Parse(tok["account_id"].(string))
	if err != nil {
		k.T.Fatal(err)
	}
	k.Tokens[id] = tok
	return id
}

// Actor calls an actor route with the account's access token.
func (k *kit) Actor(account ids.ID, method, path, key string, body any) domaintest.Response {
	k.T.Helper()
	return k.ActorWithHeaders(account, method, path, key, body, nil)
}

// ActorWithHeaders is Actor with extra headers.
func (k *kit) ActorWithHeaders(account ids.ID, method, path, key string, body any, headers map[string]string) domaintest.Response {
	k.T.Helper()
	h := map[string]string{}
	if tok, ok := k.Tokens[account]; ok {
		h["Authorization"] = "Bearer " + tok["access_token"].(string)
	}
	for n, v := range headers {
		h[n] = v
	}
	return k.Kit.ActorWithHeaders(account, method, path, key, body, h)
}
