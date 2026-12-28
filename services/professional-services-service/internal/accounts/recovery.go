package accounts

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Recovered confirms the contact of an account that an identity check gave
// back. The second factor, its recovery codes and unfinished sign-ins go: the
// person sets up a new one.
func Recovered(ctx context.Context, tx pgx.Tx, account ids.ID, channel, _ string, now time.Time) error {
	if err := domainkit.CloseSignInCodes(ctx, tx, account, channel, now); err != nil {
		return err
	}
	for _, sql := range []string{
		`UPDATE auth_factors SET state='REMOVED',removed_at=$2 WHERE account_id=$1 AND state<>'REMOVED'`,
		`UPDATE auth_recovery_codes SET used_at=$2 WHERE account_id=$1 AND used_at IS NULL`,
		`UPDATE auth_mfa_logins SET consumed_at=$2 WHERE account_id=$1 AND consumed_at IS NULL`,
	} {
		if _, err := tx.Exec(ctx, sql, account, now); err != nil {
			return err
		}
	}
	return (&Module{}).event(ctx, tx, account, "ACCOUNT_RECOVERED", nil, client{}, map[string]any{"channel": channel})
}

func (m *Module) recoveryRoutes() []core.Route {
	const post = http.MethodPost
	none := core.Status(http.StatusNoContent)
	at := func() *domainkit.Recovery { return m.e.RT.Recovery }
	return []core.Route{
		core.Plain(post, domainkit.RecoveryPath, "", "Recover an account after losing its email address, phone number or second factor; a code goes to the contact that replaces it", func(c *core.C, in domainkit.RecoveryStart) (Challenge, error) {
			if _, err := m.limit(c, "recovery"); err != nil {
				return Challenge{}, err
			}
			v, err := at().Start(c, in)
			return Challenge(v), err
		}, core.Anonymous(), core.Status(http.StatusAccepted)),
		core.Plain(post, domainkit.RecoveryVerifyPath, "", "Confirm the new contact and receive the token for the remaining steps", func(c *core.C, in domainkit.RecoveryProof) (domainkit.RecoveryOpened, error) {
			return at().Prove(c, in)
		}, core.Anonymous()),
		core.Plain(post, domainkit.RecoveryEvidencePath, "", "Prepare the upload of the identity document or of the photo with it", func(c *core.C, in domainkit.RecoveryFile) (domainkit.RecoveryUpload, error) {
			return at().Upload(c, in)
		}, core.Anonymous(), core.Status(http.StatusCreated)),
		core.Plain(post, domainkit.RecoveryUploadedPath, "", "Say that a file was uploaded, which starts its scan", func(c *core.C, in domainkit.RecoveryUploaded) (core.None, error) {
			return core.None{}, at().Uploaded(c, in)
		}, core.Anonymous(), none),
		core.Plain(post, domainkit.RecoverySubmitPath, "", "Hand the evidence in for the identity check; the account's own contacts are told and can stop it", func(c *core.C, in domainkit.RecoverySubmission) (domainkit.RecoveryStatus, error) {
			return at().Submit(c, in)
		}, core.Anonymous(), core.Status(http.StatusAccepted)),
		core.Plain(post, domainkit.RecoveryStatusPath, "", "Read where the recovery is", func(c *core.C, in domainkit.RecoveryHandle) (domainkit.RecoveryStatus, error) {
			return at().Status(c, in)
		}, core.Anonymous()),
		core.Plain(post, domainkit.RecoveryCancelPath, "", "Stop a recovery with its token or with the code from the notice", func(c *core.C, in domainkit.RecoveryHandle) (core.None, error) {
			return core.None{}, at().Cancel(c, in)
		}, core.Anonymous(), none),
	}
}
