package identity

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Recovered confirms the contact of an account that an identity check gave
// back, voids its open codes and records it for the person.
func Recovered(ctx context.Context, tx pgx.Tx, account ids.ID, channel, address string, now time.Time) error {
	if channel == "EMAIL" {
		if _, err := tx.Exec(ctx, `UPDATE account_profiles SET email_verified_at=$2,version=version+1,updated_at=$2 WHERE account_id=$1`, account, now); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE otp_challenges SET superseded_at=$2 WHERE account_id=$1 AND consumed_at IS NULL AND superseded_at IS NULL`, account, now); err != nil {
		return err
	}
	return (&Module{}).securityEvent(ctx, tx, account, "ACCOUNT_RECOVERED", nil, nil, "", map[string]any{"new": mask(address)})
}

// recoveryRoutes are the steps of the shared account recovery.
func (m *Module) recoveryRoutes() []api.Route {
	var serve map[string]http.HandlerFunc
	if m.rt != nil && m.rt.Recovery != nil {
		serve = m.rt.Recovery.Handlers()
	}
	route := func(path string, status int, req any, summary string) api.Route {
		h := serve[path]
		if h == nil {
			h = http.NotFound
		}
		return api.Route{Method: http.MethodPost, Path: path, Audience: api.Public, Tag: authTag, Status: status, Req: req, NoIdempotencyKey: true, Handler: h, Summary: summary}
	}
	return []api.Route{
		route(domainkit.RecoveryPath, 202, domainkit.RecoveryStart{}, "Recover an account after losing its email address, phone number or second factor: name the account's contact and the one that replaces it; a code goes to the new one. The answer never says whether an account exists."),
		route(domainkit.RecoveryVerifyPath, 200, domainkit.RecoveryProof{}, "Confirm the new contact and receive the token for the remaining steps."),
		route(domainkit.RecoveryEvidencePath, 201, domainkit.RecoveryFile{}, "Prepare the upload of the identity document or of the photo with it."),
		route(domainkit.RecoveryUploadedPath, 204, domainkit.RecoveryUploaded{}, "Say that a file was uploaded, which starts its scan."),
		route(domainkit.RecoverySubmitPath, 202, domainkit.RecoverySubmission{}, "Hand the evidence in for the identity check. The account's own contacts are told and can stop it."),
		route(domainkit.RecoveryStatusPath, 200, domainkit.RecoveryHandle{}, "Read where the recovery is."),
		route(domainkit.RecoveryCancelPath, 204, domainkit.RecoveryHandle{}, "Stop a recovery with its token or with the code from the notice."),
	}
}
