// Package ownesto is the one registry of Ownesto IDs and of the voluntary
// links between accounts of the five applications.
//
// An Ownesto ID names one account of one application. It is public and
// permanent. It signs nobody in and proves nothing about a person or a
// property. A link says only that two accounts agreed, each in its own
// signed-in application, to share named things; it never merges them.
package ownesto

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/outbox"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Alphabet leaves out 0, 1, I and O, which are misread.
const (
	Alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	Length   = 10
	// allocationTries bounds the search for a free identifier. With 32^10
	// possible values a single collision is already remarkable.
	allocationTries = 8
)

// Account states.
const (
	Active    = "ACTIVE"
	Suspended = "SUSPENDED"
	Retired   = "RETIRED"
)

// Events published on the verification stream, with opaque references only.
const (
	EventAssigned  = "verification.ownesto_id_assigned.v1"
	EventRetired   = "verification.ownesto_id_retired.v1"
	EventApproved  = "verification.account_link_approved.v1"
	EventSuspended = "verification.account_link_suspended.v1"
	EventRestored  = "verification.account_link_restored.v1"
	EventRevoked   = "verification.account_link_revoked.v1"
)

// products binds a calling service to the only application it speaks for.
var products = map[platform.Service]platform.Domain{
	platform.MarketplaceService:          platform.DomainMarketplace,
	platform.PropertyOperationsService:   platform.DomainPropertyOperations,
	platform.PropertyManagerService:      platform.DomainPropertyManager,
	platform.ProfessionalServicesService: platform.DomainProfessionalServices,
	platform.ArtisanService:              platform.DomainArtisan,
}

// Callers are the services that may use the registry for their accounts.
func Callers() []platform.Service {
	out := make([]platform.Service, 0, len(products))
	for s := range products {
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

func knownProduct(d platform.Domain) bool {
	for _, p := range products {
		if p == d {
			return true
		}
	}
	return false
}

// Registry is the application service.
type Registry struct {
	pool   *pgxpool.Pool
	outbox *outbox.Store
	audit  *audit.Recorder
	// key makes the digests of contact points and names. Without it accounts
	// are still numbered and linked by identifier.
	key []byte
	now func() time.Time
	log *slog.Logger
	// newID is replaced by tests that force a collision.
	newID func() (string, error)
}

// New wires the registry. key may be empty; lookup by contact is then off.
func New(pool *pgxpool.Pool, ob *outbox.Store, key []byte, now func() time.Time, log *slog.Logger) *Registry {
	if now == nil {
		now = time.Now
	}
	return &Registry{pool: pool, outbox: ob, audit: audit.NewRecorder(string(platform.VerificationService)), key: key,
		now: func() time.Time { return now().UTC().Truncate(time.Microsecond) }, log: log, newID: Generate}
}

// SetGenerator replaces the source of identifiers (tests of collisions).
func (g *Registry) SetGenerator(f func() (string, error)) { g.newID = f }

// Generate draws one identifier with at least one letter and one digit.
func Generate() (string, error) {
	size := big.NewInt(int64(len(Alphabet)))
	for {
		b := make([]byte, Length)
		for i := range b {
			n, err := rand.Int(rand.Reader, size)
			if err != nil {
				return "", err
			}
			b[i] = Alphabet[n.Int64()]
		}
		if s := string(b); strings.ContainsAny(s, "23456789") && strings.ContainsAny(s, "ABCDEFGHJKLMNPQRSTUVWXYZ") {
			return s, nil
		}
	}
}

var idForm = regexp.MustCompile(`^[A-HJ-NP-Z2-9]{10}$`)

// ParseID accepts what a person typed. Separators, lookalikes from other
// alphabets and the letters left out are refused.
func ParseID(s string) (string, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	return s, idForm.MatchString(s) && strings.ContainsAny(s, "23456789") && strings.ContainsAny(s, "ABCDEFGHJKLMNPQRSTUVWXYZ")
}

func (g *Registry) digest(kind, value string) string {
	return security.HMACSHA256Hex(g.key, []byte("ownesto:"+kind+":"+value))
}

func (g *Registry) tx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx) error) error {
	return database.WithTx(ctx, g.pool, database.TxOptions{}, fn)
}

// Subject is what an application says about one of its accounts. Only
// confirmed contact points are handed over; they are kept as digests.
type Subject struct {
	Revision int64  `json:"revision"`
	State    string `json:"state"`
	Name     string `json:"display_name"`
	Email    string `json:"email,omitempty"`
	Phone    string `json:"phone,omitempty"`
	// Identity names the account of the identity case when it is kept under
	// another service identity.
	Identity *Identity `json:"identity,omitempty"`
}

// Identity is a reference to the subject of an identity case.
type Identity struct {
	Domain platform.Domain `json:"domain"`
	ID     ids.ID          `json:"id"`
}

// Account is the public part of an entry.
type Account struct {
	Ref       ids.ID          `json:"-"`
	Product   platform.Domain `json:"product"`
	Subject   ids.ID          `json:"subject_id"`
	OwnestoID string          `json:"ownesto_id"`
	State     string          `json:"state"`
	Revision  int64           `json:"revision"`
	CreatedAt time.Time       `json:"assigned_at"`
	masked    string
	names     []string
	identity  Identity
}

const accountCols = `ref_id,product,subject_id,ownesto_id,state,revision,created_at,masked_name,name_digests,identity_domain,identity_subject`

func scanAccount(row pgx.Row) (a Account, err error) {
	err = row.Scan(&a.Ref, &a.Product, &a.Subject, &a.OwnestoID, &a.State, &a.Revision, &a.CreatedAt, &a.masked, &a.names, &a.identity.Domain, &a.identity.ID)
	return a, err
}

var errUnknownAccount = apperrors.NotFound("OWNESTO_ID_PENDING", "This account has no Ownesto ID yet. Try again shortly.")

// Sync records an account and gives it its identifier. Repeating it, in any
// order and from any number of workers, always answers with the same one.
func (g *Registry) Sync(ctx context.Context, caller platform.Service, subject ids.ID, in Subject) (Account, error) {
	product, ok := products[caller]
	if !ok {
		return Account{}, apperrors.PermissionDenied("This service keeps no Ownesto accounts.")
	}
	if subject.ValidateV7() != nil || in.Revision < 1 || len(in.Name) > 400 || in.State != Active && in.State != Suspended && in.State != Retired {
		return Account{}, apperrors.InvalidRequest("subject_id, revision and state are required.")
	}
	identity := Identity{Domain: product, ID: subject}
	if in.Identity != nil {
		if product != platform.DomainPropertyOperations || in.Identity.Domain != platform.DomainIndividualOwner || in.Identity.ID.ValidateV7() != nil {
			return Account{}, apperrors.InvalidRequest("identity may only name the person of a Property Operations account.")
		}
		identity = *in.Identity
	}
	row := g.describe(in)
	var out Account
	err := g.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		a, err := scanAccount(tx.QueryRow(ctx, `SELECT `+accountCols+` FROM ownesto_accounts WHERE product=$1 AND subject_id=$2 FOR UPDATE`, product, subject))
		if errors.Is(err, pgx.ErrNoRows) {
			if a, err = g.allocate(ctx, tx, product, subject, identity, in, row); err != nil {
				return err
			}
			// Two workers may arrive together; the second finds the entry of the
			// first and goes on to compare revisions.
		}
		if err != nil {
			return err
		}
		if out = a; a.State == Retired || a.Revision >= in.Revision {
			return nil // already known, or older than what is known
		}
		now := g.now()
		out.Revision, out.State = in.Revision, in.State
		_, err = tx.Exec(ctx, `UPDATE ownesto_accounts SET revision=$2,state=$3,masked_name=$4,name_digests=$5,email_digest=$6,phone_digest=$7,identity_domain=$8,identity_subject=$9,updated_at=$10,
			retired_at=CASE WHEN $3='RETIRED' THEN $10::timestamptz END WHERE ref_id=$1`, a.Ref, in.Revision, in.State, row.masked, row.names, row.email, row.phone, identity.Domain, identity.ID, now)
		if err != nil || a.State == in.State {
			return err
		}
		if _, err = g.audit.Record(ctx, tx, audit.Event{Action: "ownesto.account_state", TargetType: "ownesto_account", TargetID: a.Ref, ActorType: audit.ActorSystem, Changes: map[string]any{"from": a.State, "to": in.State}}); err != nil {
			return err
		}
		if in.State == Retired {
			if err = g.publish(ctx, tx, EventRetired, "ownesto_account", a.Ref, map[string]any{"product": product, "subject_id": subject, "ownesto_id": a.OwnestoID, "revision": in.Revision}); err != nil {
				return err
			}
		}
		return g.accountChanged(ctx, tx, out)
	})
	return out, err
}

type described struct {
	masked       string
	names        []string
	email, phone *string
}

func (g *Registry) describe(in Subject) described {
	d := described{names: []string{}}
	if in.State == Retired {
		return d
	}
	d.masked = mask(in.Name)
	if len(g.key) == 0 {
		return d
	}
	for _, n := range strings.FieldsFunc(strings.ToLower(in.Name), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len([]rune(n)) > 1 {
			d.names = append(d.names, g.digest("name", n))
		}
	}
	slices.Sort(d.names)
	d.names = slices.Compact(d.names)
	if in.Email != "" {
		v := g.digest("EMAIL", strings.ToLower(strings.TrimSpace(in.Email)))
		d.email = &v
	}
	if in.Phone != "" {
		v := g.digest("PHONE", strings.TrimSpace(in.Phone))
		d.phone = &v
	}
	return d
}

// mask keeps the first letter of up to three names: enough to recognise a
// person one knows, too little to learn a name.
func mask(name string) string {
	var out []string
	for _, f := range strings.Fields(name) {
		if r := []rune(f)[0]; unicode.IsLetter(r) && len(out) < 3 {
			out = append(out, string(unicode.ToUpper(r))+"***")
		}
	}
	return strings.Join(out, " ")
}

// allocate takes the first free identifier, or the entry that another worker
// made for the same account in the meantime.
func (g *Registry) allocate(ctx context.Context, tx pgx.Tx, product platform.Domain, subject ids.ID, identity Identity, in Subject, row described) (Account, error) {
	now := g.now()
	for range allocationTries {
		id, err := g.newID()
		if err != nil {
			return Account{}, err
		}
		a, err := scanAccount(tx.QueryRow(ctx, `INSERT INTO ownesto_accounts(ref_id,product,subject_id,ownesto_id,state,masked_name,name_digests,email_digest,phone_digest,identity_domain,identity_subject,revision,created_at,updated_at,retired_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$13,CASE WHEN $5='RETIRED' THEN $13::timestamptz END) ON CONFLICT DO NOTHING RETURNING `+accountCols,
			ids.New(), product, subject, id, in.State, row.masked, row.names, row.email, row.phone, identity.Domain, identity.ID, in.Revision, now))
		if err == nil {
			if _, err = g.audit.Record(ctx, tx, audit.Event{Action: "ownesto.id_assigned", TargetType: "ownesto_account", TargetID: a.Ref, ActorType: audit.ActorSystem, Metadata: map[string]any{"product": string(product), "subject_id": subject}}); err != nil {
				return a, err
			}
			return a, g.publish(ctx, tx, EventAssigned, "ownesto_account", a.Ref, map[string]any{"product": product, "subject_id": subject, "ownesto_id": a.OwnestoID, "revision": in.Revision})
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return a, err
		}
		a, err = scanAccount(tx.QueryRow(ctx, `SELECT `+accountCols+` FROM ownesto_accounts WHERE product=$1 AND subject_id=$2 FOR UPDATE`, product, subject))
		if !errors.Is(err, pgx.ErrNoRows) {
			return a, err
		}
		g.log.WarnContext(ctx, "Ownesto ID was already taken; drawing another", "product", product)
	}
	g.log.ErrorContext(ctx, "no free Ownesto ID after repeated tries", "product", product)
	return Account{}, apperrors.New(http.StatusServiceUnavailable, "OWNESTO_ID_EXHAUSTED", "No Ownesto ID could be assigned. The operators have been told.")
}

func (g *Registry) publish(ctx context.Context, tx pgx.Tx, event, aggregate string, id ids.ID, payload any) error {
	e, err := events.New(ctx, platform.VerificationService, event, aggregate, id, payload)
	if err != nil {
		return err
	}
	return g.outbox.Add(ctx, tx, e)
}

// own finds the entry of an account of the calling service.
func (g *Registry) own(ctx context.Context, q database.Querier, caller platform.Service, subject ids.ID) (Account, error) {
	a, err := scanAccount(q.QueryRow(ctx, `SELECT `+accountCols+` FROM ownesto_accounts WHERE product=$1 AND subject_id=$2`, products[caller], subject))
	if errors.Is(err, pgx.ErrNoRows) {
		err = errUnknownAccount
	}
	return a, err
}

// Get reads the entry of an account of the calling service.
func (g *Registry) Get(ctx context.Context, caller platform.Service, subject ids.ID) (Account, error) {
	return g.own(ctx, g.pool, caller, subject)
}

// verified reports whether the person of an account has a current identity check.
func (g *Registry) verified(ctx context.Context, q database.Querier, a Account) (ok bool, err error) {
	err = q.QueryRow(ctx, `SELECT EXISTS(SELECT FROM verification_cases WHERE verification_type='IDENTITY' AND subject_type='USER' AND subject_domain=$1 AND subject_id=$2 AND status='VERIFIED' AND expires_at>$3)`,
		a.identity.Domain, a.identity.ID, g.now()).Scan(&ok)
	return ok, err
}
