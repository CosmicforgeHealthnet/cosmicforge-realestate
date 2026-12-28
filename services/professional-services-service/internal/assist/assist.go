// Package assist asks the central CosmicForge AI for suggestions. It is a
// thin adapter: there is no model here, and no substitute when the central
// service is off. A suggestion is a draft beside the record. It cannot sign,
// send, pay or publish anything, and only a professional's decision moves
// its words into a draft report.
package assist

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/evidence"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/reports"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func init() {
	core.Machine("ai_jobs", "QUEUED>SENT,QUEUED>FAILED,QUEUED>CANCELLED,SENT>READY,SENT>FAILED,SENT>CANCELLED,READY>ACCEPTED,READY>EDITED,READY>REJECTED,QUEUED>PURGED,SENT>PURGED,READY>PURGED,FAILED>PURGED,CANCELLED>PURGED,ACCEPTED>PURGED,EDITED>PURGED,REJECTED>PURGED")
}

// PriorWork searches the practice's own earlier reports.
const PriorWork = "PRIOR_WORK"

// tasks fixes what is asked for each use. A caller cannot write the
// instructions, and nothing read from a source becomes one.
var tasks = map[string]string{
	"DOCUMENT_ANALYSIS":    "List the points of the excerpts that matter to the question, each with its source.",
	"RECORD_INCONSISTENCY": "List where the sources disagree about the property, naming both sources.",
	"CONTRACT_RISKS":       "List clauses that carry a risk for the client, each with its source. Do not advise.",
	"TITLE_SUMMARY":        "Summarise the chain of title as the sources state it. Do not conclude on ownership.",
	"COMPARABLES":          "Compare the comparable evidence and name outliers. Do not state a value.",
	"COST_ANOMALIES":       "List cost entries that look unusual against the others.",
	"SCHEDULE_ANOMALIES":   "List programme entries that look unusual against the others.",
	"REPORT_DRAFT":         "Draft wording for the section named in the question from the sources only.",
	"FINDINGS_ORGANISE":    "Group the inspection findings by building element.",
	"INVOICE_ANOMALIES":    "List charges that look duplicated or unusual.",
	"BOQ_DRAFT":            "Draft bill items from the sources. Leave quantities open that no source gives.",
	PriorWork:              "Name the sources that answer the question and say why.",
}

func uses() []string {
	list := make([]string, 0, len(tasks))
	for k := range tasks {
		list = append(list, k)
	}
	slices.Sort(list)
	return list
}

// promptVersion changes whenever the tasks or the envelope change.
const promptVersion = "professional-assist/1"

// Limits of one request and of what may wait at once.
const (
	mostSources = 20
	mostText    = 60000
	perPerson   = 5
	perFirm     = 20
	patience    = 30 * time.Minute
	tries       = 8
)

// Module sends requests and keeps suggestions apart from the record.
type Module struct {
	Meter func(c *core.C, workspace ids.ID, feature, key string, amount int) error
}

// Policy is the practice's own rule for assistance. It is off by default.
type Policy struct {
	WorkspaceID   ids.ID    `json:"workspace_id"`
	Version       int64     `json:"version"`
	Enabled       bool      `json:"enabled"`
	Uses          []string  `json:"uses"`
	RetentionDays int       `json:"retention_days"`
	UpdatedBy     ids.ID    `json:"updated_by"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// PolicyInput sets it.
type PolicyInput struct {
	Version       int64    `json:"version" schema:"min=0"`
	Enabled       *bool    `json:"enabled" schema:"required"`
	Uses          []string `json:"uses" schema:"items=20"`
	RetentionDays int      `json:"retention_days" schema:"required,min=1,max=90"`
}

// Status says whether assistance can be used now, and why not.
type Status struct {
	Available bool     `json:"available"` // the central service is connected
	Policy    *Policy  `json:"policy"`
	Uses      []string `json:"uses"`
	Waiting   int      `json:"waiting"`
	Units     int64    `json:"units_this_month"`
	Notice    string   `json:"notice"`
}

const notice = "Suggestions can be wrong. A professional checks, changes and signs every statement. Files are never used for training."

func status(c *core.C) (Status, error) {
	s := Status{Available: c.E.AI != nil, Uses: uses(), Notice: notice}
	list, err := core.All[Policy](c, `ai_policies WHERE workspace_id=$1`, c.P.Workspace)
	if err != nil {
		return s, err
	}
	if len(list) > 0 {
		s.Policy = &list[0]
	}
	_, err = c.Scan([]any{&s.Waiting, &s.Units}, `SELECT count(*) FILTER (WHERE state IN ('QUEUED','SENT'))::int,coalesce(sum(units) FILTER (WHERE created_at>=date_trunc('month',$2::timestamptz)),0)::bigint FROM ai_jobs WHERE workspace_id=$1`, c.P.Workspace, c.Now())
	return s, err
}

func setPolicy(c *core.C, in PolicyInput) (Policy, error) {
	for _, u := range in.Uses {
		if tasks[u] == "" {
			return Policy{}, core.Bad("UNKNOWN_USE", "%s is not a use of assistance.", u)
		}
	}
	if in.Uses == nil {
		in.Uses = []string{}
	}
	n, err := c.Exec(`INSERT INTO ai_policies(workspace_id,enabled,uses,retention_days,updated_by) VALUES($1,$2,$3,$4,$5) ON CONFLICT (workspace_id) DO UPDATE SET enabled=EXCLUDED.enabled,uses=EXCLUDED.uses,retention_days=EXCLUDED.retention_days,updated_by=EXCLUDED.updated_by,version=ai_policies.version+1,updated_at=now() WHERE ai_policies.version=$6`, c.P.Workspace, *in.Enabled, in.Uses, in.RetentionDays, c.P.Account, in.Version)
	if err != nil || n == 0 {
		return Policy{}, errors.Join(err, core.ErrStale)
	}
	// A shorter retention also applies to what is already kept.
	if _, err = c.Exec(`UPDATE ai_jobs SET expires_at=created_at+make_interval(days=>$2),version=version+1,updated_at=now() WHERE workspace_id=$1 AND state<>'PURGED' AND expires_at>created_at+make_interval(days=>$2)`, c.P.Workspace, in.RetentionDays); err != nil {
		return Policy{}, err
	}
	if !*in.Enabled {
		if err = purge(c, `workspace_id=$1`, c.P.Workspace); err != nil {
			return Policy{}, err
		}
	}
	c.Audit("ai_policy.changed", "workspace", c.P.Workspace, map[string]any{"enabled": *in.Enabled, "uses": in.Uses, "retention_days": in.RetentionDays})
	return core.One[Policy](c, "policy", `ai_policies WHERE workspace_id=$1`, c.P.Workspace)
}

// Consent is the client's agreement for one mandate.
type Consent struct {
	Allow     *bool  `json:"allow" schema:"required"`
	Statement string `json:"statement" schema:"max=1000"`
}

// Agreed says whether the client agrees now.
type Agreed struct {
	Allowed   bool       `json:"allowed"`
	Statement string     `json:"statement"`
	Since     *time.Time `json:"since"`
	Notice    string     `json:"notice"`
}

func agreed(c *core.C, mandate ids.ID) (Agreed, error) {
	a := Agreed{Notice: notice}
	ok, err := c.Scan([]any{&a.Statement, &a.Since}, `SELECT statement,created_at FROM ai_consents WHERE mandate_id=$1 AND revoked_at IS NULL`, mandate)
	a.Allowed = ok
	return a, err
}

func consent(c *core.C, p engagements.Party, in Consent) (Agreed, error) {
	v, err := engagements.ForParty(c, p, c.ID("id"), true)
	if err != nil {
		return Agreed{}, err
	}
	if *in.Allow {
		if len(strings.TrimSpace(in.Statement)) < 10 {
			return Agreed{}, core.Bad("STATEMENT_REQUIRED", "Repeat what the client agrees to.")
		}
		_, err = c.Exec(`INSERT INTO ai_consents(id,mandate_id,given_by,statement,created_at) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, ids.New(), v.ID, p.Name(), in.Statement, c.Now())
	} else {
		if _, err = c.Exec(`UPDATE ai_consents SET revoked_at=$2,revoked_by=$3 WHERE mandate_id=$1 AND revoked_at IS NULL`, v.ID, c.Now(), p.Name()); err == nil {
			err = purge(c, `(mandate_id=$1 OR sources @> jsonb_build_array(jsonb_build_object('mandate_id',$1::uuid)))`, v.ID)
		}
	}
	if err != nil {
		return Agreed{}, err
	}
	c.Audit("ai_consent.changed", "mandate", v.ID, map[string]any{"allow": *in.Allow, "by": p.Name()})
	return agreed(c, v.ID)
}

// purge removes the content of requests: what was sent, what came back and
// what was decided. The fact that a request was made stays.
func purge(c *core.C, cond string, args ...any) error {
	_, err := c.Exec(`UPDATE ai_jobs SET state='PURGED',output=NULL,question='',final_text='',review_note='',warnings='[]',sources=(SELECT coalesce(jsonb_agg(s-'text'),'[]') FROM jsonb_array_elements(sources) s),version=version+1,updated_at=now() WHERE state<>'PURGED' AND `+cond, args...)
	return err
}

// Source is one record that a suggestion may use.
type Source struct {
	Ref       int    `json:"ref"`
	Type      string `json:"type"`
	ID        ids.ID `json:"id"`
	MandateID ids.ID `json:"mandate_id"`
	Label     string `json:"label"`
	Version   int64  `json:"version"`
	SHA256    string `json:"sha256"` // of the whole document
	Digest    string `json:"digest"` // of the excerpt that was sent
	Text      string `json:"text,omitempty"`
}

// Pick names a source. A document is sent only as the excerpt chosen here.
type Pick struct {
	Type    string `json:"type" schema:"required,enum=EVIDENCE|CASE|CASE_ENTRY|REPORT|CHARGE"`
	ID      ids.ID `json:"id" schema:"required"`
	Excerpt string `json:"excerpt" schema:"max=8000"`
}

// Input asks for a suggestion.
type Input struct {
	Purpose  string `json:"purpose" schema:"required,format=code"`
	Question string `json:"question" schema:"max=1000"`
	Language string `json:"language" schema:"required,format=language"`
	Sources  []Pick `json:"sources" schema:"items=20"`
}

// Suggestion is one idea with the sources it rests on.
type Suggestion struct {
	Title       string `json:"title"`
	Text        string `json:"text"`
	Sources     []int  `json:"sources"`
	Unsupported bool   `json:"unsupported_figures"` // names a figure that no cited source holds
}

// Output is what came back, after the checks.
type Output struct {
	Suggestions []Suggestion `json:"suggestions"`
	Limitations string       `json:"limitations"`
}

// Job is one request.
type Job struct {
	core.Base
	MandateID     ids.ID     `json:"mandate_id"`
	AccountID     ids.ID     `json:"account_id"`
	Purpose       string     `json:"purpose"`
	Question      string     `json:"question"`
	PromptVersion string     `json:"prompt_version"`
	Language      string     `json:"language"`
	Sources       []Source   `json:"sources"`
	Digest        string     `json:"digest"`
	Warnings      []string   `json:"warnings"`
	Output        *Output    `json:"output"`
	Dropped       int        `json:"dropped"` // suggestions without a permitted source
	Provider      string     `json:"provider"`
	Model         string     `json:"model"`
	Units         int64      `json:"units"`
	Attempts      int        `json:"attempts"`
	NextAttemptAt time.Time  `json:"next_attempt_at"`
	SentAt        *time.Time `json:"sent_at"`
	ReadyAt       *time.Time `json:"ready_at"`
	Failure       string     `json:"failure"`
	ReviewedBy    *ids.ID    `json:"reviewed_by"`
	ReviewedAt    *time.Time `json:"reviewed_at"`
	FinalText     string     `json:"final_text"`
	ReviewNote    string     `json:"review_note"`
	ReportID      *ids.ID    `json:"report_id"`
	ExpiresAt     time.Time  `json:"expires_at"`
}

// shown leaves out the text that was sent.
func (j Job) shown() Job {
	j.Sources = slices.Clone(j.Sources)
	for i := range j.Sources {
		j.Sources[i].Text = ""
	}
	return j
}

var privileged = core.Denied("PRIVILEGED_SOURCE", "Privileged, sealed and confidential records are never sent to assistance.")

// source loads one record that the person may see, and only its needed part.
func source(c *core.C, v engagements.Mandate, p Pick) (Source, error) {
	s := Source{Type: p.Type, ID: p.ID, MandateID: v.ID}
	var kind string
	var raw []byte
	var ok bool
	var err error
	switch p.Type {
	case "EVIDENCE":
		i, err := evidence.Visible(c, p.ID, false)
		if err != nil || i.MandateID != v.ID {
			return s, errors.Join(err, core.Missing("evidence"))
		}
		if i.Confidentiality != "STANDARD" {
			return s, privileged
		}
		if i.State != "PROVIDED" && i.State != "ACCEPTED" {
			return s, core.Refuse("EVIDENCE_NOT_USABLE", "The document is "+i.State+".")
		}
		if strings.TrimSpace(p.Excerpt) == "" {
			return s, core.Bad("EXCERPT_REQUIRED", "Choose the part of the document that is needed.")
		}
		s.Label, s.Version, s.SHA256, s.Text = i.Label, int64(i.Revision), i.SHA256, p.Excerpt
	case "CASE":
		if ok, err = c.Scan([]any{&kind, &s.Label, &s.Version, &raw}, `SELECT kind,title,version,data FROM cases WHERE id=$1 AND mandate_id=$2`, p.ID, v.ID); err == nil && !ok {
			err = core.Missing("case")
		}
	case "CASE_ENTRY":
		var entry string
		if ok, err = c.Scan([]any{&kind, &entry, &s.Version, &raw}, `SELECT k.kind,e.kind,e.version,e.data FROM case_entries e JOIN cases k ON k.id=e.case_id WHERE e.id=$1 AND e.mandate_id=$2 AND e.state NOT IN ('REMOVED','SUPERSEDED')`, p.ID, v.ID); err == nil && !ok {
			err = core.Missing("entry")
		}
		s.Label = strings.ToLower(kind + " " + entry)
	case "REPORT":
		var body reports.Body
		if ok, err = c.Scan([]any{&kind, &s.Label, &s.Version, &body}, `SELECT kind,title,version,body FROM reports WHERE id=$1 AND mandate_id=$2 AND state NOT IN ('WITHDRAWN','QUARANTINED')`, p.ID, v.ID); err == nil && !ok {
			err = core.Missing("report")
		}
		s.Text = excerpt(body)
	case "CHARGE":
		if !c.P.Can("finance.view") {
			return s, core.Missing("charge")
		}
		if ok, err = c.Scan([]any{&s.Label, &s.Version, &s.Text}, `SELECT component,version,concat_ws(' ',component,description,amount_minor,currency,state) FROM charges WHERE id=$1 AND mandate_id=$2`, p.ID, v.ID); err == nil && !ok {
			err = core.Missing("charge")
		}
	}
	if err != nil {
		return s, err
	}
	if raw != nil {
		s.Text = string(raw)
	}
	if kind == "LEGAL" || kind == "LEGAL_OPINION" || raw != nil && confidential(raw) {
		return s, privileged
	}
	return s, nil
}

func confidential(raw []byte) bool {
	var v struct {
		Confidential bool `json:"confidential"`
	}
	return json.Unmarshal(raw, &v) != nil || v.Confidential
}

func excerpt(b reports.Body) string {
	var t strings.Builder
	t.WriteString(b.Summary + "\n" + b.Conclusion)
	for _, f := range b.Findings {
		fmt.Fprintf(&t, "\n[%s] %s: %s", f.Severity, f.Title, f.Detail)
	}
	return cut(t.String(), 6000)
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// prior finds earlier signed reports of the practice that the person worked
// on and whose clients agreed to assistance.
func prior(c *core.C, question string) ([]Source, error) {
	list, err := core.All[struct {
		ID        ids.ID       `json:"id"`
		MandateID ids.ID       `json:"mandate_id"`
		Title     string       `json:"title"`
		Version   int64        `json:"version"`
		Body      reports.Body `json:"body"`
	}](c, `(SELECT r.id,r.mandate_id,r.title,r.version,r.body FROM reports r WHERE r.workspace_id=$1 AND r.state='SIGNED' AND r.kind<>'LEGAL_OPINION' AND EXISTS(SELECT FROM mandate_members k WHERE k.mandate_id=r.mandate_id AND k.account_id=$2 AND k.active) AND EXISTS(SELECT FROM ai_consents a WHERE a.mandate_id=r.mandate_id AND a.revoked_at IS NULL)
		ORDER BY ts_rank(to_tsvector('simple',r.title||' '||(r.body->>'summary')||' '||(r.body->>'conclusion')),plainto_tsquery('simple',$3)) DESC,r.signed_at DESC LIMIT 12) q`, c.P.Workspace, c.P.Account, question)
	out := []Source{}
	for _, r := range list {
		out = append(out, Source{Type: "REPORT", ID: r.ID, MandateID: r.MandateID, Label: r.Title, Version: r.Version, Text: cut(excerpt(r.Body), 3000)})
	}
	return out, err
}

// orders finds text that tries to give orders. The text is still only data
// for the central service; the warning tells the professional to look.
var orders = regexp.MustCompile(`(?i)(ignore|disregard|forget)\s+(all|any|the|your|previous|prior|above)|system prompt|you are now|act as (an?|the)\b|(sign|approve|publish|release|pay|send)\s+(this|the|it)\s+(report|certificate|payment|funds|now)`)

// ended is the single answer when a right behind a request is gone.
var ended = core.Denied("AI_ACCESS_ENDED", "The policy, the client's consent or your access to a source no longer allows this.")

// allowed re-reads every right behind a request for one person.
func allowed(c *core.C, j Job, account ids.ID) error {
	ok, err := c.Exists(`mandate_members k JOIN domain_accounts a ON a.id=k.account_id AND a.status='ACTIVE' JOIN workspace_memberships w ON w.account_id=k.account_id AND w.workspace_id=$3 AND w.state='ACTIVE' AND (w.expires_at IS NULL OR w.expires_at>$5)
		JOIN ai_policies p ON p.workspace_id=$3 AND p.enabled AND $4=ANY(p.uses) JOIN ai_consents s ON s.mandate_id=k.mandate_id AND s.revoked_at IS NULL WHERE k.mandate_id=$1 AND k.account_id=$2 AND k.active`, j.MandateID, account, j.WorkspaceID, j.Purpose, c.Now())
	if err != nil {
		return err
	}
	if !ok {
		return ended
	}
	for _, s := range j.Sources {
		switch s.Type {
		case "EVIDENCE":
			ok, err = evidence.Seen(c, account, j.WorkspaceID, s.ID, s.SHA256)
		case "REPORT":
			ok, err = c.Exists(`reports r WHERE r.id=$1 AND r.state NOT IN ('WITHDRAWN','QUARANTINED') AND EXISTS(SELECT FROM ai_consents a WHERE a.mandate_id=r.mandate_id AND a.revoked_at IS NULL) AND EXISTS(SELECT FROM mandate_members k WHERE k.mandate_id=r.mandate_id AND k.account_id=$2 AND k.active)`, s.ID, account)
		default:
			continue // belongs to the mandate that was just checked
		}
		if err != nil {
			return err
		}
		if !ok {
			return ended
		}
	}
	return nil
}

func (m *Module) ask(c *core.C, in Input) (Job, error) {
	if c.E.AI == nil {
		return Job{}, core.Unavailable("CosmicForge AI")
	}
	if tasks[in.Purpose] == "" {
		return Job{}, core.Bad("UNKNOWN_USE", "%s is not a use of assistance.", in.Purpose)
	}
	v, err := engagements.Active(c, c.ID("id"), false)
	if err != nil {
		return Job{}, err
	}
	k, err := engagements.MemberOf(c, v.ID, c.P.Account)
	if err != nil {
		return Job{}, err
	}
	if k.Role == "OBSERVER" {
		return Job{}, core.Denied("OBSERVER", "An observer cannot ask for assistance.")
	}
	policy, err := core.All[Policy](c, `ai_policies WHERE workspace_id=$1 AND enabled FOR SHARE`, c.P.Workspace)
	if err != nil {
		return Job{}, err
	}
	if len(policy) == 0 || !slices.Contains(policy[0].Uses, in.Purpose) {
		return Job{}, core.Denied("AI_NOT_ALLOWED", "The practice has not allowed this use of assistance.")
	}
	if ok, err := c.Exists(`ai_consents WHERE mandate_id=$1 AND revoked_at IS NULL FOR SHARE`, v.ID); err != nil || !ok {
		return Job{}, errors.Join(err, core.Denied("CLIENT_CONSENT_REQUIRED", "The client has not agreed to assistance on this mandate."))
	}
	if _, err = c.Exec(`SELECT pg_advisory_xact_lock(hashtextextended('assist:'||$1::text,0))`, c.P.Workspace); err != nil {
		return Job{}, err
	}
	var mine, all int
	if _, err = c.Scan([]any{&mine, &all}, `SELECT count(*) FILTER (WHERE account_id=$2)::int,count(*)::int FROM ai_jobs WHERE workspace_id=$1 AND state IN ('QUEUED','SENT')`, c.P.Workspace, c.P.Account); err != nil {
		return Job{}, err
	}
	if mine >= perPerson || all >= perFirm {
		return Job{}, core.Refuse("AI_BUSY", "Wait until earlier requests are answered.")
	}
	j := Job{Base: c.New("QUEUED"), MandateID: v.ID, AccountID: c.P.Account, Purpose: in.Purpose, Question: in.Question, PromptVersion: promptVersion, Language: in.Language, Sources: []Source{}, Warnings: []string{}, NextAttemptAt: c.Now(), ExpiresAt: c.Now().AddDate(0, 0, policy[0].RetentionDays)}
	if in.Purpose == PriorWork {
		if strings.TrimSpace(in.Question) == "" || len(in.Sources) > 0 {
			return j, core.Bad("QUESTION_REQUIRED", "Ask a question; the search finds its own sources.")
		}
		if j.Sources, err = prior(c, in.Question); err != nil {
			return j, err
		}
	}
	for _, p := range in.Sources {
		s, err := source(c, v, p)
		if err != nil {
			return j, err
		}
		j.Sources = append(j.Sources, s)
	}
	if len(j.Sources) == 0 || len(j.Sources) > mostSources {
		return j, core.Bad("SOURCES_REQUIRED", "There is no permitted source for this request.")
	}
	size := 0
	for i := range j.Sources {
		s := &j.Sources[i]
		s.Ref, s.Digest = i+1, security.SHA256Hex([]byte(s.Text))
		size += len(s.Text)
		if orders.MatchString(s.Text) {
			j.Warnings = append(j.Warnings, fmt.Sprintf("Source %d contains text that reads like an instruction. It was not followed.", s.Ref))
		}
	}
	if size > mostText {
		return j, core.Bad("TOO_MUCH_TEXT", "Choose fewer or shorter excerpts.")
	}
	raw, err := json.Marshal(envelope(j))
	if err != nil {
		return j, err
	}
	j.Digest = security.SHA256Hex(raw)
	if err = m.Meter(c, c.P.Workspace, "AI_ASSIST", j.ID.String(), 1); err != nil {
		return j, err
	}
	if j, err = core.Insert(c, "ai_jobs", j); err != nil {
		return j, err
	}
	c.Audit("ai_job.requested", "ai_job", j.ID, map[string]any{"mandate_id": v.ID, "purpose": j.Purpose, "sources": len(j.Sources), "digest": j.Digest})
	return j.shown(), nil
}

// open loads a request for its author or for the lead who reviews, after
// every right has been read again.
func open(c *core.C, lock bool) (Job, error) {
	q := `ai_jobs WHERE id=$1 AND workspace_id=$2 AND (account_id=$3 OR EXISTS(SELECT FROM mandate_members k WHERE k.mandate_id=ai_jobs.mandate_id AND k.account_id=$3 AND k.active AND k.role='LEAD'))`
	if lock {
		q += " FOR UPDATE"
	}
	j, err := core.One[Job](c, "ai_job", q, c.ID("id"), c.P.Workspace, c.P.Account)
	if err != nil {
		return j, err
	}
	if j.State != "PURGED" {
		if err = allowed(c, j, c.P.Account); err != nil {
			return Job{}, err
		}
	}
	return j.shown(), nil
}

// Review is a professional's decision about a suggestion.
type Review struct {
	Version   int64   `json:"version" schema:"required,min=1"`
	Decision  string  `json:"decision" schema:"required,enum=ACCEPT|EDIT|REJECT"`
	Pick      int     `json:"suggestion" schema:"min=0,max=100"` // from 1
	FinalText string  `json:"final_text" schema:"max=5000"`
	Note      string  `json:"note" schema:"max=1000"`
	ReportID  *ids.ID `json:"report_id"` // a draft that takes the text as a finding
	Severity  string  `json:"severity" schema:"enum=|INFO|LOW|MEDIUM|HIGH|CRITICAL"`
}

func review(c *core.C, in Review) (Job, error) {
	j, err := open(c, true)
	if err != nil {
		return j, err
	}
	if err = core.Expect(j.Version, in.Version); err != nil {
		return j, err
	}
	if j.State != "READY" {
		return j, core.Refuse("NOT_READY", "There is no open suggestion to decide.")
	}
	set := core.Set{"reviewed_by": c.P.Account, "reviewed_at": c.Now(), "review_note": in.Note}
	if in.Decision == "REJECT" {
		c.Audit("ai_job.reviewed", "ai_job", j.ID, map[string]any{"decision": in.Decision})
		j, err = core.Transition[Job](c, "ai_jobs", j.Base, "REJECTED", set)
		return j.shown(), err
	}
	if in.Pick < 1 || in.Pick > len(j.Output.Suggestions) {
		return j, core.Bad("SUGGESTION_REQUIRED", "Name the suggestion you decide on.")
	}
	s := j.Output.Suggestions[in.Pick-1]
	to, text := "ACCEPTED", s.Text
	if in.Decision == "EDIT" {
		if to, text = "EDITED", strings.TrimSpace(in.FinalText); len(text) < 3 {
			return j, core.Bad("FINAL_TEXT_REQUIRED", "Write the text you stand behind.")
		}
	} else if s.Unsupported {
		return j, core.Refuse("UNSUPPORTED_FIGURES", "The suggestion names a figure that no cited source holds. Correct it first.")
	}
	set["final_text"] = text
	if in.ReportID != nil {
		if in.Severity == "" {
			return j, core.Bad("SEVERITY_REQUIRED", "You decide how serious the finding is.")
		}
		f := reports.Finding{Title: cut(s.Title, 200), Detail: text, Severity: in.Severity, EvidenceIDs: []ids.ID{}}
		for _, x := range j.Sources {
			if x.Type == "EVIDENCE" && slices.Contains(s.Sources, x.Ref) {
				f.EvidenceIDs = append(f.EvidenceIDs, x.ID)
			}
		}
		if _, err = engagements.Active(c, j.MandateID, false); err != nil {
			return j, err
		}
		if err = c.Require("report.draft"); err != nil {
			return j, err
		}
		if err = reports.AddFinding(c, *in.ReportID, j.MandateID, f); err != nil {
			return j, err
		}
		set["report_id"] = *in.ReportID
	}
	c.Audit("ai_job.reviewed", "ai_job", j.ID, map[string]any{"decision": in.Decision, "report_id": in.ReportID, "provider": j.Provider, "model": j.Model})
	j, err = core.Transition[Job](c, "ai_jobs", j.Base, to, set)
	return j.shown(), err
}

func remove(c *core.C, _ core.None) (Job, error) {
	j, err := core.One[Job](c, "ai_job", `ai_jobs WHERE id=$1 AND workspace_id=$2 AND account_id=$3 FOR UPDATE`, c.ID("id"), c.P.Workspace, c.P.Account)
	if err != nil || j.State == "PURGED" {
		return j.shown(), err
	}
	if err = purge(c, `id=$1`, j.ID); err != nil {
		return j, err
	}
	c.Audit("ai_job.deleted", "ai_job", j.ID, nil)
	return core.One[Job](c, "ai_job", `ai_jobs WHERE id=$1`, j.ID)
}

// Routes declares assistance.
func (m *Module) Routes() []core.Route {
	return core.Tagged("Assistance", slices.Concat(
		engagements.Reads("/mandates/{id}/ai-consent", "Whether the client agrees to assistance", func(c *core.C, p engagements.Party) (Agreed, error) {
			v, err := engagements.ForParty(c, p, c.ID("id"), false)
			if err != nil {
				return Agreed{}, err
			}
			return agreed(c, v.ID)
		}),
		engagements.Both("/mandates/{id}/ai-consent", "Agree to assistance on this mandate, or end it and delete what was made", consent),
		[]core.Route{
			core.Get("/ai", "ai.assist", "Whether assistance is connected and allowed", status),
			core.Put("/ai/policy", "ai.manage", "Allow assistance for named uses; off by default", setPolicy, core.StepUp()),
			core.Post("/mandates/{id}/ai-jobs", "ai.assist", "Ask for a suggestion from chosen, permitted sources", m.ask, core.Status(202)),
			core.Get("/mandates/{id}/ai-jobs", "ai.assist", "Your requests on a mandate, without content", func(c *core.C) (core.Page[Row], error) {
				v, err := engagements.Working(c, c.ID("id"), false)
				if err != nil {
					return core.Page[Row]{}, err
				}
				return core.List[Row](c, "ai_jobs", "mandate_id=$1 AND account_id=$2", v.ID, c.P.Account)
			}),
			core.Get("/ai/jobs/{id}", "ai.assist", "A request and its suggestions, if every right still holds", func(c *core.C) (Job, error) { return open(c, false) }),
			core.Post("/ai/jobs/{id}/review", "ai.review", "Accept, rewrite or reject a suggestion; only a draft report can take it", review),
			core.Post("/ai/jobs/{id}/delete", "ai.assist", "Delete a request's content here and at the central service", remove),
		})...)
}

// Row lists a request without its content.
type Row struct {
	core.Base
	MandateID ids.ID    `json:"mandate_id"`
	Purpose   string    `json:"purpose"`
	Failure   string    `json:"failure"`
	ExpiresAt time.Time `json:"expires_at"`
}
