package usecases

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/notification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// StartCompanyLink sends a code to the address of an earlier company sign-in
// that the signed-in person wants to attach. The answer is the same when that
// address has no such sign-in (known is false); nothing is sent then.
func (s *Service) StartCompanyLink(ctx context.Context, account, session ids.ID, email string, known bool, about map[string]any) (ChallengeView, error) {
	email = NormalizeEmail(email)
	var chv ChallengeView
	var code string
	err := s.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := s.lockAccount(ctx, tx, account); err != nil {
			return err
		}
		var err error
		chv, code, err = s.issueChallenge(ctx, tx, newChallenge{accountID: account, sessionID: session, purpose: PurposeCompanyLink,
			channel: notification.ChannelEmail, destination: email, ttl: s.Policy.CodeTTL, rateLimited: true, context: about})
		if err != nil {
			return err
		}
		return s.auditTx(withAccountActor(ctx, account), tx, "owner.account.company_link_started", account, audit.ResultSuccess, nil, nil)
	})
	if err != nil {
		return ChallengeView{}, err
	}
	if known {
		sent := chv
		s.background(ctx, func(ctx context.Context) { _ = s.deliverCode(ctx, account, &sent, email, code) })
	}
	chv.DeliveryStatus = ""
	return chv, nil
}

// ConfirmCompanyLink consumes the code and returns what the challenge was about.
func (s *Service) ConfirmCompanyLink(ctx context.Context, account, session, challenge ids.ID, code string) (map[string]any, error) {
	var about map[string]any
	err := s.txKeepingAttempts(ctx, func(ctx context.Context, tx pgx.Tx) error {
		ch, err := s.checkChallenge(ctx, tx, challenge, code, PurposeCompanyLink)
		if err != nil {
			return err
		}
		if ch.AccountID != account || ch.SessionID == nil || *ch.SessionID != session {
			return domain.ErrInvalidCode()
		}
		about = challengeContext(ch)
		return s.consumeChallenge(ctx, tx, ch.ChallengeID)
	})
	return about, err
}
