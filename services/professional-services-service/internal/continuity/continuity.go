// Package continuity covers helpers of a person, exports, the state of
// offline drafts and what still stands in the way of closing.
package continuity

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/go-chi/chi/v5"
)

func init() {
	core.Machine("assistants", "INVITED>ACTIVE,INVITED>DECLINED,INVITED>ENDED,INVITED>EXPIRED,ACTIVE>ENDED,ACTIVE>EXPIRED")
}

// Module runs continuity. Removed closes what a leaving member has open;
// Account and Firm list what stands in the way of closing.
type Module struct {
	Removed       func(c *core.C, workspace, account ids.ID) error
	Account, Firm func(*core.C) ([]string, error)
}

// Assistant is a helper of a professional who works alone.
type Assistant struct {
	core.Base
	PrincipalID ids.ID    `json:"principal_id"`
	Email       string    `json:"email"`
	AssistantID *ids.ID   `json:"assistant_id"`
	Purpose     string    `json:"purpose"`
	ExpiresAt   time.Time `json:"expires_at"`
	EndedBy     *ids.ID   `json:"ended_by"`
}

// AssistantInput names the helper, the reason and the end.
type AssistantInput struct {
	Email   string `json:"email" schema:"required,format=email"`
	Purpose string `json:"purpose" schema:"required,min=10,max=500"`
	Days    int    `json:"days" schema:"required,min=1,max=365"`
}

func own(c *core.C) error {
	if c.P.Kind != "PERSONAL" || !slices.Contains(c.P.Roles, core.RoleProprietor) {
		return core.Refuse("PERSONAL_WORKSPACE_ONLY", "You give this access in your own workspace. A firm invites staff instead.")
	}
	return nil
}

func (m *Module) invite(c *core.C, in AssistantInput) (Assistant, error) {
	if err := own(c); err != nil {
		return Assistant{}, err
	}
	in.Email = strings.ToLower(in.Email)
	if strings.EqualFold(in.Email, c.P.Email) {
		return Assistant{}, core.Bad("SELF_ASSISTANCE", "Name another person.")
	}
	v, err := core.Insert(c, "assistants", Assistant{Base: core.Base{ID: ids.New(), WorkspaceID: c.P.Workspace, State: "INVITED"}, PrincipalID: c.P.Account, Email: in.Email, Purpose: in.Purpose, ExpiresAt: c.Now().AddDate(0, 0, in.Days)})
	c.Audit("assistant.invited", "assistant", v.ID, map[string]any{"expires_at": v.ExpiresAt})
	return v, err
}

func (m *Module) answer(c *core.C) (Assistant, error) {
	v, err := core.One[Assistant](c, "invitation", `assistants WHERE id=$1 AND email=$2 AND state='INVITED' AND expires_at>now() FOR UPDATE`, c.ID("id"), strings.ToLower(c.P.Email))
	if err != nil {
		return v, err
	}
	if ok, err := c.Exists(`domain_accounts WHERE id=$1 AND email_verified_at IS NOT NULL`, c.P.Account); err != nil || !ok {
		return v, errors.Join(err, core.Denied("EMAIL_NOT_CONFIRMED", "Confirm your email address first."))
	}
	return v, nil
}

func (m *Module) accept(c *core.C, _ core.None) (Assistant, error) {
	v, err := m.answer(c)
	if err != nil {
		return v, err
	}
	if v, err = core.Transition[Assistant](c, "assistants", v.Base, "ACTIVE", core.Set{"assistant_id": c.P.Account}); err != nil {
		return v, err
	}
	n, err := c.Exec(`INSERT INTO workspace_memberships(id,workspace_id,account_id,state,roles,title,expires_at) VALUES($1,$2,$3,'ACTIVE',$4,'Assistant',$5)
 ON CONFLICT (workspace_id,account_id) DO UPDATE SET state='ACTIVE',roles=EXCLUDED.roles,title=EXCLUDED.title,expires_at=EXCLUDED.expires_at,ended_reason=NULL,version=workspace_memberships.version+1,updated_at=now() WHERE workspace_memberships.state IN ('LEFT','REVOKED')`,
		ids.New(), v.WorkspaceID, c.P.Account, []string{core.RoleAssistant}, v.ExpiresAt)
	if err == nil && n == 0 {
		err = core.Refuse("ALREADY_A_MEMBER", "You already work in this workspace.")
	}
	c.Audit("assistant.accepted", "assistant", v.ID, map[string]any{"principal_id": v.PrincipalID})
	return v, err
}

func (m *Module) decline(c *core.C, _ core.None) (Assistant, error) {
	v, err := m.answer(c)
	if err != nil {
		return v, err
	}
	return core.Transition[Assistant](c, "assistants", v.Base, "DECLINED", nil)
}

func (m *Module) end(c *core.C, v Assistant, to string, by *ids.ID) (Assistant, error) {
	active := v.State == "ACTIVE"
	v, err := core.Transition[Assistant](c, "assistants", v.Base, to, core.Set{"ended_by": by})
	if err != nil || !active {
		return v, err
	}
	if _, err = c.Exec(`UPDATE workspace_memberships SET state='REVOKED',ended_reason='ASSISTANCE_ENDED',version=version+1,updated_at=now() WHERE workspace_id=$1 AND account_id=$2 AND state IN ('ACTIVE','SUSPENDED')`, v.WorkspaceID, v.AssistantID); err != nil {
		return v, err
	}
	c.Audit("assistant.ended", "assistant", v.ID, map[string]any{"state": to})
	return v, m.Removed(c, v.WorkspaceID, *v.AssistantID)
}

func (m *Module) stop(c *core.C, _ core.None) (Assistant, error) {
	// The professional or the helper may end it at any time.
	v, err := core.One[Assistant](c, "assistant", `assistants WHERE id=$1 AND (principal_id=$2 OR assistant_id=$2) FOR UPDATE`, c.ID("id"), c.P.Account)
	if err != nil {
		return v, err
	}
	return m.end(c, v, "ENDED", &c.P.Account)
}

// Sweep ends expired help.
func (m *Module) Sweep(c *core.C) error {
	return c.InTx(func() error {
		l, err := core.All[Assistant](c, `assistants WHERE state IN ('INVITED','ACTIVE') AND expires_at<=$1 ORDER BY expires_at LIMIT 200 FOR UPDATE SKIP LOCKED`, c.Now())
		for _, v := range l {
			if _, err = m.end(c, v, "EXPIRED", nil); err != nil {
				return err
			}
		}
		return err
	})
}

// Readiness lists exactly what must be done before closing.
type Readiness struct {
	Ready     bool      `json:"ready"`
	Blockers  []string  `json:"blockers"`
	Kept      []string  `json:"kept"`
	CheckedAt time.Time `json:"checked_at"`
}

func ready(f func(*core.C) ([]string, error)) func(*core.C) (Readiness, error) {
	return func(c *core.C) (Readiness, error) {
		b, err := f(c)
		if b == nil {
			b = []string{}
		}
		return Readiness{Ready: len(b) == 0, Blockers: b, CheckedAt: c.Now(), Kept: []string{"Signed reports, their signatures and their evidence", "Invoices and payment records", "Records under a legal hold", "Audit history"}}, err
	}
}

// Ref names an offline draft by the reference the app chose.
type Ref struct {
	Kind      string `json:"kind" schema:"required,enum=TASK|WORK_ENTRY|CASE_RECORD"`
	ClientRef ids.ID `json:"client_ref" schema:"required"`
}

// SyncInput asks about up to 200 drafts.
type SyncInput struct {
	Items []Ref `json:"items" schema:"required,items=200"`
}

// Synced says whether a draft reached the server.
type Synced struct {
	Ref
	State   string  `json:"state"` // STORED or NOT_RECEIVED
	ID      *ids.ID `json:"id"`
	Version int64   `json:"version"`
	Record  string  `json:"record_state"`
}

// SyncStatus is the backend's view of the outbox of an app.
type SyncStatus struct {
	Items []Synced `json:"items"`
}

var drafts = map[string]string{
	"TASK":        `SELECT id,version,state FROM tasks WHERE workspace_id=$1 AND client_ref=$2 AND created_by=$3`,
	"WORK_ENTRY":  `SELECT id,version,state FROM work_entries WHERE workspace_id=$1 AND client_ref=$2 AND account_id=$3`,
	"CASE_RECORD": `SELECT e.id,e.version,e.state FROM case_entries e JOIN cases k ON k.id=e.case_id WHERE k.workspace_id=$1 AND e.client_ref=$2 AND e.author_id=$3`,
}

func (m *Module) sync(c *core.C, in SyncInput) (SyncStatus, error) {
	out := SyncStatus{Items: []Synced{}}
	for _, r := range in.Items {
		s := Synced{Ref: r, State: "NOT_RECEIVED"}
		var id ids.ID
		found, err := c.Scan([]any{&id, &s.Version, &s.Record}, drafts[r.Kind], c.P.Workspace, r.ClientRef, c.P.Account)
		if err != nil {
			return out, err
		}
		if found {
			s.State, s.ID = "STORED", &id
		}
		out.Items = append(out.Items, s)
	}
	return out, nil
}

// Export is a time-limited right to read out records.
type Export struct {
	ID          ids.ID           `json:"id"`
	WorkspaceID ids.ID           `json:"workspace_id"`
	AccountID   ids.ID           `json:"account_id"`
	Purpose     string           `json:"purpose"`
	Sections    []string         `json:"sections"`
	Counts      map[string]int64 `json:"counts"`
	ExpiresAt   time.Time        `json:"expires_at"`
	CreatedAt   time.Time        `json:"created_at"`
}

// ExportInput chooses sections; none means all the caller may read.
type ExportInput struct {
	Purpose  string   `json:"purpose" schema:"required,min=5,max=300"`
	Sections []string `json:"sections" schema:"items=30,format=code"`
}

// Part is one page of an export. Digest covers rows as sent.
type Part struct {
	Section    string            `json:"section"`
	Rows       []json.RawMessage `json:"rows"`
	Digest     string            `json:"digest"`
	NextCursor *string           `json:"next_cursor"`
}

type section struct{ permission, sql string }

// Every query takes the workspace or person as $1. Private notes, sealed
// files, codes, tokens and other parties' accounts are never part of one.
var workspaceSections = map[string]section{
	"CLIENTS":      {"client.view", `SELECT id,kind,name,email,phone,country,consent_basis,consent_at,tags,state,created_at FROM clients WHERE workspace_id=$1`},
	"LEADS":        {"client.view", `SELECT id,client_id,title,service,source,value_minor,currency,state,created_at FROM leads WHERE workspace_id=$1`},
	"REQUESTS":     {"engagement.view_all", `SELECT id,service,jurisdiction,purpose,scope,currency,state,created_at FROM service_requests WHERE workspace_id=$1`},
	"MANDATES":     {"engagement.view_all", `SELECT id,service,jurisdiction,lead_id,client_id,currency,state,ends_on,completed_at,created_at FROM mandates WHERE workspace_id=$1`},
	"REPORTS":      {"report.view", `SELECT id,mandate_id,series_id,revision,kind,title,language,manifest_digest,author_id,signed_at,delivered_at,state,created_at FROM reports WHERE workspace_id=$1 AND state<>'DRAFT'`},
	"DOCUMENTS":    {"engagement.view_all", `SELECT id,mandate_id,category,label,sha256,size_bytes,provenance,state,created_at FROM evidence_items WHERE workspace_id=$1 AND confidentiality='STANDARD'`},
	"BOOKINGS":     {"calendar.view", `SELECT id,mandate_id,account_id,kind,mode,title,starts_at,ends_at,timezone,state,created_at FROM bookings WHERE workspace_id=$1`},
	"WORK_ENTRIES": {"time.approve", `SELECT id,account_id,mandate_id,kind,done_on,description,category,minutes,billable,rate_minor,amount_minor,currency,state,created_at FROM work_entries WHERE workspace_id=$1`},
	"INVOICES":     {"finance.view", `SELECT id,mandate_id,client_id,number,currency,total_minor,credited_minor,issued_at,state,created_at FROM invoices WHERE workspace_id=$1`},
	"CHARGES":      {"finance.view", `SELECT id,invoice_id,mandate_id,label,component,amount_minor,currency,due_on,net_minor,paid_out_minor,refunded_minor,state,created_at FROM charges WHERE workspace_id=$1`},
	"COMPLAINTS":   {"complaint.manage", `SELECT id,mandate_id,kind,statement,wanted,response,proposal,resolution,state,created_at FROM complaints WHERE workspace_id=$1`},
	"REVIEWS":      {"engagement.view", `SELECT id,mandate_id,service,revision,communication,timeliness,clarity,professionalism,quality,comment,reply,state,created_at FROM reviews WHERE workspace_id=$1`},
}

var ownSections = map[string]section{
	"ACCOUNT":      {"", `SELECT id,email,phone,display_name,locale,timezone,status,created_at FROM domain_accounts WHERE id=$1`},
	"PREFERENCES":  {"", `SELECT account_id id,preferred_name,phone,high_contrast,large_text,screen_reader,captions,plain_language,muted,push,email,sms_consent,whatsapp_consent,quiet_from,quiet_to FROM account_preferences WHERE account_id=$1`},
	"CREDENTIALS":  {"", `SELECT id,profession,jurisdiction,issuing_body,licence_number,state,expires_at,created_at FROM credentials WHERE account_id=$1`},
	"MEMBERSHIPS":  {"", `SELECT id,workspace_id,roles,title,state,created_at FROM workspace_memberships WHERE account_id=$1`},
	"SECURITY":     {"", `SELECT id,kind,created_at FROM account_security_events WHERE account_id=$1`},
	"NOTICES":      {"", `SELECT id,kind,title,message,state,read_at,created_at FROM notices WHERE account_id=$1`},
	"NOTES":        {"", `SELECT id,mandate_id,privileged,body,created_at FROM private_notes WHERE account_id=$1`},
	"WORK_ENTRIES": {"", `SELECT id,mandate_id,kind,done_on,description,minutes,amount_minor,currency,state,created_at FROM work_entries WHERE account_id=$1`},
}

// clientSections are filtered by the client's own party columns.
var clientSections = map[string]string{
	"REQUESTS":   `SELECT id,service,jurisdiction,purpose,scope,currency,state,created_at FROM service_requests WHERE `,
	"MANDATES":   `SELECT id,service,jurisdiction,currency,state,ends_on,completed_at,created_at FROM mandates WHERE `,
	"REPORTS":    `SELECT id,mandate_id,revision,kind,title,language,manifest_digest,signed_at,delivered_at,acknowledged_at,state,created_at FROM reports WHERE delivered_at IS NOT NULL AND mandate_id IN (SELECT id FROM mandates WHERE %)`,
	"DOCUMENTS":  `SELECT id,mandate_id,category,label,sha256,size_bytes,provenance,state,created_at FROM evidence_items WHERE client_visible AND mandate_id IN (SELECT id FROM mandates WHERE %)`,
	"CHARGES":    `SELECT id,mandate_id,label,component,amount_minor,currency,due_on,refunded_minor,state,created_at FROM charges WHERE mandate_id IN (SELECT id FROM mandates WHERE %)`,
	"COMPLAINTS": `SELECT id,mandate_id,kind,statement,wanted,response,proposal,resolution,state,created_at FROM complaints WHERE `,
	"REVIEWS":    `SELECT id,mandate_id,revision,communication,timeliness,clarity,professionalism,quality,comment,reply,state,created_at FROM reviews WHERE `,
}

const page = 500

func part(c *core.C, name, sql string, args ...any) (Part, error) {
	out := Part{Section: name, Rows: []json.RawMessage{}}
	after := ids.Nil
	if s := c.Query("cursor"); s != "" {
		var err error
		if after, err = ids.Parse(s); err != nil {
			return out, apperrors.InvalidRequest("Unknown cursor.")
		}
	}
	args = append(args, after, page+1)
	rows, err := c.DB().Query(c, `SELECT id,to_jsonb(x) FROM (`+sql+`) x WHERE ($`+itoa(len(args)-1)+`::uuid IS NULL OR id>$`+itoa(len(args)-1)+`) ORDER BY id LIMIT $`+itoa(len(args)), args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	sum := sha256.New()
	var last string
	for rows.Next() {
		var id ids.ID
		var raw []byte
		if err = rows.Scan(&id, &raw); err != nil {
			return out, err
		}
		if len(out.Rows) == page {
			out.NextCursor = &last
			break
		}
		out.Rows, last = append(out.Rows, raw), id.String()
		sum.Write(append(raw, '\n'))
	}
	out.Digest = hex.EncodeToString(sum.Sum(nil))
	return out, rows.Err()
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func (m *Module) export(c *core.C, in ExportInput) (Export, error) {
	x := Export{ID: ids.New(), WorkspaceID: c.P.Workspace, AccountID: c.P.Account, Purpose: in.Purpose, Counts: map[string]int64{}, ExpiresAt: c.Now().Add(24 * time.Hour)}
	if len(in.Sections) == 0 {
		for name, s := range workspaceSections {
			if c.P.Can(s.permission) {
				in.Sections = append(in.Sections, name)
			}
		}
	}
	slices.Sort(in.Sections)
	for _, name := range slices.Compact(in.Sections) {
		s, ok := workspaceSections[name]
		if !ok {
			return x, core.Bad("UNKNOWN_SECTION", "There is no section %s.", name)
		}
		if err := c.Require(s.permission); err != nil {
			return x, err
		}
		var n int64
		if _, err := c.Scan([]any{&n}, `SELECT count(*) FROM (`+s.sql+`) x`, c.P.Workspace); err != nil {
			return x, err
		}
		x.Sections, x.Counts[name] = append(x.Sections, name), n
	}
	x, err := core.Insert(c, "workspace_exports", x)
	c.Audit("workspace.exported", "export", x.ID, map[string]any{"sections": x.Sections, "purpose": x.Purpose})
	return x, err
}

func (m *Module) exportPart(c *core.C) (Part, error) {
	x, err := core.One[Export](c, "export", `workspace_exports WHERE id=$1 AND workspace_id=$2 AND account_id=$3 AND expires_at>$4`, c.ID("id"), c.P.Workspace, c.P.Account, c.Now())
	if err != nil {
		return Part{}, err
	}
	name := chi.URLParam(c.R, "section")
	if !slices.Contains(x.Sections, name) {
		return Part{}, core.Missing("section")
	}
	s := workspaceSections[name]
	if err = c.Require(s.permission); err != nil { // the role may have changed
		return Part{}, err
	}
	return part(c, name, s.sql, c.P.Workspace)
}

func (m *Module) mine(c *core.C) (Part, error) {
	name := chi.URLParam(c.R, "section")
	s, ok := ownSections[name]
	if !ok {
		return Part{}, core.Missing("section")
	}
	return part(c, name, s.sql, c.P.Account)
}

func (m *Module) party(c *core.C, p engagements.Party) (Part, error) {
	name := chi.URLParam(c.R, "section")
	sql, ok := clientSections[name]
	if !ok {
		return Part{}, core.Missing("section")
	}
	cond, args := p.Match(1)
	if strings.Contains(sql, "%") {
		sql = strings.Replace(sql, "%", cond, 1)
	} else {
		sql += cond
	}
	return part(c, name, sql, args...)
}

// Routes declares the continuity API.
func (m *Module) Routes() []core.Route {
	list := func(cond string, arg func(*core.C) any) func(*core.C) (core.Page[Assistant], error) {
		return func(c *core.C) (core.Page[Assistant], error) {
			return core.List[Assistant](c, "assistants", cond, arg(c))
		}
	}
	return slices.Concat(core.Tagged("Assistance and closing",
		core.Get("/assistants", "", "People who may help me", list(`principal_id=$1`, func(c *core.C) any { return c.P.Account }), core.Paging()),
		core.Post("/assistants", "workspace.view", "Invite a helper for a purpose and a time", m.invite, core.StepUp(), core.Status(201)),
		core.Post("/assistants/{id}/end", "", "End the help, as the professional or as the helper", m.stop),
		core.Get("/assistance", "", "People I may help", list(`email=$1`, func(c *core.C) any { return strings.ToLower(c.P.Email) }), core.Paging()),
		core.Post("/assistance/{id}/accept", "", "Accept to help; I act under my own name", m.accept),
		core.Post("/assistance/{id}/decline", "", "Decline to help", m.decline),
		core.Get("/account/closure", "", "What stands in the way of closing my account", ready(m.Account)),
		core.Get("/firm/closure", "account.close", "What stands in the way of closing the firm", ready(m.Firm)),
		core.Post("/sync/status", "workspace.view", "Which offline drafts reached the server", m.sync),
		core.Post("/exports", "export.create", "Prepare an export of records I may read", m.export, core.StepUp(), core.Status(201)),
		core.Get("/exports/{id}/{section}", "export.create", "Read one section of an export", m.exportPart, core.Q("cursor", "The next_cursor of the previous page.")),
		core.Get("/account/data/{section}", "", "A copy of my own data", m.mine, core.Q("cursor", "The next_cursor of the previous page.")),
	), core.Tagged("Clients of professionals",
		engagements.Reads("/my-data/{section}", "A copy of my own data as a client", m.party, core.Q("cursor", "The next_cursor of the previous page."))...))
}
