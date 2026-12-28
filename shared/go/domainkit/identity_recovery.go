package domainkit

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	sharedcfg "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// Recovery gives an account back to a person who can no longer receive codes
// at its email address or phone number, or lost the second factor.
//
// The person proves a contact point they do have and hands in an identity
// document and a photo with it. verification-service decides the case; the
// account's existing contacts are told and can stop it; after a waiting time
// the new contact point replaces the lost one. Nobody in this service, and
// no code sent to a new address, can open an account alone.
//
// No answer says whether an account exists: a request that matches none is
// taken through the same steps and declined later.
type Recovery struct {
	Pool   *pgxpool.Pool
	Domain platform.Domain
	// Key makes digests of short codes; only the API needs it.
	Key      []byte
	Accounts RecoverableAccounts
	// Media and Verification are nil when not configured; recovery is then
	// unavailable.
	Media, Verification *httpx.Client
	Codes               CodeSender
	Audit               *audit.Recorder
	// Wait is how long the existing contacts can stop an approved recovery.
	Wait time.Duration
	Now  func() time.Time
	Log  *slog.Logger

	sending sync.WaitGroup
}

// RecoverableAccounts is what recovery needs from the owner of the accounts.
// Channel is EMAIL or SMS; addresses are normalised.
type RecoverableAccounts interface {
	// FindForRecovery names the active account with this confirmed contact
	// point, or none.
	FindForRecovery(ctx context.Context, tx pgx.Tx, channel, address string) (ids.ID, error)
	// ContactInUse reports whether another account signs in with it.
	ContactInUse(ctx context.Context, tx pgx.Tx, except ids.ID, channel, address string) (bool, error)
	// RecoveryNotices lists the confirmed contact points of an account.
	RecoveryNotices(ctx context.Context, tx pgx.Tx, account ids.ID) (email, phone string, err error)
	// Recover sets the contact point as confirmed, removes the second factor
	// and ends every session and open code of the account. It refuses an
	// account that is not active.
	Recover(ctx context.Context, tx pgx.Tx, account ids.ID, channel, address string) error
}

const (
	recoveryStartTTL   = 24 * time.Hour      // from the first request to handing in the evidence
	recoveryReviewTTL  = 30 * 24 * time.Hour // for the decision
	recoveryStarts     = 10                  // for one lost contact in a day
	recoveryUploads    = 10
	recoveryCaseType   = "ACCOUNT_RECOVERY"
	recoveryRetryAfter = time.Minute
	// DefaultRecoveryWait is the time the existing contacts have.
	DefaultRecoveryWait = 72 * time.Hour
)

// recoveryEvidence must all be handed in.
var recoveryEvidence = []string{"IDENTITY_DOCUMENT", "PHOTO_WITH_DOCUMENT"}

var errRecovery = apperrors.New(http.StatusUnauthorized, "INVALID_RECOVERY", "This recovery does not exist or has ended. Start again.")

// NewRecovery wires recovery for the accounts of l's service. pool holds the
// accounts and the account_recoveries table.
func NewRecovery(l *sharedcfg.Loader, id *serviceauth.Identity, domain platform.Domain, pool *pgxpool.Pool, key []byte, accounts RecoverableAccounts, now func() time.Time, log *slog.Logger) (*Recovery, error) {
	r := &Recovery{Pool: pool, Domain: domain, Key: key, Accounts: accounts, Wait: DefaultRecoveryWait, Now: now, Log: log}
	service, ok := platform.ServiceForDomain(domain)
	if !ok {
		return nil, fmt.Errorf("recovery: %s has no service", domain)
	}
	r.Audit = audit.NewRecorder(string(service))
	if l == nil || id == nil || id.Signer == nil {
		return r, nil
	}
	r.Wait = l.Duration("ACCOUNT_RECOVERY_WAIT", DefaultRecoveryWait)
	if r.Wait < time.Hour && l.Environment() != sharedcfg.EnvDevelopment && l.Environment() != sharedcfg.EnvTest {
		return nil, errors.New("ACCOUNT_RECOVERY_WAIT must be at least one hour")
	}
	for name, to := range map[string]struct {
		client   **httpx.Client
		audience platform.Service
	}{"MEDIA_SERVICE_URL": {&r.Media, platform.MediaDocumentService}, "VERIFICATION_SERVICE_URL": {&r.Verification, platform.VerificationService}} {
		address := l.String(name, "")
		if address == "" {
			continue
		}
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: address, Audience: string(to.audience), Tokens: id.Signer, Timeout: 8 * time.Second, MaxAttempts: 2, MaxResponseBytes: 256 << 10})
		if err != nil {
			return nil, err
		}
		*to.client = c
	}
	r.Codes = codeSender(&Config{Loader: l, Identity: id, Domain: domain})
	return r, nil
}

// EnableRecovery offers recovery for the accounts in domain_accounts. extra
// confirms the contact point and removes what only this service keeps, such
// as a second factor; nil stands for CloseSignInCodes. A service with a wrong
// setting does not start.
func (rt *Runtime) EnableRecovery(extra func(ctx context.Context, tx pgx.Tx, account ids.ID, channel, address string, now time.Time) error) {
	if rt == nil || rt.Pool == nil || rt.Cfg == nil {
		return
	}
	var key []byte
	if rt.Cfg.TokenKey.PrivateKey != nil {
		key = codeKey(rt.Cfg)
	}
	r, err := NewRecovery(rt.Cfg.Loader, rt.Cfg.Identity, rt.Cfg.Domain, rt.Pool, key, domainAccounts{rt: rt, extra: extra}, rt.Now, rt.Log)
	rt.Recovery, rt.recoveryErr = r, err
}

// EnableRecoveryFor offers recovery for accounts that a part of this service
// keeps itself, under that part's own identity and in its own schema.
func (rt *Runtime) EnableRecoveryFor(l *sharedcfg.Loader, part platform.Service, pool *pgxpool.Pool, accounts RecoverableAccounts) error {
	domain, ok := platform.DomainForService(part)
	if !ok {
		return fmt.Errorf("recovery: %s keeps no accounts", part)
	}
	id, err := serviceauth.LoadIdentity(l, part)
	if err != nil {
		return err
	}
	var key []byte
	if rt.Cfg.TokenKey.PrivateKey != nil {
		key = codeKey(rt.Cfg)
	}
	rt.Recovery, err = NewRecovery(l, id, domain, pool, key, accounts, rt.Now, rt.Log)
	return err
}

// RecoveryStart names the lost sign-in and the contact point that replaces it.
// Both may be the same when only the second factor was lost.
type RecoveryStart struct {
	Account Contact `json:"account" schema:"required"`
	Contact Contact `json:"contact" schema:"required"`
}

// RecoveryProof is the code sent to the new contact point.
type RecoveryProof struct {
	Challenge ids.ID `json:"challenge_id" schema:"required"`
	Code      string `json:"code" schema:"required,min=6,max=6"`
}

// RecoveryOpened carries the token for the remaining steps. It opens nothing
// else.
type RecoveryOpened struct {
	Token     string    `json:"recovery_token"`
	ExpiresAt time.Time `json:"expires_at"`
	Evidence  []string  `json:"evidence_required"`
}

// RecoveryFile describes one piece of evidence to upload.
type RecoveryFile struct {
	Token    string `json:"recovery_token" schema:"required,max=60"`
	Evidence string `json:"evidence_type" schema:"required,enum=IDENTITY_DOCUMENT|PHOTO_WITH_DOCUMENT"`
	Filename string `json:"filename" schema:"required,min=1,max=200"`
	Mime     string `json:"mime_type" schema:"required,min=3,max=100"`
	Size     int64  `json:"size_bytes" schema:"required,min=1"`
	SHA256   string `json:"checksum_sha256" schema:"required,min=64,max=64"`
}

// RecoveryUpload is where the file goes.
type RecoveryUpload struct {
	Media  ids.ID          `json:"media_id"`
	Upload json.RawMessage `json:"upload"`
}

// RecoveryUploaded says that one file has been sent.
type RecoveryUploaded struct {
	Token string `json:"recovery_token" schema:"required,max=60"`
	Media ids.ID `json:"media_id" schema:"required"`
}

// RecoverySubmission hands the evidence in.
type RecoverySubmission struct {
	Token string `json:"recovery_token" schema:"required,max=60"`
	Name  string `json:"full_name" schema:"required,min=2,max=120"`
}

// RecoveryHandle names a recovery by its token, or, to stop it, by the code
// in the notice to the account's own contacts.
type RecoveryHandle struct {
	Token      string `json:"recovery_token,omitempty"`
	CancelCode string `json:"cancel_code,omitempty"`
}

// RecoveryStatus is what the applicant sees.
type RecoveryStatus struct {
	State string `json:"status"`
	// ReadyAt is when an approved recovery takes effect.
	ReadyAt *time.Time `json:"ready_at,omitempty"`
}

type recoveryRow struct {
	id, account            ids.ID
	channel, address, name string
	state                  string
	evidence               map[string]ids.ID
	uploads, attempts      int
	verification           ids.ID
	expires                time.Time
	completes              *time.Time
}

const recoveryCols = `id,account_id,channel,address,coalesce(claimed_name,''),state,evidence,uploads,attempts,verification_id,expires_at,completes_at`

func scanRecovery(row pgx.Row) (r recoveryRow, err error) {
	var account, verification *ids.ID
	err = row.Scan(&r.id, &account, &r.channel, &r.address, &r.name, &r.state, &r.evidence, &r.uploads, &r.attempts, &verification, &r.expires, &r.completes)
	if account != nil {
		r.account = *account
	}
	if verification != nil {
		r.verification = *verification
	}
	return r, err
}

func (s *Recovery) ready() error {
	if s == nil || s.Media == nil || s.Verification == nil || s.Codes == nil || len(s.Key) == 0 {
		return apperrors.Unavailable("Account recovery is not available at the moment.")
	}
	return nil
}

func (s *Recovery) digest(kind, value string) string {
	return security.HMACSHA256Hex(s.Key, []byte("recovery:"+kind+":"+value))
}

func (s *Recovery) tx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx) error) error {
	return database.WithTx(ctx, s.Pool, database.TxOptions{}, fn)
}

// send hands a message over after the answer, so that its duration tells
// nothing. The recovery is the recipient: a new contact point is not the
// account's.
func (s *Recovery) send(m CodeMessage) {
	if m.Destination == "" || s.Codes == nil {
		return
	}
	s.sending.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := s.Codes.SendCode(ctx, m); err != nil {
			s.Log.Warn("recovery message was not accepted", "key", m.Key, "channel", m.Channel, "error", err)
		}
	})
}

// Drain waits for messages that are being handed over.
func (s *Recovery) Drain() { s.sending.Wait() }

// Start sends a code to the new contact point.
func (s *Recovery) Start(ctx context.Context, in RecoveryStart) (Challenge, error) {
	if err := s.ready(); err != nil {
		return Challenge{}, err
	}
	_, lost, err := in.Account.Parse()
	if err != nil {
		return Challenge{}, err
	}
	channel, address, err := in.Contact.Parse()
	if err != nil {
		return Challenge{}, err
	}
	lostChannel, _, _ := in.Account.Parse()
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return Challenge{}, err
	}
	now, code, id := s.Now(), fmt.Sprintf("%06d", n), ids.New()
	out := Challenge{ID: id, Channel: channel, ExpiresAt: now.Add(codeTTL), ResendAfter: int(codeResend.Seconds())}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		lostKey := s.digest("lost", lostChannel+":"+lost)
		for _, lock := range []string{address, lostKey} {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('recovery:'||$1,0))`, lock); err != nil {
				return err
			}
		}
		// The limits depend only on what was asked before.
		var here, forLost int
		var last *time.Time
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE address=$1 AND created_at>$3),max(created_at) FILTER (WHERE address=$1),count(*) FILTER (WHERE lost_key=$2) FROM account_recoveries WHERE (address=$1 OR lost_key=$2) AND created_at>$4`,
			address, lostKey, now.Add(-codeWindow), now.Add(-24*time.Hour)).Scan(&here, &last, &forLost); err != nil {
			return err
		}
		if here >= codesAllowed || forLost >= recoveryStarts || last != nil && now.Sub(*last) < codeResend {
			return apperrors.New(http.StatusTooManyRequests, "CODE_RECENTLY_SENT", "Wait before asking for another code.")
		}
		account, err := s.Accounts.FindForRecovery(ctx, tx, lostChannel, lost)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO account_recoveries(id,account_id,lost_key,channel,address,code_digest,code_expires_at,state,created_at,updated_at,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,'STARTED',$8,$8,$9)`,
			id, optional(account), lostKey, channel, address, s.digest("code", id.String()+":"+code), out.ExpiresAt, now, now.Add(recoveryStartTTL))
		return err
	})
	if err != nil {
		return Challenge{}, err
	}
	s.send(CodeMessage{Account: id, Channel: channel, Destination: address, Template: "account.verification_code", Variables: map[string]string{"code": code}, Key: "recovery-code:" + id.String()})
	return out, nil
}

// Prove uses the code once and opens the remaining steps.
func (s *Recovery) Prove(ctx context.Context, in RecoveryProof) (RecoveryOpened, error) {
	if err := s.ready(); err != nil {
		return RecoveryOpened{}, err
	}
	if in.Challenge.ValidateV7() != nil {
		return RecoveryOpened{}, errInvalidCode
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return RecoveryOpened{}, err
	}
	out := RecoveryOpened{Token: base64.RawURLEncoding.EncodeToString(raw), Evidence: recoveryEvidence}
	wrong := false
	err := s.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var digest, channel, address string
		var account *ids.ID
		now := s.Now()
		err := tx.QueryRow(ctx, `SELECT code_digest,account_id,channel,address,expires_at FROM account_recoveries WHERE id=$1 AND state='STARTED' AND code_expires_at>$2 AND code_attempts<$3 FOR UPDATE`, in.Challenge, now, codeAttempts).
			Scan(&digest, &account, &channel, &address, &out.ExpiresAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return errInvalidCode
		}
		if err != nil {
			return err
		}
		if !security.ConstantTimeEqual(s.digest("code", in.Challenge.String()+":"+strings.TrimSpace(in.Code)), digest) {
			wrong = true
			_, err = tx.Exec(ctx, `UPDATE account_recoveries SET code_attempts=code_attempts+1,updated_at=$2 WHERE id=$1`, in.Challenge, now)
			return err
		}
		// Whoever holds the new contact point may know that it is taken.
		var own ids.ID
		if account != nil {
			own = *account
		}
		if used, err := s.Accounts.ContactInUse(ctx, tx, own, channel, address); err != nil {
			return err
		} else if used {
			return apperrors.Conflict("CONTACT_IN_USE", "This contact already signs in to an account. Use another one.")
		}
		_, err = tx.Exec(ctx, `UPDATE account_recoveries SET state='PROVED',token_hash=$2,updated_at=$3 WHERE id=$1`, in.Challenge, security.SHA256Hex([]byte(out.Token)), now)
		return err
	})
	if err == nil && wrong {
		err = errInvalidCode
	}
	if err != nil {
		return RecoveryOpened{}, err
	}
	return out, nil
}

func (s *Recovery) byToken(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, token, more string) (recoveryRow, error) {
	if len(token) < 40 || len(token) > 60 {
		return recoveryRow{}, errRecovery
	}
	row, err := scanRecovery(q.QueryRow(ctx, `SELECT `+recoveryCols+` FROM account_recoveries WHERE token_hash=$1 `+more, security.SHA256Hex([]byte(token))))
	if errors.Is(err, pgx.ErrNoRows) {
		return row, errRecovery
	}
	return row, err
}

// open is byToken for a recovery that still takes evidence.
func (s *Recovery) open(ctx context.Context, token string) (recoveryRow, error) {
	if err := s.ready(); err != nil {
		return recoveryRow{}, err
	}
	row, err := s.byToken(ctx, s.Pool, token, "")
	if err == nil && (row.state != "PROVED" || !row.expires.After(s.Now())) {
		err = errRecovery
	}
	return row, err
}

// Upload prepares the upload of one piece of evidence. Media keeps the file,
// scans it and shows it only to verification-service and its reviewers.
func (s *Recovery) Upload(ctx context.Context, in RecoveryFile) (RecoveryUpload, error) {
	row, err := s.open(ctx, in.Token)
	if err != nil {
		return RecoveryUpload{}, err
	}
	known := false
	for _, t := range recoveryEvidence {
		known = known || t == in.Evidence
	}
	if !known {
		return RecoveryUpload{}, apperrors.InvalidRequest("evidence_type must be " + strings.Join(recoveryEvidence, " or ") + ".")
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE account_recoveries SET uploads=uploads+1,updated_at=$3 WHERE id=$1 AND state='PROVED' AND uploads<$2`, row.id, recoveryUploads, s.Now())
	if err != nil {
		return RecoveryUpload{}, err
	}
	if tag.RowsAffected() == 0 {
		return RecoveryUpload{}, apperrors.New(http.StatusTooManyRequests, "TOO_MANY_UPLOADS", "Too many files were started. Start the recovery again.")
	}
	var env struct {
		Data struct {
			Media struct {
				ID ids.ID `json:"media_id"`
			} `json:"media"`
			Upload json.RawMessage `json:"upload"`
		} `json:"data"`
	}
	if err = s.Media.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/media/uploads", IdempotencyKey: "recovery:" + ids.New().String(), Body: map[string]any{
		"owner":       map[string]any{"owner_domain": s.Domain, "owner_type": "ACCOUNT_RECOVERY", "owner_id": row.id},
		"media_class": "VERIFICATION_DOCUMENT", "filename": in.Filename, "mime_type": in.Mime, "size_bytes": in.Size,
		"checksum_sha256": in.SHA256, "document_type": in.Evidence, "access_classification": "DOMAIN_RESTRICTED"}}, &env); err != nil {
		return RecoveryUpload{}, httpx.ToAppError(err)
	}
	tag, err = s.Pool.Exec(ctx, `UPDATE account_recoveries SET evidence=evidence||jsonb_build_object($2::text,$3::text),updated_at=$4 WHERE id=$1 AND state='PROVED'`, row.id, in.Evidence, env.Data.Media.ID.String(), s.Now())
	if err == nil && tag.RowsAffected() == 0 {
		err = errRecovery
	}
	return RecoveryUpload{Media: env.Data.Media.ID, Upload: env.Data.Upload}, err
}

// Uploaded tells Media that a file is complete, which starts the scan.
func (s *Recovery) Uploaded(ctx context.Context, in RecoveryUploaded) error {
	row, err := s.open(ctx, in.Token)
	if err != nil {
		return err
	}
	for _, media := range row.evidence {
		if media == in.Media {
			if err := s.Media.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/media/" + url.PathEscape(media.String()) + "/complete", IdempotencyKey: "recovery-complete:" + media.String()}, nil); err != nil {
				return httpx.ToAppError(err)
			}
			return nil
		}
	}
	return apperrors.NotFound("EVIDENCE_NOT_FOUND", "This file is not part of the recovery.")
}

// Submit hands the evidence in. The account's own contacts are told at once.
func (s *Recovery) Submit(ctx context.Context, in RecoverySubmission) (RecoveryStatus, error) {
	row, err := s.open(ctx, in.Token)
	if err != nil {
		return RecoveryStatus{}, err
	}
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Name) < 2 || len(in.Name) > 120 {
		return RecoveryStatus{}, apperrors.InvalidRequest("Give your full name as it is on the identity document.")
	}
	for _, t := range recoveryEvidence {
		id, ok := row.evidence[t]
		if !ok {
			return RecoveryStatus{}, apperrors.Unprocessable("EVIDENCE_REQUIRED", t+" is missing.")
		}
		var env struct {
			Data MediaRef `json:"data"`
		}
		if err = s.Media.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/media/" + url.PathEscape(id.String())}, &env); err != nil {
			return RecoveryStatus{}, httpx.ToAppError(err)
		}
		if env.Data.OwnerID != row.id || env.Data.OwnerDomain != string(s.Domain) {
			return RecoveryStatus{}, apperrors.Unprocessable("EVIDENCE_REQUIRED", t+" is missing.")
		}
		if env.Data.Status != "READY" {
			return RecoveryStatus{}, apperrors.Conflict("EVIDENCE_NOT_READY", t+" is not ready yet. Wait until it has been checked, or upload it again.")
		}
	}
	// A request without an account ends like a declined one, one to three
	// days later.
	decline, err := rand.Int(rand.Reader, big.NewInt(int64(48*time.Hour)))
	if err != nil {
		return RecoveryStatus{}, err
	}
	cancel, err := cancelCode()
	if err != nil {
		return RecoveryStatus{}, err
	}
	var notices []CodeMessage
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		now := s.Now()
		expires := now.Add(recoveryReviewTTL)
		if row.account.IsZero() {
			expires = now.Add(24*time.Hour + time.Duration(decline.Int64()))
		}
		tag, err := tx.Exec(ctx, `UPDATE account_recoveries SET state='SUBMITTED',claimed_name=$2,cancel_hash=$3,expires_at=$4,next_attempt_at=$5,updated_at=$5 WHERE id=$1 AND state='PROVED'`,
			row.id, in.Name, security.SHA256Hex([]byte(cancel)), expires, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errRecovery
		}
		if row.account.IsZero() {
			return nil
		}
		notices, err = s.notices(ctx, tx, row, "submitted", "someone who lost access asked to recover it with an identity check. If it was not you, stop it with the code "+cancel)
		if err != nil {
			return err
		}
		_, err = s.Audit.Record(ctx, tx, audit.Event{Action: "account.recovery_requested", TargetType: "account", TargetID: row.account, ActorType: audit.ActorSystem, Metadata: map[string]any{"recovery_id": row.id, "channel": row.channel}})
		return err
	})
	if err != nil {
		return RecoveryStatus{}, err
	}
	for _, m := range notices {
		s.send(m)
	}
	return RecoveryStatus{State: "IN_REVIEW"}, nil
}

// cancelCode has 80 random bits and is easy to type.
func cancelCode() (string, error) {
	b := make([]byte, 10)
	_, err := rand.Read(b)
	t := base32.StdEncoding.EncodeToString(b)
	return t[:4] + "-" + t[4:8] + "-" + t[8:12] + "-" + t[12:], err
}

func (s *Recovery) notices(ctx context.Context, tx pgx.Tx, row recoveryRow, stage, event string) ([]CodeMessage, error) {
	email, phone, err := s.Accounts.RecoveryNotices(ctx, tx, row.account)
	if err != nil {
		return nil, err
	}
	var out []CodeMessage
	for channel, to := range map[string]string{"EMAIL": email, "SMS": phone} {
		if to != "" {
			out = append(out, CodeMessage{Account: row.account, Channel: channel, Destination: to, Template: "account.security_alert", Variables: map[string]string{"event": event}, Key: "recovery-" + stage + ":" + strings.ToLower(channel) + ":" + row.id.String()})
		}
	}
	return out, nil
}

// Status is the applicant's view.
func (s *Recovery) Status(ctx context.Context, in RecoveryHandle) (RecoveryStatus, error) {
	row, err := s.byToken(ctx, s.Pool, in.Token, "")
	if err != nil {
		return RecoveryStatus{}, err
	}
	out := RecoveryStatus{State: row.state}
	switch row.state {
	case "PROVED":
		out.State = "EVIDENCE_NEEDED"
	case "SUBMITTED":
		out.State = "IN_REVIEW"
	case "WAITING":
		out.State, out.ReadyAt = "APPROVED", row.completes
	}
	return out, nil
}

// Cancel stops a recovery: the applicant with the token, or whoever holds one
// of the account's own contacts with the code from the notice.
func (s *Recovery) Cancel(ctx context.Context, in RecoveryHandle) error {
	if (in.Token == "") == (in.CancelCode == "") {
		return apperrors.InvalidRequest("Send either recovery_token or cancel_code.")
	}
	return s.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		column, value, by := "token_hash", in.Token, "APPLICANT"
		if in.CancelCode != "" {
			column, value, by = "cancel_hash", strings.ToUpper(strings.TrimSpace(in.CancelCode)), "ACCOUNT_CONTACT"
		}
		row, err := scanRecovery(tx.QueryRow(ctx, `UPDATE account_recoveries SET state='CANCELLED',reason=$2,closed_at=$3,updated_at=$3,next_attempt_at=$3 WHERE `+column+`=$1 AND state IN ('PROVED','SUBMITTED','IN_REVIEW','WAITING') RETURNING `+recoveryCols, security.SHA256Hex([]byte(value)), by, s.Now()))
		if errors.Is(err, pgx.ErrNoRows) {
			return errRecovery
		}
		if err != nil || row.account.IsZero() {
			return err
		}
		_, err = s.Audit.Record(ctx, tx, audit.Event{Action: "account.recovery_cancelled", TargetType: "account", TargetID: row.account, ActorType: audit.ActorSystem, Metadata: map[string]any{"recovery_id": row.id, "by": by}})
		return err
	})
}

// Sweep moves recoveries on: it opens cases, reads decisions, completes what
// has waited long enough and removes evidence no case needs.
func (s *Recovery) Sweep(ctx context.Context) error {
	if s == nil {
		return nil
	}
	defer s.Drain()
	now := s.Now()
	for range 50 {
		// The claim lasts one retry interval, so two workers never share a row.
		row, err := scanRecovery(s.Pool.QueryRow(ctx, `UPDATE account_recoveries SET next_attempt_at=$2,attempts=attempts+1 WHERE id=(
			SELECT id FROM account_recoveries WHERE next_attempt_at<=$1 ORDER BY next_attempt_at LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING `+recoveryCols, now, now.Add(recoveryRetryAfter)))
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err == nil {
			err = s.advance(ctx, row)
		}
		if err != nil {
			if ctx.Err() != nil {
				return err
			}
			s.Log.WarnContext(ctx, "recovery step failed", "recovery_id", row.id, "state", row.state, "error", err)
		}
	}
	_, err := s.Pool.Exec(ctx, `UPDATE account_recoveries SET state='EXPIRED',closed_at=$1,updated_at=$1,next_attempt_at=CASE WHEN uploads>0 THEN $1::timestamptz END WHERE state IN ('STARTED','PROVED') AND expires_at<=$1`, now)
	return err
}

// Run sweeps until ctx ends; several workers may run at once.
func (s *Recovery) Run(ctx context.Context) error {
	t := time.NewTicker(recoveryRetryAfter / 4)
	defer t.Stop()
	for {
		if err := s.Sweep(ctx); err != nil && ctx.Err() == nil {
			s.Log.WarnContext(ctx, "recovery sweep failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

type recoveryCase struct {
	ID     ids.ID `json:"verification_id"`
	Status string `json:"status"`
}

func (s *Recovery) advance(ctx context.Context, row recoveryRow) error {
	switch row.state {
	case "SUBMITTED":
		if !row.expires.After(s.Now()) {
			return s.close(ctx, row, "REFUSED", "NOT_CONFIRMED")
		}
		if row.account.IsZero() {
			return s.later(ctx, row, row.expires)
		}
		return s.openCase(ctx, row)
	case "IN_REVIEW":
		c, err := s.readCase(ctx, row)
		switch {
		case err != nil:
			return err
		case c.Status == "VERIFIED":
			return s.approve(ctx, row)
		case c.Status == "REJECTED" || c.Status == "EXPIRED":
			return s.close(ctx, row, "REFUSED", "NOT_CONFIRMED")
		case !row.expires.After(s.Now()):
			return s.close(ctx, row, "REFUSED", "NOT_DECIDED_IN_TIME")
		}
		return nil
	case "WAITING":
		if row.completes.After(s.Now()) {
			return s.later(ctx, row, *row.completes)
		}
		return s.complete(ctx, row)
	}
	return s.discard(ctx, row)
}

func (s *Recovery) later(ctx context.Context, row recoveryRow, at time.Time) error {
	_, err := s.Pool.Exec(ctx, `UPDATE account_recoveries SET next_attempt_at=$2 WHERE id=$1 AND state=$3`, row.id, at, row.state)
	return err
}

func (s *Recovery) verification(ctx context.Context, method, path, key string, body any) (recoveryCase, error) {
	var env struct {
		Data recoveryCase `json:"data"`
	}
	if s.Verification == nil {
		return env.Data, errors.New("verification-service is not configured")
	}
	err := s.Verification.Do(ctx, httpx.Request{Method: method, Path: "/internal/v1/verifications" + path, Body: body, IdempotencyKey: key}, &env)
	return env.Data, err
}

func (s *Recovery) readCase(ctx context.Context, row recoveryRow) (recoveryCase, error) {
	return s.verification(ctx, http.MethodGet, "/"+row.verification.String(), "", nil)
}

// openCase can be repeated after any failure: each step looks at what the
// case has reached. Another open recovery of the same account is waited for.
func (s *Recovery) openCase(ctx context.Context, row recoveryRow) error {
	key := "account-recovery:" + row.id.String()
	if row.verification.IsZero() {
		c, err := s.verification(ctx, http.MethodPost, "", key, map[string]any{"verification_type": recoveryCaseType, "caller_reference": key,
			"subject": map[string]any{"subject_type": "USER", "subject_domain": s.Domain, "subject_id": row.account}})
		if err != nil {
			return err
		}
		if row.verification = c.ID; c.ID.ValidateV7() != nil {
			return errors.New("verification-service returned no case")
		}
		if _, err = s.Pool.Exec(ctx, `UPDATE account_recoveries SET verification_id=$2 WHERE id=$1`, row.id, c.ID); err != nil {
			return err
		}
	}
	c, err := s.readCase(ctx, row)
	if err != nil {
		return err
	}
	path := "/" + row.verification.String()
	if c.Status == "DRAFT" {
		for _, t := range recoveryEvidence {
			if _, err = s.verification(ctx, http.MethodPost, path+"/evidence", key+":"+t, map[string]any{"media_id": row.evidence[t], "evidence_type": t}); err != nil {
				return err
			}
		}
		if c, err = s.verification(ctx, http.MethodPost, path+"/submit", key+":submit", nil); err != nil {
			return err
		}
	}
	if c.Status == "SUBMITTED" {
		if _, err = s.verification(ctx, http.MethodPost, path+"/process", key+":process", nil); err != nil {
			return err
		}
	}
	_, err = s.Pool.Exec(ctx, `UPDATE account_recoveries SET state='IN_REVIEW',updated_at=$2 WHERE id=$1 AND state='SUBMITTED'`, row.id, s.Now())
	return err
}

// approve starts the waiting time and tells the account's own contacts again,
// with a new code to stop it.
func (s *Recovery) approve(ctx context.Context, row recoveryRow) error {
	cancel, err := cancelCode()
	if err != nil {
		return err
	}
	var notices []CodeMessage
	at := s.Now().Add(s.Wait)
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE account_recoveries SET state='WAITING',completes_at=$2,cancel_hash=$3,next_attempt_at=$2,updated_at=$4 WHERE id=$1 AND state='IN_REVIEW'`, row.id, at, security.SHA256Hex([]byte(cancel)), s.Now())
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if notices, err = s.notices(ctx, tx, row, "approved", "its sign-in contact will be replaced after "+at.UTC().Format("2 January 15:04")+" UTC following an identity check. If it was not you, stop it with the code "+cancel); err != nil {
			return err
		}
		notices = append(notices, s.toApplicant(row, "approved", "your identity check was accepted; you can sign in with this contact after "+at.UTC().Format("2 January 15:04")+" UTC"))
		_, err = s.Audit.Record(ctx, tx, audit.Event{Action: "account.recovery_approved", TargetType: "account", TargetID: row.account, ActorType: audit.ActorSystem, Metadata: map[string]any{"recovery_id": row.id, "verification_id": row.verification}})
		return err
	})
	if err == nil {
		for _, m := range notices {
			s.send(m)
		}
	}
	return err
}

func (s *Recovery) toApplicant(row recoveryRow, stage, event string) CodeMessage {
	return CodeMessage{Account: row.id, Channel: row.channel, Destination: row.address, Template: "account.security_alert", Variables: map[string]string{"event": event}, Key: "recovery-" + stage + ":applicant:" + row.id.String()}
}

func (s *Recovery) complete(ctx context.Context, row recoveryRow) error {
	var notices []CodeMessage
	err := s.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE account_recoveries SET state='COMPLETED',closed_at=$2,updated_at=$2,next_attempt_at=NULL WHERE id=$1 AND state='WAITING' AND completes_at<=$2`, row.id, s.Now())
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		// The contacts from before hear of it last.
		if notices, err = s.notices(ctx, tx, row, "completed", "its sign-in contact was replaced after an identity check, and every device was signed out"); err != nil {
			return err
		}
		if err = s.Accounts.Recover(ctx, tx, row.account, row.channel, row.address); err != nil {
			return err
		}
		_, err = s.Audit.Record(ctx, tx, audit.Event{Action: "account.recovered", TargetType: "account", TargetID: row.account, ActorType: audit.ActorSystem, Changes: map[string]any{"contact": row.channel}, Metadata: map[string]any{"recovery_id": row.id, "verification_id": row.verification}})
		return err
	})
	var refused *apperrors.Error
	if errors.As(err, &refused) && refused.Status < http.StatusInternalServerError {
		return s.close(ctx, row, "REFUSED", refused.Code)
	}
	if err != nil {
		return err
	}
	for _, m := range append(notices, s.toApplicant(row, "completed", "your account was recovered; sign in with this contact and set up a second factor again")) {
		s.send(m)
	}
	return nil
}

func (s *Recovery) close(ctx context.Context, row recoveryRow, state, reason string) error {
	changed := false
	err := s.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE account_recoveries SET state=$2,reason=$3,closed_at=$4,updated_at=$4,next_attempt_at=$4 WHERE id=$1 AND state=$5`, row.id, state, reason, s.Now(), row.state)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		changed = true
		if row.account.IsZero() {
			return nil
		}
		_, err = s.Audit.Record(ctx, tx, audit.Event{Action: "account.recovery_refused", TargetType: "account", TargetID: row.account, ActorType: audit.ActorSystem, Metadata: map[string]any{"recovery_id": row.id, "reason": reason}})
		return err
	})
	if err == nil && changed {
		s.send(s.toApplicant(row, "refused", "the recovery you asked for could not be confirmed and has ended"))
	}
	return err
}

// discard asks Media to delete evidence that never reached a case. Evidence
// of a case follows the retention of verification-service.
func (s *Recovery) discard(ctx context.Context, row recoveryRow) error {
	if row.verification.IsZero() && s.Media != nil {
		for _, id := range row.evidence {
			err := s.Media.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/media/" + url.PathEscape(id.String()) + "/deletion", IdempotencyKey: "recovery-delete:" + id.String(), Body: map[string]any{"reason": "RECOVERY_ENDED"}}, nil)
			var remote *httpx.RemoteError
			if err != nil && (!errors.As(err, &remote) || remote.Status >= 500 || remote.Status == http.StatusTooManyRequests) {
				return err
			}
			if err != nil {
				s.Log.WarnContext(ctx, "recovery evidence was not deleted", "recovery_id", row.id, "media_id", id, "error", err)
			}
		}
	}
	return s.done(ctx, row)
}

func (s *Recovery) done(ctx context.Context, row recoveryRow) error {
	_, err := s.Pool.Exec(ctx, `UPDATE account_recoveries SET next_attempt_at=NULL WHERE id=$1 AND state=$2`, row.id, row.state)
	return err
}

// RecoveryView is the list for platform administration. The lost contact is
// never kept, and the new one is left out.
func RecoveryView() oversight.View {
	return oversight.View{Name: "account-recoveries", Title: "Accounts being recovered by identity check", From: "account_recoveries", Key: "id",
		Columns: []string{"id", "account_id", "verification_id", "state", "reason", "channel", "claimed_name", "created_at", "completes_at", "closed_at"},
		Filters: map[string]string{"state": "state", "account_id": "account_id", "verification_id": "verification_id"},
		State:   "state", Time: "created_at", Personal: true}
}

// Paths of the recovery steps below a service's own prefix.
const (
	RecoveryPath         = "/auth/identity-recovery"
	RecoveryVerifyPath   = RecoveryPath + "/verify"
	RecoveryEvidencePath = RecoveryPath + "/evidence"
	RecoveryUploadedPath = RecoveryPath + "/evidence/complete"
	RecoverySubmitPath   = RecoveryPath + "/submit"
	RecoveryStatusPath   = RecoveryPath + "/status"
	RecoveryCancelPath   = RecoveryPath + "/cancel"
)

// Handlers are the steps by path, for a service that lists its own routes.
func (s *Recovery) Handlers() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		RecoveryPath:         recoveryStep(http.StatusAccepted, s.Start),
		RecoveryVerifyPath:   recoveryStep(http.StatusOK, s.Prove),
		RecoveryEvidencePath: recoveryStep(http.StatusCreated, s.Upload),
		RecoveryUploadedPath: recoveryStep(http.StatusNoContent, func(ctx context.Context, in RecoveryUploaded) (struct{}, error) {
			return struct{}{}, s.Uploaded(ctx, in)
		}),
		RecoverySubmitPath: recoveryStep(http.StatusAccepted, s.Submit),
		RecoveryStatusPath: recoveryStep(http.StatusOK, s.Status),
		RecoveryCancelPath: recoveryStep(http.StatusNoContent, func(ctx context.Context, in RecoveryHandle) (struct{}, error) { return struct{}{}, s.Cancel(ctx, in) }),
	}
}

// Mount serves the steps below prefix; the caller authenticates the gateway.
func (s *Recovery) Mount(r chi.Router, prefix string) {
	for path, h := range s.Handlers() {
		r.Post(prefix+path, h)
	}
}

func recoveryStep[In, Out any](status int, do func(context.Context, In) (Out, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var in In
		err := httpx.DecodeJSON(w, r, &in, 16<<10)
		var out Out
		if err == nil {
			out, err = do(r.Context(), in)
		}
		switch {
		case err != nil:
			httpx.WriteError(w, r, err)
		case status == http.StatusNoContent:
			w.WriteHeader(status)
		default:
			httpx.WriteData(w, status, out)
		}
	}
}

// domainAccounts recovers accounts kept in domain_accounts.
type domainAccounts struct {
	rt    *Runtime
	extra func(ctx context.Context, tx pgx.Tx, account ids.ID, channel, address string, now time.Time) error
}

func (d domainAccounts) FindForRecovery(ctx context.Context, tx pgx.Tx, channel, address string) (id ids.ID, err error) {
	err = tx.QueryRow(ctx, `SELECT id FROM domain_accounts WHERE status='ACTIVE' AND ($1='EMAIL' AND email=$2 OR $1='SMS' AND phone=$2 AND phone_verified_at IS NOT NULL)`, channel, address).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return id, err
}

func (d domainAccounts) ContactInUse(ctx context.Context, tx pgx.Tx, except ids.ID, channel, address string) (used bool, err error) {
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM domain_accounts WHERE id IS DISTINCT FROM $1 AND ($2='EMAIL' AND email=$3 OR $2='SMS' AND phone=$3 AND phone_verified_at IS NOT NULL))`, optional(except), channel, address).Scan(&used)
	return used, err
}

func (d domainAccounts) RecoveryNotices(ctx context.Context, tx pgx.Tx, account ids.ID) (email, phone string, err error) {
	err = tx.QueryRow(ctx, `SELECT email,CASE WHEN phone_verified_at IS NOT NULL THEN phone ELSE '' END FROM domain_accounts WHERE id=$1`, account).Scan(&email, &phone)
	return email, phone, err
}

func (d domainAccounts) Recover(ctx context.Context, tx pgx.Tx, account ids.ID, channel, address string) error {
	now := d.rt.Now()
	sql := `UPDATE domain_accounts SET email=$2,version=version+1,updated_at=$3 WHERE id=$1 AND status='ACTIVE'`
	if channel == "SMS" {
		sql = `UPDATE domain_accounts SET phone=$2,phone_verified_at=$3,version=version+1,updated_at=$3 WHERE id=$1 AND status='ACTIVE'`
	}
	tag, err := tx.Exec(ctx, sql, account, address, now)
	if database.IsUniqueViolation(err, "") {
		return apperrors.Conflict("CONTACT_IN_USE", "Another account signs in with this contact.")
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperrors.Conflict("ACCOUNT_NOT_ACTIVE", "The account is not active.")
	}
	if _, err = tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=$2,revoke_reason='ACCOUNT_RECOVERED' WHERE account_id=$1 AND revoked_at IS NULL`, account, now); err != nil {
		return err
	}
	if d.extra != nil {
		return d.extra(ctx, tx, account, channel, address, now)
	}
	return CloseSignInCodes(ctx, tx, account, channel, now)
}

// CloseSignInCodes confirms a recovered email address and voids the codes of
// an account in the shared table.
func CloseSignInCodes(ctx context.Context, tx pgx.Tx, account ids.ID, channel string, now time.Time) error {
	if channel == "EMAIL" {
		if _, err := tx.Exec(ctx, `UPDATE domain_accounts SET email_verified_at=$2 WHERE id=$1`, account, now); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE sign_in_codes SET closed_at=$2 WHERE recipient_id=$1 AND closed_at IS NULL`, account, now)
	return err
}
