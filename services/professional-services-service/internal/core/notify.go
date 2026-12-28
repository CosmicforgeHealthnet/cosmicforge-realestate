package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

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
	Data      map[string]string // opaque push data for the deep link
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
	if len(m.Data) > 0 {
		body["data"] = m.Data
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
	if !e.reachable.allow(r.Name, e.RT.Now()) {
		return Unavailable(r.Name)
	}
	err := r.Client.Do(ctx, httpx.Request{Method: r.Method, Path: r.Path, Body: r.Body, IdempotencyKey: r.Key}, &env)
	e.reachable.saw(r.Name, silent(ctx, err), e.RT.Now())
	return err
}

// silent reports that a service gave no answer, as opposed to a refusal.
func silent(ctx context.Context, err error) bool {
	var remote *httpx.RemoteError
	if err == nil || ctx.Err() == context.Canceled {
		return false
	}
	return !errors.As(err, &remote) || remote.Status >= 502 && remote.Status <= 504
}

// breaker stops calling a service that has stopped answering, so waiting
// requests do not use up this service too. It lets calls through again after
// a short rest. A state is never guessed from it: callers get a 503.
type breaker struct {
	mu   sync.Mutex
	seen map[string]*silence
}

type silence struct {
	count int
	until time.Time
}

const (
	silentCalls = 10
	restTime    = 10 * time.Second
)

func (b *breaker) allow(name string, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.seen[name]
	return s == nil || !now.Before(s.until)
}

func (b *breaker) saw(name string, silent bool, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !silent {
		delete(b.seen, name)
		return
	}
	if b.seen == nil {
		b.seen = map[string]*silence{}
	}
	s := b.seen[name]
	if s == nil {
		s = &silence{}
		b.seen[name] = s
	}
	if s.count++; s.count >= silentCalls {
		s.until = now.Add(restTime)
	}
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

// Mandatory kinds concern safety, a licence or a restriction. Nobody can
// mute them.
var Mandatory = []string{"SAFETY", "RESTRICTION", "CREDENTIAL"}

type delivery struct {
	off   map[string]bool
	until time.Time
}

// plan applies the recipient's own preferences.
func (c *C) plan(account *ids.ID, kind string, urgent bool) (delivery, error) {
	d := delivery{off: map[string]bool{}}
	if account == nil || urgent || slices.Contains(Mandatory, kind) {
		return d, nil
	}
	var push, email, muted bool
	var from, to, zone string
	found, err := c.Scan([]any{&push, &email, &muted, &from, &to, &zone}, `SELECT p.push,p.email,$2=ANY(p.muted),p.quiet_from,p.quiet_to,a.timezone FROM account_preferences p JOIN domain_accounts a ON a.id=p.account_id WHERE p.account_id=$1`, *account, kind)
	if err != nil || !found {
		return d, err
	}
	d.off["PUSH"], d.off["EMAIL"] = muted || !push, muted || !email
	loc, lerr := time.LoadLocation(zone)
	if from == "" || lerr != nil || muted {
		return d, nil
	}
	now := time.Now().In(loc)
	clock := now.Format("15:04")
	if from <= to && clock >= from && clock < to || from > to && (clock >= from || clock < to) {
		end, _ := time.ParseInLocation("2006-01-02 15:04", now.Format(time.DateOnly)+" "+to, loc)
		if !end.After(now) {
			end = end.AddDate(0, 0, 1)
		}
		d.until = end
	}
	return d, nil
}

// ReadDeliveries asks notification-service what became of accepted notices.
func (e *Env) ReadDeliveries(ctx context.Context) error {
	if e.Notification == nil {
		return nil
	}
	c := &C{Context: ctx, E: e}
	type sent struct {
		ID           ids.ID `json:"id"`
		Notification ids.ID `json:"notification_id"`
	}
	list, err := All[sent](c, `notices WHERE state='ACCEPTED' AND notification_id IS NOT NULL AND delivery NOT IN ('DELIVERED','FAILED','SUPPRESSED') AND created_at>now()-interval '7 days' AND (delivery_checked_at IS NULL OR delivery_checked_at<now()-interval '10 minutes') ORDER BY delivery_checked_at NULLS FIRST LIMIT 50`)
	for _, n := range list {
		var v struct {
			Deliveries []struct {
				Channel string `json:"channel"`
				Status  string `json:"status"`
			} `json:"deliveries"`
			Suppressed []json.RawMessage `json:"suppressed"`
		}
		if cerr := e.Call(ctx, Remote{Client: e.Notification, Name: "The Notification Service", Method: http.MethodGet, Path: "/internal/v1/notifications/" + n.Notification.String()}, &v); cerr != nil {
			e.RT.Log.Warn("delivery not read", "notice_id", n.ID, "error", cerr)
			return nil
		}
		result := "SENDING"
		failed := 0
		for _, d := range v.Deliveries {
			switch d.Status {
			case "SENT":
				result = "DELIVERED"
			case "FAILED_FINAL":
				failed++
			}
		}
		switch {
		case result == "DELIVERED":
		case len(v.Deliveries) == 0 && len(v.Suppressed) > 0:
			result = "SUPPRESSED"
		case len(v.Deliveries) > 0 && failed == len(v.Deliveries):
			result = "FAILED"
		}
		if _, err = c.Exec(`UPDATE notices SET delivery=$2,delivery_checked_at=now() WHERE id=$1`, n.ID, result); err != nil {
			return err
		}
	}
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
		Account   *ids.ID         `json:"account_id"`
		Kind      string          `json:"kind"`
		Urgent    bool            `json:"urgent"`
		ID        ids.ID          `json:"id"`
		Domain    platform.Domain `json:"recipient_domain"`
		Recipient ids.ID          `json:"recipient_id"`
		Email     string          `json:"email"`
		Title     string          `json:"title"`
		Message   string          `json:"message"`
		LinkType  string          `json:"link_type"`
		Link      *ids.ID         `json:"link_id"`
		Attempts  int             `json:"attempts"`
	}
	list, err := All[due](c, `notices WHERE state='PENDING' AND next_attempt_at<=now() ORDER BY urgent DESC,next_attempt_at LIMIT 100`)
	for _, n := range list {
		plan, perr := c.plan(n.Account, n.Kind, n.Urgent)
		if perr != nil {
			return perr
		}
		if !plan.until.IsZero() {
			if _, err = c.Exec(`UPDATE notices SET next_attempt_at=$2 WHERE id=$1`, n.ID, plan.until); err != nil {
				return err
			}
			continue
		}
		channels := []string{"PUSH"}
		if n.Email != "" {
			channels = []string{"EMAIL"}
			if n.Recipient != n.ID {
				channels = []string{"PUSH", "EMAIL"}
			}
		}
		channels = slices.DeleteFunc(channels, func(s string) bool { return plan.off[s] })
		if len(channels) == 0 { // it stays in the inbox
			if _, err = c.Exec(`UPDATE notices SET state='MUTED' WHERE id=$1`, n.ID); err != nil {
				return err
			}
			continue
		}
		if !slices.Contains(channels, "EMAIL") {
			n.Email = ""
		}
		template := "activity.generic_update"
		if slices.Contains(Mandatory, n.Kind) {
			template = "professional.mandatory_notice"
		} else if n.Domain != platform.DomainProfessionalServices {
			template = "professional.client_update"
		}
		var data map[string]string
		if n.Link != nil {
			data = map[string]string{"link_type": n.LinkType, "link_id": n.Link.String()}
		}
		id, serr := e.Send(ctx, Message{Domain: n.Domain, Recipient: n.Recipient, Template: template, Data: data, Channels: channels, Variables: map[string]string{"title": n.Title, "message": n.Message}, Email: n.Email, Key: "ps-notice:" + n.ID.String()})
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
