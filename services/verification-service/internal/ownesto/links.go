package ownesto

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Limits of the ceremony.
const (
	RequestTTL     = 10 * time.Minute
	proofTTL       = 15 * time.Minute
	proofSkew      = time.Minute
	requestsPerDay = 10 // sent by one account
	lookupsPerDay  = 10 // aimed at one identifier or contact point, by anybody
	refusalsMonth  = 3  // after which one account no longer reaches another
)

// scopes names what may be shared and which application holds it. A scope is
// offered only between applications of which at least one holds it.
var scopes = map[string][]platform.Domain{
	"profile.basic":     {platform.DomainMarketplace, platform.DomainPropertyOperations, platform.DomainPropertyManager, platform.DomainProfessionalServices, platform.DomainArtisan},
	"identity.status":   {platform.DomainMarketplace, platform.DomainPropertyOperations, platform.DomainPropertyManager, platform.DomainProfessionalServices, platform.DomainArtisan},
	"acquisitions.read": {platform.DomainMarketplace},
	"projects.read":     {platform.DomainMarketplace, platform.DomainPropertyOperations},
	"records.read":      {platform.DomainMarketplace, platform.DomainPropertyOperations},
	"properties.read":   {platform.DomainPropertyOperations, platform.DomainPropertyManager},
	"engagements.read":  {platform.DomainProfessionalServices, platform.DomainArtisan},
}

// Proof says how the person confirmed moments ago that it is them. The
// application checked it; Reference is bound to one session, action and request.
type Proof struct {
	Reference string    `json:"reference"`
	Method    string    `json:"method"`
	At        time.Time `json:"at"`
}

var errProof = apperrors.New(http.StatusForbidden, "STEP_UP_REQUIRED", "Confirm it is you, then try again.")

func (g *Registry) proof(caller platform.Service, p Proof) (string, error) {
	now := g.now()
	if len(p.Reference) < 16 || len(p.Reference) > 200 || p.Method == "" || p.At.Before(now.Add(-proofTTL)) || p.At.After(now.Add(proofSkew)) {
		return "", errProof
	}
	return security.SHA256Hex([]byte(string(caller) + "|" + p.Reference)), nil
}

// Ask is a request to link. Lookup is an Ownesto ID, or a contact point that
// the application saw the person control.
type Ask struct {
	Subject ids.ID          `json:"subject_id"`
	Product platform.Domain `json:"target_product"`
	Kind    string          `json:"lookup_kind"`
	Lookup  string          `json:"lookup_value"`
	Purpose string          `json:"purpose"`
	Scopes  []string        `json:"scopes"`
	Proof   Proof           `json:"proof"`
}

// Request is what one side sees of a link request.
type Request struct {
	ID        ids.ID          `json:"id"`
	Direction string          `json:"direction"`
	State     string          `json:"state"`
	Product   platform.Domain `json:"product"`
	// OwnestoID and Name describe the requester to the person asked. The
	// requester learns nothing about the other account before it agrees.
	OwnestoID   string     `json:"ownesto_id,omitempty"`
	Name        string     `json:"masked_name,omitempty"`
	LookupKind  string     `json:"lookup_kind"`
	Purpose     string     `json:"purpose"`
	Scopes      []string   `json:"scopes"`
	ConsentHash string     `json:"consent_hash"`
	Version     int        `json:"version"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	DecidedAt   *time.Time `json:"decided_at"`
}

type request struct {
	Request
	initiator, target ids.ID
	pair              string
	reason            string
}

const requestCols = `r.id,r.state,r.target_product,r.lookup_kind,r.purpose,r.scopes,r.consent_hash,r.version,r.created_at,r.expires_at,r.decided_at,r.initiator_ref,r.target_ref,r.pair_key,coalesce(r.reason,'')`

func scanRequest(row pgx.Row, more ...any) (r request, err error) {
	var target *ids.ID
	err = row.Scan(append([]any{&r.ID, &r.State, &r.Product, &r.LookupKind, &r.Purpose, &r.Scopes, &r.ConsentHash, &r.Version, &r.CreatedAt, &r.ExpiresAt, &r.DecidedAt, &r.initiator, &target, &r.pair, &r.reason}, more...)...)
	if target != nil {
		r.target = *target
	}
	return r, err
}

// seen is the request as viewer reads it. A request that ran out a moment ago
// reads as expired before the worker has written that down.
func (g *Registry) seen(r request, viewer Account, from Account) Request {
	v := r.Request
	if v.State == "PENDING" && !v.ExpiresAt.After(g.now()) {
		v.State = "EXPIRED"
	}
	if r.initiator == viewer.Ref {
		v.Direction = "OUTGOING"
		if v.State == "REVIEW" { // who reported it stays between them and the staff
			v.State = "REJECTED"
		}
		return v
	}
	v.Direction, v.Product, v.OwnestoID, v.Name = "INCOMING", from.Product, from.OwnestoID, from.masked
	return v
}

func pairKey(a, b ids.ID) string {
	if bytes.Compare(a[:], b[:]) > 0 {
		a, b = b, a
	}
	return a.String() + ":" + b.String()
}

func cleanScopes(in []string, a, b platform.Domain) ([]string, error) {
	out := slices.Compact(slices.Sorted(slices.Values(in)))
	if len(out) == 0 || len(out) > 10 {
		return nil, apperrors.InvalidRequest("Choose what the two accounts may share.")
	}
	for _, s := range out {
		holders := scopes[s]
		if !slices.Contains(holders, a) && !slices.Contains(holders, b) {
			return nil, apperrors.InvalidRequest("scopes contains something these two applications do not share.")
		}
	}
	return out, nil
}

var errPending = apperrors.Unavailable("Linking by email address or phone number is not available at the moment. Use the Ownesto ID.")

// Validate checks an Ask before anything is recorded and returns it cleaned.
func (g *Registry) Validate(caller platform.Service, in Ask) (Ask, error) {
	own := products[caller]
	in.Purpose = strings.Join(strings.Fields(in.Purpose), " ")
	switch {
	case in.Subject.ValidateV7() != nil:
		return in, apperrors.InvalidRequest("subject_id is required.")
	case !knownProduct(in.Product):
		return in, apperrors.InvalidRequest("target_product must be one of the other Ownesto applications.")
	case in.Product == own:
		return in, apperrors.New(http.StatusUnprocessableEntity, "SAME_PRODUCT", "Choose another application: two accounts of one application cannot be linked.")
	case len(in.Purpose) < 3 || len(in.Purpose) > 200:
		return in, apperrors.InvalidRequest("purpose must be 3 to 200 characters.")
	}
	var err error
	if in.Scopes, err = cleanScopes(in.Scopes, own, in.Product); err != nil {
		return in, err
	}
	switch in.Kind {
	case "OWNESTO_ID":
		id, ok := ParseID(in.Lookup)
		if !ok {
			return in, apperrors.InvalidRequest("An Ownesto ID has ten letters and numbers.")
		}
		in.Lookup = id
	case "EMAIL", "PHONE":
		if len(g.key) == 0 {
			return in, errPending
		}
		if in.Lookup = strings.ToLower(strings.TrimSpace(in.Lookup)); len(in.Lookup) < 5 || len(in.Lookup) > 254 {
			return in, apperrors.InvalidRequest("lookup_value is not a contact point.")
		}
	default:
		return in, apperrors.InvalidRequest("lookup_kind must be OWNESTO_ID, EMAIL or PHONE.")
	}
	return in, nil
}

func (g *Registry) lookupDigest(in Ask) string {
	if in.Kind == "OWNESTO_ID" {
		return security.SHA256Hex([]byte("ownesto-id:" + in.Lookup))
	}
	return g.digest(in.Kind, in.Lookup)
}

// Redact removes the contact point from a request body before the
// idempotency store takes its fingerprint.
func (g *Registry) Redact(in Ask) []byte {
	in.Lookup = g.lookupDigest(in)
	in.Proof = Proof{}
	b, _ := json.Marshal(in)
	return b
}

// find names the one live account that a lookup means, or none. Two accounts
// with the same contact point mean none.
func (g *Registry) find(ctx context.Context, tx pgx.Tx, in Ask) (Account, bool, error) {
	column, value := "ownesto_id", in.Lookup
	switch in.Kind {
	case "EMAIL":
		column, value = "email_digest", g.digest("EMAIL", in.Lookup)
	case "PHONE":
		column, value = "phone_digest", g.digest("PHONE", in.Lookup)
	}
	rows, err := tx.Query(ctx, `SELECT `+accountCols+` FROM ownesto_accounts WHERE product=$1 AND `+column+`=$2 AND state='ACTIVE' LIMIT 2`, in.Product, value)
	if err != nil {
		return Account{}, false, err
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Account, error) { return scanAccount(row) })
	if err != nil || len(found) != 1 {
		return Account{}, false, err
	}
	return found[0], true, nil
}

// Create records a request to link. The answer has the same form, and the
// same life, whether or not the lookup meant anybody.
func (g *Registry) Create(ctx context.Context, tx pgx.Tx, caller platform.Service, in Ask) (Request, error) {
	proof, err := g.proof(caller, in.Proof)
	if err != nil {
		return Request{}, err
	}
	me, err := g.own(ctx, tx, caller, in.Subject)
	if err != nil {
		return Request{}, err
	}
	if me.State != Active {
		return Request{}, apperrors.PermissionDenied("This account cannot be linked at the moment.")
	}
	now, digest := g.now(), g.lookupDigest(in)
	if in.Kind == "OWNESTO_ID" && in.Lookup == me.OwnestoID {
		return Request{}, apperrors.New(http.StatusUnprocessableEntity, "OWN_ACCOUNT", "This is the Ownesto ID of the account you are signed in to.")
	}
	for _, lock := range []string{"from:" + me.Ref.String(), "to:" + digest} {
		if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('ownesto:'||$1,0))`, lock); err != nil {
			return Request{}, err
		}
	}
	// The limits look only at what was asked, never at what was found.
	var sent, aimed int
	if err = tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE initiator_ref=$1),count(*) FILTER (WHERE lookup_digest=$2) FROM ownesto_link_requests WHERE (initiator_ref=$1 OR lookup_digest=$2) AND created_at>$3`,
		me.Ref, digest, now.Add(-24*time.Hour)).Scan(&sent, &aimed); err != nil {
		return Request{}, err
	}
	// An open request is answered with itself, so it does not count again.
	target, found, err := g.find(ctx, tx, in)
	if err != nil {
		return Request{}, err
	}
	if found {
		var stopped bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM ownesto_link_blocks WHERE blocker_ref=$1 AND blocked_ref=$2)
			OR (SELECT count(*) FROM ownesto_link_requests WHERE initiator_ref=$2 AND target_ref=$1 AND state='REJECTED' AND decided_at>$3)>=$4`,
			target.Ref, me.Ref, now.Add(-30*24*time.Hour), refusalsMonth).Scan(&stopped); err != nil {
			return Request{}, err
		}
		found = !stopped
	}
	pair := "none:" + me.Ref.String() + ":" + string(in.Product) + ":" + digest
	var to *ids.ID
	if found {
		pair, to = pairKey(me.Ref, target.Ref), &target.Ref
		var live []string
		err = tx.QueryRow(ctx, `SELECT scopes FROM ownesto_links WHERE a_ref=least($1::uuid,$2) AND b_ref=greatest($1::uuid,$2) AND state<>'REVOKED'`, me.Ref, target.Ref).Scan(&live)
		if err == nil && slices.Equal(live, in.Scopes) {
			return Request{}, apperrors.Conflict("ALREADY_LINKED", "These two accounts are already linked. See Connected accounts.")
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return Request{}, err
		}
	}
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('ownesto:pair:'||$1,0))`, pair); err != nil {
		return Request{}, err
	}
	if err = g.expirePair(ctx, tx, pair); err != nil {
		return Request{}, err
	}
	open, err := scanRequest(tx.QueryRow(ctx, `SELECT `+requestCols+` FROM ownesto_link_requests r WHERE r.pair_key=$1 AND r.state='PENDING'`, pair))
	switch {
	case err == nil && open.initiator != me.Ref:
		// Both asked at the same time. One request stays, and the second person
		// still has to approve it.
		return g.seen(open, me, target), nil
	case err == nil && slices.Equal(open.Scopes, in.Scopes):
		return g.seen(open, me, target), nil
	case err == nil:
		// Asking for something else needs a new consent.
		if err = g.decide(ctx, tx, &open, "CANCELLED", "REPLACED", ""); err != nil {
			return Request{}, err
		}
		if err = g.record(ctx, tx, entry{request: open, action: "CANCELLED", actor: &me.Ref, reason: "REPLACED"}); err != nil {
			return Request{}, err
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return Request{}, err
	}
	if sent >= requestsPerDay || aimed >= lookupsPerDay {
		return Request{}, apperrors.New(http.StatusTooManyRequests, "TOO_MANY_LINK_REQUESTS", "Too many requests were made. Try again tomorrow.").WithRetryAfter(3600)
	}
	id := ids.New()
	r, err := scanRequest(tx.QueryRow(ctx, `INSERT INTO ownesto_link_requests AS r (id,pair_key,initiator_ref,target_ref,target_product,lookup_kind,lookup_digest,purpose,scopes,consent_hash,state,initiator_proof,created_at,updated_at,expires_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'PENDING',$11,$12,$12,$13) RETURNING `+requestCols,
		id, pair, me.Ref, to, in.Product, in.Kind, digest, in.Purpose, in.Scopes, consentHash(id, me.Product, in), proof, now, now.Add(RequestTTL)))
	if database.IsUniqueViolation(err, "") {
		return Request{}, errProof // the same confirmation was used before
	}
	if err != nil {
		return Request{}, err
	}
	e := entry{request: r, action: "REQUESTED", actor: &me.Ref}
	if found { // only the person asked is told
		e.tell, e.channels = [][2]ids.ID{{target.Ref, me.Ref}}, []string{"IN_APP", "EMAIL"}
	}
	return g.seen(r, me, target), g.record(ctx, tx, e)
}

func consentHash(id ids.ID, from platform.Domain, in Ask) string {
	b, _ := json.Marshal([]any{id, from, in.Product, in.Purpose, in.Scopes})
	return security.SHA256Hex(b)
}

// Requests lists the requests of one account, newest first.
func (g *Registry) Requests(ctx context.Context, caller platform.Service, subject ids.ID, direction string, before ids.ID, limit int) ([]Request, error) {
	me, err := g.own(ctx, g.pool, caller, subject)
	if err != nil {
		return nil, err
	}
	where := map[string]string{"incoming": "r.target_ref=$1", "outgoing": "r.initiator_ref=$1", "": "(r.target_ref=$1 OR r.initiator_ref=$1)"}[direction]
	if where == "" {
		return nil, apperrors.InvalidRequest("direction must be incoming or outgoing.")
	}
	rows, err := g.pool.Query(ctx, `SELECT `+requestCols+`,i.product,i.ownesto_id,i.masked_name FROM ownesto_link_requests r JOIN ownesto_accounts i ON i.ref_id=r.initiator_ref
		WHERE `+where+` AND ($2::uuid IS NULL OR r.id<$2) ORDER BY r.id DESC LIMIT $3`, me.Ref, optional(before), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Request, error) {
		var from Account
		r, err := scanRequest(row, &from.Product, &from.OwnestoID, &from.masked)
		return g.seen(r, me, from), err
	})
}

func optional(id ids.ID) *ids.ID {
	if id.IsZero() {
		return nil
	}
	return &id
}

// Answer is a decision of one side about a request or a link.
type Answer struct {
	Subject ids.ID `json:"subject_id"`
	Version int    `json:"version"`
	// ConsentHash repeats exactly what the person was shown when approving.
	ConsentHash string `json:"consent_hash,omitempty"`
	Reason      string `json:"reason,omitempty"`
	Proof       *Proof `json:"proof,omitempty"`
}

var (
	errNoRequest = apperrors.NotFound("LINK_REQUEST_NOT_FOUND", "There is no such request.")
	errNoLink    = apperrors.NotFound("LINK_NOT_FOUND", "There is no such link.")
	errStale     = apperrors.Conflict("STALE_VERSION", "This changed in the meantime. Read it again.")
)

// lockAccounts takes the entries of a pair in one order, so that a decision
// and a change of either account wait for each other.
func lockAccounts(ctx context.Context, tx pgx.Tx, refs ...ids.ID) (map[ids.ID]Account, error) {
	rows, err := tx.Query(ctx, `SELECT `+accountCols+` FROM ownesto_accounts WHERE ref_id=ANY($1) ORDER BY ref_id FOR UPDATE`, refs)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Account, error) { return scanAccount(row) })
	out := map[ids.ID]Account{}
	for _, a := range list {
		out[a.Ref] = a
	}
	return out, err
}

// Decide approves, rejects, cancels or reports a request.
func (g *Registry) Decide(ctx context.Context, tx pgx.Tx, caller platform.Service, id ids.ID, action string, in Answer) (any, error) {
	me, err := g.own(ctx, tx, caller, in.Subject)
	if err != nil {
		return nil, err
	}
	r, err := scanRequest(tx.QueryRow(ctx, `SELECT `+requestCols+` FROM ownesto_link_requests r WHERE r.id=$1 AND (r.initiator_ref=$2 OR r.target_ref=$2)`, id, me.Ref))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNoRequest
	}
	if err != nil {
		return nil, err
	}
	if incoming := r.target == me.Ref; incoming == (action == "cancel") {
		return nil, apperrors.PermissionDenied("Only the account that was asked can answer, and only the one that asked can cancel.")
	}
	refs := []ids.ID{r.initiator}
	if !r.target.IsZero() {
		refs = append(refs, r.target)
	}
	accounts, err := lockAccounts(ctx, tx, refs...)
	if err != nil {
		return nil, err
	}
	if r, err = scanRequest(tx.QueryRow(ctx, `SELECT `+requestCols+` FROM ownesto_link_requests r WHERE r.id=$1 FOR UPDATE`, id)); err != nil {
		return nil, err
	}
	me = accounts[me.Ref]
	want := map[string]string{"approve": "APPROVED", "reject": "REJECTED", "cancel": "CANCELLED", "report": "REVIEW"}[action]
	if r.State == want { // repeated: the saved result
		if action == "approve" {
			return g.linkOf(ctx, tx, me, r.ID)
		}
		return g.seen(r, me, accounts[r.initiator]), nil
	}
	if r.State == "PENDING" && !r.ExpiresAt.After(g.now()) {
		return nil, apperrors.Conflict("LINK_REQUEST_EXPIRED", "This request has run out. Ask for a new one.")
	}
	if r.State != "PENDING" {
		return nil, apperrors.InvalidStateTransition(r.State, want)
	}
	if in.Version != r.Version {
		return nil, errStale
	}
	if action != "approve" {
		if err = g.decide(ctx, tx, &r, want, map[string]string{"report": "REPORTED"}[action], ""); err != nil {
			return nil, err
		}
		if action == "report" {
			if _, err = tx.Exec(ctx, `INSERT INTO ownesto_link_blocks(blocker_ref,blocked_ref,created_at) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, me.Ref, r.initiator, g.now()); err != nil {
				return nil, err
			}
		}
		return g.seen(r, me, accounts[r.initiator]), g.record(ctx, tx, entry{request: r, action: map[string]string{"reject": "REJECTED", "cancel": "CANCELLED", "report": "REPORTED"}[action], actor: &me.Ref, reason: r.reason})
	}
	if in.Proof == nil {
		return nil, errProof
	}
	proof, err := g.proof(caller, *in.Proof)
	if err != nil {
		return nil, err
	}
	if in.ConsentHash != r.ConsentHash {
		return nil, errStale
	}
	from := accounts[r.initiator]
	if me.State != Active || from.State != Active {
		return nil, apperrors.Conflict("ACCOUNT_NOT_ACTIVE", "One of the two accounts is not active.")
	}
	return g.approve(ctx, tx, r, me, from, proof)
}

func (g *Registry) approve(ctx context.Context, tx pgx.Tx, r request, me, from Account, proof string) (any, error) {
	now := g.now()
	if err := g.decide(ctx, tx, &r, "APPROVED", "", proof); err != nil {
		if database.IsUniqueViolation(err, "") {
			return nil, errProof
		}
		return nil, err
	}
	// New terms replace the old link; the history keeps both.
	old, err := scanLink(tx.QueryRow(ctx, `UPDATE ownesto_links l SET state='REVOKED',suspended_for=NULL,reason='REPLACED',revoked_at=$3,updated_at=$3,version=version+1
		WHERE a_ref=least($1::uuid,$2) AND b_ref=greatest($1::uuid,$2) AND state<>'REVOKED' AND suspended_for IS DISTINCT FROM 'REPORT' RETURNING `+linkCols, me.Ref, from.Ref, now))
	if err == nil {
		if err = g.record(ctx, tx, entry{request: r, link: &old, action: "REVOKED", actor: &me.Ref, reason: "REPLACED"}); err != nil {
			return nil, err
		}
		if err = g.linkEvent(ctx, tx, EventRevoked, old, "REPLACED"); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	sharing := "OPEN"
	conflict, err := g.conflict(ctx, tx, me, from)
	if err != nil {
		return nil, err
	}
	if conflict {
		sharing = "HELD"
	}
	l, err := scanLink(tx.QueryRow(ctx, `INSERT INTO ownesto_links AS l (id,pair_key,request_id,a_ref,b_ref,scopes,state,sharing,approved_at,updated_at)
		VALUES($1,$2,$3,least($4::uuid,$5),greatest($4::uuid,$5),$6,'ACTIVE',$7,$8,$8) RETURNING `+linkCols, ids.New(), r.pair, r.ID, me.Ref, from.Ref, r.Scopes, sharing, now))
	if database.IsUniqueViolation(err, "ownesto_links_live") {
		return nil, apperrors.Conflict("LINK_UNDER_REVIEW", "The earlier link between these accounts is being looked into.")
	}
	if err != nil {
		return nil, err
	}
	if err = g.record(ctx, tx, entry{request: r, link: &l, action: "APPROVED", actor: &me.Ref, tell: both(me, from), channels: everyChannel}); err != nil {
		return nil, err
	}
	if conflict {
		if err = g.record(ctx, tx, entry{request: r, link: &l, action: "SHARING_HELD", reason: "IDENTITY_MISMATCH"}); err != nil {
			return nil, err
		}
	}
	return l.view(me, from), g.linkEvent(ctx, tx, EventApproved, l, "")
}

// conflict reports two confirmed identities that have no name in common. A
// person decides what that means; until then nothing is shared.
func (g *Registry) conflict(ctx context.Context, tx pgx.Tx, a, b Account) (bool, error) {
	if len(a.names) == 0 || len(b.names) == 0 {
		return false, nil
	}
	for _, n := range a.names {
		if slices.Contains(b.names, n) {
			return false, nil
		}
	}
	for _, x := range []Account{a, b} {
		if ok, err := g.verified(ctx, tx, x); err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

func (g *Registry) decide(ctx context.Context, tx pgx.Tx, r *request, state, reason, proof string) error {
	now := g.now()
	tag, err := tx.Exec(ctx, `UPDATE ownesto_link_requests SET state=$2,reason=nullif($3,''),target_proof=nullif($4,''),version=version+1,decided_at=$5,updated_at=$5 WHERE id=$1 AND state='PENDING'`, r.ID, state, reason, proof, now)
	if err == nil && tag.RowsAffected() != 1 {
		err = errStale
	}
	r.State, r.reason, r.Version, r.DecidedAt = state, reason, r.Version+1, &now
	return err
}

// Link is what one side sees of a link.
type Link struct {
	ID        ids.ID          `json:"id"`
	Product   platform.Domain `json:"product"`
	OwnestoID string          `json:"ownesto_id"`
	Name      string          `json:"masked_name"`
	Scopes    []string        `json:"scopes"`
	State     string          `json:"state"`
	// Sharing is HELD while an identity question is looked into.
	Sharing    string     `json:"sharing"`
	Reason     string     `json:"reason,omitempty"`
	CanRestore bool       `json:"can_restore"`
	Version    int        `json:"version"`
	ApprovedAt time.Time  `json:"approved_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

type link struct {
	Link
	request, a, b, reporter ids.ID
	suspended               string
	cleared                 *time.Time
}

const linkCols = `l.id,l.request_id,l.a_ref,l.b_ref,l.scopes,l.state,l.sharing,coalesce(l.suspended_for,''),l.reported_by_ref,l.cleared_at,coalesce(l.reason,''),l.version,l.approved_at,l.revoked_at`

func scanLink(row pgx.Row, more ...any) (l link, err error) {
	var reporter *ids.ID
	err = row.Scan(append([]any{&l.ID, &l.request, &l.a, &l.b, &l.Scopes, &l.State, &l.Sharing, &l.suspended, &reporter, &l.cleared, &l.Reason, &l.Version, &l.ApprovedAt, &l.RevokedAt}, more...)...)
	if reporter != nil {
		l.reporter = *reporter
	}
	return l, err
}

func (l link) other(me ids.ID) ids.ID {
	if l.a == me {
		return l.b
	}
	return l.a
}

func (l link) view(me, other Account) Link {
	v := l.Link
	v.Product, v.OwnestoID, v.Name = other.Product, other.OwnestoID, other.masked
	v.CanRestore = l.State == "SUSPENDED" && l.suspended == "REPORT" && l.cleared != nil && l.reporter == me.Ref
	return v
}

func (g *Registry) linkOf(ctx context.Context, tx pgx.Tx, me Account, request ids.ID) (Link, error) {
	l, err := scanLink(tx.QueryRow(ctx, `SELECT `+linkCols+` FROM ownesto_links l WHERE l.request_id=$1`, request))
	if err != nil {
		return Link{}, err
	}
	other, err := scanAccount(tx.QueryRow(ctx, `SELECT `+accountCols+` FROM ownesto_accounts WHERE ref_id=$1`, l.other(me.Ref)))
	return l.view(me, other), err
}

// Links lists the live links of an account, or all of them with history.
func (g *Registry) Links(ctx context.Context, caller platform.Service, subject ids.ID, history bool, before ids.ID, limit int) ([]Link, error) {
	me, err := g.own(ctx, g.pool, caller, subject)
	if err != nil {
		return nil, err
	}
	rows, err := g.pool.Query(ctx, `SELECT `+linkCols+`,o.product,o.ownesto_id,o.masked_name FROM ownesto_links l JOIN ownesto_accounts o ON o.ref_id=CASE WHEN l.a_ref=$1 THEN l.b_ref ELSE l.a_ref END
		WHERE (l.a_ref=$1 OR l.b_ref=$1) AND ($2 OR l.state<>'REVOKED') AND ($3::uuid IS NULL OR l.id<$3) ORDER BY l.id DESC LIMIT $4`, me.Ref, history, optional(before), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Link, error) {
		var other Account
		l, err := scanLink(row, &other.Product, &other.OwnestoID, &other.masked)
		return l.view(me, other), err
	})
}

// Change revokes, reports or restores a link for one of its two sides.
func (g *Registry) Change(ctx context.Context, tx pgx.Tx, caller platform.Service, id ids.ID, action string, in Answer) (Link, error) {
	me, err := g.own(ctx, tx, caller, in.Subject)
	if err != nil {
		return Link{}, err
	}
	l, err := scanLink(tx.QueryRow(ctx, `SELECT `+linkCols+` FROM ownesto_links l WHERE l.id=$1 AND (l.a_ref=$2 OR l.b_ref=$2)`, id, me.Ref))
	if errors.Is(err, pgx.ErrNoRows) {
		return Link{}, errNoLink
	}
	if err != nil {
		return Link{}, err
	}
	accounts, err := lockAccounts(ctx, tx, l.a, l.b)
	if err != nil {
		return Link{}, err
	}
	if l, err = scanLink(tx.QueryRow(ctx, `SELECT `+linkCols+` FROM ownesto_links l WHERE l.id=$1 FOR UPDATE`, id)); err != nil {
		return Link{}, err
	}
	me, other := accounts[me.Ref], accounts[l.other(me.Ref)]
	switch {
	case action == "revoke" && l.State == "REVOKED", action == "report" && l.State == "SUSPENDED" && l.suspended == "REPORT":
		return l.view(me, other), nil // repeated
	case l.State == "REVOKED":
		return Link{}, apperrors.InvalidStateTransition(l.State, strings.ToUpper(action))
	case in.Version != l.Version:
		return Link{}, errStale
	}
	switch action {
	case "revoke":
		l, err = g.move(ctx, tx, l, "REVOKED", "", "UNLINKED", nil, &me, both(me, other))
	case "report":
		reason := in.Reason
		if reason == "" {
			reason = "REPORTED"
		}
		if !slices.Contains([]string{"REPORTED", "NOT_ME", "ACCOUNT_COMPROMISED", "FRAUD", "UNWANTED"}, reason) {
			return Link{}, apperrors.InvalidRequest("reason must be NOT_ME, ACCOUNT_COMPROMISED, FRAUD or UNWANTED.")
		}
		l, err = g.move(ctx, tx, l, "SUSPENDED", "REPORT", reason, &me.Ref, &me, both(me, other))
	case "restore":
		// Staff cleared it, but only the person who reported it can open it again.
		if !l.view(me, other).CanRestore {
			return Link{}, apperrors.Conflict("LINK_UNDER_REVIEW", "This link cannot be restored. It is still being looked into, or it was suspended for another reason.")
		}
		if in.Proof == nil {
			return Link{}, errProof
		}
		if _, err = g.proof(caller, *in.Proof); err != nil {
			return Link{}, err
		}
		if me.State != Active || other.State != Active {
			l, err = g.move(ctx, tx, l, "SUSPENDED", "ACCOUNT", "ACCOUNT_SUSPENDED", nil, &me, nil)
		} else {
			l, err = g.move(ctx, tx, l, "ACTIVE", "", "", nil, &me, both(me, other))
		}
	default:
		return Link{}, errNoLink
	}
	return l.view(me, other), err
}

// move changes a link and records, announces and publishes the change.
func (g *Registry) move(ctx context.Context, tx pgx.Tx, l link, state, why, reason string, reporter *ids.ID, by *Account, tell [][2]ids.ID) (link, error) {
	now := g.now()
	next, err := scanLink(tx.QueryRow(ctx, `UPDATE ownesto_links l SET state=$2,suspended_for=nullif($3,''),reason=nullif($4,''),reported_by_ref=$5,cleared_at=NULL,revoked_at=CASE WHEN $2='REVOKED' THEN $6::timestamptz END,updated_at=$6,version=version+1
		WHERE l.id=$1 AND l.version=$7 RETURNING `+linkCols, l.ID, state, why, reason, reporter, now, l.Version))
	if errors.Is(err, pgx.ErrNoRows) {
		return l, errStale
	}
	if err != nil {
		return l, err
	}
	action := map[string]string{"REVOKED": "REVOKED", "SUSPENDED": "SUSPENDED", "ACTIVE": "RESTORED"}[state]
	if why == "REPORT" {
		action = "REPORTED"
	}
	r, err := scanRequest(tx.QueryRow(ctx, `SELECT `+requestCols+` FROM ownesto_link_requests r WHERE r.id=$1`, l.request))
	if err != nil {
		return next, err
	}
	e := entry{request: r, link: &next, action: action, reason: reason, tell: tell, channels: everyChannel}
	if by != nil {
		e.actor = &by.Ref
	}
	if err = g.record(ctx, tx, e); err != nil {
		return next, err
	}
	return next, g.linkEvent(ctx, tx, map[string]string{"REVOKED": EventRevoked, "SUSPENDED": EventSuspended, "ACTIVE": EventRestored}[state], next, reason)
}

// accountChanged carries a change of an account over to its links. The caller
// holds the entry of the account.
func (g *Registry) accountChanged(ctx context.Context, tx pgx.Tx, a Account) error {
	if a.State != Active {
		rows, err := tx.Query(ctx, `SELECT `+requestCols+` FROM ownesto_link_requests r WHERE r.initiator_ref=$1 AND r.state='PENDING' ORDER BY r.id FOR UPDATE`, a.Ref)
		if err != nil {
			return err
		}
		open, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (request, error) { return scanRequest(row) })
		if err != nil {
			return err
		}
		for _, r := range open {
			if err = g.decide(ctx, tx, &r, "CANCELLED", "ACCOUNT_"+a.State, ""); err != nil {
				return err
			}
			if err = g.record(ctx, tx, entry{request: r, action: "CANCELLED", reason: r.reason}); err != nil {
				return err
			}
		}
	}
	rows, err := tx.Query(ctx, `SELECT `+linkCols+` FROM ownesto_links l WHERE (l.a_ref=$1 OR l.b_ref=$1) AND l.state<>'REVOKED' ORDER BY l.id FOR UPDATE`, a.Ref)
	if err != nil {
		return err
	}
	links, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (link, error) { return scanLink(row) })
	if err != nil {
		return err
	}
	for _, l := range links {
		other, err := scanAccount(tx.QueryRow(ctx, `SELECT `+accountCols+` FROM ownesto_accounts WHERE ref_id=$1`, l.other(a.Ref)))
		if err != nil {
			return err
		}
		tell := both(a, other)
		switch {
		case a.State == Retired:
			_, err = g.move(ctx, tx, l, "REVOKED", "", "ACCOUNT_CLOSED", nil, nil, [][2]ids.ID{{other.Ref, a.Ref}})
		case a.State == Suspended && l.State == "ACTIVE":
			_, err = g.move(ctx, tx, l, "SUSPENDED", "ACCOUNT", "ACCOUNT_SUSPENDED", nil, nil, tell)
		case a.State == Active && l.suspended == "ACCOUNT" && other.State == Active:
			_, err = g.move(ctx, tx, l, "ACTIVE", "", "", nil, nil, tell)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func both(a, b Account) [][2]ids.ID { return [][2]ids.ID{{a.Ref, b.Ref}, {b.Ref, a.Ref}} }

var everyChannel = []string{"IN_APP", "EMAIL", "SMS"}

// entry is one line of the consent history and the messages it causes.
type entry struct {
	request  request
	link     *link
	action   string
	actor    *ids.ID
	staff    *ids.ID
	reason   string
	tell     [][2]ids.ID // recipient and the account it is about
	channels []string
}

func (g *Registry) record(ctx context.Context, tx pgx.Tx, e entry) error {
	now, id := g.now(), ids.New()
	var linkID *ids.ID
	granted, target, kind := e.request.Scopes, e.request.ID, "ownesto_link_request"
	if e.link != nil {
		linkID, granted, target, kind = &e.link.ID, e.link.Scopes, e.link.ID, "ownesto_link"
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ownesto_link_events(id,request_id,link_id,action,actor_ref,staff_id,reason,scopes,consent_hash,occurred_at) VALUES($1,$2,$3,$4,$5,$6,nullif($7,''),$8,$9,$10)`,
		id, e.request.ID, linkID, e.action, e.actor, e.staff, e.reason, granted, e.request.ConsentHash, now); err != nil {
		return err
	}
	for _, t := range e.tell {
		for _, channel := range e.channels {
			// The inbox entry is there as soon as this commits; reading it is its
			// delivery. The other two wait for the recipient's own service.
			state, due := "QUEUED", &now
			if channel == "IN_APP" {
				state, due = "SENT", nil
			}
			if _, err := tx.Exec(ctx, `INSERT INTO ownesto_link_alerts(id,event_id,recipient_ref,other_ref,channel,state,next_attempt_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$8)`,
				ids.New(), id, t[0], t[1], channel, state, due, now); err != nil {
				return err
			}
		}
	}
	a := audit.Event{Action: "ownesto.link_" + strings.ToLower(e.action), TargetType: kind, TargetID: target, Metadata: map[string]any{"request_id": e.request.ID, "reason": e.reason}}
	if e.actor == nil && e.staff == nil {
		a.ActorType = audit.ActorSystem
	}
	_, err := g.audit.Record(ctx, tx, a)
	return err
}

func (g *Registry) linkEvent(ctx context.Context, tx pgx.Tx, event string, l link, reason string) error {
	rows, err := tx.Query(ctx, `SELECT product,subject_id FROM ownesto_accounts WHERE ref_id IN ($1,$2) ORDER BY ref_id`, l.a, l.b)
	if err != nil {
		return err
	}
	type party struct {
		Product platform.Domain `json:"product"`
		Subject ids.ID          `json:"subject_id"`
	}
	parties, err := pgx.CollectRows(rows, pgx.RowToStructByPos[party])
	if err != nil {
		return err
	}
	body := map[string]any{"link_id": l.ID, "parties": parties, "scopes": l.Scopes, "sharing": l.Sharing, "version": l.Version}
	if reason != "" {
		body["reason"] = reason
	}
	return g.publish(ctx, tx, event, "ownesto_link", l.ID, body)
}

// expirePair writes down that an open request of a pair ran out.
func (g *Registry) expirePair(ctx context.Context, tx pgx.Tx, pair string) error {
	r, err := scanRequest(tx.QueryRow(ctx, `SELECT `+requestCols+` FROM ownesto_link_requests r WHERE r.pair_key=$1 AND r.state='PENDING' AND r.expires_at<=$2 FOR UPDATE`, pair, g.now()))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return g.expire(ctx, tx, r)
}

func (g *Registry) expire(ctx context.Context, tx pgx.Tx, r request) error {
	if err := g.decide(ctx, tx, &r, "EXPIRED", "", ""); err != nil {
		return err
	}
	return g.record(ctx, tx, entry{request: r, action: "EXPIRED"})
}

// ExpireDue writes down requests that ran out. Several workers may run it.
func (g *Registry) ExpireDue(ctx context.Context, batch int) (n int, err error) {
	err = g.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+requestCols+` FROM ownesto_link_requests r WHERE r.state='PENDING' AND r.expires_at<=$1 ORDER BY r.expires_at LIMIT $2 FOR UPDATE SKIP LOCKED`, g.now(), batch)
		if err != nil {
			return err
		}
		due, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (request, error) { return scanRequest(row) })
		if err != nil {
			return err
		}
		for _, r := range due {
			if err = g.expire(ctx, tx, r); err != nil {
				return err
			}
		}
		n = len(due)
		return nil
	})
	return n, err
}

// Entry is one line of the consent history as a side reads it.
type Entry struct {
	ID         ids.ID          `json:"id"`
	RequestID  ids.ID          `json:"request_id"`
	LinkID     *ids.ID         `json:"link_id"`
	Action     string          `json:"action"`
	By         string          `json:"by"`
	Product    platform.Domain `json:"product"`
	OwnestoID  *string         `json:"ownesto_id"`
	Reason     *string         `json:"reason"`
	Scopes     []string        `json:"scopes"`
	OccurredAt time.Time       `json:"occurred_at"`
}

// History lists what happened to the requests and links of an account.
func (g *Registry) History(ctx context.Context, caller platform.Service, subject ids.ID, before ids.ID, limit int) ([]Entry, error) {
	me, err := g.own(ctx, g.pool, caller, subject)
	if err != nil {
		return nil, err
	}
	// The requester sees the other identifier only once there was a link, and a
	// report reads as a refusal.
	rows, err := g.pool.Query(ctx, `SELECT e.id,e.request_id,e.link_id,CASE WHEN e.action='REPORTED' AND e.link_id IS NULL AND r.initiator_ref=$1 THEN 'REJECTED' ELSE e.action END,
		CASE WHEN e.actor_ref=$1 THEN 'YOU' WHEN e.actor_ref IS NOT NULL THEN 'OTHER_ACCOUNT' WHEN e.staff_id IS NOT NULL THEN 'STAFF' ELSE 'SYSTEM' END,
		coalesce(o.product,r.target_product),CASE WHEN r.target_ref=$1 OR e.link_id IS NOT NULL THEN o.ownesto_id END,
		CASE WHEN e.action='REPORTED' AND e.link_id IS NULL AND r.initiator_ref=$1 THEN NULL ELSE e.reason END,e.scopes,e.occurred_at
		FROM ownesto_link_requests r JOIN ownesto_link_events e ON e.request_id=r.id
		LEFT JOIN ownesto_accounts o ON o.ref_id=CASE WHEN r.initiator_ref=$1 THEN r.target_ref ELSE r.initiator_ref END
		WHERE (r.initiator_ref=$1 OR r.target_ref=$1) AND ($2::uuid IS NULL OR e.id<$2) ORDER BY e.id DESC LIMIT $3`, me.Ref, optional(before), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Entry])
}

// Counterpart is an account on the other side of a link that shares scope.
type Counterpart struct {
	LinkID     ids.ID          `json:"link_id"`
	Product    platform.Domain `json:"product"`
	Subject    ids.ID          `json:"subject_id"`
	OwnestoID  string          `json:"ownesto_id"`
	Scopes     []string        `json:"scopes"`
	Version    int             `json:"version"`
	ApprovedAt time.Time       `json:"approved_at"`
	// Verified says whether that account has a current identity check.
	Verified bool `json:"identity_verified"`
}

// Resolve names the accounts directly linked with one of the caller's for one
// scope. It is asked at every use, so an ended link stops at once, and it
// never follows a second link.
func (g *Registry) Resolve(ctx context.Context, caller platform.Service, subject ids.ID, product platform.Domain, scope string) ([]Counterpart, error) {
	if _, ok := scopes[scope]; !ok || !knownProduct(product) {
		return nil, apperrors.InvalidRequest("product and scope are required.")
	}
	me, err := g.own(ctx, g.pool, caller, subject)
	if err != nil {
		return nil, err
	}
	out := []Counterpart{}
	if me.State != Active {
		return out, nil
	}
	rows, err := g.pool.Query(ctx, `SELECT l.id,o.product,o.subject_id,o.ownesto_id,l.scopes,l.version,l.approved_at,
		EXISTS(SELECT FROM verification_cases c WHERE c.verification_type='IDENTITY' AND c.subject_type='USER' AND c.subject_domain=o.identity_domain AND c.subject_id=o.identity_subject AND c.status='VERIFIED' AND c.expires_at>$4)
		FROM ownesto_links l JOIN ownesto_accounts o ON o.ref_id=CASE WHEN l.a_ref=$1 THEN l.b_ref ELSE l.a_ref END
		WHERE (l.a_ref=$1 OR l.b_ref=$1) AND l.state='ACTIVE' AND l.sharing='OPEN' AND o.state='ACTIVE' AND o.product=$2 AND $3=ANY(l.scopes) ORDER BY l.id LIMIT 50`, me.Ref, product, scope, g.now())
	if err != nil {
		return nil, err
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Counterpart])
	return append(out, found...), err
}

// Review is the decision of a member of staff. It can open or end what was
// held, and never approves a link for a person.
type Review struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

// Decided records a review of a link: CLEAR opens held sharing, or lets the
// person who reported the link restore it; END revokes it.
func (g *Registry) Decided(ctx context.Context, tx pgx.Tx, id ids.ID, in Review) (Link, error) {
	actor, ok := requestcontext.ActorFrom(ctx)
	if !ok || actor.Domain != string(platform.DomainAdmin) || actor.ID.IsZero() {
		return Link{}, apperrors.PermissionDenied("A named member of staff must decide.")
	}
	if in.Decision != "CLEAR" && in.Decision != "END" || !reasonForm.MatchString(in.Reason) {
		return Link{}, apperrors.InvalidRequest("decision must be CLEAR or END, with a reason code.")
	}
	l, err := scanLink(tx.QueryRow(ctx, `SELECT `+linkCols+` FROM ownesto_links l WHERE l.id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Link{}, errNoLink
	}
	if err != nil {
		return Link{}, err
	}
	accounts, err := lockAccounts(ctx, tx, l.a, l.b)
	if err != nil {
		return Link{}, err
	}
	if l, err = scanLink(tx.QueryRow(ctx, `SELECT `+linkCols+` FROM ownesto_links l WHERE l.id=$1 FOR UPDATE`, id)); err != nil {
		return Link{}, err
	}
	a, b := accounts[l.a], accounts[l.b]
	reported := l.State == "SUSPENDED" && l.suspended == "REPORT"
	if !reported && l.Sharing != "HELD" || l.State == "REVOKED" {
		return Link{}, apperrors.Conflict("NOTHING_TO_REVIEW", "This link has no open question.")
	}
	r, err := scanRequest(tx.QueryRow(ctx, `SELECT `+requestCols+` FROM ownesto_link_requests r WHERE r.id=$1`, l.request))
	if err != nil {
		return Link{}, err
	}
	if in.Decision == "END" {
		if err = g.record(ctx, tx, entry{request: r, link: &l, action: "REVIEWED", staff: &actor.ID, reason: in.Reason}); err != nil {
			return Link{}, err
		}
		l, err = g.move(ctx, tx, l, "REVOKED", "", in.Reason, nil, nil, both(a, b))
		return l.view(a, b), err
	}
	set, action := `sharing='OPEN'`, "SHARING_OPENED"
	if reported {
		set, action = `cleared_at=$2`, "REVIEWED"
	}
	if l, err = scanLink(tx.QueryRow(ctx, `UPDATE ownesto_links l SET `+set+`,updated_at=$2,version=version+1 WHERE l.id=$1 RETURNING `+linkCols, id, g.now())); err != nil {
		return Link{}, err
	}
	return l.view(a, b), g.record(ctx, tx, entry{request: r, link: &l, action: action, staff: &actor.ID, reason: in.Reason})
}
