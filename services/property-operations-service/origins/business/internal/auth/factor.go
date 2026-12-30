package auth

import (
	"context"
	"errors"
	sharedauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth/credentials"
	businessEvents "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/notification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Company accounts have no sign-in of their own any more. Accounts created before
// that may still have a second factor; it is asked for once, when their holder
// attaches the account to their one identity, and is then retired.
func invalidMFA() error {
	return apperrors.New(401, "MFA_VERIFICATION_FAILED", "MFA verification failed.")
}
func (s *Service) mfaReady() error {
	if s.Sealer == nil {
		return apperrors.Unavailable("MFA protected storage is unavailable.")
	}
	return nil
}

type mfaMethod struct {
	id                ids.ID
	account           ids.ID
	status, key, kind string
	cipher            []byte
	last              int64
	expiry            *time.Time
}

func loadMethod(ctx context.Context, tx pgx.Tx, account ids.ID, status string) (mfaMethod, error) {
	var m mfaMethod
	err := tx.QueryRow(ctx, `SELECT id,account_id,status,key_id,encrypted_secret,last_step,expires_at,kind FROM business_mfa_methods WHERE account_id=$1 AND status=$2 FOR UPDATE`, account, status).Scan(&m.id, &m.account, &m.status, &m.key, &m.cipher, &m.last, &m.expiry, &m.kind)
	return m, err
}
func aad(account, method ids.ID) []byte { return []byte(account.String() + ":" + method.String()) }
func (s *Service) verifyCode(ctx context.Context, tx pgx.Tx, account ids.ID, code string, backup bool, binding ids.ID, purpose string) error {
	m, err := loadMethod(ctx, tx, account, "ACTIVE")
	if errors.Is(err, pgx.ErrNoRows) {
		return invalidMFA()
	}
	if err != nil {
		return err
	}
	now := s.Now().UTC()
	if backup {
		tag, err := tx.Exec(ctx, `UPDATE business_mfa_recovery_codes SET consumed_at=$3 WHERE method_id=$1 AND code_hash=$2 AND consumed_at IS NULL`, m.id, s.hash("recovery:"+m.id.String(), credentials.NormalizeRecoveryCode(code)), now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return invalidMFA()
		}
		return nil
	}
	if m.kind != "TOTP" {
		return s.consumeMFAOTP(ctx, tx, m, binding, purpose, code)
	}
	secret, err := s.Sealer.Open(m.key, m.cipher, aad(account, m.id))
	if err != nil {
		return err
	}
	step, err := (credentials.TOTP{}).Verify(secret, code, now)
	if err != nil || step <= m.last {
		return invalidMFA()
	}
	_, err = tx.Exec(ctx, `UPDATE business_mfa_methods SET last_step=$2 WHERE id=$1`, m.id, step)
	return err
}

// FactorChallenge asks for the account's earlier second factor.
type FactorChallenge struct {
	Token     string
	Kind      string
	Queued    bool
	ExpiresAt time.Time
}

// BeginFactor starts the proof of an account's earlier second factor. It
// returns nil when the account never had one.
func (s *Service) BeginFactor(ctx context.Context, account ids.ID) (*FactorChallenge, error) {
	if err := s.mfaReady(); err != nil {
		return nil, err
	}
	if err := s.limit(ctx, "mfa-proof:"+account.String(), 5); err != nil {
		return nil, err
	}
	var out *FactorChallenge
	err := database.WithTx(ctx, s.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		out = nil
		method, err := loadMethod(ctx, tx, account, "ACTIVE")
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		c := FactorChallenge{Token: security.RandomToken(32), Kind: method.kind, ExpiresAt: s.Now().UTC().Add(5 * time.Minute)}
		id := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO business_mfa_challenges(id,account_id,token_hash,purpose,expires_at) VALUES($1,$2,$3,'LOGIN',$4)`, id, account, s.hash("mfa-login", c.Token), c.ExpiresAt); err != nil {
			return err
		}
		if method.kind != "TOTP" {
			if _, err = s.queueMFAOTP(ctx, tx, method, id, "LOGIN"); err != nil {
				return err
			}
			c.Queued = true
		}
		out = &c
		return s.record(ctx, tx, &account, "MFA_LOGIN_CHALLENGE", id)
	})
	return out, err
}

// CompleteFactor returns the account whose second factor was proven.
func (s *Service) CompleteFactor(ctx context.Context, raw, code string, backup bool) (ids.ID, error) {
	if err := s.mfaReady(); err != nil {
		return ids.Nil, err
	}
	if raw == "" || len(raw) > 128 || len(code) > 100 {
		return ids.Nil, invalidMFA()
	}
	if err := s.limit(ctx, "mfa-login:"+s.hash("challenge", raw), 10); err != nil {
		return ids.Nil, err
	}
	var account ids.ID
	var clientErr error
	err := database.WithTx(ctx, s.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		clientErr = nil
		var id ids.ID
		var expires time.Time
		var consumed *time.Time
		var attempts int
		err := tx.QueryRow(ctx, `SELECT id,account_id,expires_at,consumed_at,attempts FROM business_mfa_challenges WHERE token_hash=$1 AND purpose='LOGIN' FOR UPDATE`, s.hash("mfa-login", raw)).Scan(&id, &account, &expires, &consumed, &attempts)
		if errors.Is(err, pgx.ErrNoRows) {
			clientErr = invalidMFA()
			return nil
		}
		if err != nil {
			return err
		}
		now := s.Now().UTC()
		if consumed != nil || attempts >= 5 || !now.Before(expires) {
			clientErr = invalidMFA()
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE business_mfa_challenges SET attempts=attempts+1 WHERE id=$1`, id); err != nil {
			return err
		}
		// A savepoint preserves failed-attempt accounting while rolling back any
		// partial one-time-code state if verification itself fails.
		nested, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		if err := s.verifyCode(ctx, nested, account, code, backup, id, "LOGIN"); err != nil {
			_ = nested.Rollback(ctx)
			if errors.As(err, new(*apperrors.Error)) {
				clientErr = invalidMFA()
				return s.record(ctx, tx, &account, "MFA_LOGIN_FAILED", id)
			}
			return err
		}
		if err := nested.Commit(ctx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE business_mfa_challenges SET consumed_at=$2 WHERE id=$1`, id, now); err != nil {
			return err
		}
		return s.record(ctx, tx, &account, "MFA_LOGIN_SUCCEEDED", id)
	})
	if err == nil {
		err = clientErr
	}
	if err != nil {
		return ids.Nil, err
	}
	return account, nil
}

type DeliveryChallenge struct {
	Kind           string    `json:"kind"`
	DeliveryQueued bool      `json:"delivery_queued"`
	ExpiresAt      time.Time `json:"expires_at"`
}

func (s *Service) queueMFAOTP(ctx context.Context, tx pgx.Tx, method mfaMethod, binding ids.ID, purpose string) (DeliveryChallenge, error) {
	if method.kind != "EMAIL" && method.kind != "SMS" {
		return DeliveryChallenge{}, apperrors.InvalidRequest("This method uses an authenticator code, not a delivered challenge.")
	}
	contact, err := s.Sealer.Open(method.key, method.cipher, aad(method.account, method.id))
	if err != nil {
		return DeliveryChallenge{}, err
	}
	now := s.Now().UTC()
	expires := now.Add(5 * time.Minute)
	id := ids.New()
	code := credentials.NumericCode(8)
	if _, err = tx.Exec(ctx, `UPDATE business_mfa_one_time_codes SET consumed_at=$4 WHERE method_id=$1 AND binding_id=$2 AND purpose=$3 AND consumed_at IS NULL`, method.id, binding, purpose, now); err != nil {
		return DeliveryChallenge{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO business_mfa_one_time_codes(id,account_id,method_id,binding_id,purpose,code_hash,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, id, method.account, method.id, binding, purpose, s.hash("mfa-otp:"+method.id.String()+":"+binding.String()+":"+purpose, code), expires); err != nil {
		return DeliveryChallenge{}, err
	}
	request := notification.SendRequest{Recipient: notification.Recipient{Domain: string(platform.DomainBusinessOperations), ID: method.account}, TemplateKey: notification.TemplateVerificationCode, Variables: map[string]string{"code": code}, CallerReference: "business-mfa:" + id.String()}
	if method.kind == "EMAIL" {
		request.Channels = []string{notification.ChannelEmail}
		request.Destinations.Email = string(contact)
	} else {
		request.Channels = []string{notification.ChannelSMS}
		request.Destinations.Phone = string(contact)
	}
	job, err := businessEvents.NotificationRequest(ctx, s.Sealer, ids.New(), request)
	if err != nil {
		return DeliveryChallenge{}, err
	}
	if err = s.Outbox.Add(ctx, tx, job); err != nil {
		return DeliveryChallenge{}, err
	}
	return DeliveryChallenge{Kind: method.kind, DeliveryQueued: true, ExpiresAt: expires}, nil
}
func (s *Service) consumeMFAOTP(ctx context.Context, tx pgx.Tx, method mfaMethod, binding ids.ID, purpose, code string) error {
	var id ids.ID
	var hash string
	var attempts int
	var expiry time.Time
	err := tx.QueryRow(ctx, `SELECT id,code_hash,attempts,expires_at FROM business_mfa_one_time_codes WHERE account_id=$1 AND method_id=$2 AND binding_id=$3 AND purpose=$4 AND consumed_at IS NULL FOR UPDATE`, method.account, method.id, binding, purpose).Scan(&id, &hash, &attempts, &expiry)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalidMFA()
	}
	if err != nil {
		return err
	}
	if attempts >= 5 || !s.Now().Before(expiry) {
		return invalidMFA()
	}
	if _, err = tx.Exec(ctx, `UPDATE business_mfa_one_time_codes SET attempts=attempts+1 WHERE id=$1`, id); err != nil {
		return err
	}
	if len(code) != 8 || !security.ConstantTimeEqual(hash, s.hash("mfa-otp:"+method.id.String()+":"+binding.String()+":"+purpose, code)) {
		return invalidMFA()
	}
	_, err = tx.Exec(ctx, `UPDATE business_mfa_one_time_codes SET consumed_at=$2 WHERE id=$1`, id, s.Now().UTC())
	return err
}

// WithMember names the member for one question about their rights. The
// parent proved the session; the answer reads it again from the database.
func WithMember(ctx context.Context, account, session, organisation ids.ID) context.Context {
	ctx = context.WithValue(ctx, principalKey{}, sharedauth.Principal{Domain: platform.DomainBusinessOperations, ActorID: account, OrganizationID: organisation, SessionID: session})
	ctx = requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(platform.DomainBusinessOperations), ID: account})
	return requestcontext.WithOrganization(ctx, organisation)
}
