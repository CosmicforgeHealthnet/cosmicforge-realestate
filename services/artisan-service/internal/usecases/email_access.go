package usecases

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

const (
	emailCodeTTL = 10 * time.Minute
	resendDelay  = time.Minute
	maxOTPTries  = 5
)

var invalidEmailCode = apperrors.New(http.StatusBadRequest, "INVALID_OR_EXPIRED_CODE", "The code is invalid or has expired. Request a new code.")

func (s *svc) configureEmailAccess() {
	cfg := s.rt.Cfg
	encoded := cfg.Loader.Secret("VENDOR_ARTISAN_OTP_KEY", false).Reveal()
	secret, err := base64.RawURLEncoding.DecodeString(encoded)
	endpoint := cfg.Loader.String("NOTIFICATION_SERVICE_URL", "")
	if err != nil || len(secret) < sha256.Size || endpoint == "" || cfg.Identity.Signer == nil {
		return
	}
	s.mail, err = httpx.NewClient(httpx.ClientConfig{BaseURL: endpoint, Audience: string(platform.NotificationService), Tokens: cfg.Identity.Signer, Timeout: 4 * time.Second, MaxAttempts: 1})
	if err == nil {
		s.otpKey = secret
	}
}

func (s *svc) requestEmailCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email   string `json:"email"`
		Purpose string `json:"purpose"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 4096); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || len(email) > 254 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A valid email is required."))
		return
	}
	switch in.Purpose {
	case "", "ACCESS", "REGISTER", "LOGIN":
	default:
		domainkit.Fail(w, r, apperrors.InvalidRequest("The requested verification purpose is unsupported."))
		return
	}
	if s.mail == nil || s.rt.Accounts == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Email sign-in is unavailable."))
		return
	}
	now := s.rt.Now()
	challenge := ids.New()
	err = database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('provider-email:' || $1, 0))`, email); err != nil {
			return err
		}
		var recent int
		var latest *time.Time
		if err := tx.QueryRow(ctx, `SELECT count(*), max(created_at) FROM provider_email_challenges WHERE purpose='ACCESS' AND email=$1 AND created_at>$2`, email, now.Add(-15*time.Minute)).Scan(&recent, &latest); err != nil {
			return err
		}
		if recent >= 3 || latest != nil && now.Sub(*latest) < resendDelay {
			// Confirm the pending challenge so a response lost in transit can
			// be retried without invalidating the code already sent.
			err := tx.QueryRow(ctx, `SELECT id FROM provider_email_challenges WHERE purpose='ACCESS' AND email=$1 AND inactive_at IS NULL AND expires_at>$2 ORDER BY created_at DESC LIMIT 1`, email, now).Scan(&challenge)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		}
		recipient := ids.New()
		var status string
		err := tx.QueryRow(ctx, `SELECT id,status FROM domain_accounts WHERE email=$1`, email).Scan(&recipient, &status)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		deliveryAttempts := 0
		if err == nil && status != "ACTIVE" {
			deliveryAttempts = 5 // same challenge shape, with no pending delivery
		}
		if _, err := tx.Exec(ctx, `UPDATE provider_email_challenges SET inactive_at=$2 WHERE purpose='ACCESS' AND email=$1 AND inactive_at IS NULL`, email, now); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO provider_email_challenges (id,email,recipient_id,code_digest,created_at,expires_at,next_delivery_at,delivery_attempts)
			VALUES($1,$2,$3,$4,$5,$6,$5,$7)`, challenge, email, recipient, s.emailCodeDigest(challenge, s.emailCode(challenge)), now, now.Add(emailCodeTTL), deliveryAttempts)
		return err
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusAccepted, map[string]any{"challenge_id": challenge, "resend_after_seconds": int(resendDelay.Seconds())})
}

func (s *svc) verifyEmailCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Challenge ids.ID `json:"challenge_id"`
		Code      string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 4096); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if s.mail == nil || s.rt.Accounts == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Email sign-in is unavailable."))
		return
	}
	var account ids.ID
	var invalid bool
	err := database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var email, digest string
		var recipient ids.ID
		var attempts int
		var expires time.Time
		var inactive *time.Time
		err := tx.QueryRow(ctx, `SELECT email,recipient_id,code_digest,attempts,expires_at,inactive_at
			FROM provider_email_challenges WHERE id=$1 AND purpose='ACCESS' FOR UPDATE`, in.Challenge).
			Scan(&email, &recipient, &digest, &attempts, &expires, &inactive)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalidEmailCode
		}
		if err != nil {
			return err
		}
		now := s.rt.Now()
		if inactive != nil || attempts >= maxOTPTries || !now.Before(expires) {
			return invalidEmailCode
		}
		code := strings.TrimSpace(in.Code)
		if len(code) != 6 || !security.ConstantTimeEqual(s.emailCodeDigest(in.Challenge, code), digest) {
			invalid = true
			_, err := tx.Exec(ctx, `UPDATE provider_email_challenges SET attempts=attempts+1 WHERE id=$1`, in.Challenge)
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE provider_email_challenges SET inactive_at=$2 WHERE id=$1`, in.Challenge, now); err != nil {
			return err
		}
		account, err = s.verifyAccountEmail(ctx, tx, recipient, email, now)
		return err
	})
	if err == nil && invalid {
		err = invalidEmailCode
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.rt.Accounts.StartVerifiedSession(w, r, account)
}

func (s *svc) verifyAccountEmail(ctx context.Context, tx pgx.Tx, recipient ids.ID, email string, now time.Time) (ids.ID, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO domain_accounts (id,email,password_hash,display_name,email_verified_at)
		VALUES ($1,$2,'','Provider',$3) ON CONFLICT (email) DO NOTHING`, recipient, email, now)
	if err != nil {
		return ids.Nil, err
	}
	if tag.RowsAffected() == 0 {
		var existing ids.ID
		err := tx.QueryRow(ctx, `UPDATE domain_accounts SET email_verified_at=coalesce(email_verified_at,$2)
			WHERE email=$1 AND status='ACTIVE' RETURNING id`, email, now).Scan(&existing)
		if errors.Is(err, pgx.ErrNoRows) {
			return ids.Nil, invalidEmailCode
		}
		return existing, err
	}
	changed := domainkit.Change{Audit: &audit.Event{Action: "account.registered", TargetType: "account", TargetID: recipient}}
	event, err := s.rt.Event(ctx, s.rt.Cfg.Area+".account.registered.v1", "account", recipient,
		map[string]any{"account_id": recipient, "roles": []string{}})
	if err != nil {
		return ids.Nil, err
	}
	changed.Events = []events.Envelope{event}
	return recipient, s.rt.Commit(ctx, tx, changed)
}

func (s *svc) emailCode(challenge ids.ID) string {
	// The worker can retry the same message after a restart. The code only
	// exists in memory and needs the configured key to reconstruct it.
	m := hmac.New(sha256.New, s.otpKey)
	m.Write([]byte("provider-email-code:" + challenge.String()))
	return fmt.Sprintf("%06d", binary.BigEndian.Uint64(m.Sum(nil))%1_000_000)
}

func (s *svc) emailCodeDigest(challenge ids.ID, code string) string {
	return security.HMACSHA256Hex(s.otpKey, []byte("provider-email-check:"+challenge.String()+":"+code))
}

func (s *svc) sweepProvider(ctx context.Context) error {
	steps := []sweepStep{
		{"contractAlerts", s.contractAlerts},
		{"sweepTransport", s.sweepTransport},
		{"expireField", s.expireField},
		{"sweepCommunications", s.sweepCommunications},
		{"activatePolicies", s.activatePolicies},
		{"expireContacts", s.expireContacts},
		{"expireProcurement", s.expireProcurement},
		{"expireStock", s.expireStock},
		{"syncStockAlerts", s.syncStockAlerts},
		{"overdueTransfers", s.overdueTransfers},
		{"overdueInvoices", s.overdueInvoices},
		{"buildStatements", s.buildStatements},
		{"buildReports", s.buildReports},
		{"refreshReports", s.refreshReports},
		{"sweepManufacturing", s.sweepManufacturing},
		{"syncManufacturing", s.syncManufacturing},
		{"syncBookingPayments", s.syncBookingPayments},
		{"syncPOS", s.syncPOS},
		{"expireCommitments", s.expireCommitments},
		{"expireUnheldQuotes", s.expireUnheldQuotes},
		{"reconcileSales", s.reconcileSales},
		{"syncFreight", s.syncFreight},
		{"syncCrewPayments", s.syncCrewPayments},
		{"syncPaymentOutcomes", s.syncPaymentOutcomes},
		{"syncGoodsRefunds", s.syncGoodsRefunds},
		{"overdueReturns", s.overdueReturns},
		{"expirePickupProofs", s.expirePickupProofs},
		{"expireProductWarranties", s.expireProductWarranties},
		{"syncRecalls", s.syncRecalls},
		{"syncRecallEvidence", s.syncRecallEvidence},
		{"sweepPrivacy", s.sweepPrivacy},
		{"sweepCover", s.sweepCover},
		{"sweepClaims", s.sweepClaims},
		{"sweepFeedback", s.sweepFeedback},
		{"sweepRemediations", s.sweepRemediations},
		{"sweepProofAppeals", s.sweepProofAppeals},
		{"sweepMailboxReviews", s.sweepMailboxReviews},
		{"sweepOrderDisputes", s.sweepOrderDisputes},
		{"sweepRentals", s.sweepRentals},
		{"expireBookings", s.expireBookings},
		{"expireEntryDirections", s.expireEntryDirections},
		{"expireServiceSlots", s.expireServiceSlots},
		{"expireRequests", s.expireRequests},
		{"sweepWorkforce", s.sweepWorkforce},
		{"sweepNotices", s.sweepNotices},
		{"sendRequestAlerts", s.sendRequestAlerts},
		{"checkRequestAlerts", s.checkRequestAlerts},
		{"expireWorkmanship", s.expireWorkmanship},
		{"sweepAssetServices", s.sweepAssetServices},
		{"sweepServiceWarranties", s.sweepServiceWarranties},
		{"expireGrants", s.expireGrants},
		{"expireStaff", s.expireStaff},
		{"sendStaffInvitations", s.sendStaffInvitations},
		{"sweep", s.sweep},
	}
	if s.mail != nil {
		steps = append(steps, sweepStep{"sendProviderEmailCodes", s.sendProviderEmailCodes})
	}
	return s.runSweepSteps(ctx, steps)
}

func (s *svc) sendProviderEmailCodes(ctx context.Context) error {
	now := s.rt.Now()
	if _, err := s.rt.Pool.Exec(ctx, `DELETE FROM provider_email_challenges
 WHERE id IN (SELECT id FROM provider_email_challenges WHERE expires_at<$1
 ORDER BY expires_at,id LIMIT 100 FOR UPDATE SKIP LOCKED)`, now.Add(-24*time.Hour)); err != nil {
		return err
	}
	rows, err := s.rt.Pool.Query(ctx, `SELECT id,email,recipient_id FROM provider_email_challenges
		WHERE inactive_at IS NULL AND accepted_at IS NULL AND expires_at>$1 AND attempts<5
		AND delivery_attempts<5 AND next_delivery_at<=$2 ORDER BY next_delivery_at LIMIT 20`, now.Add(time.Minute), now)
	if err != nil {
		return err
	}
	type delivery struct {
		id, recipient ids.ID
		email         string
	}
	batch, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (delivery, error) {
		var next delivery
		err := row.Scan(&next.id, &next.email, &next.recipient)
		return next, err
	})
	if err != nil {
		return err
	}
	for _, d := range batch {
		key := "provider-email-code:" + d.id.String()
		body := map[string]any{
			"recipient":        map[string]any{"recipient_domain": platform.DomainArtisan, "recipient_id": d.recipient},
			"template_key":     "account.verification_code",
			"channels":         []string{"EMAIL"},
			"variables":        map[string]string{"code": s.emailCode(d.id)},
			"destinations":     map[string]string{"email": d.email},
			"caller_reference": key,
		}
		err := s.mail.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/notifications", Body: body, IdempotencyKey: key}, nil)
		if _, updateErr := s.rt.Pool.Exec(ctx, `UPDATE provider_email_challenges SET delivery_attempts=delivery_attempts+1,
			next_delivery_at=$2, accepted_at=CASE WHEN $3 THEN $4 ELSE accepted_at END WHERE id=$1`, d.id, now.Add(30*time.Second), err == nil, now); updateErr != nil {
			return updateErr
		}
	}
	return nil
}
