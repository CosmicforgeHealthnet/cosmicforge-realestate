// Package contact decides who may talk to whom, and keeps each person's
// inbox and preferences. CF Meet carries messages, calls and history; this
// service stores no message, no recording and no private number of a client.
package contact

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/cfmeet"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func init() {
	core.Machine("conversations", "OPEN>CLOSED")
	core.Machine("conversation_members", "PENDING>ACTIVE,PENDING>REVOKING,PENDING>REVOKED,ACTIVE>REVOKING,REVOKING>REVOKED")
}

// Module runs conversations. Without a CF Meet credential every member
// stays PENDING and nobody can join.
type Module struct {
	meet       *cfmeet.Client
	principals map[string]ids.ID
}

// New reads the CF Meet configuration. Incomplete configuration means that
// calls and messages are not activated.
func New(l *config.Loader) *Module {
	m := &Module{}
	if l == nil || l.String("PROFESSIONAL_CFMEET_API_BASE_URL", "") == "" {
		return m
	}
	var people map[string]ids.ID
	if json.Unmarshal([]byte(l.String("PROFESSIONAL_CFMEET_PRINCIPALS", "")), &people) != nil {
		return m
	}
	seen := map[ids.ID]bool{}
	for _, id := range people {
		if id.IsZero() || seen[id] {
			return m
		}
		seen[id] = true
	}
	client, err := cfmeet.NewClient(cfmeet.Config{BaseURL: l.String("PROFESSIONAL_CFMEET_API_BASE_URL", ""), Credential: l.String("PROFESSIONAL_CFMEET_API_CREDENTIAL", ""), ActingPrincipal: l.String("PROFESSIONAL_CFMEET_ACTING_PRINCIPAL_ID", ""), Namespace: "cosmicforge-realestate-professional", ContextClass: "TRANSACTION", AllowInsecure: l.Environment() == config.EnvTest,
		HTTP: &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}})
	if err == nil {
		m.meet, m.principals = client, people
	}
	return m
}

// Conversation is one matter that people may talk about.
type Conversation struct {
	core.Base
	SubjectType     string  `json:"subject_type"`
	SubjectID       ids.ID  `json:"subject_id"`
	ConversationRef *ids.ID `json:"conversation_ref"`
}

// Member is one person's permission to take part.
type Member struct {
	core.Base
	ConversationID ids.ID     `json:"conversation_id"`
	Side           string     `json:"side"`
	Domain         string     `json:"domain"`
	MemberID       ids.ID     `json:"member_id"`
	PartyOrg       *ids.ID    `json:"party_org"`
	PrincipalID    *ids.ID    `json:"principal_id"`
	Messages       bool       `json:"messages"`
	Voice          bool       `json:"voice"`
	Video          bool       `json:"video"`
	ConsentedAt    *time.Time `json:"consented_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	Reason         string     `json:"reason"`
}

// Consent chooses how the caller may be reached about one matter.
type Consent struct {
	Messages bool `json:"messages"`
	Voice    bool `json:"voice"`
	Video    bool `json:"video"`
}

// Open names the matter and gives consent.
type Open struct {
	SubjectType string `json:"subject_type" schema:"required,enum=REQUEST|MANDATE|BOOKING|COMPLAINT"`
	SubjectID   ids.ID `json:"subject_id" schema:"required"`
	Consent
}

// Join says whether and how the caller can take part now.
type Join struct {
	Available bool     `json:"available"`
	Reason    string   `json:"reason"`
	Provider  string   `json:"provider"`
	Ref       *ids.ID  `json:"conversation_ref"`
	Modes     []string `json:"modes"`
	Contact   string   `json:"contact_mode"`
}

// View is a conversation as one member sees it.
type View struct {
	ID          ids.ID    `json:"id"`
	SubjectType string    `json:"subject_type"`
	SubjectID   ids.ID    `json:"subject_id"`
	State       string    `json:"state"`
	MemberState string    `json:"member_state"`
	Version     int64     `json:"member_version"`
	Consent     Consent   `json:"consent"`
	ExpiresAt   time.Time `json:"expires_at"`
	Others      int       `json:"other_members"`
	Join        Join      `json:"join"`
}

const days = 30

// live are the matters that allow contact. $1 is the matter; $2 to $4 are
// the professional's account, or the client's domain, person and company.
var live = map[string]struct{ table, provider, client string }{
	"REQUEST":   {"service_requests", `state IN ('OPEN','QUOTED') AND (assignee_id=$2 OR EXISTS(SELECT 1 FROM workspace_memberships w WHERE w.workspace_id=t.workspace_id AND w.account_id=$2 AND w.state='ACTIVE' AND w.roles && '{PROPRIETOR,PRACTICE_LEAD}'))`, `state IN ('OPEN','QUOTED') AND `},
	"MANDATE":   {"mandates", `state IN ('ACTIVE','PAUSED') AND EXISTS(SELECT 1 FROM mandate_members k WHERE k.mandate_id=t.id AND k.account_id=$2 AND k.active)`, `state IN ('ACTIVE','PAUSED') AND `},
	"COMPLAINT": {"complaints", `state IN ('OPEN','ANSWERED','ESCALATED') AND EXISTS(SELECT 1 FROM workspace_memberships w WHERE w.workspace_id=t.workspace_id AND w.account_id=$2 AND w.state='ACTIVE' AND w.roles && '{PROPRIETOR,PRACTICE_LEAD}')`, `state IN ('OPEN','ANSWERED','ESCALATED') AND `},
	"BOOKING": {"(SELECT b.id,b.workspace_id,b.account_id,b.representative_id,b.state,coalesce(m.party_domain,r.party_domain) party_domain,coalesce(m.party_id,r.party_id) party_id,coalesce(m.party_org,r.party_org) party_org FROM bookings b LEFT JOIN mandates m ON m.id=b.mandate_id LEFT JOIN service_requests r ON r.id=b.request_id WHERE b.kind NOT IN ('INTERNAL','LEAVE') AND b.ends_at>now()-interval '1 day')",
		`state IN ('PROPOSED','CONFIRMED','IN_PROGRESS') AND $2 IN (account_id,representative_id)`, `state IN ('PROPOSED','CONFIRMED','IN_PROGRESS') AND `},
}

const clientMatch = `party_domain=$2 AND ($4::uuid IS NOT NULL AND party_org=$4 OR $4::uuid IS NULL AND party_org IS NULL AND party_id=$3)`

// allowed asks the records of this service whether v may still take part.
func allowed(c *core.C, k Conversation, v Member) (bool, ids.ID, error) {
	l := live[k.SubjectType]
	var workspace ids.ID
	cond, args := l.provider, []any{k.SubjectID, v.MemberID}
	if v.Side == "CLIENT" {
		cond, args = l.client+clientMatch, []any{k.SubjectID, v.Domain, v.MemberID, v.PartyOrg}
	} else {
		cond += ` AND EXISTS(SELECT 1 FROM domain_accounts a JOIN workspace_memberships w ON w.account_id=a.id AND w.workspace_id=t.workspace_id AND w.state='ACTIVE' WHERE a.id=$2 AND a.status='ACTIVE')`
	}
	ok, err := c.Scan([]any{&workspace}, `SELECT t.workspace_id FROM `+l.table+` t WHERE t.id=$1 AND `+cond, args...)
	return ok, workspace, err
}

func (m *Module) open(c *core.C, who Member, in Open) (View, error) {
	k := Conversation{Base: core.Base{ID: ids.New(), State: "OPEN"}, SubjectType: in.SubjectType, SubjectID: in.SubjectID}
	ok, workspace, err := allowed(c, k, who)
	if err != nil || !ok || who.Side == "PROVIDER" && workspace != c.P.Workspace {
		return View{}, errors.Join(err, core.Missing("conversation subject"))
	}
	k.WorkspaceID = workspace
	if _, err = c.Exec(`INSERT INTO conversations(id,workspace_id,subject_type,subject_id,state) VALUES($1,$2,$3,$4,'OPEN') ON CONFLICT DO NOTHING`, k.ID, workspace, k.SubjectType, k.SubjectID); err != nil {
		return View{}, err
	}
	if k, err = core.One[Conversation](c, "conversation", `conversations WHERE subject_type=$1 AND subject_id=$2 FOR UPDATE`, k.SubjectType, k.SubjectID); err != nil {
		return View{}, err
	}
	if k.State != "OPEN" {
		return View{}, core.Refuse("CONVERSATION_CLOSED", "This matter is closed.")
	}
	v, err := core.One[Member](c, "member", `conversation_members WHERE conversation_id=$1 AND domain=$2 AND member_id=$3 AND state IN ('PENDING','ACTIVE') FOR UPDATE`, k.ID, who.Domain, who.MemberID)
	if core.Code(err) == "MEMBER_NOT_FOUND" {
		now := c.Now()
		who.Base, who.ConversationID, who.ConsentedAt, who.ExpiresAt = core.Base{ID: ids.New(), WorkspaceID: workspace, State: "PENDING"}, k.ID, &now, now.AddDate(0, 0, days)
		who.Messages, who.Voice, who.Video = in.Messages, in.Voice, in.Video
		v, err = core.Insert(c, "conversation_members", who)
		c.Audit("conversation.joined", "conversation", k.ID, map[string]any{"side": who.Side, "domain": who.Domain, "voice": in.Voice, "video": in.Video})
	}
	if err != nil {
		return View{}, err
	}
	return m.view(c, k, v)
}

func (m *Module) view(c *core.C, k Conversation, v Member) (View, error) {
	out := View{ID: k.ID, SubjectType: k.SubjectType, SubjectID: k.SubjectID, State: k.State, MemberState: v.State, Version: v.Version, Consent: Consent{v.Messages, v.Voice, v.Video}, ExpiresAt: v.ExpiresAt, Join: Join{Provider: "CF_MEET", Contact: "MASKED", Modes: []string{}}}
	var messages, voice, video bool
	if _, err := c.Scan([]any{&out.Others, &messages, &voice, &video}, `SELECT count(*),coalesce(bool_or(messages),false),coalesce(bool_or(voice),false),coalesce(bool_or(video),false) FROM conversation_members WHERE conversation_id=$1 AND side<>$2 AND state IN ('PENDING','ACTIVE') AND expires_at>now()`, k.ID, v.Side); err != nil {
		return out, err
	}
	// A way of contact works only when both sides agreed to it.
	for name, both := range map[string]bool{"MESSAGES": v.Messages && messages, "VOICE": v.Voice && voice, "VIDEO": v.Video && video} {
		if both {
			out.Join.Modes = append(out.Join.Modes, name)
		}
	}
	slices.Sort(out.Join.Modes)
	switch {
	case m.meet == nil:
		out.Join.Reason = "CF_MEET_NOT_ACTIVATED"
	case v.State != "ACTIVE" || k.ConversationRef == nil:
		out.Join.Reason = "WAITING_FOR_CF_MEET"
	case len(out.Join.Modes) == 0:
		out.Join.Reason = "WAITING_FOR_CONSENT"
	default:
		out.Join.Available, out.Join.Ref = true, k.ConversationRef
	}
	return out, nil
}

// mine finds the caller's own live membership and checks authority again.
func (m *Module) mine(c *core.C, who Member, id ids.ID, lock bool) (Conversation, Member, error) {
	k, err := core.One[Conversation](c, "conversation", `conversations WHERE id=$1`, id)
	if err != nil {
		return k, who, err
	}
	q := `conversation_members WHERE conversation_id=$1 AND domain=$2 AND member_id=$3 AND state IN ('PENDING','ACTIVE') AND expires_at>now()`
	if lock {
		q += " FOR UPDATE"
	}
	v, err := core.One[Member](c, "conversation", q, id, who.Domain, who.MemberID)
	if err != nil {
		return k, v, err
	}
	ok, _, err := allowed(c, k, v)
	if err == nil && !ok {
		err = core.Missing("conversation")
	}
	return k, v, err
}

func (m *Module) read(c *core.C, who Member) (View, error) {
	k, v, err := m.mine(c, who, c.ID("id"), false)
	if err != nil {
		return View{}, err
	}
	return m.view(c, k, v)
}

func (m *Module) consent(c *core.C, who Member, in Consent) (View, error) {
	k, v, err := m.mine(c, who, c.ID("id"), true)
	if err != nil {
		return View{}, err
	}
	if v, err = core.Update[Member](c, "conversation_members", v.ID, v.Version, core.Set{"messages": in.Messages, "voice": in.Voice, "video": in.Video, "consented_at": c.Now(), "expires_at": c.Now().AddDate(0, 0, days)}); err != nil {
		return View{}, err
	}
	c.Audit("conversation.consent", "conversation", k.ID, map[string]any{"messages": in.Messages, "voice": in.Voice, "video": in.Video})
	return m.view(c, k, v)
}

func (m *Module) leave(c *core.C, who Member, _ core.None) (core.Ref, error) {
	k, v, err := m.mine(c, who, c.ID("id"), true)
	if err != nil {
		return core.Ref{}, err
	}
	v, err = core.Transition[Member](c, "conversation_members", v.Base, "REVOKING", core.Set{"reason": "LEFT", "next_attempt": c.Now()})
	c.Audit("conversation.left", "conversation", k.ID, nil)
	return core.Ref{ID: k.ID, State: v.State}, err
}

// Sweep brings CF Meet in line with the authority recorded here. It asks
// again on every pass, so ending a mandate ends access to its conversation.
func (m *Module) Sweep(c *core.C) error {
	for range 50 {
		var id ids.ID
		found, err := c.Scan([]any{&id}, `UPDATE conversation_members SET version=version+1,lease_until=now()+interval '1 minute' WHERE id=(SELECT id FROM conversation_members WHERE state<>'REVOKED' AND next_attempt<=now() AND (lease_until IS NULL OR lease_until<now()) ORDER BY next_attempt,id LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING id`)
		if err != nil || !found {
			return err
		}
		if err = m.sync(c, id); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) sync(c *core.C, id ids.ID) error {
	v, err := core.One[Member](c, "member", `conversation_members WHERE id=$1`, id)
	if err != nil {
		return err
	}
	k, err := core.One[Conversation](c, "conversation", `conversations WHERE id=$1`, v.ConversationID)
	if err != nil {
		return err
	}
	ok, _, err := allowed(c, k, v)
	if err != nil {
		return err
	}
	to, set := v.State, core.Set{}
	principal := m.principals[v.Domain+":"+v.MemberID.String()]
	stale := v.PrincipalID != nil && *v.PrincipalID != principal
	switch {
	case v.State == "REVOKING" || !ok || !c.Now().Before(v.ExpiresAt) || stale:
		if to = "REVOKED"; v.PrincipalID != nil && k.ConversationRef != nil && (m.meet == nil || m.meet.SetMember(c, k.ConversationRef.String(), v.PrincipalID.String(), false) != nil) {
			to = "REVOKING"
		}
		if v.State != "REVOKING" {
			set["reason"] = "ACCESS_ENDED"
		}
	case m.meet == nil || principal.IsZero():
	default:
		to = m.admit(c, &k, v, principal)
	}
	return c.InTx(func() error {
		if _, err := c.Exec(`UPDATE conversation_members SET version=version+1,lease_until=NULL,next_attempt=now()+interval '1 minute' WHERE id=$1`, id); err != nil {
			return err
		}
		now, err := core.One[Member](c, "member", `conversation_members WHERE id=$1 FOR UPDATE`, id)
		if err != nil {
			return err
		}
		if now.State == "REVOKING" && to != "REVOKED" {
			to = "REVOKING" // the member left while CF Meet answered
		}
		if to == now.State {
			return nil
		}
		if to == "REVOKED" && now.State == "ACTIVE" { // the machine passes through REVOKING
			if now, err = core.Transition[Member](c, "conversation_members", now.Base, "REVOKING", set); err != nil {
				return err
			}
			set = core.Set{}
		}
		_, err = core.Transition[Member](c, "conversation_members", now.Base, to, set)
		return err
	})
}

// admit adds one member. The intended principal is stored first, so a lost
// answer can never leave an unknown participant behind.
func (m *Module) admit(c *core.C, k *Conversation, v Member, principal ids.ID) string {
	if k.ConversationRef == nil {
		remote, err := m.meet.EnsureContext(c, cfmeet.CFMeetContextRequest{ContextID: k.ID})
		if err != nil || remote.State != "ACTIVE" {
			return v.State
		}
		ref, err := ids.Parse(remote.ConversationRef)
		if err != nil || ref.IsZero() {
			return v.State
		}
		if n, err := c.Exec(`UPDATE conversations SET conversation_ref=$2,version=version+1,updated_at=now() WHERE id=$1 AND (conversation_ref IS NULL OR conversation_ref=$2)`, k.ID, ref); err != nil || n != 1 {
			return v.State
		}
		k.ConversationRef = &ref
	}
	remote, err := m.meet.ReadContext(c, k.ConversationRef.String())
	if err != nil || remote.State != "ACTIVE" || remote.ConversationRef != k.ConversationRef.String() || v.State == "ACTIVE" {
		return v.State
	}
	if n, err := c.Exec(`UPDATE conversation_members SET version=version+1,principal_id=$2 WHERE id=$1 AND state='PENDING'`, v.ID, principal); err != nil || n != 1 {
		return v.State
	}
	if err = m.meet.SetMember(c, remote.ConversationRef, principal.String(), true); err != nil {
		var status *cfmeet.StatusError
		if errors.As(err, &status) && status.Status == http.StatusConflict {
			// A duplicate proves nothing. Remove it and admit again next time.
			_ = m.meet.SetMember(c, remote.ConversationRef, principal.String(), false)
		}
		return v.State
	}
	return "ACTIVE"
}

// Notice is one entry of the inbox.
type Notice struct {
	ID          ids.ID     `json:"id"`
	WorkspaceID *ids.ID    `json:"workspace_id"`
	Kind        string     `json:"kind"`
	Urgent      bool       `json:"urgent"`
	Title       string     `json:"title"`
	Message     string     `json:"message"`
	LinkType    string     `json:"link_type"`
	LinkID      *ids.ID    `json:"link_id"`
	State       string     `json:"state"`
	Delivery    string     `json:"delivery"`
	ReadAt      *time.Time `json:"read_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

// Marked counts what was marked as read.
type Marked struct {
	Read int64 `json:"read"`
}

// MarkInput names notices, or none for all.
type MarkInput struct {
	IDs []ids.ID `json:"ids" schema:"items=200"`
}

// Preferences belong to a person, not to a practice.
type Preferences struct {
	Version         int64      `json:"version" schema:"min=0"`
	PreferredName   string     `json:"preferred_name" schema:"max=120"`
	Phone           string     `json:"phone" schema:"max=30"` // never shown to clients
	PhotoMediaID    *ids.ID    `json:"photo_media_id"`
	HighContrast    bool       `json:"high_contrast"`
	LargeText       bool       `json:"large_text"`
	ScreenReader    bool       `json:"screen_reader"`
	Captions        bool       `json:"captions"`
	PlainLanguage   bool       `json:"plain_language"`
	Muted           []string   `json:"muted" schema:"items=30,format=code"`
	Push            bool       `json:"push"`
	Email           bool       `json:"email"`
	SMSConsent      bool       `json:"sms_consent"`
	WhatsappConsent bool       `json:"whatsapp_consent"`
	ConsentAt       *time.Time `json:"messaging_consent_at"`
	QuietFrom       string     `json:"quiet_from" schema:"max=5"`
	QuietTo         string     `json:"quiet_to" schema:"max=5"`
}

// Settings are preferences with what the platform can do today.
type Settings struct {
	Preferences
	Mandatory []string          `json:"mandatory"`
	Channels  map[string]string `json:"channels"`
}

func settings(c *core.C, account ids.ID) (Settings, error) {
	p, err := core.One[Preferences](c, "preferences", `account_preferences WHERE account_id=$1`, account)
	if core.Code(err) == "PREFERENCES_NOT_FOUND" {
		p, err = Preferences{Push: true, Email: true, Muted: []string{}}, nil
	}
	return Settings{Preferences: p, Mandatory: core.Mandatory, Channels: map[string]string{"IN_APP": "AVAILABLE", "PUSH": "BY_DEVICE", "EMAIL": "AVAILABLE", "SMS": "NOT_ACTIVATED", "WHATSAPP": "NOT_ACTIVATED"}}, err
}

func clock(s string) bool {
	_, err := time.Parse("15:04", s)
	return err == nil && len(s) == 5
}

func (m *Module) photo(c *core.C, in Preferences) (core.None, error) {
	if in.PhotoMediaID == nil {
		return core.None{}, nil
	}
	f, err := c.File(*in.PhotoMediaID, platform.DomainProfessionalServices, c.P.Account)
	if err == nil && !strings.HasPrefix(f.MIME, "image/") {
		err = core.Bad("PHOTO_REQUIRED", "Choose a picture.")
	}
	return core.None{}, err
}

func (m *Module) save(c *core.C, in Preferences, _ core.None) (Settings, error) {
	if (in.QuietFrom == "") != (in.QuietTo == "") || in.QuietFrom != "" && (!clock(in.QuietFrom) || !clock(in.QuietTo) || in.QuietFrom == in.QuietTo) {
		return Settings{}, core.Bad("INVALID_PERIOD", "Give quiet hours as HH:MM to HH:MM.")
	}
	for _, k := range in.Muted {
		if slices.Contains(core.Mandatory, k) {
			return Settings{}, core.Bad("NOTICE_MANDATORY", "%s notices cannot be turned off.", k)
		}
	}
	if in.Muted == nil {
		in.Muted = []string{}
	}
	var consent *time.Time
	if in.SMSConsent || in.WhatsappConsent {
		now := c.Now()
		consent = &now
	}
	n, err := c.Exec(`INSERT INTO account_preferences(account_id,preferred_name,phone,photo_media_id,high_contrast,large_text,screen_reader,captions,plain_language,muted,push,email,sms_consent,whatsapp_consent,messaging_consent_at,quiet_from,quiet_to) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
 ON CONFLICT (account_id) DO UPDATE SET preferred_name=$2,phone=$3,photo_media_id=$4,high_contrast=$5,large_text=$6,screen_reader=$7,captions=$8,plain_language=$9,muted=$10,push=$11,email=$12,sms_consent=$13,whatsapp_consent=$14,messaging_consent_at=$15,quiet_from=$16,quiet_to=$17,version=account_preferences.version+1,updated_at=now() WHERE account_preferences.version=$18`,
		c.P.Account, in.PreferredName, in.Phone, in.PhotoMediaID, in.HighContrast, in.LargeText, in.ScreenReader, in.Captions, in.PlainLanguage, in.Muted, in.Push, in.Email, in.SMSConsent, in.WhatsappConsent, consent, in.QuietFrom, in.QuietTo, in.Version)
	if err != nil {
		return Settings{}, err
	}
	if n == 0 {
		return Settings{}, core.ErrStale
	}
	c.Audit("preferences.changed", "account", c.P.Account, map[string]any{"sms_consent": in.SMSConsent, "whatsapp_consent": in.WhatsappConsent})
	return settings(c, c.P.Account)
}

func provider(c *core.C) Member {
	return Member{Side: "PROVIDER", Domain: string(platform.DomainProfessionalServices), MemberID: c.P.Account}
}

func client(p engagements.Party) Member {
	v := Member{Side: "CLIENT", Domain: string(p.Domain), MemberID: p.ID}
	if !p.Org.IsZero() {
		v.PartyOrg = &p.Org
	}
	return v
}

// Routes declares the contact API.
func (m *Module) Routes() []core.Route {
	perm := "communication.manage"
	return slices.Concat(core.Tagged("Conversations",
		core.Post("/conversations", perm, "Open the conversation of a matter and say how I may be reached", func(c *core.C, in Open) (View, error) { return m.open(c, provider(c), in) }, core.Status(201)),
		core.Get("/conversations/{id}", perm, "My access to a conversation and how to join in CF Meet", func(c *core.C) (View, error) { return m.read(c, provider(c)) }),
		core.Post("/conversations/{id}/consent", perm, "Change how I may be reached", func(c *core.C, in Consent) (View, error) { return m.consent(c, provider(c), in) }),
		core.Post("/conversations/{id}/leave", perm, "Leave a conversation", func(c *core.C, in core.None) (core.Ref, error) { return m.leave(c, provider(c), in) }),
	), core.Tagged("Clients of professionals", engagements.WithAccount(
		engagements.Both("/conversations", "Open the conversation of a matter and say how I may be reached", func(c *core.C, p engagements.Party, in Open) (View, error) { return m.open(c, client(p), in) }, core.Status(201)),
		engagements.Reads("/conversations/{id}", "My access to a conversation and how to join in CF Meet", func(c *core.C, p engagements.Party) (View, error) { return m.read(c, client(p)) }),
		engagements.Both("/conversations/{id}/consent", "Change how I may be reached", func(c *core.C, p engagements.Party, in Consent) (View, error) { return m.consent(c, client(p), in) }),
		engagements.Both("/conversations/{id}/leave", "Leave a conversation", func(c *core.C, p engagements.Party, in core.None) (core.Ref, error) { return m.leave(c, client(p), in) }),
	)...), core.Tagged("Notices and preferences",
		core.Get("/notices", "", "My notices and whether they were delivered", func(c *core.C) (core.Page[Notice], error) {
			return core.List[Notice](c, "notices", `account_id=$1 AND ($2='' OR read_at IS NULL)`, c.P.Account, c.Query("unread"))
		}, core.Q("unread", "Any value shows only unread notices."), core.Paging()),
		core.Post("/notices/read", "", "Mark notices as read", func(c *core.C, in MarkInput) (Marked, error) {
			if in.IDs == nil {
				in.IDs = []ids.ID{}
			}
			n, err := c.Exec(`UPDATE notices SET read_at=now() WHERE account_id=$1 AND read_at IS NULL AND (cardinality($2::uuid[])=0 OR id=ANY($2))`, c.P.Account, in.IDs)
			return Marked{n}, err
		}),
		core.Get("/me/preferences", "", "My contact, accessibility and notice settings", func(c *core.C) (Settings, error) { return settings(c, c.P.Account) }),
		core.PostX("/me/preferences", "", "Change my settings; safety and licence notices always arrive", m.photo, m.save),
	))
}
