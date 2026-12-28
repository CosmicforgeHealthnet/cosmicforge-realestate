package enterprise

import (
	"crypto/subtle"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Header carries an institution's credential: "<client id>.<secret>".
const Header = "X-Institution-Key"

// overlap is how long a replaced secret keeps working.
const overlap = 24 * time.Hour

// Scopes of API credentials. None of them approves or pays anything.
const (
	scopeSubmit = "batch.submit"
	scopeRead   = "portfolio.read"
	scopeExport = "export.read"
)

// APIClient is an institution's system. Its secret is never stored.
type APIClient struct {
	core.Base
	Name          string     `json:"name"`
	PortfolioIDs  []ids.ID   `json:"portfolio_ids"`
	Scopes        []string   `json:"scopes"`
	PerMinute     int        `json:"per_minute"`
	PerDay        int        `json:"per_day"`
	PreviousUntil *time.Time `json:"previous_until"`
	ExpiresAt     time.Time  `json:"expires_at"`
	CreatedBy     ids.ID     `json:"created_by"`
	LastUsedAt    *time.Time `json:"last_used_at"`
	Reason        string     `json:"reason"`
}

// Issued shows a secret once.
type Issued struct {
	APIClient
	Key string `json:"key"`
}

// ClientInput creates a credential.
type ClientInput struct {
	Name         string   `json:"name" schema:"required,min=3,max=100"`
	PortfolioIDs []ids.ID `json:"portfolio_ids" schema:"required,items=100"`
	Scopes       []string `json:"scopes" schema:"required,enum=batch.submit|portfolio.read|export.read,items=3"`
	PerMinute    int      `json:"per_minute" schema:"required,min=1,max=6000"`
	PerDay       int      `json:"per_day" schema:"required,min=1,max=10000000"`
	Days         int      `json:"days" schema:"required,min=1,max=365"`
}

func portfolios(c *core.C, list []ids.ID) error {
	for _, id := range list {
		x, err := core.Own[Portfolio](c, "portfolios", "portfolio", id)
		if err != nil {
			return err
		}
		if x.State != "ACTIVE" {
			return core.Refuse("PORTFOLIO_CLOSED", "The portfolio is closed.")
		}
	}
	return nil
}

func proprietor(c *core.C) error {
	if _, err := admitted(c); err != nil {
		return err
	}
	if !chief(c) {
		return core.Denied("PROPRIETOR_ONLY", "The organisation's representative manages integrations.")
	}
	return nil
}

func secret() (plain, hash string) {
	s := security.RandomToken(32)
	return s, security.SHA256Hex([]byte(s))
}

func createClient(c *core.C, in ClientInput) (Issued, error) {
	var out Issued
	err := c.InTx(func() error {
		if err := proprietor(c); err != nil {
			return err
		}
		if err := portfolios(c, in.PortfolioIDs); err != nil {
			return err
		}
		plain, hash := secret()
		slices.Sort(in.Scopes)
		n := APIClient{Base: c.New("ACTIVE"), Name: in.Name, PortfolioIDs: in.PortfolioIDs, Scopes: slices.Compact(in.Scopes), PerMinute: in.PerMinute, PerDay: in.PerDay, ExpiresAt: c.Now().AddDate(0, 0, in.Days), CreatedBy: c.P.Account}
		if _, err := c.Exec(`INSERT INTO institution_clients(id,workspace_id,name,portfolio_ids,scopes,secret_hash,per_minute,per_day,expires_at,created_by,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'ACTIVE')`, n.ID, n.WorkspaceID, n.Name, n.PortfolioIDs, n.Scopes, hash, n.PerMinute, n.PerDay, n.ExpiresAt, n.CreatedBy); err != nil {
			return err
		}
		x, err := core.Own[APIClient](c, "institution_clients", "credential", n.ID)
		if err != nil {
			return err
		}
		out = Issued{x, x.ID.String() + "." + plain}
		c.Audit("api_client.created", "api_client", x.ID, map[string]any{"scopes": x.Scopes, "portfolio_ids": x.PortfolioIDs, "expires_at": x.ExpiresAt})
		return nil
	})
	return out, err
}

func rotateClient(c *core.C, _ core.None) (Issued, error) {
	var out Issued
	err := c.InTx(func() error {
		if err := proprietor(c); err != nil {
			return err
		}
		x, err := core.Lock[APIClient](c, "institution_clients", "credential", c.ID("id"))
		if err != nil {
			return err
		}
		if x.State != "ACTIVE" || !x.ExpiresAt.After(c.Now()) {
			return core.Refuse("CREDENTIAL_ENDED", "Create a new credential.")
		}
		plain, hash := secret()
		if _, err = c.Exec(`UPDATE institution_clients SET previous_hash=secret_hash,previous_until=$3,secret_hash=$2,version=version+1,updated_at=now() WHERE id=$1`, x.ID, hash, c.Now().Add(overlap)); err != nil {
			return err
		}
		if x, err = core.Own[APIClient](c, "institution_clients", "credential", x.ID); err != nil {
			return err
		}
		out = Issued{x, x.ID.String() + "." + plain}
		c.Audit("api_client.rotated", "api_client", x.ID, nil)
		return nil
	})
	return out, err
}

// revokeClient ends a credential at once. Its unapproved batches are held
// and its running batches stop until a person answers for them.
func revokeClient(c *core.C, in engagements.Reason) (APIClient, error) {
	x, err := core.Lock[APIClient](c, "institution_clients", "credential", c.ID("id"))
	if err != nil {
		return x, err
	}
	if !chief(c) {
		return x, core.Denied("PROPRIETOR_ONLY", "The organisation's representative manages integrations.")
	}
	if x, err = core.Transition[APIClient](c, "institution_clients", x.Base, "REVOKED", core.Set{"reason": in.Reason}); err != nil {
		return x, err
	}
	if _, err = c.Exec(`UPDATE batches SET held=true,reason='CREDENTIAL_REVOKED',version=version+1,updated_at=now() WHERE client_id=$1 AND state IN ('DRAFT','RUNNING')`, x.ID); err != nil {
		return x, err
	}
	c.Audit("api_client.revoked", "api_client", x.ID, map[string]any{"reason": in.Reason})
	return x, nil
}

// Authenticate checks an institution's credential, scope, rate and quota. It
// runs again inside each command's transaction, without counting twice.
func (m *Module) Authenticate(c *core.C) error {
	wrong := apperrors.New(http.StatusUnauthorized, "INVALID_CREDENTIAL", "The API credential is not valid.")
	name, plain, _ := strings.Cut(c.R.Header.Get(Header), ".")
	id, err := ids.ParseV7(name)
	if err != nil || plain == "" {
		return wrong
	}
	var x struct {
		workspace              ids.ID
		scopes                 []string
		hash, previous         string
		until                  *time.Time
		expires                time.Time
		state                  string
		minute, day, now, used int
	}
	found, err := c.Scan([]any{&x.workspace, &x.scopes, &x.hash, &x.previous, &x.until, &x.expires, &x.state, &x.minute, &x.day}, `SELECT workspace_id,scopes,secret_hash,coalesce(previous_hash,''),previous_until,expires_at,state,per_minute,per_day FROM institution_clients WHERE id=$1`, id)
	if err != nil {
		return err
	}
	hash := []byte(security.SHA256Hex([]byte(plain)))
	match := subtle.ConstantTimeCompare(hash, []byte(x.hash)) == 1 || x.until != nil && c.Now().Before(*x.until) && subtle.ConstantTimeCompare(hash, []byte(x.previous)) == 1
	if !found || !match || x.state != "ACTIVE" || !x.expires.After(c.Now()) {
		return wrong
	}
	if ok, err := c.Exists(standing, x.workspace, c.Now()); err != nil {
		return err
	} else if !ok {
		return core.Denied("INSTITUTION_NOT_APPROVED", "This organisation has no current institutional access.")
	}
	if !slices.Contains(x.scopes, c.Scope()) {
		return core.Denied("SCOPE_REQUIRED", "This credential lacks the scope "+c.Scope()+".")
	}
	c.P.Client, c.P.Workspace = id, x.workspace
	if c.Tx != nil {
		return nil
	}
	c.Context = requestcontext.WithActor(c.Context, requestcontext.Actor{Domain: "PROFESSIONAL_API_CLIENT", ID: id})
	minute := c.Now().Truncate(time.Minute)
	if _, err = c.Scan([]any{&x.now}, `INSERT INTO client_usage(client_id,minute) VALUES($1,$2) ON CONFLICT (client_id,minute) DO UPDATE SET calls=client_usage.calls+1 RETURNING calls`, id, minute); err != nil {
		return err
	}
	if x.now > x.minute {
		return apperrors.RateLimited(int(minute.Add(time.Minute).Sub(c.Now()).Seconds()) + 1)
	}
	day := c.Now().Truncate(24 * time.Hour)
	if _, err = c.Scan([]any{&x.used}, `SELECT coalesce(sum(calls),0)::int FROM client_usage WHERE client_id=$1 AND minute>=$2`, id, day); err != nil {
		return err
	}
	if x.used > x.day {
		return apperrors.RateLimited(int(day.AddDate(0, 0, 1).Sub(c.Now()).Seconds()) + 1)
	}
	if x.now == 1 {
		_, err = c.Exec(`UPDATE institution_clients SET last_used_at=$2,version=version+1,updated_at=now() WHERE id=$1`, id, c.Now())
	}
	return err
}

// reach loads a portfolio that the credential names. Any other portfolio,
// also of the same institution, does not exist for it.
func reach(c *core.C, id ids.ID) (Portfolio, error) {
	return core.One[Portfolio](c, "portfolio", `portfolios WHERE id=$1 AND workspace_id=$2 AND EXISTS(SELECT FROM institution_clients k WHERE k.id=$3 AND portfolios.id=ANY(k.portfolio_ids))`, id, c.P.Workspace, c.P.Client)
}

// Submitted tells a system what became of its import.
type Submitted struct {
	BatchID     ids.ID       `json:"batch_id"`
	BatchKey    string       `json:"batch_key"`
	Digest      string       `json:"digest"`
	State       string       `json:"state"`
	Existing    bool         `json:"existing"`
	Held        bool         `json:"held"`
	RowsTotal   int          `json:"rows_total"`
	RowsValid   int          `json:"rows_valid"`
	RowsInvalid int          `json:"rows_invalid"`
	Invalid     []InvalidRow `json:"invalid"`
}

// InvalidRow says why a row cannot run.
type InvalidRow struct {
	Line   int       `json:"line"`
	RowKey string    `json:"row_key"`
	Errors []Problem `json:"errors"`
}

func submitted(p Preview) Submitted {
	b := p.Batch
	out := Submitted{BatchID: b.ID, BatchKey: b.BatchKey, Digest: b.Digest, State: b.State, Existing: p.Existing, Held: b.Held, RowsTotal: b.RowsTotal, RowsValid: b.RowsValid, RowsInvalid: b.RowsInvalid, Invalid: []InvalidRow{}}
	for _, r := range p.Invalid {
		out.Invalid = append(out.Invalid, InvalidRow{r.Line, r.RowKey, r.Errors})
	}
	return out
}

func (m *Module) apiImport(c *core.C, in Import) (Submitted, error) {
	x, err := reach(c, c.ID("id"))
	if err != nil {
		return Submitted{}, err
	}
	inst, err := admitted(c)
	if err != nil {
		return Submitted{}, err
	}
	p, err := m.importRows(c, x, inst, in)
	return submitted(p), err
}

func apiBatch(c *core.C) (Submitted, error) {
	b, err := core.Own[Batch](c, "batches", "batch", c.ID("id"))
	if err != nil {
		return Submitted{}, err
	}
	if _, err = reach(c, b.PortfolioID); err != nil {
		return Submitted{}, core.Missing("batch")
	}
	p := Preview{Batch: b}
	p.Invalid, err = core.All[Row](c, `batch_rows WHERE batch_id=$1 AND state='INVALID' ORDER BY line`, b.ID)
	return submitted(p), err
}

// APIRow is the restricted view of a row: no people, prices or contacts.
type APIRow struct {
	ID          ids.ID     `json:"id"`
	BatchID     ids.ID     `json:"batch_id"`
	RowKey      string     `json:"row_key"`
	ExternalRef string     `json:"external_ref"`
	Service     string     `json:"service"`
	Region      string     `json:"region"`
	State       string     `json:"state"`
	Reason      string     `json:"reason"`
	DueOn       *time.Time `json:"due_on"`
	DoneAt      *time.Time `json:"done_at"`
	ReportID    *ids.ID    `json:"report_id"`
}

func apiRows(c *core.C) (core.Page[APIRow], error) {
	out := core.Page[APIRow]{Items: []APIRow{}}
	x, err := reach(c, c.ID("id"))
	if err != nil {
		return out, err
	}
	page, err := rows(c, x.ID)
	for _, r := range page.Items {
		out.Items = append(out.Items, APIRow{r.ID, r.BatchID, r.RowKey, r.ExternalRef, r.Service, r.Region, r.State, r.Reason, r.DueOn, r.DoneAt, r.ReportID})
	}
	out.NextCursor = page.NextCursor
	return out, err
}
