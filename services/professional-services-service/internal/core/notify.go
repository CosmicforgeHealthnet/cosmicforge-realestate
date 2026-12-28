package core

import (
	"context"
	"errors"
	"net/http"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// Message is one request to notification-service, which owns delivery,
// preferences and provider state. Acceptance there is not delivery.
type Message struct {
	Domain    platform.Domain
	Recipient ids.ID
	Template  string
	Channels  []string
	Variables map[string]string
	Email     string
	Key       string
}

// Rejected reports a definite refusal that the same request cannot fix;
// anything else is an outage or an unknown outcome and is retried with the
// same key.
func Rejected(err error) bool {
	var re *httpx.RemoteError
	return errors.As(err, &re) && re.Status >= 400 && re.Status < 500 && re.Status != 408 && re.Status != 429 && re.Code != "IDEMPOTENCY_IN_PROGRESS"
}

// ErrNoNotification means NOTIFICATION_SERVICE_URL is not configured.
var ErrNoNotification = errors.New("notification-service is not configured")

// Send submits m and returns the notification id.
func (e *Env) Send(ctx context.Context, m Message) (ids.ID, error) {
	if e.Notification == nil {
		return ids.Nil, ErrNoNotification
	}
	body := map[string]any{"recipient": map[string]any{"recipient_domain": m.Domain, "recipient_id": m.Recipient}, "template_key": m.Template, "channels": m.Channels, "variables": m.Variables, "caller_reference": m.Key}
	if m.Email != "" {
		body["destinations"] = map[string]any{"email": m.Email}
	}
	var out struct {
		Data struct {
			ID ids.ID `json:"notification_id"`
		} `json:"data"`
	}
	err := e.Notification.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/notifications", Body: body, IdempotencyKey: m.Key}, &out)
	return out.Data.ID, err
}

// Remote is one signed call to another service.
type Remote struct {
	Client *httpx.Client
	Name   string
	Method string
	Path   string
	Key    string
	Body   any
	Actor  ids.ID // delegated professional account
	Org    ids.ID // delegated organisation (the firm, for firm wallets)
}

// Call executes a signed call and decodes its data object. Unavailable
// dependencies answer 503; they are never replaced by a simulated result.
func (e *Env) Call(ctx context.Context, r Remote, out any) error {
	if r.Client == nil {
		return Unavailable(r.Name)
	}
	// The signer derives the delegation from the context, never from headers.
	v := requestcontext.From(ctx)
	v.OrganizationID, v.Actor = r.Org, requestcontext.Actor{}
	if !r.Actor.IsZero() {
		v.Actor = requestcontext.Actor{Domain: string(platform.DomainProfessionalServices), ID: r.Actor}
	}
	ctx = requestcontext.With(ctx, v)
	env := struct {
		Data any `json:"data"`
	}{Data: out}
	return r.Client.Do(ctx, httpx.Request{Method: r.Method, Path: r.Path, Body: r.Body, IdempotencyKey: r.Key}, &env)
}

// Notice is an in-app message that notification-service also delivers.
// Titles and messages are shown on lock screens and sent by email: they name
// the kind of work, never evidence, amounts of others or private parties.
type Notice struct {
	Kind      string
	Account   ids.ID // professional recipient
	Domain    platform.Domain
	Recipient ids.ID // recipient in another domain
	Email     string // external recipient without an account
	Title     string
	Message   string
	LinkType  string
	Link      ids.ID
	Dedupe    string
	Urgent    bool
	Workspace ids.ID
}

// Notify stores n in the current transaction; the worker delivers it once.
func (c *C) Notify(n Notice) error {
	id := ids.New()
	var account, link, workspace *ids.ID
	domain, recipient := n.Domain, n.Recipient
	if domain == "" {
		domain = platform.DomainProfessionalServices
	}
	if n.Account.IsZero() && n.Email != "" {
		if _, err := c.Scan([]any{&n.Account}, `SELECT id FROM domain_accounts WHERE email=$1 AND status='ACTIVE'`, n.Email); err != nil {
			return err
		}
	}
	if n.Account.IsZero() && n.Domain == platform.DomainProfessionalServices {
		n.Account = n.Recipient // a client who is a professional too
	}
	if !n.Account.IsZero() {
		account, recipient, domain = &n.Account, n.Account, platform.DomainProfessionalServices
		if n.Email == "" {
			if _, err := c.Scan([]any{&n.Email}, `SELECT email FROM domain_accounts WHERE id=$1`, n.Account); err != nil {
				return err
			}
		}
	}
	if recipient.IsZero() {
		recipient = id
	}
	if !n.Link.IsZero() {
		link = &n.Link
	}
	if !n.Workspace.IsZero() {
		workspace = &n.Workspace
	}
	_, err := c.Exec(`INSERT INTO notices(id,account_id,workspace_id,recipient_domain,recipient_id,email,kind,urgent,title,message,link_type,link_id,dedupe_key) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) ON CONFLICT (dedupe_key) DO NOTHING`,
		id, account, workspace, domain, recipient, n.Email, n.Kind, n.Urgent, n.Title, n.Message, n.LinkType, link, n.Dedupe)
	return err
}

// DeliverNotices submits due notices. An outage keeps them queued; only a
// definite refusal fails them.
func (e *Env) DeliverNotices(ctx context.Context) error {
	if e.Notification == nil {
		return nil
	}
	c := &C{Context: ctx, E: e}
	type due struct {
		ID        ids.ID          `json:"id"`
		Domain    platform.Domain `json:"recipient_domain"`
		Recipient ids.ID          `json:"recipient_id"`
		Email     string          `json:"email"`
		Title     string          `json:"title"`
		Message   string          `json:"message"`
		Attempts  int             `json:"attempts"`
	}
	list, err := All[due](c, `notices WHERE state='PENDING' AND next_attempt_at<=now() ORDER BY urgent DESC,next_attempt_at LIMIT 100`)
	for _, n := range list {
		channels := []string{"PUSH"}
		if n.Email != "" {
			channels = []string{"EMAIL"}
			if n.Recipient != n.ID {
				channels = []string{"PUSH", "EMAIL"}
			}
		}
		id, serr := e.Send(ctx, Message{Domain: n.Domain, Recipient: n.Recipient, Template: "activity.generic_update", Channels: channels, Variables: map[string]string{"title": n.Title, "message": n.Message}, Email: n.Email, Key: "ps-notice:" + n.ID.String()})
		state := "ACCEPTED"
		if serr != nil {
			if state = "PENDING"; Rejected(serr) || n.Attempts >= 20 {
				state = "FAILED"
			}
			e.RT.Log.Warn("notice not accepted", "notice_id", n.ID, "state", state, "error", serr)
		}
		if _, err = c.Exec(`UPDATE notices SET state=$2,notification_id=nullif($3,'00000000-0000-0000-0000-000000000000'::uuid),attempts=attempts+1,next_attempt_at=now()+least(attempts+1,30)*interval '1 minute' WHERE id=$1`, n.ID, state, id); err != nil {
			return err
		}
	}
	return err
}
