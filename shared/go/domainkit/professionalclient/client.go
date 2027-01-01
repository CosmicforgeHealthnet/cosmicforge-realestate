// Package professionalclient lets a service offer Professional Services to
// its own signed-in users. The user's service proves who the user is and
// whether they may act for an organisation; Professional Services owns the
// work and checks every step again; Payment alone holds money.
package professionalclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/professionalpay"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Kind is the authority that a step needs in the user's own service.
type Kind int

// Kinds of steps, from reading a public list to paying.
const (
	Discover Kind = iota // find a listed service
	Read                 // read own work
	Write                // ask, answer or arrange
	Commit               // bind the client to a contract or an amount
	Pay                  // start or finish a payment
)

// Operation is one route under /professionals of Professional Services.
type Operation struct {
	Method, Path string
	Kind         Kind
	Summary      string
}

// Party is the user, proven by the user's own service.
type Party struct {
	Domain       platform.Domain
	Account      ids.ID
	Organization ids.ID
	Email        string
}

func (p Party) context(ctx context.Context) context.Context {
	ctx = requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(p.Domain), ID: p.Account})
	if !p.Organization.IsZero() {
		ctx = requestcontext.WithOrganization(ctx, p.Organization)
	}
	return ctx
}

// Wallet says how the party is registered as a payer at Payment.
type Wallet struct {
	Role        string // CUSTOMER, OWNER, CORPORATE_OWNER, MANAGER, …
	PayerType   string // CUSTOMER, OWNER, BUSINESS, …
	Kind        string // PERSON or ORGANIZATION
	LegalEntity string
	Reference   string
	Holder      ids.ID
	// Bare calls carry no person: the wallet belongs to the organisation.
	Bare bool
}

// Caller is a signed client of Professional Services.
type Caller interface {
	Do(ctx context.Context, req httpx.Request, out any) error
}

// Gateway serves the routes of one user service.
type Gateway struct {
	Professionals Caller
	Payment       *httpx.Client
	Now           func() time.Time
	// Authorize identifies the user and checks the authority for a step. It
	// is not asked for Discover.
	Authorize func(r *http.Request, k Kind) (Party, error)
	// ManagedProperty verifies the principal's current authority for a
	// manager-originated enquiry. Only Property Operations installs this.
	ManagedProperty func(r *http.Request, p Party, assignment ids.ID, kind Kind) (ids.ID, error)
	// Bind may complete or refuse a body with facts of the user's service.
	Bind func(r *http.Request, o Operation, body []byte) ([]byte, error)
	// Wallet names the payer. Nil means that this service does not pay.
	Wallet func(p Party) (Wallet, error)
}

// Claims are the records of the user's service that new work is about. Bind
// must prove the user's authority over each before the body goes on:
// Professional Services takes them as proven.
type Claims struct {
	Property *ids.ID `json:"property_ref"`
	Project  *ids.ID `json:"project_ref"`
	Sale     *ids.ID `json:"sale_ref"`
	Role     string  `json:"party_role"`
}

// Claimed reads the claims of a request or tender; other bodies have none.
func Claimed(o Operation, body []byte) (c Claims, err error) {
	if o.Method == http.MethodPost && slices.Contains([]string{"/requests", "/tenders", "/tenders/{id}/terms"}, o.Path) && json.Unmarshal(body, &c) != nil {
		err = apperrors.InvalidRequest("Send a JSON object with valid references.")
	}
	return c, err
}

// About reports whether two references may name the same record.
func About(a, b *ids.ID) bool { return a == nil || b == nil || *a == *b }

const maxBody = 1 << 20

type envelope struct {
	Data json.RawMessage `json:"data"`
}

// Mount registers the discovery routes, or all others, below the router.
func (g Gateway) Mount(r chi.Router, discovery bool) {
	for _, o := range Operations {
		if (o.Kind == Discover) != discovery {
			continue
		}
		r.Method(o.Method, o.Path, g.Handler(o))
	}
	if !discovery && g.Wallet != nil {
		r.Post("/charges/{id}/pay", g.pay)
		r.Post("/charges/{id}/sync-payment", g.sync)
	}
}

func fail(w http.ResponseWriter, r *http.Request, err error) { httpx.WriteError(w, r, err) }

// upstream turns a dependency's answer into the caller's own error.
func upstream(err error) error {
	var known *apperrors.Error
	if errors.As(err, &known) {
		return err
	}
	return httpx.ToAppError(err)
}

func path(r *http.Request, pattern string) (string, error) {
	for _, part := range strings.Split(pattern, "/") {
		if !strings.HasPrefix(part, "{") {
			continue
		}
		v := chi.URLParam(r, strings.Trim(part, "{}"))
		if part == "{section}" {
			if v == "" || strings.Trim(v, "abcdefghijklmnopqrstuvwxyz_-") != "" {
				return "", apperrors.InvalidRequest("A section name is required.")
			}
		} else if _, err := ids.ParseV7(v); err != nil {
			return "", apperrors.InvalidRequest("A valid identifier is required.")
		}
		pattern = strings.Replace(pattern, part, v, 1)
	}
	return "/internal/v1/professionals" + pattern, nil
}

// key keeps two users with the same key apart.
func key(p Party, r *http.Request) (string, error) {
	raw := r.Header.Get("Idempotency-Key")
	if raw == "" || len(raw) > 200 {
		return "", apperrors.InvalidRequest("An Idempotency-Key header of at most 200 characters is required.")
	}
	return "client-" + security.SHA256Hex([]byte(string(p.Domain)+":"+p.Organization.String()+":"+p.Account.String()+":"+raw)), nil
}

// Handler serves one operation; its path parameters keep their names.
func (g Gateway) Handler(o Operation) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if g.Professionals == nil {
			fail(w, r, apperrors.Unavailable("Professional services are not configured."))
			return
		}
		to, err := path(r, o.Path)
		if err != nil {
			fail(w, r, err)
			return
		}
		ctx, req := r.Context(), httpx.Request{Method: o.Method, Path: to, Query: r.URL.Query()}
		var p Party
		if o.Kind != Discover {
			if p, err = g.Authorize(r, o.Kind); err != nil {
				fail(w, r, err)
				return
			}
			ctx = p.context(ctx)
		}
		if req.Query.Has("manager_assignment_id") {
			q := req.Query
			id, parseErr := ids.ParseV7(q.Get("manager_assignment_id"))
			read := o.Method == http.MethodGet && (o.Path == "/requests" || o.Path == "/requests/{id}")
			accept := o.Method == http.MethodPost && o.Path == "/quotes/{id}/accept"
			if g.ManagedProperty == nil || !read && !accept || len(q["manager_assignment_id"]) != 1 || parseErr != nil {
				fail(w, r, apperrors.InvalidRequest("Choose a valid manager assignment for this request."))
				return
			}
			property, checkErr := g.ManagedProperty(r, p, id, o.Kind)
			if checkErr != nil {
				fail(w, r, checkErr)
				return
			}
			if property.IsZero() {
				fail(w, r, apperrors.PermissionDenied("This assignment has no property."))
				return
			}
			q.Del("manager_assignment_id")
			req.Path = "/internal/v1/managed-professional-requests/" + id.String() + "/" + property.String() + strings.TrimPrefix(to, "/internal/v1/professionals")
		}
		if o.Method != http.MethodGet {
			req.Query = nil
			if req.IdempotencyKey, err = key(p, r); err != nil {
				fail(w, r, err)
				return
			}
			raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
			if err != nil || len(raw) > 0 && !json.Valid(raw) {
				fail(w, r, apperrors.InvalidRequest("Send a JSON object."))
				return
			}
			if g.Bind != nil {
				if raw, err = g.Bind(r, o, raw); err != nil {
					fail(w, r, err)
					return
				}
			}
			if len(raw) > 0 {
				req.Body = json.RawMessage(raw)
			}
		}
		var out envelope
		if err = g.Professionals.Do(ctx, req, &out); err != nil {
			fail(w, r, upstream(err))
			return
		}
		httpx.WriteData(w, http.StatusOK, out.Data)
	}
}

func ask[T any](ctx context.Context, c Caller, method, path, key string, body any) (T, error) {
	var out struct{ Data T }
	if c == nil {
		return out.Data, apperrors.Unavailable("Professional services are not configured.")
	}
	err := c.Do(ctx, httpx.Request{Method: method, Path: "/internal/v1" + path, IdempotencyKey: key, Body: body}, &out)
	if err != nil {
		return out.Data, upstream(err)
	}
	return out.Data, nil
}

func (g Gateway) payer(ctx context.Context, p Party, currency string) (professionalpay.Payer, error) {
	w, err := g.Wallet(p)
	if err != nil {
		return professionalpay.Payer{}, err
	}
	if g.Payment == nil {
		return professionalpay.Payer{}, apperrors.Unavailable("Payment is not configured.")
	}
	ctx = p.context(ctx)
	if w.Bare {
		ctx = requestcontext.With(ctx, requestcontext.Values{RequestID: requestcontext.RequestID(ctx), TraceID: requestcontext.TraceID(ctx)})
	}
	got, err := ask[struct {
		ID       ids.ID `json:"wallet_id"`
		Currency string `json:"currency"`
		State    string `json:"state"`
	}](ctx, g.Payment, http.MethodPost, "/wallets/ensure", w.Reference+":"+currency, map[string]any{"domain": p.Domain, "account_id": w.Holder, "role": w.Role, "party_kind": w.Kind, "legal_entity": w.LegalEntity, "currency": currency, "registration_ref": w.Reference})
	if err == nil && (got.ID.ValidateV7() != nil || got.Currency != currency || got.State != "ACTIVE") {
		err = apperrors.Conflict("PAYMENT_CONTEXT_CHANGED", "Your payment wallet cannot be used now.")
	}
	return professionalpay.Payer{Domain: p.Domain, Account: p.Account, Organization: p.Organization, Type: w.PayerType, Wallet: got.ID, Email: p.Email}, err
}

type report struct {
	Intent     ids.ID  `json:"intent_id"`
	Allocation *ids.ID `json:"allocation_id,omitempty"`
	Outcome    string  `json:"outcome"`
}

// tell reports what Payment said. Professional Services reads the money
// back from Payment itself.
func (g Gateway) tell(ctx context.Context, charge ids.ID, in report) (json.RawMessage, error) {
	step := in.Outcome
	if in.Allocation != nil {
		step = in.Allocation.String()
	} else if step == "PENDING" {
		step = ids.New().String() // each look counts
	}
	return ask[json.RawMessage](ctx, g.Professionals, http.MethodPost, "/professionals/charges/"+charge.String()+"/payment", "client-payment-"+charge.String()+"-"+step, in)
}

func (g Gateway) start(w http.ResponseWriter, r *http.Request) (Party, ids.ID, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		fail(w, r, apperrors.InvalidRequest("A valid identifier is required."))
		return Party{}, id, false
	}
	p, err := g.Authorize(r, Pay)
	if err != nil {
		fail(w, r, err)
		return p, id, false
	}
	return p, id, true
}

// pay starts the collection of one charge the client approved. Every key
// derives from the charge, so repeating it returns the same checkout.
func (g Gateway) pay(w http.ResponseWriter, r *http.Request) {
	p, id, ok := g.start(w, r)
	if !ok {
		return
	}
	ctx := p.context(r.Context())
	t, err := ask[professionalpay.Terms](ctx, g.Professionals, http.MethodPost, "/professionals/charges/"+id.String()+"/payment-terms", "client-terms-"+id.String()+"-"+ids.New().String(), nil)
	if err == nil && t.Charge != id {
		err = apperrors.Conflict("PAYMENT_CONTEXT_CHANGED", "The charge changed. Reload it.")
	}
	var out professionalpay.Checkout
	if err == nil {
		var by professionalpay.Payer
		if by, err = g.payer(r.Context(), p, t.Currency); err == nil {
			out, err = professionalpay.Start(ctx, g.Payment, t, by, g.Now())
		}
	}
	if err == nil {
		_, err = g.tell(ctx, id, report{Intent: out.Intent, Outcome: "PENDING"})
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteData(w, http.StatusOK, out)
}

type collection struct {
	professionalpay.Terms
	State  string          `json:"state"`
	Party  ids.ID          `json:"party_id"`
	Org    *ids.ID         `json:"party_org"`
	Domain platform.Domain `json:"party_domain"`
	Intent *ids.ID         `json:"intent_id"`
}

func (c collection) open() bool { return c.State == "COLLECTING" || c.State == "UNKNOWN" }

// settle asks Payment about a started payment and passes the result on.
func (g Gateway) settle(ctx context.Context, p Party, c collection) (string, error) {
	r, err := professionalpay.Sync(ctx, g.Payment, c.Terms, professionalpay.Payer{Domain: p.Domain, Account: p.Account, Organization: p.Organization}, g.Now())
	if err != nil {
		return c.State, err
	}
	in := report{Intent: r.Intent, Outcome: "PENDING"}
	switch {
	case !r.Allocation.IsZero():
		in.Allocation, in.Outcome = &r.Allocation, "ALLOCATED"
	case r.Failed():
		in.Outcome = "FAILED"
	}
	if in.Outcome == "PENDING" {
		return c.State, nil
	}
	raw, err := g.tell(p.context(ctx), c.Charge, in)
	var now struct {
		State string `json:"state"`
	}
	if err == nil {
		err = json.Unmarshal(raw, &now)
	}
	return now.State, err
}

func (g Gateway) sync(w http.ResponseWriter, r *http.Request) {
	p, id, ok := g.start(w, r)
	if !ok {
		return
	}
	c, err := ask[collection](p.context(r.Context()), g.Professionals, http.MethodGet, "/professionals/charges/"+id.String()+"/collection", "", nil)
	state := c.State
	if err == nil && c.open() {
		state, err = g.settle(r.Context(), p, c)
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteData(w, http.StatusOK, map[string]any{"charge_id": id, "state": state, "amount_minor": c.Amount, "currency": c.Currency})
}

// Finish completes payments whose payer closed the app. One that fails is
// tried again on the next run.
func (g Gateway) Finish(ctx context.Context) error {
	if g.Professionals == nil || g.Payment == nil {
		return nil
	}
	page, err := ask[struct{ Items []collection }](ctx, g.Professionals, http.MethodGet, "/professionals/collections", "", nil)
	failed := []error{err}
	for _, c := range page.Items {
		p := Party{Domain: c.Domain, Account: c.Party}
		if c.Org != nil {
			p.Organization = *c.Org
		}
		before := c.State
		if after, err := g.settle(ctx, p, c); err != nil || after == before {
			_, late := g.tell(p.context(ctx), c.Charge, report{Intent: *c.Intent, Outcome: "PENDING"})
			failed = append(failed, err, late)
		}
	}
	return errors.Join(failed...)
}
