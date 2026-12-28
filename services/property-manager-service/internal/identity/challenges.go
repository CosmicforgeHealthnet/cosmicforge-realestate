package identity

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Challenge purposes.
const (
	PurposeRegister    = "REGISTER"
	PurposeLogin       = "LOGIN"
	PurposeStepUp      = "STEP_UP"
	PurposeEmailChange = "EMAIL_CHANGE"
	PurposePhoneChange = "PHONE_CHANGE"
)

// ChallengeView is returned when a code is requested. It never says whether
// a code was actually sent.
type ChallengeView struct {
	ChallengeID        ids.ID    `json:"challenge_id"`
	Channel            string    `json:"channel"`
	ExpiresAt          time.Time `json:"expires_at"`
	DestinationHint    string    `json:"destination_hint"`
	ResendAfterSeconds int       `json:"resend_after_seconds"`
}

var errInvalidCode = apperrors.New(http.StatusBadRequest, "INVALID_OR_EXPIRED_CODE", "The code is invalid or has expired. Request a new code.")

func numericCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		panic(err) // crypto/rand failure is unrecoverable
	}
	return fmt.Sprintf("%06d", n.Int64())
}

func (m *Module) hashCode(purpose string, id ids.ID, code string) string {
	return security.HMACSHA256Hex(m.codeKey, []byte(purpose+"|"+id.String()+"|"+code))
}

// pseudonym hashes an identifier (IP, device key) with the service key.
func (m *Module) pseudonym(kind, v string) string {
	if v == "" {
		return ""
	}
	return security.HMACSHA256Hex(m.codeKey, []byte(kind+"|"+v))[:32]
}

// mask shows enough of an address or phone number to recognise it.
func mask(contact string) string {
	if strings.HasPrefix(contact, "+") && len(contact) > 6 {
		return contact[:4] + strings.Repeat("*", len(contact)-6) + contact[len(contact)-2:]
	}
	local, domain, ok := strings.Cut(contact, "@")
	if !ok || local == "" {
		return "***"
	}
	return local[:1] + strings.Repeat("*", max(len(local)-1, 2)) + "@" + domain
}

// client is informational request metadata (never used for authorization).
type client struct {
	IPHash, DeviceKey, DeviceName, Platform, UserAgent string
}

func (m *Module) clientInfo(r *http.Request) client {
	c := client{UserAgent: trunc(r.UserAgent(), 300), DeviceName: trunc(strings.TrimSpace(r.Header.Get("X-Device-Name")), 120),
		Platform: trunc(strings.ToUpper(strings.TrimSpace(r.Header.Get("X-Device-Platform"))), 16)}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if ip, err := netip.ParseAddr(strings.TrimSpace(strings.Split(xff, ",")[0])); err == nil {
			c.IPHash = m.pseudonym("ip", ip.String())
		}
	}
	key := strings.TrimSpace(r.Header.Get("X-Device-ID"))
	if len(key) < 8 || len(key) > 128 {
		key = "ua:" + c.UserAgent
	}
	c.DeviceKey = m.pseudonym("device", key)
	return c
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// limitIP counts an unauthenticated auth request against the caller's IP.
// It never depends on whether an email address has an account.
func (m *Module) limitIP(ctx context.Context, kind string, c client) error {
	if c.IPHash == "" {
		return nil
	}
	var n int
	err := database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM auth_rate_events WHERE kind=$1 AND key_hash=$2 AND created_at>$3`, kind, c.IPHash, m.rt.Now().Add(-m.policy.IPWindow)).Scan(&n); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO auth_rate_events(id,key_hash,kind) VALUES($1,$2,$3)`, ids.New(), c.IPHash, kind)
		return err
	})
	if err != nil {
		return err
	}
	if n >= m.policy.IPLimit {
		return apperrors.New(http.StatusTooManyRequests, "RATE_LIMITED", "Too many requests. Try again later.")
	}
	return nil
}

type newChallenge struct {
	accountID            ids.ID
	purpose              string
	channel, destination string
	sessionID            ids.ID
	client               client
}

// issue creates a challenge inside tx unless the account is inside its resend
// cooldown or send limit; then it returns a decoy view and no code. The
// caller must deliver the returned code after commit.
func (m *Module) issue(ctx context.Context, tx pgx.Tx, c newChallenge) (ChallengeView, string, error) {
	now := m.rt.Now()
	view := ChallengeView{ChallengeID: ids.New(), Channel: c.channel, ExpiresAt: now.Add(m.policy.CodeTTL), DestinationHint: mask(c.destination), ResendAfterSeconds: int(m.policy.ResendCooldown.Seconds())}
	var recent int
	var last *time.Time
	if err := tx.QueryRow(ctx, `SELECT count(*), max(created_at) FROM otp_challenges WHERE account_id=$1 AND purpose=$2 AND created_at>$3`,
		c.accountID, c.purpose, now.Add(-m.policy.SendWindow)).Scan(&recent, &last); err != nil {
		return view, "", err
	}
	if recent >= m.policy.SendLimit || last != nil && now.Sub(*last) < m.policy.ResendCooldown {
		return view, "", nil // silently not sent: identical response
	}
	if _, err := tx.Exec(ctx, `UPDATE otp_challenges SET superseded_at=$3 WHERE account_id=$1 AND purpose=$2 AND consumed_at IS NULL AND superseded_at IS NULL`, c.accountID, c.purpose, now); err != nil {
		return view, "", err
	}
	code := numericCode()
	var session *ids.ID
	if !c.sessionID.IsZero() {
		session = &c.sessionID
	}
	_, err := tx.Exec(ctx, `INSERT INTO otp_challenges(id,account_id,purpose,channel,destination,code_hash,session_id,max_attempts,expires_at,ip_hash,user_agent,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		view.ChallengeID, c.accountID, c.purpose, c.channel, c.destination, m.hashCode(c.purpose, view.ChallengeID, code), session, m.policy.MaxAttempts, view.ExpiresAt, nullable(c.client.IPHash), c.client.UserAgent, now)
	return view, code, err
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// deliver sends a code in the background so that responses take the same
// time whether or not a code was issued. The outcome is recorded on the
// challenge; failures are retried by the sweep with a fresh code.
func (m *Module) deliver(accountID, challengeID ids.ID, channel, destination, code string) {
	if code == "" {
		return
	}
	m.bg.Add(1)
	go func() {
		defer m.bg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		m.send(ctx, accountID, challengeID, channel, destination, code)
	}()
}

func (m *Module) send(ctx context.Context, accountID, challengeID ids.ID, channel, destination, code string) {
	nid, err := m.mailer.Send(ctx, Mail{AccountID: accountID, Channel: channel, Destination: destination, Template: TemplateVerificationCode, Variables: map[string]string{"code": code},
		Key: "pm-otp:" + challengeID.String() + ":" + m.pseudonym("code", code)[:8], Reference: "pm-otp:" + challengeID.String()})
	state := "ACCEPTED"
	switch {
	case errors.Is(err, ErrDefinite):
		state = "FAILED"
	case err != nil:
		state = "PENDING_CHANNEL"
	}
	var notification *ids.ID
	if !nid.IsZero() {
		notification = &nid
	}
	if _, uerr := m.rt.Pool.Exec(ctx, `UPDATE otp_challenges SET delivery_state=$2,delivery_attempts=delivery_attempts+1,notification_id=coalesce($3,notification_id) WHERE id=$1`, challengeID, state, notification); uerr != nil {
		m.rt.Log.Error("record code delivery", "challenge_id", challengeID, "error", uerr)
	}
	if err != nil {
		m.rt.Log.Warn("code delivery not accepted", "challenge_id", challengeID, "state", state, "error", err)
	}
}

// alert sends a security alert email in the background (best effort).
func (m *Module) alert(accountID ids.ID, email, event, key string) {
	if m.mailer == nil || email == "" {
		return
	}
	m.bg.Add(1)
	go func() {
		defer m.bg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if _, err := m.mailer.Send(ctx, Mail{AccountID: accountID, Channel: "EMAIL", Destination: email, Template: TemplateSecurityAlert, Variables: map[string]string{"event": event}, Key: key, Reference: key}); err != nil {
			m.rt.Log.Warn("security alert not accepted", "key", key, "error", err)
		}
	}()
}

type challenge struct {
	ID, AccountID ids.ID
	Purpose       string
	Channel       string
	Destination   string
	CodeHash      string
	SessionID     *ids.ID
	Attempts, Max int
	ExpiresAt     time.Time
	Consumed      bool
}

// consume verifies code against challenge id for one of purposes, locking
// the row. A wrong code is counted (and committed) and locks the challenge
// at its attempt limit. Every failure is the same INVALID_OR_EXPIRED_CODE.
func (m *Module) consume(ctx context.Context, id ids.ID, code string, purposes ...string) (challenge, error) {
	var ch challenge
	code = strings.TrimSpace(code)
	var wrong bool
	err := database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var consumed, superseded, locked *time.Time
		err := tx.QueryRow(ctx, `SELECT id,account_id,purpose,channel,destination,code_hash,session_id,attempts,max_attempts,expires_at,consumed_at,superseded_at,locked_at FROM otp_challenges WHERE id=$1 FOR UPDATE`, id).
			Scan(&ch.ID, &ch.AccountID, &ch.Purpose, &ch.Channel, &ch.Destination, &ch.CodeHash, &ch.SessionID, &ch.Attempts, &ch.Max, &ch.ExpiresAt, &consumed, &superseded, &locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return errInvalidCode
		}
		if err != nil {
			return err
		}
		valid := false
		for _, p := range purposes {
			valid = valid || ch.Purpose == p
		}
		if !valid || consumed != nil || superseded != nil || locked != nil || !m.rt.Now().Before(ch.ExpiresAt) {
			return errInvalidCode
		}
		if len(code) != 6 || !security.ConstantTimeEqual(m.hashCode(ch.Purpose, ch.ID, code), ch.CodeHash) {
			wrong = true
			_, err = tx.Exec(ctx, `UPDATE otp_challenges SET attempts=attempts+1, locked_at=CASE WHEN attempts+1>=max_attempts THEN now() END WHERE id=$1`, ch.ID)
			if err == nil && ch.Attempts+1 >= ch.Max {
				err = m.securityEvent(ctx, tx, ch.AccountID, "CODE_LOCKED", nil, nil, "", map[string]any{"purpose": ch.Purpose, "challenge_id": ch.ID})
			}
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE otp_challenges SET consumed_at=now() WHERE id=$1`, ch.ID)
		return err
	})
	if err == nil && wrong {
		err = errInvalidCode
	}
	return ch, err
}

// Sweep redelivers codes whose delivery did not complete (fresh code each
// time, so a never-delivered code is never resurrected) and prunes rate
// counters.
func (m *Module) Sweep(ctx context.Context) error {
	if m.mailer == nil {
		return nil
	}
	rows, err := m.rt.Pool.Query(ctx, `SELECT id,account_id,purpose,channel,destination FROM otp_challenges
		WHERE consumed_at IS NULL AND superseded_at IS NULL AND locked_at IS NULL AND expires_at>now()+interval '1 minute' AND delivery_attempts<$1
		  AND (delivery_state='PENDING_CHANNEL' OR delivery_state='PENDING' AND created_at<now()-interval '30 seconds')
		ORDER BY created_at LIMIT 50`, m.policy.DeliveryRetries)
	if err != nil {
		return err
	}
	type due struct {
		id, account                   ids.ID
		purpose, channel, destination string
	}
	var list []due
	for rows.Next() {
		var d due
		if err = rows.Scan(&d.id, &d.account, &d.purpose, &d.channel, &d.destination); err != nil {
			rows.Close()
			return err
		}
		list = append(list, d)
	}
	rows.Close()
	for _, d := range list {
		code := numericCode()
		tag, err := m.rt.Pool.Exec(ctx, `UPDATE otp_challenges SET code_hash=$2 WHERE id=$1 AND consumed_at IS NULL AND superseded_at IS NULL`, d.id, m.hashCode(d.purpose, d.id, code))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 1 {
			m.send(ctx, d.account, d.id, d.channel, d.destination, code)
		}
	}
	_, err = m.rt.Pool.Exec(ctx, `DELETE FROM auth_rate_events WHERE created_at<now()-interval '1 day'`)
	return err
}
