// Package evidence runs the data room of a mandate. Media & Document holds
// the bytes; this package decides who may see which file, for what purpose
// and for how long, and records every access.
package evidence

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Changed tells sources that a file was accepted, replaced or quarantined.
var Changed = core.Event("professional.evidence.changed.v1", "evidence", map[string]any{"evidence_id": core.UUID, "mandate_id": core.UUID, "workspace_id": core.UUID, "category": core.Str, "revision": core.Int, "state": core.Str, "sha256": core.Str})

func init() {
	core.Machine("evidence_items", "REQUESTED>PROVIDED,REQUESTED>UNAVAILABLE,UNAVAILABLE>PROVIDED,PROVIDED>ACCEPTED,PROVIDED>REJECTED,REJECTED>PROVIDED,ACCEPTED>PROVIDED,PROVIDED>QUARANTINED,ACCEPTED>QUARANTINED,REJECTED>QUARANTINED,QUARANTINED>PROVIDED")
	core.Machine("room_questions", "OPEN>ANSWERED")
	core.Machine("legal_holds", "ACTIVE>RELEASED")
}

// Module is the data room.
type Module struct{}

// Item is one required or provided document.
type Item struct {
	core.Base
	MandateID       ids.ID     `json:"mandate_id"`
	Category        string     `json:"category"`
	Label           string     `json:"label"`
	Folder          string     `json:"folder"`
	Tags            []string   `json:"tags"`
	Required        bool       `json:"required"`
	RequestedFrom   string     `json:"requested_from"`
	DueOn           *time.Time `json:"due_on"`
	Confidentiality string     `json:"confidentiality"`
	Disciplines     []string   `json:"disciplines"`
	Source          string     `json:"source"`
	Provenance      string     `json:"provenance"`
	PropertyRef     *ids.ID    `json:"property_ref"`
	MediaID         *ids.ID    `json:"media_id"`
	Revision        int        `json:"revision"`
	SHA256          string     `json:"sha256"`
	SizeBytes       int64      `json:"size_bytes"`
	MIME            string     `json:"mime_type"`
	DocumentDate    *time.Time `json:"document_date"`
	ExpiresOn       *time.Time `json:"expires_on"`
	UploadedBy      string     `json:"uploaded_by"`
	ClientVisible   bool       `json:"client_visible"`
	Reason          string     `json:"reason"`
	CreatedBy       *ids.ID    `json:"created_by"`
}

// Spec describes a document that is wanted or shared.
type Spec struct {
	Category        string    `json:"category" schema:"required,enum=PROPERTY|OWNERSHIP|IDENTITY|TITLE|SURVEY|PLANNING|BUILDING|AGREEMENT|PAYMENT|DISPUTE|PHOTO|DRAWING|MODEL|CALCULATION|INSURANCE|OTHER"`
	Label           string    `json:"label" schema:"required,min=2,max=200"`
	Folder          string    `json:"folder" schema:"max=200"`
	Tags            []string  `json:"tags" schema:"max=40,items=20"`
	Required        bool      `json:"required"`
	DueOn           core.Date `json:"due_on" schema:"format=date"`
	Confidentiality string    `json:"confidentiality" schema:"required,enum=STANDARD|PRIVILEGED|SEALED"`
	Disciplines     []string  `json:"disciplines" schema:"format=code,items=20"`
	ClientVisible   bool      `json:"client_visible"`
}

// Requests is a document checklist.
type Requests struct {
	From  string `json:"from" schema:"required,enum=CLIENT|TEAM"`
	Items []Spec `json:"items" schema:"required,items=100"`
}

// FileInput names an uploaded file and where it comes from.
type FileInput struct {
	MediaID      ids.ID    `json:"media_id" schema:"required"`
	Provenance   string    `json:"provenance" schema:"required,min=3,max=500"`
	DocumentDate core.Date `json:"document_date" schema:"format=date"`
	ExpiresOn    core.Date `json:"expires_on" schema:"format=date"`
}

// NewFile shares a file nobody asked for.
type NewFile struct {
	Spec
	FileInput
}

// Items is a list answer.
type Items struct {
	Items []Item `json:"items"`
}

func (s Spec) item(b core.Base, v engagements.Mandate) Item {
	i := Item{Base: b, MandateID: v.ID, Category: s.Category, Label: s.Label, Folder: s.Folder, Tags: s.Tags, Required: s.Required, Confidentiality: s.Confidentiality, Disciplines: s.Disciplines, ClientVisible: s.ClientVisible, PropertyRef: v.PropertyRef}
	i.DueOn = core.Day(s.DueOn)
	return i
}

func (m *Module) request(c *core.C, in Requests) (Items, error) {
	v, err := engagements.Active(c, c.ID("id"), false)
	out := Items{Items: []Item{}}
	if err != nil {
		return out, err
	}
	for _, s := range in.Items {
		i := s.item(c.New("REQUESTED"), v)
		i.RequestedFrom, i.CreatedBy, i.ClientVisible = in.From, &c.P.Account, in.From == "CLIENT" || s.ClientVisible
		if i, err = core.Insert(c, "evidence_items", i); err != nil {
			return out, err
		}
		out.Items = append(out.Items, i)
	}
	c.Audit("evidence.requested", "mandate", v.ID, map[string]any{"count": len(in.Items), "from": in.From})
	if in.From == "CLIENT" {
		err = engagements.TellClient(c, v.ClientID, "Your professional needs documents from you", "mandate", v.ID, "evidence-request:"+out.Items[0].ID.String())
	}
	return out, err
}

// canSee is the SQL rule for a team member: standard files of their
// discipline, or an explicit live grant. The lead sees everything but the
// sealed files that others wrote.
const canSee = `(EXISTS(SELECT 1 FROM mandate_members k WHERE k.mandate_id=evidence_items.mandate_id AND k.account_id=$1 AND k.active AND (k.role='LEAD' AND evidence_items.confidentiality<>'SEALED' OR evidence_items.confidentiality='STANDARD' AND (evidence_items.disciplines='{}' OR k.discipline=ANY(evidence_items.disciplines)))) AND evidence_items.workspace_id=$2
 OR (evidence_items.created_by=$1 OR EXISTS(SELECT 1 FROM evidence_grants g WHERE g.item_id=evidence_items.id AND g.account_id=$1 AND g.revoked_at IS NULL AND g.expires_at>now())) AND EXISTS(SELECT 1 FROM mandate_members k WHERE k.mandate_id=evidence_items.mandate_id AND k.account_id=$1 AND k.active) AND evidence_items.workspace_id=$2)`

// Seen reports whether an account may still see a file at the given bytes.
func Seen(c *core.C, account, workspace, id ids.ID, sha256 string) (bool, error) {
	return c.Exists(`evidence_items WHERE id=$3 AND sha256=$4 AND confidentiality='STANDARD' AND state IN ('PROVIDED','ACCEPTED') AND `+canSee, account, workspace, id, sha256)
}

// Visible loads an item the principal may see.
func Visible(c *core.C, id ids.ID, lock bool) (Item, error) {
	q := `evidence_items WHERE id=$3 AND ` + canSee
	if lock {
		q += " FOR UPDATE"
	}
	return core.One[Item](c, "evidence", q, c.P.Account, c.P.Workspace, id)
}

func (m *Module) own(c *core.C, in FileInput) (core.File, error) {
	return c.File(in.MediaID, platform.DomainProfessionalServices, c.P.Account)
}

// partyFile checks a client's file in the client's own domain, or one the
// client uploaded here through the private link.
func (m *Module) partyFile(c *core.C, p engagements.Party, in FileInput) (core.File, error) {
	if p.Domain == "" {
		return c.File(in.MediaID, platform.DomainProfessionalServices, p.Client)
	}
	return c.File(in.MediaID, p.Domain, p.ID, p.Org)
}

func (m *Module) provide(c *core.C, i Item, in FileInput, f core.File, source, by string) (Item, error) {
	if i.State != "" { // a new version of an existing item
		if used, err := c.Exists(`evidence_versions WHERE item_id=$1 AND sha256=$2`, i.ID, f.SHA256); err != nil || used {
			return i, errors.Join(err, core.Refuse("SAME_FILE", "This version is already on record."))
		}
	}
	// A quarantined file never comes back under another label.
	if bad, err := c.Exists(`evidence_items WHERE sha256=$1 AND state='QUARANTINED'`, f.SHA256); err != nil || bad {
		return i, errors.Join(err, core.Refuse("EVIDENCE_QUARANTINED", "This file was found unreliable and cannot be used."))
	}
	set := core.Set{"media_id": f.ID, "revision": i.Revision + 1, "sha256": f.SHA256, "size_bytes": f.Size, "mime_type": f.MIME, "source": source, "provenance": in.Provenance, "document_date": core.Day(in.DocumentDate), "expires_on": core.Day(in.ExpiresOn), "uploaded_by": by, "reason": ""}
	var err error
	if i.State == "PROVIDED" {
		i, err = core.Update[Item](c, "evidence_items", i.ID, i.Version, set)
	} else {
		i, err = core.Transition[Item](c, "evidence_items", i.Base, "PROVIDED", set)
	}
	if err != nil {
		return i, err
	}
	if _, err = c.Exec(`INSERT INTO evidence_versions(item_id,revision,media_id,sha256,size_bytes,mime_type,source,provenance,uploaded_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, i.ID, i.Revision, f.ID, f.SHA256, f.Size, f.MIME, source, in.Provenance, by); err != nil {
		return i, err
	}
	// Files that arrive during a hold are held too.
	if _, err = c.Exec(`INSERT INTO media_holds(hold_id,media_id,action) SELECT id,$2,'PLACE' FROM legal_holds WHERE mandate_id=$1 AND state='ACTIVE' AND $3 ON CONFLICT DO NOTHING`, i.MandateID, f.ID, f.OwnerDomain == string(platform.DomainProfessionalServices)); err != nil {
		return i, err
	}
	c.Audit("evidence.provided", "evidence", i.ID, map[string]any{"revision": i.Revision, "sha256": f.SHA256, "source": source})
	return i, changed(c, i)
}

func changed(c *core.C, i Item) error {
	return c.Emit(Changed, "evidence", i.ID, map[string]any{"evidence_id": i.ID, "mandate_id": i.MandateID, "workspace_id": i.WorkspaceID, "category": i.Category, "revision": i.Revision, "state": i.State, "sha256": i.SHA256})
}

func (m *Module) add(c *core.C, in NewFile, f core.File) (Item, error) {
	v, err := engagements.Active(c, c.ID("id"), false)
	if err != nil {
		return Item{}, err
	}
	if _, err = engagements.MemberOf(c, v.ID, c.P.Account); err != nil {
		return Item{}, err
	}
	i := in.item(c.New("REQUESTED"), v)
	i.RequestedFrom, i.CreatedBy = "TEAM", &c.P.Account
	if i, err = core.Insert(c, "evidence_items", i); err != nil {
		return i, err
	}
	return m.provide(c, i, in.FileInput, f, "PROVIDER", c.P.Account.String())
}

func (m *Module) upload(c *core.C, in FileInput, f core.File) (Item, error) {
	i, err := Visible(c, c.ID("id"), true)
	if err != nil {
		return i, err
	}
	if _, err = engagements.Active(c, i.MandateID, false); err != nil {
		return i, err
	}
	if i.RequestedFrom == "CLIENT" && i.State != "REQUESTED" && i.State != "UNAVAILABLE" {
		return i, core.Refuse("CLIENT_FILE", "The client replaces their own file.")
	}
	return m.provide(c, i, in, f, "PROVIDER", c.P.Account.String())
}

// Assessment is the professional's judgement of a file.
type Assessment struct {
	Outcome string `json:"outcome" schema:"required,enum=ACCEPTED|REJECTED|UNAVAILABLE"`
	Reason  string `json:"reason" schema:"max=1000"`
}

func (m *Module) assess(c *core.C, in Assessment) (Item, error) {
	i, err := Visible(c, c.ID("id"), true)
	if err != nil {
		return i, err
	}
	if in.Outcome != "ACCEPTED" && len(in.Reason) < 3 {
		return i, core.Bad("REASON_REQUIRED", "Say what is wrong or missing.")
	}
	if i, err = core.Transition[Item](c, "evidence_items", i.Base, in.Outcome, core.Set{"reason": in.Reason}); err != nil {
		return i, err
	}
	c.Audit("evidence."+strings.ToLower(in.Outcome), "evidence", i.ID, map[string]any{"revision": i.Revision})
	if in.Outcome == "REJECTED" && i.RequestedFrom == "CLIENT" {
		v, err := engagements.Working(c, i.MandateID, false)
		if err == nil {
			err = engagements.TellClient(c, v.ClientID, "A document needs to be replaced", "mandate", v.ID, fmt.Sprintf("evidence-rejected:%s:%d", i.ID, i.Version))
		}
		if err != nil {
			return i, err
		}
	}
	return i, changed(c, i)
}

// GrantInput gives a colleague on the mandate access to one file.
type GrantInput struct {
	AccountID   ids.ID    `json:"account_id" schema:"required"`
	Permissions []string  `json:"permissions" schema:"required,enum=VIEW|DOWNLOAD|SHARE,items=3"`
	Purpose     string    `json:"purpose" schema:"required,min=3,max=300"`
	ExpiresAt   time.Time `json:"expires_at" schema:"required"`
}

// Grant is a time-limited permission.
type Grant struct {
	ID          ids.ID     `json:"id"`
	WorkspaceID ids.ID     `json:"workspace_id"`
	MandateID   ids.ID     `json:"mandate_id"`
	ItemID      ids.ID     `json:"item_id"`
	AccountID   ids.ID     `json:"account_id"`
	Permissions []string   `json:"permissions"`
	Purpose     string     `json:"purpose"`
	GrantedBy   ids.ID     `json:"granted_by"`
	ExpiresAt   time.Time  `json:"expires_at"`
	RevokedAt   *time.Time `json:"revoked_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

func (m *Module) mayShare(c *core.C, i Item) error {
	k, err := engagements.MemberOf(c, i.MandateID, c.P.Account)
	if err != nil {
		return err
	}
	if k.Role == "LEAD" || i.CreatedBy != nil && *i.CreatedBy == c.P.Account {
		return nil
	}
	ok, err := c.Exists(`evidence_grants WHERE item_id=$1 AND account_id=$2 AND 'SHARE'=ANY(permissions) AND revoked_at IS NULL AND expires_at>now()`, i.ID, c.P.Account)
	if err == nil && !ok {
		err = apperrors.PermissionDenied("Only the lead or the owner of the file shares it.")
	}
	return err
}

func (m *Module) grant(c *core.C, in GrantInput) (Grant, error) {
	i, err := Visible(c, c.ID("id"), true)
	if err != nil {
		return Grant{}, err
	}
	if err = m.mayShare(c, i); err != nil {
		return Grant{}, err
	}
	if _, err = engagements.Active(c, i.MandateID, false); err != nil {
		return Grant{}, err
	}
	if _, err = engagements.MemberOf(c, i.MandateID, in.AccountID); err != nil {
		return Grant{}, err
	}
	if !in.ExpiresAt.After(c.Now()) || in.ExpiresAt.After(c.Now().AddDate(1, 0, 0)) {
		return Grant{}, core.Bad("INVALID_EXPIRY", "Access lasts at most one year.")
	}
	g, err := core.Insert(c, "evidence_grants", Grant{ID: ids.New(), WorkspaceID: i.WorkspaceID, MandateID: i.MandateID, ItemID: i.ID, AccountID: in.AccountID, Permissions: in.Permissions, Purpose: in.Purpose, GrantedBy: c.P.Account, ExpiresAt: in.ExpiresAt})
	c.Audit("evidence.access_granted", "evidence", i.ID, map[string]any{"account_id": in.AccountID, "permissions": in.Permissions, "expires_at": in.ExpiresAt})
	return g, err
}

func (m *Module) revoke(c *core.C) (core.None, error) {
	i, err := Visible(c, c.ID("id"), true)
	if err == nil {
		err = m.mayShare(c, i)
	}
	if err != nil {
		return core.None{}, err
	}
	n, err := c.Exec(`UPDATE evidence_grants SET revoked_at=now() WHERE id=$1 AND item_id=$2 AND revoked_at IS NULL`, c.ID("grant_id"), i.ID)
	if err == nil && n == 0 {
		err = core.Missing("grant")
	}
	c.Audit("evidence.access_revoked", "evidence", i.ID, map[string]any{"grant_id": c.ID("grant_id")})
	return core.None{}, err
}

// Left ends the grants of a person who leaves a mandate. Their membership
// already ended, which alone closes the room to them.
func (m *Module) Left(c *core.C, v engagements.Mandate, account ids.ID) error {
	_, err := c.Exec(`UPDATE evidence_grants SET revoked_at=now() WHERE mandate_id=$1 AND account_id=$2 AND revoked_at IS NULL`, v.ID, account)
	return err
}

// Ended ends every grant of a finished mandate.
func (m *Module) Ended(c *core.C, v engagements.Mandate) error {
	_, err := c.Exec(`UPDATE evidence_grants SET revoked_at=now() WHERE mandate_id=$1 AND revoked_at IS NULL`, v.ID)
	return err
}

// Open is one recorded access. Apps show the watermark over the document;
// the stored file itself is not altered.
type Open struct {
	core.Link
	AccessID  ids.ID `json:"access_id"`
	SHA256    string `json:"sha256"`
	Watermark string `json:"watermark"`
}

// Purpose is why someone opens a file.
type Purpose struct {
	Purpose string `json:"purpose" schema:"required,min=3,max=100"`
}

// Log records an access decision.
func Log(c *core.C, workspace ids.ID, mandate *ids.ID, kind string, subject ids.ID, actor, action, purpose, mark string, granted bool) (ids.ID, error) {
	id := ids.New()
	_, err := c.Exec(`INSERT INTO access_log(id,workspace_id,mandate_id,subject_type,subject_id,actor,action,purpose,watermark,granted) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, id, workspace, mandate, kind, subject, actor, action, purpose, mark, granted)
	return id, err
}

// Fetch records the access, checks that the bytes are still the recorded
// ones and returns a short-lived address.
func Fetch(c *core.C, workspace ids.ID, mandate *ids.ID, kind string, subject, media ids.ID, sha256, actor, name, purpose string) (Open, error) {
	mark := fmt.Sprintf("Confidential. Opened by %s on %s for: %s", name, c.Now().UTC().Format("2006-01-02 15:04 MST"), purpose)
	id, err := Log(c, workspace, mandate, kind, subject, actor, "DOWNLOAD", purpose, mark, true)
	if err != nil {
		return Open{}, err
	}
	if err = c.Unchanged(media, sha256); err != nil {
		return Open{}, err
	}
	l, err := c.Download(c, media, purpose)
	return Open{Link: l, AccessID: id, SHA256: sha256, Watermark: mark}, err
}

func usable(c *core.C, i Item) error {
	if i.MediaID == nil {
		return core.Refuse("NOT_PROVIDED", "This document has not been provided.")
	}
	if i.State == "QUARANTINED" {
		return core.Denied("EVIDENCE_QUARANTINED", "This file was found unreliable and is locked.")
	}
	return nil
}

func (m *Module) download(c *core.C, in Purpose) (Open, error) {
	i, err := Visible(c, c.ID("id"), false)
	if err != nil {
		return Open{}, err
	}
	if err = usable(c, i); err != nil {
		return Open{}, err
	}
	v, err := engagements.Working(c, i.MandateID, false)
	if err != nil {
		return Open{}, err
	}
	// After the mandate a professional keeps their own work, not the client's papers.
	if i.Source == "CLIENT" {
		if _, err = engagements.Active(c, v.ID, false); err != nil {
			return Open{}, err
		}
	}
	return Fetch(c, i.WorkspaceID, &i.MandateID, "EVIDENCE", i.ID, *i.MediaID, i.SHA256, c.P.Account.String(), c.P.Name, in.Purpose)
}

func forParty(c *core.C, p engagements.Party, id ids.ID, lock bool) (Item, engagements.Mandate, error) {
	i, err := core.One[Item](c, "evidence", `evidence_items WHERE id=$1 AND client_visible AND confidentiality='STANDARD'`, id)
	if err != nil {
		return i, engagements.Mandate{}, err
	}
	v, err := engagements.ForParty(c, p, i.MandateID, false)
	if err != nil {
		return Item{}, v, core.Missing("evidence")
	}
	if lock {
		i, err = core.One[Item](c, "evidence", `evidence_items WHERE id=$1 FOR UPDATE`, id)
	}
	return i, v, err
}

func (m *Module) partyProvide(c *core.C, p engagements.Party, in FileInput, f core.File) (Item, error) {
	i, v, err := forParty(c, p, c.ID("id"), true)
	if err != nil {
		return i, err
	}
	if i.RequestedFrom != "CLIENT" {
		return i, apperrors.PermissionDenied("This document was not requested from you.")
	}
	if v.State != "ACTIVE" && v.State != "PAUSED" {
		return i, core.Refuse("MANDATE_NOT_ACTIVE", "The mandate has ended.")
	}
	if i, err = m.provide(c, i, in, f, "CLIENT", p.Name()); err != nil {
		return i, err
	}
	return i, c.Notify(core.Notice{Kind: "EVIDENCE", Account: v.LeadID, Workspace: v.WorkspaceID, Title: "A client provided a document", Message: "Open the data room to review it.", LinkType: "mandate", Link: v.ID, Dedupe: fmt.Sprintf("evidence:%s:%d", i.ID, i.Revision)})
}

// Question is a clarification in the data room.
type Question struct {
	core.Base
	MandateID  ids.ID     `json:"mandate_id"`
	ItemID     *ids.ID    `json:"item_id"`
	Side       string     `json:"side"`
	AskedBy    string     `json:"asked_by"`
	Question   string     `json:"question"`
	Answer     string     `json:"answer"`
	AnsweredBy string     `json:"answered_by"`
	AnsweredAt *time.Time `json:"answered_at"`
}

// QuestionInput asks.
type QuestionInput struct {
	ItemID   *ids.ID `json:"item_id"`
	Question string  `json:"question" schema:"required,min=5,max=3000"`
}

// AnswerInput answers.
type AnswerInput struct {
	Answer string `json:"answer" schema:"required,min=1,max=5000"`
}

func (m *Module) ask(c *core.C, v engagements.Mandate, side, by string, in QuestionInput) (Question, error) {
	if in.ItemID != nil {
		if ok, err := c.Exists(`evidence_items WHERE id=$1 AND mandate_id=$2`, in.ItemID, v.ID); err != nil || !ok {
			return Question{}, errors.Join(err, core.Missing("evidence"))
		}
	}
	return core.Insert(c, "room_questions", Question{Base: core.Base{ID: ids.New(), WorkspaceID: v.WorkspaceID, State: "OPEN"}, MandateID: v.ID, ItemID: in.ItemID, Side: side, AskedBy: by, Question: in.Question})
}

func (m *Module) answer(c *core.C, mandate ids.ID, side, by, text string) (Question, error) {
	q, err := core.One[Question](c, "question", `room_questions WHERE id=$1 AND mandate_id=$2 AND side<>$3 FOR UPDATE`, c.ID("question_id"), mandate, side)
	if err != nil {
		return q, err
	}
	return core.Transition[Question](c, "room_questions", q.Base, "ANSWERED", core.Set{"answer": text, "answered_by": by, "answered_at": c.Now()})
}

// Note is a private work note of one professional. Nobody else reads it, not
// even the firm's owner, and it never enters search or AI requests.
type Note struct {
	ID          ids.ID    `json:"id"`
	Version     int64     `json:"version"`
	WorkspaceID ids.ID    `json:"workspace_id"`
	MandateID   ids.ID    `json:"mandate_id"`
	AccountID   ids.ID    `json:"account_id"`
	Privileged  bool      `json:"privileged"`
	Body        string    `json:"body"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// NoteInput writes a note.
type NoteInput struct {
	Privileged bool   `json:"privileged"`
	Body       string `json:"body" schema:"required,min=1,max=20000"`
}

// Hold keeps the records of a mandate from deletion.
type Hold struct {
	core.Base
	MandateID  ids.ID     `json:"mandate_id"`
	Reason     string     `json:"reason"`
	Reference  string     `json:"reference"`
	PlacedBy   string     `json:"placed_by"`
	ReleasedBy string     `json:"released_by"`
	ReleasedAt *time.Time `json:"released_at"`
}

// HoldInput places a hold.
type HoldInput struct {
	MandateID ids.ID `json:"mandate_id" schema:"required"`
	Reason    string `json:"reason" schema:"required,min=5,max=1000"`
	Reference string `json:"reference" schema:"required,min=3,max=100"`
}

func (m *Module) hold(c *core.C, v engagements.Mandate, in HoldInput, by string) (Hold, error) {
	h, err := core.Insert(c, "legal_holds", Hold{Base: core.Base{ID: ids.New(), WorkspaceID: v.WorkspaceID, State: "ACTIVE"}, MandateID: v.ID, Reason: in.Reason, Reference: in.Reference, PlacedBy: by})
	if err != nil {
		return h, err
	}
	// Media can only hold files of this service's own domain.
	_, err = c.Exec(`INSERT INTO media_holds(hold_id,media_id,action) SELECT DISTINCT $1::uuid,media_id,'PLACE' FROM evidence_versions WHERE item_id IN (SELECT id FROM evidence_items WHERE mandate_id=$2) AND source='PROVIDER' ON CONFLICT DO NOTHING`, h.ID, v.ID)
	c.Audit("hold.placed", "mandate", v.ID, map[string]any{"hold_id": h.ID, "reference": in.Reference, "by": by})
	return h, err
}

// Blockers keeps a practice open while a legal hold is active.
func (m *Module) Blockers(c *core.C, spaces []ids.ID) ([]string, error) {
	held, err := c.Exists(`legal_holds WHERE state='ACTIVE' AND mandate_id IN (SELECT id FROM mandates WHERE workspace_id=ANY($1))`, spaces)
	if err != nil || !held {
		return nil, err
	}
	return []string{"Release or resolve legal holds first."}, nil
}

// Keep places a hold once for a reference.
func (m *Module) Keep(c *core.C, v engagements.Mandate, reason, reference, by string) error {
	if held, err := c.Exists(`legal_holds WHERE mandate_id=$1 AND reference=$2`, v.ID, reference); err != nil || held {
		return err
	}
	_, err := m.hold(c, v, HoldInput{MandateID: v.ID, Reason: reason, Reference: reference}, by)
	return err
}

// LetGo releases the hold that Keep placed for a reference.
func (m *Module) LetGo(c *core.C, mandate ids.ID, reference, by string) error {
	h, err := core.One[Hold](c, "hold", `legal_holds WHERE mandate_id=$1 AND reference=$2 AND state='ACTIVE' FOR UPDATE`, mandate, reference)
	if core.Code(err) == "HOLD_NOT_FOUND" {
		return nil
	}
	if err == nil {
		_, err = m.release(c, h, by)
	}
	return err
}

// HandOver copies the references of documents to a new professional of the
// same client. The bytes, their digest and their origin stay the same.
func (m *Module) HandOver(c *core.C, from, to engagements.Mandate, items []ids.ID, by string) error {
	for _, id := range items {
		i, err := core.One[Item](c, "document", `evidence_items WHERE id=$1 AND mandate_id=$2 AND client_visible AND confidentiality='STANDARD' AND state IN ('PROVIDED','ACCEPTED')`, id, from.ID)
		if err != nil {
			return err
		}
		n := i
		n.Base, n.MandateID, n.Required, n.RequestedFrom, n.Revision, n.CreatedBy = core.Base{ID: ids.New(), WorkspaceID: to.WorkspaceID, State: "REQUESTED"}, to.ID, false, "CLIENT", 0, nil
		if n, err = core.Insert(c, "evidence_items", n); err != nil {
			return err
		}
		f := core.File{ID: *i.MediaID, SHA256: i.SHA256, Size: i.SizeBytes, MIME: i.MIME}
		if _, err = m.provide(c, n, FileInput{MediaID: f.ID, Provenance: "Handed over from mandate " + from.ID.String() + ". " + i.Provenance}, f, "CLIENT", by); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) release(c *core.C, h Hold, by string) (Hold, error) {
	h, err := core.Transition[Hold](c, "legal_holds", h.Base, "RELEASED", core.Set{"released_by": by, "released_at": c.Now()})
	if err != nil {
		return h, err
	}
	_, err = c.Exec(`INSERT INTO media_holds(hold_id,media_id,action) SELECT hold_id,media_id,'RELEASE' FROM media_holds WHERE hold_id=$1 AND action='PLACE' ON CONFLICT DO NOTHING`, h.ID)
	c.Audit("hold.released", "mandate", h.MandateID, map[string]any{"hold_id": h.ID, "by": by})
	return h, err
}

// SyncHolds tells Media which files to keep. A failure is retried and stays
// visible; nothing here assumes that a hold was placed.
func SyncHolds(e *core.Env) func(context.Context) error {
	return func(ctx context.Context) error {
		rows, err := e.RT.Pool.Query(ctx, `SELECT h.hold_id,h.media_id,h.action,h.attempts FROM media_holds h WHERE h.done_at IS NULL AND h.next_at<=now() AND h.attempts<20 AND (h.action='PLACE' OR EXISTS(SELECT 1 FROM media_holds p WHERE p.hold_id=h.hold_id AND p.media_id=h.media_id AND p.action='PLACE' AND p.done_at IS NOT NULL)) ORDER BY h.next_at LIMIT 50`)
		if err != nil {
			return err
		}
		type work struct {
			hold, media ids.ID
			action      string
			attempts    int
		}
		var list []work
		for rows.Next() {
			var w work
			if err = rows.Scan(&w.hold, &w.media, &w.action, &w.attempts); err != nil {
				rows.Close()
				return err
			}
			list = append(list, w)
		}
		rows.Close()
		for _, w := range list {
			err := e.Call(ctx, core.Remote{Client: e.RT.Media, Name: "Media & Document", Method: http.MethodPost, Path: "/internal/v1/media/" + url.PathEscape(w.media.String()) + "/case-holds", Key: "hold:" + w.hold.String() + ":" + w.media.String() + ":" + w.action, Body: map[string]any{"case_id": w.hold, "action": w.action}}, nil)
			var re *httpx.RemoteError
			if errors.As(err, &re) && re.Code == "MEDIA_HOLD_CHANGED" {
				err = nil // the hold is already in that state
			}
			if err != nil {
				_, err = e.RT.Pool.Exec(ctx, `UPDATE media_holds SET attempts=attempts+1,next_at=now()+make_interval(mins=>least(60,1<<least(attempts,6))),error=left($4,300) WHERE hold_id=$1 AND media_id=$2 AND action=$3`, w.hold, w.media, w.action, err.Error())
			} else {
				_, err = e.RT.Pool.Exec(ctx, `UPDATE media_holds SET done_at=now(),error='' WHERE hold_id=$1 AND media_id=$2 AND action=$3`, w.hold, w.media, w.action)
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
}

// Access is one history line.
type Access struct {
	ID          ids.ID    `json:"id"`
	SubjectType string    `json:"subject_type"`
	SubjectID   ids.ID    `json:"subject_id"`
	Actor       string    `json:"actor"`
	Action      string    `json:"action"`
	Purpose     string    `json:"purpose"`
	Watermark   string    `json:"watermark"`
	Granted     bool      `json:"granted"`
	CreatedAt   time.Time `json:"created_at"`
}

// Version is one stored revision of a document.
type Version struct {
	ItemID     ids.ID    `json:"item_id"`
	Revision   int       `json:"revision"`
	MediaID    ids.ID    `json:"media_id"`
	SHA256     string    `json:"sha256"`
	SizeBytes  int64     `json:"size_bytes"`
	MIME       string    `json:"mime_type"`
	Source     string    `json:"source"`
	Provenance string    `json:"provenance"`
	UploadedBy string    `json:"uploaded_by"`
	CreatedAt  time.Time `json:"created_at"`
}

// Detail is an item with its versions.
type Detail struct {
	Item
	Versions []Version `json:"versions"`
}

// UploadInput announces a file an off-platform client will upload.
type UploadInput struct {
	Filename  string `json:"filename" schema:"required,min=1,max=200"`
	MIME      string `json:"mime_type" schema:"required,max=100"`
	SizeBytes int64  `json:"size_bytes" schema:"required,min=1"`
	SHA256    string `json:"checksum_sha256" schema:"required,min=64,max=64"`
}

// Upload is where the client sends the bytes.
type Upload struct {
	MediaID ids.ID            `json:"media_id"`
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
}

func (m *Module) startUpload(c *core.C, in engagements.WithToken[UploadInput]) (Upload, error) {
	p, err := engagements.FromToken(c, in.Token)
	if err != nil {
		return Upload{}, err
	}
	i, _, err := forParty(c, p, c.ID("id"), false)
	if err != nil {
		return Upload{}, err
	}
	if i.RequestedFrom != "CLIENT" {
		return Upload{}, apperrors.PermissionDenied("This document was not requested from you.")
	}
	var out struct {
		Media  core.File `json:"media"`
		Upload Upload    `json:"upload"`
	}
	class := "DOCUMENT"
	if strings.HasPrefix(in.Input.MIME, "image/") {
		class = "IMAGE"
	}
	body := map[string]any{"owner": map[string]any{"owner_domain": platform.DomainProfessionalServices, "owner_type": "CLIENT", "owner_id": p.Client}, "media_class": class, "filename": in.Input.Filename, "mime_type": in.Input.MIME, "size_bytes": in.Input.SizeBytes, "checksum_sha256": in.Input.SHA256, "access_classification": "PRIVATE"}
	if class == "DOCUMENT" {
		body["document_type"] = "CLIENT_EVIDENCE"
	}
	if err = c.E.Call(c, core.Remote{Client: c.E.RT.Media, Name: "Media & Document", Method: http.MethodPost, Path: "/internal/v1/media/uploads", Key: "client-upload:" + i.ID.String() + ":" + in.Input.SHA256, Body: body}, &out); err != nil {
		return Upload{}, httpx.ToAppError(err)
	}
	out.Upload.MediaID = out.Media.ID
	return out.Upload, nil
}

// Finished tells Media that an off-platform client's upload is complete.
type Finished struct {
	MediaID ids.ID `json:"media_id" schema:"required"`
}

func (m *Module) finishUpload(c *core.C, in engagements.WithToken[Finished]) (core.None, error) {
	p, err := engagements.FromToken(c, in.Token)
	if err != nil {
		return core.None{}, err
	}
	var f core.File
	path := "/internal/v1/media/" + url.PathEscape(in.Input.MediaID.String())
	if err = c.E.Call(c, core.Remote{Client: c.E.RT.Media, Name: "Media & Document", Method: http.MethodGet, Path: path}, &f); err != nil {
		return core.None{}, httpx.ToAppError(err)
	}
	if f.OwnerID != p.Client {
		return core.None{}, core.ErrFile
	}
	if err = c.E.Call(c, core.Remote{Client: c.E.RT.Media, Name: "Media & Document", Method: http.MethodPost, Path: path + "/complete", Key: "client-complete:" + in.Input.MediaID.String(), Body: map[string]any{}}, nil); err != nil {
		return core.None{}, httpx.ToAppError(err)
	}
	return core.None{}, nil
}

// Decision is an Admin finding about one file or report.
type Decision struct {
	SubjectType       string `json:"subject_type" schema:"required,enum=REPORT|EVIDENCE"`
	SubjectID         ids.ID `json:"subject_id" schema:"required"`
	Action            string `json:"action" schema:"required,enum=QUARANTINE|RESTORE"`
	Reason            string `json:"reason" schema:"required,min=5,max=1000"`
	DecisionReference string `json:"decision_reference" schema:"required,min=3,max=100"`
	DecisionVersion   int    `json:"decision_version" schema:"required,min=1"`
}

// Quarantine applies an Admin decision to a file.
func Quarantine(c *core.C, d Decision) error {
	i, err := core.One[Item](c, "evidence", `evidence_items WHERE id=$1 FOR UPDATE`, d.SubjectID)
	if err != nil {
		return err
	}
	to := "QUARANTINED"
	if d.Action == "RESTORE" {
		to = "PROVIDED"
	}
	if i, err = core.Transition[Item](c, "evidence_items", i.Base, to, core.Set{"reason": "Decision " + d.DecisionReference}); err != nil {
		return err
	}
	return changed(c, i)
}

// Routes declares the data room API.
func (m *Module) Routes() []core.Route {
	inRoom := func(c *core.C) (engagements.Mandate, error) { return engagements.Working(c, c.ID("id"), false) }
	own := core.Tagged("Data room",
		core.Get("/mandates/{id}/evidence", "evidence.view", "Documents of a mandate that I may see", func(c *core.C) (core.Page[Item], error) {
			if _, err := inRoom(c); err != nil {
				return core.Page[Item]{}, err
			}
			return core.List[Item](c, "evidence_items", canSee+` AND mandate_id=$3 AND ($4='' OR state=$4) AND ($5='' OR category=$5)`, c.P.Account, c.P.Workspace, c.ID("id"), c.Query("state"), c.Query("category"))
		}, core.Q("state", "Only this state."), core.Q("category", "Only this category."), core.Paging()),
		core.Post("/mandates/{id}/evidence/requests", "evidence.contribute", "Ask the client or the team for documents", m.request, core.Status(201)),
		core.PostX("/mandates/{id}/evidence", "evidence.contribute", "Add one of my scanned files", func(c *core.C, in NewFile) (core.File, error) { return m.own(c, in.FileInput) }, m.add, core.Status(201)),
		core.Get("/evidence/{id}", "evidence.view", "One document with its versions", func(c *core.C) (Detail, error) {
			i, err := Visible(c, c.ID("id"), false)
			d := Detail{Item: i}
			if err == nil {
				d.Versions, err = core.All[Version](c, `evidence_versions WHERE item_id=$1 ORDER BY revision DESC`, i.ID)
			}
			return d, err
		}),
		core.PostX("/evidence/{id}/file", "evidence.contribute", "Provide a requested document or a new version", m.own, m.upload),
		core.Post("/evidence/{id}/assess", "evidence.contribute", "Accept or reject a document, or record that it cannot be had", m.assess),
		core.Plain("POST", "/evidence/{id}/download", "evidence.view", "Open a document; the access is recorded", m.download),
		core.Post("/evidence/{id}/grants", "evidence.share", "Give a colleague on the mandate access for a limited time", m.grant, core.Status(201)),
		core.Delete("/evidence/{id}/grants/{grant_id}", "evidence.share", "Withdraw access", m.revoke),
		core.Get("/evidence/{id}/history", "evidence.view", "Who opened a document", func(c *core.C) (core.Page[Access], error) {
			if _, err := Visible(c, c.ID("id"), false); err != nil {
				return core.Page[Access]{}, err
			}
			return core.List[Access](c, "access_log", "subject_id=$1", c.ID("id"))
		}, core.Paging()),
		core.Get("/mandates/{id}/questions", "evidence.view", "Questions in the data room", func(c *core.C) (core.Page[Question], error) {
			if _, err := inRoom(c); err != nil {
				return core.Page[Question]{}, err
			}
			return core.List[Question](c, "room_questions", "mandate_id=$1", c.ID("id"))
		}, core.Paging()),
		core.Post("/mandates/{id}/questions", "evidence.contribute", "Ask the client", func(c *core.C, in QuestionInput) (Question, error) {
			v, err := engagements.Active(c, c.ID("id"), false)
			if err != nil {
				return Question{}, err
			}
			q, err := m.ask(c, v, "PROVIDER", c.P.Account.String(), in)
			if err == nil {
				err = engagements.TellClient(c, v.ClientID, "Your professional has a question", "mandate", v.ID, "question:"+q.ID.String())
			}
			return q, err
		}, core.Status(201)),
		core.Post("/mandates/{id}/questions/{question_id}/answer", "evidence.contribute", "Answer the client", func(c *core.C, in AnswerInput) (Question, error) {
			if _, err := inRoom(c); err != nil {
				return Question{}, err
			}
			return m.answer(c, c.ID("id"), "PROVIDER", c.P.Account.String(), in.Answer)
		}),
		core.Get("/mandates/{id}/notes", "case.view", "My private notes", func(c *core.C) (core.Page[Note], error) {
			return core.List[Note](c, "private_notes", "account_id=$1 AND mandate_id=$2 AND workspace_id=$3", c.P.Account, c.ID("id"), c.P.Workspace)
		}, core.Paging()),
		core.Post("/mandates/{id}/notes", "case.edit", "Write a private note", func(c *core.C, in NoteInput) (Note, error) {
			v, err := inRoom(c)
			if err == nil {
				_, err = engagements.MemberOf(c, v.ID, c.P.Account)
			}
			if err != nil {
				return Note{}, err
			}
			return core.Insert(c, "private_notes", Note{ID: ids.New(), WorkspaceID: v.WorkspaceID, MandateID: v.ID, AccountID: c.P.Account, Privileged: in.Privileged, Body: in.Body})
		}, core.Status(201)),
		core.Get("/holds", "evidence.hold", "Legal holds of the workspace", func(c *core.C) (core.Page[Hold], error) {
			return core.List[Hold](c, "legal_holds", "workspace_id=$1", c.P.Workspace)
		}, core.Paging()),
		core.Post("/holds", "evidence.hold", "Keep all records of a mandate", func(c *core.C, in HoldInput) (Hold, error) {
			v, err := core.Own[engagements.Mandate](c, "mandates", "mandate", in.MandateID)
			if err != nil {
				return Hold{}, err
			}
			return m.hold(c, v, in, "ACCOUNT:"+c.P.Account.String())
		}, core.Status(201), core.StepUp()),
		core.Post("/holds/{id}/release", "evidence.hold", "Release a hold this workspace placed", func(c *core.C, _ core.None) (Hold, error) {
			h, err := core.Lock[Hold](c, "legal_holds", "hold", c.ID("id"))
			if err != nil {
				return h, err
			}
			if !strings.HasPrefix(h.PlacedBy, "ACCOUNT:") {
				return h, core.Denied("HOLD_NOT_YOURS", "The authority that placed this hold releases it.")
			}
			return m.release(c, h, "ACCOUNT:"+c.P.Account.String())
		}, core.StepUp()),
		core.Get("/access-history", "analytics.view", "Access to files and reports of the workspace", func(c *core.C) (core.Page[Access], error) {
			return core.List[Access](c, "access_log", "workspace_id=$1", c.P.Workspace)
		}, core.Paging()),
	)
	admin := core.From(platform.AdminService)
	own = append(own, core.Tagged("Authority decisions",
		core.Post("/professionals/holds", "", "Place a hold by decision", func(c *core.C, in HoldInput) (Hold, error) {
			v, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1`, in.MandateID)
			if err != nil {
				return Hold{}, err
			}
			return m.hold(c, v, in, "SERVICE:"+string(c.P.Service))
		}, admin, core.Status(201)),
		core.Post("/professionals/holds/{id}/release", "", "Release a hold by decision", func(c *core.C, _ core.None) (Hold, error) {
			h, err := core.One[Hold](c, "hold", `legal_holds WHERE id=$1 AND placed_by=$2 FOR UPDATE`, c.ID("id"), "SERVICE:"+string(c.P.Service))
			if err != nil {
				return h, err
			}
			return m.release(c, h, "SERVICE:"+string(c.P.Service))
		}, admin))...)
	client := slices.Concat(
		engagements.Reads("/mandates/{id}/evidence", "Documents shared with me or requested from me", func(c *core.C, p engagements.Party) (Items, error) {
			v, err := engagements.ForParty(c, p, c.ID("id"), false)
			if err != nil {
				return Items{}, err
			}
			l, err := core.All[Item](c, `evidence_items WHERE mandate_id=$1 AND client_visible AND confidentiality='STANDARD' ORDER BY id DESC LIMIT 500`, v.ID)
			return Items{Items: l}, err
		}),
		engagements.BothX("/evidence/{id}/file", "Provide a requested document from my own files", m.partyFile, m.partyProvide),
		openForParty(),
		engagements.Reads("/mandates/{id}/questions", "Questions in the data room", func(c *core.C, p engagements.Party) (core.Page[Question], error) {
			v, err := engagements.ForParty(c, p, c.ID("id"), false)
			if err != nil {
				return core.Page[Question]{}, err
			}
			return core.List[Question](c, "room_questions", "mandate_id=$1", v.ID)
		}, core.Paging()),
		engagements.Both("/mandates/{id}/questions", "Ask the professional", func(c *core.C, p engagements.Party, in QuestionInput) (Question, error) {
			v, err := engagements.ForParty(c, p, c.ID("id"), false)
			if err != nil {
				return Question{}, err
			}
			q, err := m.ask(c, v, "CLIENT", p.Name(), in)
			if err == nil {
				err = c.Notify(core.Notice{Kind: "EVIDENCE", Account: v.LeadID, Workspace: v.WorkspaceID, Title: "A client asked a question", Message: "Open the data room.", LinkType: "mandate", Link: v.ID, Dedupe: "question:" + q.ID.String()})
			}
			return q, err
		}, core.Status(201)),
		engagements.Both("/mandates/{id}/questions/{question_id}/answer", "Answer the professional", func(c *core.C, p engagements.Party, in AnswerInput) (Question, error) {
			v, err := engagements.ForParty(c, p, c.ID("id"), false)
			if err != nil {
				return Question{}, err
			}
			return m.answer(c, v.ID, "CLIENT", p.Name(), in.Answer)
		}),
		[]core.Route{
			core.Plain("POST", "/client-access/evidence/{id}/upload", "", "Get an address to upload a requested document (private link)", m.startUpload, core.Anonymous(), core.Status(201)),
			core.Plain("POST", "/client-access/evidence/uploads/complete", "", "Say that the upload is complete (private link)", m.finishUpload, core.Anonymous(), core.Status(204)),
		},
	)
	return append(own, core.Tagged("Clients of professionals", client...)...)
}

// openForParty declares the client's download: a recorded access that is
// never replayed from a stored answer.
func openForParty() []core.Route {
	fetch := func(c *core.C, p engagements.Party, in Purpose) (Open, error) {
		i, v, err := forParty(c, p, c.ID("id"), false)
		if err == nil {
			err = usable(c, i)
		}
		if err != nil {
			return Open{}, err
		}
		return Fetch(c, i.WorkspaceID, &v.ID, "EVIDENCE", i.ID, *i.MediaID, i.SHA256, p.Name(), "the client", in.Purpose)
	}
	return Opens("/evidence/{id}/download", "Open a shared document; the access is recorded", fetch)
}

// Opens declares a client operation whose answer is a short-lived address.
func Opens[In, Out any](path, summary string, fn func(*core.C, engagements.Party, In) (Out, error)) []core.Route {
	return []core.Route{
		core.Plain("POST", "/professionals"+path, "", summary, func(c *core.C, in In) (out Out, err error) {
			p, err := engagements.FromService(c)
			if err == nil {
				out, err = fn(c, p, in)
			}
			return out, err
		}, engagements.Sources),
		core.Plain("POST", "/client-access"+path, "", summary+" (private link)", func(c *core.C, in engagements.WithToken[In]) (out Out, err error) {
			p, err := engagements.FromToken(c, in.Token)
			if err == nil {
				out, err = fn(c, p, in.Input)
			}
			return out, err
		}, core.Anonymous()),
	}
}
