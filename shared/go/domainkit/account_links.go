package domainkit

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	sharedcfg "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// AccountLinks gives the accounts of one application their Ownesto IDs and
// lets a signed-in person link them with their accounts in the other
// applications (ADR-0019).
//
// verification-service keeps the one registry. This side reports its accounts
// there, proves that the person is present and in control of a contact point
// they search by, and sends the messages about a link to the current confirmed
// contact points of its own accounts. Signing in never waits for any of it.
type AccountLinks struct {
	Pool     *pgxpool.Pool
	Domain   platform.Domain // of the application, as the registry names it
	Accounts LinkableAccounts
	// Registry is verification-service, Notices notification-service; nil when
	// not configured, which leaves identifiers pending and linking unavailable.
	Registry, Notices *httpx.Client
	Codes             CodeSender
	Audit             *audit.Recorder
	Key               []byte
	Now               func() time.Time
	Log               *slog.Logger
	// NoticeDomain is how notification-service knows these accounts.
	NoticeDomain platform.Domain

	sending sync.WaitGroup
}

// LinkProfile is what the registry and the messages need of an account.
type LinkProfile struct {
	State string // ACTIVE, SUSPENDED or RETIRED; empty: not opened yet
	Name  string
	// Confirmed contact points only.
	Email, Phone string
	// Identity is the account whose identity check speaks for this one, when
	// that is another account of the same person.
	Identity *LinkIdentity
	// Recipient is the account as notification-service knows it, when that is
	// another one.
	Recipient ids.ID
}

// LinkIdentity names an account at the verification service.
type LinkIdentity struct {
	Domain platform.Domain `json:"domain"`
	ID     ids.ID          `json:"id"`
}

// LinkableAccounts is what the owner of the accounts provides.
type LinkableAccounts interface {
	Profile(ctx context.Context, account ids.ID) (LinkProfile, error)
	// Confirmed says when and how the person last proved who they are in this
	// session. It answers false for a session that has ended.
	Confirmed(ctx context.Context, account, session ids.ID) (at time.Time, method string, ok bool, err error)
	// Notice changes that no trigger can, before a sweep.
	Notice(ctx context.Context) error
}

const (
	linkFresh     = 15 * time.Minute
	linkCodeTTL   = 10 * time.Minute
	linkCodesDay  = 10 // for one account in a day
	linkSyncBatch = 100
	linkEvery     = 5 * time.Second
)

var (
	errLinkStepUp = apperrors.New(http.StatusForbidden, "STEP_UP_REQUIRED", "Confirm it is you before this action.")
	errIDPending  = apperrors.New(http.StatusConflict, "OWNESTO_ID_PENDING", "Your Ownesto ID is still being prepared. Try again in a moment.")
	errLinksOff   = apperrors.Unavailable("Linked accounts are not available at the moment.")
)

// EnableAccountLinks offers Ownesto IDs and linked accounts for domain_accounts.
// confirmed is the column of auth_sessions with the last step-up; email is an
// SQL condition on account a that says whether its address is confirmed.
func (rt *Runtime) EnableAccountLinks(confirmed, email string) {
	if rt == nil || rt.Pool == nil || rt.Cfg == nil {
		return
	}
	rt.Links = rt.AccountLinksFor(rt.Pool, rt.Cfg.Domain, rt.Cfg.Domain, domainLinks{rt, confirmed, email})
}

// AccountLinksFor wires linked accounts for accounts kept elsewhere. When
// notification-service knows them under another domain, NotifyThrough follows.
func (rt *Runtime) AccountLinksFor(pool *pgxpool.Pool, domain, notices platform.Domain, accounts LinkableAccounts) *AccountLinks {
	s := &AccountLinks{Pool: pool, Domain: domain, NoticeDomain: notices, Accounts: accounts, Audit: rt.Audit, Now: rt.Now, Log: rt.Log}
	if rt.Cfg.TokenKey.PrivateKey != nil {
		s.Key = codeKey(rt.Cfg)
	}
	l, id := rt.Cfg.Loader, rt.Cfg.Identity
	if l == nil || id == nil || id.Signer == nil {
		return s
	}
	s.Registry = s.route(l, "VERIFICATION_SERVICE_URL", platform.VerificationService, id)
	if notices == domain {
		s.NotifyThrough(l, id)
	}
	return s
}

// NotifyThrough sends the messages as id, which must own the accounts for
// notification-service.
func (s *AccountLinks) NotifyThrough(l *sharedcfg.Loader, id *serviceauth.Identity) {
	if s.Notices = s.route(l, "NOTIFICATION_SERVICE_URL", platform.NotificationService, id); s.Notices != nil {
		s.Codes = notificationSender{client: s.Notices, domain: s.NoticeDomain}
	}
}

func (s *AccountLinks) route(l *sharedcfg.Loader, setting string, to platform.Service, id *serviceauth.Identity) *httpx.Client {
	address := l.String(setting, "")
	if address == "" {
		s.Log.Warn("linked accounts are incomplete: a route is not set", "setting", setting)
		return nil
	}
	c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: address, Audience: string(to), Tokens: id.Signer, Timeout: 5 * time.Second, MaxAttempts: 2, MaxResponseBytes: 1 << 20})
	if err != nil {
		s.Log.Error("linked accounts have no route", "setting", setting, "error", err)
		return nil
	}
	return c
}

// LinkActor is the signed-in person of a request.
type LinkActor struct{ Account, Session ids.ID }

// OwnestoID is what a person sees of their own identifier.
type OwnestoID struct {
	Product platform.Domain `json:"product"`
	// ID is empty while Status is PENDING. It is public and never a credential.
	ID     string `json:"ownesto_id"`
	Status string `json:"status" schema:"enum=ASSIGNED|PENDING"`
	// CanLink is false until the identifier is there and linking is available.
	CanLink bool `json:"can_link"`
}

// OwnID reads the identifier of an account, and reports the account at once
// when the worker has not done so yet.
func (s *AccountLinks) OwnID(ctx context.Context, account ids.ID) (OwnestoID, error) {
	v := OwnestoID{Product: s.Domain, Status: "PENDING"}
	row, err := s.row(ctx, account)
	if err != nil {
		return v, err
	}
	if s.Registry != nil && (row.id == "" || row.revision > row.synced) {
		if err = s.sync(ctx, row); err != nil {
			s.Log.WarnContext(ctx, "account not reported to the registry yet", "account_id", account, "error", err)
		} else if row, err = s.row(ctx, account); err != nil {
			return v, err
		}
	}
	if row.id != "" {
		v.ID, v.Status, v.CanLink = row.id, "ASSIGNED", s.Registry != nil
	}
	return v, nil
}

type linkRow struct {
	account          ids.ID
	id               string
	revision, synced int64
	attempts         int
}

const linkRowCols = `account_id,coalesce(ownesto_id,''),revision,synced_revision,attempts`

func scanLinkRow(row pgx.Row) (r linkRow, err error) {
	err = row.Scan(&r.account, &r.id, &r.revision, &r.synced, &r.attempts)
	return r, err
}

func (s *AccountLinks) row(ctx context.Context, account ids.ID) (linkRow, error) {
	r, err := scanLinkRow(s.Pool.QueryRow(ctx, `SELECT `+linkRowCols+` FROM ownesto_profiles WHERE account_id=$1`, account))
	if errors.Is(err, pgx.ErrNoRows) {
		return linkRow{account: account}, nil
	}
	return r, err
}

// sync reports an account as it is now. The registry ignores a revision older
// than one it has, so a repeated or late report does no harm.
func (s *AccountLinks) sync(ctx context.Context, row linkRow) error {
	if row.revision == 0 {
		return nil // nothing recorded yet
	}
	p, err := s.Accounts.Profile(ctx, row.account)
	if err != nil {
		return err
	}
	if p.State == "" { // reported once it is opened
		_, err = s.Pool.Exec(ctx, `UPDATE ownesto_profiles SET next_attempt_at=NULL WHERE account_id=$1 AND revision=$2`, row.account, row.revision)
		return err
	}
	body := map[string]any{"revision": row.revision, "state": p.State, "display_name": p.Name}
	if p.State != "RETIRED" {
		if p.Email != "" {
			body["email"] = p.Email
		}
		if p.Phone != "" {
			body["phone"] = p.Phone
		}
		if p.Identity != nil {
			body["identity"] = p.Identity
		}
	}
	var out struct {
		Data struct {
			ID string `json:"ownesto_id"`
		} `json:"data"`
	}
	if err = s.Registry.Do(ctx, httpx.Request{Method: http.MethodPut, Path: "/internal/v1/ownesto/accounts/" + row.account.String(), Body: body,
		IdempotencyKey: "ownesto:" + row.account.String() + ":" + strconv.FormatInt(row.revision, 10)}, &out); err != nil {
		return err
	}
	if len(out.Data.ID) != 10 {
		return errors.New("the registry returned no Ownesto ID")
	}
	// A change made meanwhile keeps the row due.
	_, err = s.Pool.Exec(ctx, `UPDATE ownesto_profiles SET ownesto_id=$2,synced_revision=greatest(synced_revision,$3),attempts=0,updated_at=$4,
		next_attempt_at=CASE WHEN revision=$3 THEN NULL ELSE next_attempt_at END WHERE account_id=$1`, row.account, out.Data.ID, row.revision, s.Now())
	return err
}

func (s *AccountLinks) confirmed(ctx context.Context, who LinkActor) (time.Time, string, error) {
	at, method, ok, err := s.Accounts.Confirmed(ctx, who.Account, who.Session)
	if err == nil && (!ok || s.Now().Sub(at) > linkFresh) {
		err = errLinkStepUp
	}
	return at, method, err
}

// proof ties a decision to one session, one confirmation and one action. It
// tells the registry nothing else about the session.
func (s *AccountLinks) proof(ctx context.Context, who LinkActor, action, about string) (map[string]any, error) {
	at, method, err := s.confirmed(ctx, who)
	if err != nil {
		return nil, err
	}
	return map[string]any{"method": method, "at": at,
		"reference": security.SHA256Hex([]byte(strings.Join([]string{who.Session.String(), at.UTC().Format(time.RFC3339Nano), action, about}, "|")))}, nil
}

func (s *AccountLinks) ready(ctx context.Context, account ids.ID) error {
	if s.Registry == nil {
		return errLinksOff
	}
	v, err := s.OwnID(ctx, account)
	if err == nil && v.ID == "" {
		err = errIDPending
	}
	return err
}

func (s *AccountLinks) call(ctx context.Context, r httpx.Request, out any) error {
	r.Path = "/internal/v1/ownesto" + r.Path
	env := struct {
		Data any `json:"data"`
	}{out}
	if err := s.Registry.Do(ctx, r, &env); err != nil {
		return httpx.ToAppError(err)
	}
	return nil
}

// LinkContactCode asks for a code to a contact point that the person wants to
// search by.
type LinkContactCode struct {
	Email string `json:"email,omitempty" schema:"max=254"`
	Phone string `json:"phone,omitempty" schema:"max=20"`
}

// LinkContactProof is the code that arrived there.
type LinkContactProof struct {
	Challenge ids.ID `json:"challenge_id" schema:"required"`
	Code      string `json:"code" schema:"required,min=6,max=6"`
}

// LinkContactConfirmed lets one request search by the contact point.
type LinkContactConfirmed struct {
	Challenge ids.ID    `json:"contact_challenge_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (s *AccountLinks) digest(kind, value string) string {
	return security.HMACSHA256Hex(s.Key, []byte("account-link:"+kind+":"+value))
}

// SendContactCode always sends: whether an account has the contact point is
// not known here and never told.
func (s *AccountLinks) SendContactCode(ctx context.Context, who LinkActor, in LinkContactCode) (Challenge, error) {
	if s.Codes == nil || len(s.Key) == 0 || s.Registry == nil {
		return Challenge{}, errLinksOff
	}
	channel, address, err := Contact(in).Parse()
	if err != nil {
		return Challenge{}, err
	}
	if _, _, err = s.confirmed(ctx, who); err != nil {
		return Challenge{}, err
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return Challenge{}, err
	}
	now, id, code := s.Now(), ids.New(), fmt.Sprintf("%06d", n)
	v := Challenge{ID: id, Channel: channel, ExpiresAt: now.Add(linkCodeTTL), ResendAfter: int(codeResend.Seconds())}
	contact := s.digest("contact", channel+":"+address)
	err = database.WithTx(ctx, s.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		for _, lock := range []string{contact, who.Account.String()} {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('account-link:'||$1,0))`, lock); err != nil {
				return err
			}
		}
		var here, mine int
		var last *time.Time
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE contact_digest=$1 AND created_at>$3),max(created_at) FILTER (WHERE contact_digest=$1),count(*) FILTER (WHERE account_id=$2)
			FROM ownesto_contact_codes WHERE (contact_digest=$1 OR account_id=$2) AND created_at>$4`, contact, who.Account, now.Add(-codeWindow), now.Add(-24*time.Hour)).Scan(&here, &last, &mine); err != nil {
			return err
		}
		if here >= codesAllowed || mine >= linkCodesDay || last != nil && now.Sub(*last) < codeResend {
			return apperrors.New(http.StatusTooManyRequests, "CODE_RECENTLY_SENT", "Wait before asking for another code.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ownesto_contact_codes(id,account_id,session_id,contact_digest,code_digest,created_at,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7)`,
			id, who.Account, who.Session, contact, s.digest("code", id.String()+":"+code), now, v.ExpiresAt); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM ownesto_contact_codes WHERE id IN (SELECT id FROM ownesto_contact_codes WHERE expires_at<$1 ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED)`, now.Add(-48*time.Hour))
		return err
	})
	if err != nil {
		return Challenge{}, err
	}
	s.sending.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		// The challenge is the recipient: the contact point may be anybody's.
		if err := s.Codes.SendCode(ctx, CodeMessage{Account: id, Channel: channel, Destination: address, Template: "account.link_code",
			Variables: map[string]string{"code": code, "app": ProductName(s.Domain)}, Key: "account-link-code:" + id.String()}); err != nil {
			s.Log.Warn("link code was not accepted", "challenge_id", id, "channel", channel, "error", err)
		}
	})
	return v, nil
}

// Drain waits for codes that are being handed over.
func (s *AccountLinks) Drain() { s.sending.Wait() }

// ConfirmContactCode takes the code in the session that asked for it.
func (s *AccountLinks) ConfirmContactCode(ctx context.Context, who LinkActor, in LinkContactProof) (LinkContactConfirmed, error) {
	v := LinkContactConfirmed{Challenge: in.Challenge}
	if in.Challenge.ValidateV7() != nil || len(s.Key) == 0 {
		return v, errInvalidCode
	}
	wrong := false
	err := database.WithTx(ctx, s.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var digest string
		err := tx.QueryRow(ctx, `SELECT code_digest,expires_at FROM ownesto_contact_codes WHERE id=$1 AND account_id=$2 AND session_id=$3 AND proved_at IS NULL AND expires_at>$4 AND attempts<$5 FOR UPDATE`,
			in.Challenge, who.Account, who.Session, s.Now(), codeAttempts).Scan(&digest, &v.ExpiresAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return errInvalidCode
		}
		if err != nil {
			return err
		}
		sql := `UPDATE ownesto_contact_codes SET proved_at=$2 WHERE id=$1`
		if wrong = !security.ConstantTimeEqual(s.digest("code", in.Challenge.String()+":"+strings.TrimSpace(in.Code)), digest); wrong {
			sql = `UPDATE ownesto_contact_codes SET attempts=attempts+1 WHERE id=$1 AND $2::timestamptz IS NOT NULL`
		}
		_, err = tx.Exec(ctx, sql, in.Challenge, s.Now())
		return err
	})
	if err == nil && wrong {
		err = errInvalidCode
	}
	return v, err
}

// LinkAsk is a request to link the signed-in account with one of another
// application, found by exactly one of its Ownesto ID, email or phone.
type LinkAsk struct {
	Product   platform.Domain `json:"target_product" schema:"required,enum=marketplace|property-operations|property-manager|professional-services|artisan"`
	OwnestoID string          `json:"ownesto_id,omitempty" schema:"max=20"`
	Email     string          `json:"email,omitempty" schema:"max=254"`
	Phone     string          `json:"phone,omitempty" schema:"max=20"`
	// Challenge is needed for a contact point other than the account's own.
	Challenge *ids.ID  `json:"contact_challenge_id,omitempty"`
	Purpose   string   `json:"purpose" schema:"required,min=3,max=200"`
	Scopes    []string `json:"scopes" schema:"required"`
}

// LinkRequest is a request to link as one side sees it.
type LinkRequest struct {
	ID        ids.ID          `json:"id"`
	Direction string          `json:"direction" schema:"enum=INCOMING|OUTGOING"`
	State     string          `json:"state" schema:"enum=PENDING|APPROVED|REJECTED|CANCELLED|EXPIRED|REVIEW"`
	Product   platform.Domain `json:"product"`
	// OwnestoID and Name are the requester's, for the account that was asked.
	OwnestoID   string     `json:"ownesto_id,omitempty"`
	Name        string     `json:"masked_name,omitempty"`
	LookupKind  string     `json:"lookup_kind" schema:"enum=OWNESTO_ID|EMAIL|PHONE"`
	Purpose     string     `json:"purpose"`
	Scopes      []string   `json:"scopes"`
	ConsentHash string     `json:"consent_hash"`
	Version     int        `json:"version"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	DecidedAt   *time.Time `json:"decided_at"`
}

// LinkedAccount is a link as one side sees it.
type LinkedAccount struct {
	ID         ids.ID          `json:"id"`
	Product    platform.Domain `json:"product"`
	OwnestoID  string          `json:"ownesto_id"`
	Name       string          `json:"masked_name"`
	Scopes     []string        `json:"scopes"`
	State      string          `json:"state" schema:"enum=ACTIVE|SUSPENDED|REVOKED"`
	Sharing    string          `json:"sharing" schema:"enum=OPEN|HELD"`
	Reason     string          `json:"reason,omitempty"`
	CanRestore bool            `json:"can_restore"`
	Version    int             `json:"version"`
	ApprovedAt time.Time       `json:"approved_at"`
	RevokedAt  *time.Time      `json:"revoked_at"`
}

// LinkHistoryEntry is one line of the consent history.
type LinkHistoryEntry struct {
	ID         ids.ID          `json:"id"`
	RequestID  ids.ID          `json:"request_id"`
	LinkID     *ids.ID         `json:"link_id"`
	Action     string          `json:"action"`
	By         string          `json:"by" schema:"enum=YOU|OTHER_ACCOUNT|STAFF|SYSTEM"`
	Product    platform.Domain `json:"product"`
	OwnestoID  *string         `json:"ownesto_id"`
	Reason     *string         `json:"reason"`
	Scopes     []string        `json:"scopes"`
	OccurredAt time.Time       `json:"occurred_at"`
}

// LinkNotice is an in-app message about a link.
type LinkNotice struct {
	ID         ids.ID          `json:"id"`
	Action     string          `json:"action"`
	Product    platform.Domain `json:"product"`
	OwnestoID  string          `json:"ownesto_id"`
	RequestID  ids.ID          `json:"request_id"`
	LinkID     *ids.ID         `json:"link_id"`
	Message    string          `json:"message"`
	OccurredAt time.Time       `json:"occurred_at"`
}

// LinkAnswer decides about a request or a link as it was shown.
type LinkAnswer struct {
	Version int `json:"version" schema:"required,min=1"`
	// ConsentHash is needed to approve: it names exactly what was shown.
	ConsentHash string `json:"consent_hash,omitempty" schema:"max=64"`
	Reason      string `json:"reason,omitempty" schema:"max=64"`
}

// LinkChanged answers a decision: the link after an approval or a change,
// otherwise the request.
type LinkChanged struct {
	Request *LinkRequest   `json:"request,omitempty"`
	Link    *LinkedAccount `json:"link,omitempty"`
}

// Ask sends a request. Everything but the shape of the input answers alike,
// whether or not the other account exists.
func (s *AccountLinks) Ask(ctx context.Context, who LinkActor, key string, in LinkAsk) (out LinkRequest, err error) {
	if err = s.ready(ctx, who.Account); err != nil {
		return out, err
	}
	kind, value := "OWNESTO_ID", strings.TrimSpace(in.OwnestoID)
	if value == "" || in.Email != "" || in.Phone != "" {
		channel, address, err := Contact{Email: in.Email, Phone: in.Phone}.Parse()
		if err != nil || value != "" {
			return out, apperrors.InvalidRequest("Name the other account by one of its Ownesto ID, email address or phone number.")
		}
		kind, value = map[string]string{"EMAIL": "EMAIL", "SMS": "PHONE"}[channel], address
		if err = s.controls(ctx, who, channel, address, in.Challenge); err != nil {
			return out, err
		}
	}
	proof, err := s.proof(ctx, who, "ask", key)
	if err != nil {
		return out, err
	}
	err = s.call(ctx, httpx.Request{Method: http.MethodPost, Path: "/link-requests", IdempotencyKey: s.key("ask", who, key), Body: map[string]any{
		"subject_id": who.Account, "target_product": in.Product, "lookup_kind": kind, "lookup_value": value, "purpose": in.Purpose, "scopes": in.Scopes, "proof": proof}}, &out)
	return out, err
}

// controls refuses a contact point that the person did not prove: anyone could
// otherwise ask whoever has it.
func (s *AccountLinks) controls(ctx context.Context, who LinkActor, channel, address string, challenge *ids.ID) error {
	p, err := s.Accounts.Profile(ctx, who.Account)
	if err != nil {
		return err
	}
	if channel == "EMAIL" && address == p.Email || channel == "SMS" && address == p.Phone {
		return nil
	}
	if challenge != nil && len(s.Key) > 0 {
		// Used once; the same request may repeat it until it runs out.
		tag, err := s.Pool.Exec(ctx, `UPDATE ownesto_contact_codes SET used_at=coalesce(used_at,$6) WHERE id=$1 AND account_id=$2 AND session_id=$3 AND contact_digest=$4 AND proved_at IS NOT NULL AND expires_at>$5`,
			*challenge, who.Account, who.Session, s.digest("contact", channel+":"+address), s.Now(), s.Now())
		if err != nil || tag.RowsAffected() == 1 {
			return err
		}
	}
	return apperrors.New(http.StatusForbidden, "CONTACT_NOT_CONFIRMED", "Confirm that this contact is yours with the code sent to it, or use the Ownesto ID.")
}

func (s *AccountLinks) key(action string, who LinkActor, key string) string {
	return "link:" + security.SHA256Hex([]byte(action+"|"+who.Account.String()+"|"+key))
}

// Decide approves, rejects, cancels or reports a request.
func (s *AccountLinks) Decide(ctx context.Context, who LinkActor, key string, id ids.ID, action string, in LinkAnswer) (LinkChanged, error) {
	return s.change(ctx, who, key, "/link-requests/", id, action, in)
}

// Change ends, reports or restores a link.
func (s *AccountLinks) Change(ctx context.Context, who LinkActor, key string, id ids.ID, action string, in LinkAnswer) (LinkChanged, error) {
	return s.change(ctx, who, key, "/links/", id, action, in)
}

func (s *AccountLinks) change(ctx context.Context, who LinkActor, key, kind string, id ids.ID, action string, in LinkAnswer) (out LinkChanged, err error) {
	if err = s.ready(ctx, who.Account); err != nil {
		return out, err
	}
	body := map[string]any{"subject_id": who.Account, "version": in.Version}
	if in.Reason != "" {
		body["reason"] = in.Reason
	}
	if action == "approve" || action == "restore" {
		proof, err := s.proof(ctx, who, action, id.String()+"|"+key)
		if err != nil {
			return out, err
		}
		body["proof"], body["consent_hash"] = proof, in.ConsentHash
	}
	r := httpx.Request{Method: http.MethodPost, Path: kind + id.String() + "/" + action, IdempotencyKey: s.key(action+id.String(), who, key), Body: body}
	if kind == "/links/" || action == "approve" {
		out.Link = &LinkedAccount{}
		return out, s.call(ctx, r, out.Link)
	}
	out.Request = &LinkRequest{}
	return out, s.call(ctx, r, out.Request)
}

// LinkPage selects one page of a list.
type LinkPage struct {
	Before, Limit, Direction string
	Ended                    bool
}

// LinkList reads one list of the account from the registry.
func LinkList[T any](ctx context.Context, s *AccountLinks, account ids.ID, list string, page LinkPage) ([]T, error) {
	if err := s.ready(ctx, account); err != nil {
		return nil, err
	}
	q := url.Values{}
	for k, v := range map[string]string{"before": page.Before, "limit": page.Limit, "direction": page.Direction} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if page.Ended {
		q.Set("ended", "true")
	}
	out := []T{}
	err := s.call(ctx, httpx.Request{Method: http.MethodGet, Path: "/accounts/" + account.String() + "/" + list, Query: q}, &out)
	return out, err
}

type linkAlert struct {
	ID           ids.ID          `json:"id"`
	Subject      ids.ID          `json:"subject_id"`
	OwnestoID    string          `json:"ownesto_id"`
	Channel      string          `json:"channel"`
	Action       string          `json:"action"`
	RequestID    ids.ID          `json:"request_id"`
	LinkID       *ids.ID         `json:"link_id"`
	Other        platform.Domain `json:"other_product"`
	OtherID      string          `json:"other_ownesto_id"`
	OccurredAt   time.Time       `json:"occurred_at"`
	Attempts     int             `json:"attempts"`
	Notification *ids.ID         `json:"notification_id"`
}

// Notices reads the in-app messages; showing them is their delivery.
func (s *AccountLinks) Inbox(ctx context.Context, account ids.ID, page LinkPage) ([]LinkNotice, error) {
	list, err := LinkList[linkAlert](ctx, s, account, "inbox", page)
	out := make([]LinkNotice, 0, len(list))
	for _, a := range list {
		out = append(out, LinkNotice{ID: a.ID, Action: a.Action, Product: a.Other, OwnestoID: a.OtherID, RequestID: a.RequestID, LinkID: a.LinkID, Message: s.summary(a), OccurredAt: a.OccurredAt})
	}
	return out, err
}

// Counterpart is an account of another application that is linked with one of
// this application and shares what was asked for.
type Counterpart struct {
	Link      ids.ID          `json:"link_id"`
	Product   platform.Domain `json:"product"`
	Subject   ids.ID          `json:"subject_id"`
	OwnestoID string          `json:"ownesto_id"`
	Scopes    []string        `json:"scopes"`
	Version   int             `json:"version"`
	Verified  bool            `json:"identity_verified"`
}

// Counterparts asks the registry at every use: a link that ended a moment ago
// shares nothing.
func (s *AccountLinks) Counterparts(ctx context.Context, account ids.ID, product platform.Domain, scope string) (out []Counterpart, err error) {
	if s == nil || s.Registry == nil {
		return nil, errLinksOff
	}
	err = s.call(ctx, httpx.Request{Method: http.MethodGet, Path: "/accounts/" + account.String() + "/counterparts", Query: url.Values{"product": {string(product)}, "scope": {scope}}}, &out)
	var e *apperrors.Error
	if errors.As(err, &e) && e.Status == http.StatusNotFound {
		return nil, nil // no identifier yet, so no link either
	}
	return out, err
}

// ProductName is how a person knows an application.
func ProductName(d platform.Domain) string {
	switch d {
	case platform.DomainMarketplace:
		return "Ownesto Marketplace"
	case platform.DomainPropertyOperations:
		return "Ownesto Property Operations"
	case platform.DomainPropertyManager:
		return "Ownesto Property Manager"
	case platform.DomainProfessionalServices:
		return "Ownesto Professional Services"
	case platform.DomainArtisan:
		return "Ownesto Vendor & Artisan"
	}
	return "Ownesto"
}

func (s *AccountLinks) summary(a linkAlert) string {
	mine, other := ProductName(s.Domain)+" account "+a.OwnestoID, ProductName(a.Other)+" account "+a.OtherID
	at := " on " + a.OccurredAt.UTC().Format("2 January 2006 at 15:04") + " UTC."
	switch a.Action {
	case "REQUESTED":
		return other + " asked to be linked with your " + mine + at + " Nothing is shared unless you approve it."
	case "APPROVED":
		return "Your " + mine + " was linked with " + other + at
	case "SUSPENDED", "REPORTED":
		return "The link between your " + mine + " and " + other + " was suspended" + at + " Nothing is shared through it."
	case "RESTORED":
		return "The link between your " + mine + " and " + other + " works again since" + strings.TrimPrefix(at, " on")
	case "REVOKED":
		return "The link between your " + mine + " and " + other + " ended" + at
	}
	return "The link between your " + mine + " and " + other + " changed" + at
}

// Run reports changed accounts and sends the messages about links until ctx
// ends. Several workers may run at once.
func (s *AccountLinks) Run(ctx context.Context) error {
	t := time.NewTicker(linkEvery)
	defer t.Stop()
	for {
		if err := s.Sweep(ctx); err != nil && ctx.Err() == nil {
			s.Log.WarnContext(ctx, "account link sweep failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

// Sweep does what is due once.
func (s *AccountLinks) Sweep(ctx context.Context) error {
	if err := s.Accounts.Notice(ctx); err != nil {
		return err
	}
	if s.Registry == nil {
		return nil
	}
	// The next attempt moves on first, so that another worker leaves the row
	// and a failure waits longer each time.
	rows, err := s.Pool.Query(ctx, `UPDATE ownesto_profiles SET attempts=attempts+1,next_attempt_at=$1+least(interval '1 hour',interval '10 seconds'*power(2,least(attempts,9)))
		WHERE account_id IN (SELECT account_id FROM ownesto_profiles WHERE next_attempt_at<=$1 ORDER BY next_attempt_at LIMIT $2 FOR UPDATE SKIP LOCKED) RETURNING `+linkRowCols, s.Now(), linkSyncBatch)
	if err != nil {
		return err
	}
	due, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (linkRow, error) { return scanLinkRow(row) })
	if err != nil {
		return err
	}
	var failed error
	for _, row := range due {
		if err = s.sync(ctx, row); err != nil {
			failed = errors.Join(failed, fmt.Errorf("account %s: %w", row.account, err))
		}
	}
	return errors.Join(failed, s.notify(ctx))
}

type linkOutcome struct {
	State        string  `json:"state"`
	Reason       string  `json:"reason,omitempty"`
	Notification *ids.ID `json:"notification_id,omitempty"`
}

func (s *AccountLinks) notify(ctx context.Context) error {
	if s.Notices == nil {
		return nil
	}
	var due []linkAlert
	if err := s.call(ctx, httpx.Request{Method: http.MethodPost, Path: "/alerts/claim"}, &due); err != nil {
		return err
	}
	var failed error
	for _, a := range due {
		out, err := s.deliver(ctx, a)
		if err != nil { // the claim runs out and the same message is tried again
			failed = errors.Join(failed, fmt.Errorf("message %s: %w", a.ID, err))
			continue
		}
		failed = errors.Join(failed, s.Registry.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/ownesto/alerts/" + a.ID.String() + "/outcome", Body: out}, nil))
	}
	return failed
}

type notificationState struct {
	Data struct {
		ID         ids.ID `json:"notification_id"`
		Deliveries []struct {
			Channel string `json:"channel"`
			Status  string `json:"status"`
			Receipt string `json:"receipt_status"`
		} `json:"deliveries"`
		Suppressed []struct {
			Channel string `json:"channel"`
			Reason  string `json:"reason"`
		} `json:"suppressed"`
	} `json:"data"`
}

// deliver sends a message to the account's contact point of today, or reads
// back what became of it.
func (s *AccountLinks) deliver(ctx context.Context, a linkAlert) (linkOutcome, error) {
	var n notificationState
	if a.Notification != nil {
		if err := s.Notices.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/notifications/" + a.Notification.String()}, &n); err != nil {
			return linkOutcome{}, err
		}
		return outcomeOf(n), nil
	}
	p, err := s.Accounts.Profile(ctx, a.Subject)
	if err != nil {
		return linkOutcome{}, err
	}
	to, address := map[string]string{"email": p.Email}, p.Email
	if a.Channel == "SMS" {
		to, address = map[string]string{"phone": p.Phone}, p.Phone
	}
	if address == "" {
		return linkOutcome{State: "UNAVAILABLE", Reason: "NO_CONFIRMED_" + map[string]string{"EMAIL": "EMAIL", "SMS": "PHONE"}[a.Channel]}, nil
	}
	recipient := a.Subject
	if !p.Recipient.IsZero() {
		recipient = p.Recipient
	}
	key := "account-link:" + a.ID.String() + ":" + strconv.Itoa(a.Attempts)
	err = s.Notices.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/notifications", IdempotencyKey: key, Body: map[string]any{
		"recipient":    map[string]any{"recipient_domain": s.NoticeDomain, "recipient_id": recipient},
		"template_key": "account.link_notice", "channels": []string{a.Channel}, "variables": map[string]string{"summary": s.summary(a)},
		"destinations": to, "caller_reference": key}}, &n)
	var remote *httpx.RemoteError
	if errors.As(err, &remote) && remote.Status < 500 && remote.Status != http.StatusConflict && remote.Status != http.StatusTooManyRequests {
		s.Log.WarnContext(ctx, "link message was refused", "alert_id", a.ID, "code", remote.Code)
		return linkOutcome{State: "FAILED", Reason: "NOTIFICATION_REFUSED"}, nil
	}
	if err != nil {
		return linkOutcome{}, err
	}
	return outcomeOf(n), nil
}

// outcomeOf never calls a message delivered because a provider took it.
func outcomeOf(n notificationState) linkOutcome {
	v := linkOutcome{State: "QUEUED"}
	if !n.Data.ID.IsZero() {
		v.Notification = &n.Data.ID
	}
	if len(n.Data.Deliveries) == 0 {
		v.State, v.Reason = "UNAVAILABLE", "CHANNEL_UNAVAILABLE"
		if len(n.Data.Suppressed) > 0 && n.Data.Suppressed[0].Reason != "" {
			v.Reason = n.Data.Suppressed[0].Reason
		}
		return v
	}
	switch d := n.Data.Deliveries[0]; {
	case d.Receipt == "DELIVERED" || d.Receipt == "READ" || d.Receipt == "COMPLAINED":
		v.State = "DELIVERED"
	case d.Receipt == "BOUNCED" || d.Receipt == "FAILED":
		v.State, v.Reason = "FAILED", d.Receipt
	case d.Status == "SENT":
		v.State = "SENT"
	case d.Status == "FAILED_FINAL":
		v.State, v.Reason = "FAILED", "PROVIDER_REFUSED"
	}
	return v
}

// domainLinks are the accounts in domain_accounts; triggers there record what
// has to be reported.
type domainLinks struct {
	rt               *Runtime
	confirmed, email string
}

func (domainLinks) Notice(context.Context) error { return nil }

func (d domainLinks) Profile(ctx context.Context, account ids.ID) (p LinkProfile, err error) {
	var status string
	err = d.rt.Pool.QueryRow(ctx, `SELECT a.status,a.display_name,CASE WHEN `+d.email+` THEN a.email ELSE '' END,CASE WHEN a.phone_verified_at IS NOT NULL THEN a.phone ELSE '' END FROM domain_accounts a WHERE a.id=$1`, account).
		Scan(&status, &p.Name, &p.Email, &p.Phone)
	p.State = LinkState(status)
	return p, err
}

// LinkState is the state of an account as the registry knows it.
func LinkState(status string) string {
	switch status {
	case "ACTIVE", "CLOSURE_PENDING":
		return "ACTIVE"
	case "PENDING_VERIFICATION":
		return ""
	case "CLOSED":
		return "RETIRED"
	}
	return "SUSPENDED"
}

func (d domainLinks) Confirmed(ctx context.Context, account, session ids.ID) (at time.Time, method string, ok bool, err error) {
	var step *time.Time
	err = d.rt.Pool.QueryRow(ctx, `SELECT created_at,`+d.confirmed+` FROM auth_sessions WHERE id=$1 AND account_id=$2 AND revoked_at IS NULL AND expires_at>$3`, session, account, d.rt.Now()).Scan(&at, &step)
	if errors.Is(err, pgx.ErrNoRows) {
		return at, "", false, nil
	}
	if step != nil && step.After(at) {
		return *step, "STEP_UP", err == nil, err
	}
	return at, "SIGN_IN", err == nil, err
}
