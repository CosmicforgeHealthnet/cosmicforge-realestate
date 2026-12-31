package market

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Circle is a group of people who rent, buy, work or travel together.
type Circle struct {
	ID         ids.ID     `json:"id"`
	Kind       string     `json:"kind"`
	Name       string     `json:"name"`
	CompanyRef string     `json:"company_verification_ref"`
	Role       string     `json:"my_role"`
	Can        []string   `json:"my_permissions"`
	ClosedAt   *time.Time `json:"closed_at"`
	Version    int64      `json:"version"`
	CreatedAt  time.Time  `json:"created_at"`
}

// Member is a person of a circle. Contacts and identity stay private.
type Member struct {
	ID        ids.ID     `json:"id"`
	Name      string     `json:"name"`
	Role      string     `json:"role"`
	Can       []string   `json:"permissions"`
	State     string     `json:"state"`
	Me        bool       `json:"me"`
	JoinedAt  *time.Time `json:"joined_at"`
	EndedAt   *time.Time `json:"ended_at"`
	ExpiresAt *time.Time `json:"invitation_expires_at"`
	Version   int64      `json:"version"`
}

// CirclePage is a circle with its people and what is shared with it.
type CirclePage struct {
	Circle  Circle   `json:"circle"`
	Members []Member `json:"members"`
	Records []Record `json:"records"`
}

// CircleInput starts a circle.
type CircleInput struct {
	Kind       string `json:"kind" schema:"required,enum=HOUSEHOLD|FAMILY|COMPANY|JOINT_BUYERS|TRAVEL"`
	Name       string `json:"name" schema:"required,max=120"`
	CompanyRef string `json:"company_verification_ref" schema:"max=200"`
}

// everyPermission is what the organiser of a circle has. VIEW shows shared
// records, ACT answers on them, SIGN also accepts offers and signs,
// DOCUMENTS opens shared documents, EXPENSES records costs and MANAGE
// changes the people.
var everyPermission = []string{"VIEW", "ACT", "SIGN", "DOCUMENTS", "EXPENSES", "MANAGE"}

const circleFields = `c.id,c.kind,c.name,c.company_ref,m.role,m.permissions,c.closed_at,c.version,c.created_at`

func (s *Service) circles(ctx context.Context, q database.Querier, account ids.ID, id *ids.ID) ([]Circle, error) {
	rows, err := q.Query(ctx, `SELECT `+circleFields+` FROM market_circles c JOIN market_circle_members m ON m.circle_id=c.id WHERE m.account_id=$1 AND m.state='ACTIVE' AND ($2::uuid IS NULL OR c.id=$2) ORDER BY c.id DESC`, account, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Circle])
}

// member returns the circle when the person is in it and may do what is
// asked. Everybody else gets the answer that it does not exist.
func (s *Service) member(ctx context.Context, q database.Querier, account, id ids.ID, permission string) (Circle, error) {
	list, err := s.circles(ctx, q, account, &id)
	if err != nil {
		return Circle{}, err
	}
	if len(list) == 0 {
		return Circle{}, apperrors.NotFound("NOT_FOUND", "This does not exist.")
	}
	c := list[0]
	if permission != "" {
		if c.ClosedAt != nil {
			return c, apperrors.Conflict("CIRCLE_CLOSED", "This group is closed.")
		}
		if !slices.Contains(c.Can, permission) {
			return c, apperrors.PermissionDenied("Your role in this group does not allow this.")
		}
	}
	return c, nil
}

func (s *Service) listCircles(ctx context.Context, c *Call) (Page[Circle], error) {
	list, err := s.circles(ctx, s.RT.Pool, c.Account, nil)
	return pageOf(list), err
}

func (s *Service) readCircle(ctx context.Context, c *Call) (CirclePage, error) {
	id, err := c.ID("id")
	if err != nil {
		return CirclePage{}, err
	}
	return s.circlePage(ctx, s.RT.Pool, c.Account, id)
}

func (s *Service) circlePage(ctx context.Context, q database.Querier, account, id ids.ID) (CirclePage, error) {
	var out CirclePage
	var err error
	if out.Circle, err = s.member(ctx, q, account, id, ""); err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `SELECT m.id,m.invited_name,m.role,m.permissions,CASE WHEN m.state='INVITED' AND m.expires_at<=now() THEN 'EXPIRED' ELSE m.state END,coalesce(m.account_id=$2,false),m.joined_at,m.ended_at,CASE WHEN m.state='INVITED' THEN m.expires_at END,m.version
 FROM market_circle_members m WHERE m.circle_id=$1 ORDER BY m.id`, id, account)
	if err != nil {
		return out, err
	}
	if out.Members, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Member]); err != nil {
		return out, err
	}
	out.Records = []Record{}
	if slices.Contains(out.Circle.Can, "VIEW") {
		out.Records, err = s.records(ctx, q, `r.ended_access_at IS NULL AND r.id IN (SELECT record_id FROM market_circle_records WHERE circle_id=$1) ORDER BY r.changed_at DESC,r.id DESC LIMIT 200`, id)
	}
	return out, err
}

func (s *Service) createCircle(ctx context.Context, tx pgx.Tx, c *Call, in CircleInput) (Done[CirclePage], error) {
	name, err := person(ctx)
	if err != nil {
		return Done[CirclePage]{}, err
	}
	if in.CompanyRef != "" && in.Kind != "COMPANY" {
		return Done[CirclePage]{}, bad("company_verification_ref", "Only a company has a company verification.")
	}
	var n int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM market_circles WHERE created_by=$1 AND closed_at IS NULL`, c.Account).Scan(&n); err != nil {
		return Done[CirclePage]{}, err
	}
	if n >= 20 {
		return Done[CirclePage]{}, apperrors.Conflict("LIST_FULL", "Close a group before you start another.")
	}
	id := ids.New()
	if _, err = tx.Exec(ctx, `INSERT INTO market_circles(id,kind,name,company_ref,created_by) VALUES($1,$2,$3,$4,$5)`, id, in.Kind, strings.TrimSpace(in.Name), in.CompanyRef, c.Account); err != nil {
		return Done[CirclePage]{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO market_circle_members(id,circle_id,account_id,invited_name,role,permissions,state,invited_by,joined_at) VALUES($1,$2,$3,$4,'ORGANISER',$5,'ACTIVE',$3,now())`, ids.New(), id, c.Account, name, everyPermission); err != nil {
		return Done[CirclePage]{}, err
	}
	out, err := s.circlePage(ctx, tx, c.Account, id)
	if err != nil {
		return Done[CirclePage]{}, err
	}
	return done(out, "market.circle.created", "market_circle", id, map[string]any{"kind": in.Kind})
}

// InviteInput invites one person by a link that works once.
type InviteInput struct {
	Name  string   `json:"name" schema:"required,min=2,max=200"`
	Role  string   `json:"role" schema:"required,enum=CO_APPLICANT|CO_TENANT|ROOMMATE|OCCUPANT|GUARANTOR|JOINT_BUYER|REPRESENTATIVE|COMPANION|ADVISER"`
	Can   []string `json:"permissions" schema:"enum=VIEW|ACT|SIGN|DOCUMENTS|EXPENSES|MANAGE,items=6"`
	Hours int      `json:"expires_in_hours" schema:"max=720"`
}

// Invitation carries the secret of the link, shown once.
type Invitation struct {
	MemberID  ids.ID    `json:"member_id"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	Note      string    `json:"note"`
}

func (s *Service) invite(ctx context.Context, tx pgx.Tx, c *Call, in InviteInput) (Done[Invitation], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[Invitation]{}, err
	}
	circle, err := s.member(ctx, tx, c.Account, id, "MANAGE")
	if err != nil {
		return Done[Invitation]{}, err
	}
	if in.Can == nil {
		in.Can = []string{"VIEW"}
	}
	for _, p := range in.Can {
		// Nobody hands on more than they have.
		if !slices.Contains(circle.Can, p) {
			return Done[Invitation]{}, apperrors.PermissionDenied("You cannot give a permission that you do not have.")
		}
	}
	if in.Role == "GUARANTOR" && len(in.Can) > 0 && (slices.Contains(in.Can, "ACT") || slices.Contains(in.Can, "SIGN") || slices.Contains(in.Can, "MANAGE")) {
		return Done[Invitation]{}, bad("permissions", "A guarantor stands for the obligation and cannot act for the tenant.")
	}
	if in.Hours == 0 {
		in.Hours = 72
	}
	var open int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM market_circle_members WHERE circle_id=$1 AND (state='ACTIVE' OR state='INVITED' AND expires_at>now())`, id).Scan(&open); err != nil {
		return Done[Invitation]{}, err
	}
	if open >= 50 {
		return Done[Invitation]{}, apperrors.Conflict("LIST_FULL", "This group holds no more people.")
	}
	out := Invitation{MemberID: ids.New(), Token: security.RandomToken(32), ExpiresAt: s.RT.Now().UTC().Add(time.Duration(in.Hours) * time.Hour).Truncate(time.Second), Note: "Give this link to the person yourself. It works once, and they must sign in and accept."}
	if _, err = tx.Exec(ctx, `INSERT INTO market_circle_members(id,circle_id,invited_name,role,permissions,state,token_hash,expires_at,invited_by) VALUES($1,$2,$3,$4,$5,'INVITED',$6,$7,$8)`, out.MemberID, id, in.Name, in.Role, in.Can, security.SHA256Hex([]byte(out.Token)), out.ExpiresAt, c.Account); err != nil {
		return Done[Invitation]{}, err
	}
	return done(out, "market.circle.invited", "market_circle", id, map[string]any{"member_id": out.MemberID, "role": in.Role, "permissions": in.Can})
}

// InvitationPage is what an invited person reads before they decide.
type InvitationPage struct {
	Kind      string    `json:"kind"`
	Name      string    `json:"group_name"`
	InvitedBy string    `json:"invited_by"`
	Role      string    `json:"role"`
	Can       []string  `json:"permissions"`
	ExpiresAt time.Time `json:"expires_at"`
	Meaning   string    `json:"meaning"`
}

var roleMeanings = map[string]string{
	"GUARANTOR":      "You state that you stand for the obligations of the tenant. Accepting this invitation is not the guarantee itself: you confirm that separately in the agreement.",
	"CO_TENANT":      "You are named as a tenant. Obligations follow from the agreement that you sign, not from this group.",
	"JOINT_BUYER":    "You are named as a buyer. Ownership follows from the sale and its registration, not from this group.",
	"REPRESENTATIVE": "You act for the company within the permissions shown. The company can end this at any time.",
}

func (s *Service) invitation(ctx context.Context, q database.Querier, token string) (member ids.ID, circle ids.ID, page InvitationPage, err error) {
	err = q.QueryRow(ctx, `SELECT m.id,c.id,c.kind,c.name,coalesce((SELECT invited_name FROM market_circle_members i WHERE i.circle_id=c.id AND i.account_id=m.invited_by ORDER BY i.id DESC LIMIT 1),''),m.role,m.permissions,m.expires_at
 FROM market_circle_members m JOIN market_circles c ON c.id=m.circle_id WHERE m.token_hash=$1 AND m.state='INVITED' AND m.expires_at>now() AND c.closed_at IS NULL`, security.SHA256Hex([]byte(token))).
		Scan(&member, &circle, &page.Kind, &page.Name, &page.InvitedBy, &page.Role, &page.Can, &page.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("LINK_NOT_VALID", "This link does not work any more. Ask for a new one.")
	}
	if page.Meaning = roleMeanings[page.Role]; page.Meaning == "" {
		page.Meaning = "You see what is shared with this group, within the permissions shown."
	}
	return member, circle, page, err
}

func (s *Service) previewInvitation(ctx context.Context, _ pgx.Tx, _ *Call, in TokenInput) (Done[InvitationPage], error) {
	_, _, page, err := s.invitation(ctx, s.RT.Pool, in.Token)
	return Done[InvitationPage]{Body: page}, err
}

// AnswerInput accepts or declines an invitation.
type AnswerInput struct {
	Token  string `json:"token" schema:"required,min=20,max=200"`
	Accept bool   `json:"accept"`
}

// Answered says what became of an invitation.
type Answered struct {
	State    string  `json:"state"`
	CircleID *ids.ID `json:"circle_id"`
}

func (s *Service) answerInvitation(ctx context.Context, tx pgx.Tx, c *Call, in AnswerInput) (Done[Answered], error) {
	member, circle, page, err := s.invitation(ctx, tx, in.Token)
	if err != nil {
		return Done[Answered]{}, err
	}
	if !in.Accept {
		_, err = tx.Exec(ctx, `UPDATE market_circle_members SET state='DECLINED',token_hash=NULL,version=version+1 WHERE id=$1`, member)
		if err != nil {
			return Done[Answered]{}, err
		}
		return done(Answered{State: "DECLINED"}, "market.circle.declined", "market_circle", circle, map[string]any{"member_id": member})
	}
	name, err := person(ctx)
	if err != nil {
		return Done[Answered]{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE market_circle_members SET state='ACTIVE',account_id=$2,invited_name=$3,token_hash=NULL,joined_at=now(),version=version+1 WHERE id=$1 AND state='INVITED' AND NOT EXISTS (SELECT 1 FROM market_circle_members x WHERE x.circle_id=$4 AND x.account_id=$2 AND x.state='ACTIVE')`, member, c.Account, name, circle)
	if err != nil {
		return Done[Answered]{}, err
	}
	if tag.RowsAffected() == 0 {
		return Done[Answered]{}, apperrors.Conflict("ALREADY_A_MEMBER", "You are in this group already.")
	}
	if err = s.tellCircle(ctx, tx, circle, c.Account, "MEMBER_JOINED", member.String(), page.Name, map[string]any{"name": name, "role": page.Role}); err != nil {
		return Done[Answered]{}, err
	}
	return done(Answered{State: "ACTIVE", CircleID: &circle}, "market.circle.joined", "market_circle", circle, map[string]any{"member_id": member, "role": page.Role})
}

// tellCircle alerts the other people of a circle.
func (s *Service) tellCircle(ctx context.Context, tx pgx.Tx, circle, except ids.ID, kind, key, title string, detail map[string]any) error {
	rows, err := tx.Query(ctx, `SELECT account_id FROM market_circle_members WHERE circle_id=$1 AND state='ACTIVE' AND account_id<>$2`, circle, except)
	if err != nil {
		return err
	}
	people, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if err != nil {
		return err
	}
	for _, p := range people {
		if err = raise(ctx, tx, p, kind, "circle:"+circle.String()+":"+kind+":"+key, nil, "circle", &circle, title, detail, true); err != nil {
			return err
		}
	}
	return nil
}

// MemberInput changes what a person may do, or ends their part.
type MemberInput struct {
	Can     []string `json:"permissions" schema:"enum=VIEW|ACT|SIGN|DOCUMENTS|EXPENSES|MANAGE,items=6"`
	End     bool     `json:"end"`
	Reason  string   `json:"reason" schema:"max=500"`
	Version int64    `json:"version" schema:"required,min=1"`
}

func (s *Service) changeMember(ctx context.Context, tx pgx.Tx, c *Call, in MemberInput) (Done[CirclePage], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[CirclePage]{}, err
	}
	target, err := c.ID("member_id")
	if err != nil {
		return Done[CirclePage]{}, err
	}
	circle, err := s.member(ctx, tx, c.Account, id, "")
	if err != nil {
		return Done[CirclePage]{}, err
	}
	var who *ids.ID
	var state, role string
	if err = tx.QueryRow(ctx, `SELECT account_id,state,role FROM market_circle_members WHERE id=$1 AND circle_id=$2 FOR UPDATE`, target, id).Scan(&who, &state, &role); err != nil {
		return Done[CirclePage]{}, apperrors.NotFound("NOT_FOUND", "This person is not in the group.")
	}
	mine := who != nil && *who == c.Account
	if !slices.Contains(circle.Can, "MANAGE") && (!mine || !in.End) {
		return Done[CirclePage]{}, apperrors.PermissionDenied("Your role in this group does not allow this.")
	}
	if state != "ACTIVE" && state != "INVITED" {
		return Done[CirclePage]{}, apperrors.Conflict("ALREADY_ENDED", "This person has left already.")
	}
	if role == "ORGANISER" {
		var others int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM market_circle_members WHERE circle_id=$1 AND id<>$2 AND state='ACTIVE' AND 'MANAGE'=ANY(permissions)`, id, target).Scan(&others); err != nil {
			return Done[CirclePage]{}, err
		}
		if others == 0 && (in.End || !slices.Contains(in.Can, "MANAGE")) {
			return Done[CirclePage]{}, apperrors.Conflict("MANAGER_REQUIRED", "Give somebody else the MANAGE permission first, or close the group.")
		}
	}
	for _, p := range in.Can {
		if !slices.Contains(circle.Can, p) {
			return Done[CirclePage]{}, apperrors.PermissionDenied("You cannot give a permission that you do not have.")
		}
	}
	next, action := state, "market.circle.member_changed"
	if in.End {
		next, action = "REMOVED", "market.circle.member_removed"
		if mine {
			next, action = "LEFT", "market.circle.left"
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE market_circle_members SET state=$3,permissions=CASE WHEN $4 THEN permissions ELSE $5 END,ended_at=CASE WHEN $4 THEN now() END,ended_reason=$6,token_hash=CASE WHEN $4 THEN NULL ELSE token_hash END,version=version+1 WHERE id=$1 AND version=$2`, target, in.Version, next, in.End, append([]string{}, in.Can...), in.Reason)
	if err != nil {
		return Done[CirclePage]{}, err
	}
	if tag.RowsAffected() == 0 {
		return Done[CirclePage]{}, apperrors.Conflict("VERSION_CONFLICT", "This changed since you read it. Read it again.")
	}
	if in.End && who != nil {
		if _, err = tx.Exec(ctx, `DELETE FROM market_circle_records WHERE circle_id=$1 AND shared_by=$2`, id, *who); err != nil {
			return Done[CirclePage]{}, err
		}
	}
	if who != nil && !mine {
		if err = raise(ctx, tx, *who, "MEMBERSHIP_CHANGED", "member:"+target.String()+":"+itoa(in.Version), nil, "circle", &id, circle.Name, map[string]any{"ended": in.End, "permissions": in.Can}, true); err != nil {
			return Done[CirclePage]{}, err
		}
	}
	if mine && in.End {
		return done(CirclePage{Circle: circle, Members: []Member{}, Records: []Record{}}, action, "market_circle", id, map[string]any{"member_id": target})
	}
	out, err := s.circlePage(ctx, tx, c.Account, id)
	if err != nil {
		return Done[CirclePage]{}, err
	}
	return done(out, action, "market_circle", id, map[string]any{"member_id": target, "permissions": in.Can})
}

func (s *Service) closeCircle(ctx context.Context, tx pgx.Tx, c *Call, _ None) (Done[Removed], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[Removed]{}, err
	}
	if _, err = s.member(ctx, tx, c.Account, id, "MANAGE"); err != nil {
		return Done[Removed]{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE market_circles SET closed_at=now(),version=version+1,updated_at=now() WHERE id=$1`, id); err != nil {
		return Done[Removed]{}, err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM market_circle_records WHERE circle_id=$1`, id); err != nil {
		return Done[Removed]{}, err
	}
	return done(Removed{true}, "market.circle.closed", "market_circle", id, nil)
}

// ShareRecordInput shows one of my records to a circle, or stops it.
type ShareRecordInput struct {
	RecordID ids.ID `json:"record_id" schema:"required"`
	Shared   bool   `json:"shared"`
}

func (s *Service) shareRecord(ctx context.Context, tx pgx.Tx, c *Call, in ShareRecordInput) (Done[CirclePage], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[CirclePage]{}, err
	}
	if _, err = s.member(ctx, tx, c.Account, id, "VIEW"); err != nil {
		return Done[CirclePage]{}, err
	}
	if _, err = s.record(ctx, tx, c.Account, in.RecordID); err != nil {
		return Done[CirclePage]{}, err
	}
	if in.Shared {
		_, err = tx.Exec(ctx, `INSERT INTO market_circle_records(circle_id,record_id,shared_by) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, id, in.RecordID, c.Account)
	} else {
		_, err = tx.Exec(ctx, `DELETE FROM market_circle_records WHERE circle_id=$1 AND record_id=$2`, id, in.RecordID)
	}
	if err != nil {
		return Done[CirclePage]{}, err
	}
	out, err := s.circlePage(ctx, tx, c.Account, id)
	if err != nil {
		return Done[CirclePage]{}, err
	}
	return done(out, "market.circle.record_shared", "market_circle", id, map[string]any{"record_id": in.RecordID, "shared": in.Shared})
}

// reach finds a record that the person made or that a circle lets them use,
// and says for whom they act.
func (s *Service) reach(ctx context.Context, account, id ids.ID, permission string) (Record, ids.ID, error) {
	r, err := s.record(ctx, s.RT.Pool, account, id)
	if err == nil {
		if permission != "VIEW" {
			away, err := s.handedAway(ctx, id)
			if err == nil && away {
				err = apperrors.Conflict("HANDED_OVER", "A colleague took this over. You can still read it.")
			}
			return r, account, err
		}
		return r, account, nil
	}
	if yes, e := s.takenOver(ctx, account, id); e != nil {
		return r, account, e
	} else if yes {
		rows, e := s.records(ctx, s.RT.Pool, `r.id=$1`, id)
		var from ids.ID
		if e == nil {
			e = s.RT.Pool.QueryRow(ctx, `SELECT account_id FROM market_records WHERE id=$1`, id).Scan(&from)
		}
		if e != nil || len(rows) != 1 {
			return r, account, errors.Join(e, err)
		}
		return rows[0], from, nil
	}
	var owner ids.ID
	var can []string
	e := s.RT.Pool.QueryRow(ctx, `SELECT r.account_id,m.permissions FROM market_circle_records x JOIN market_circles c ON c.id=x.circle_id AND c.closed_at IS NULL JOIN market_circle_members m ON m.circle_id=c.id AND m.account_id=$1 AND m.state='ACTIVE' JOIN market_records r ON r.id=x.record_id
 JOIN market_circle_members o ON o.circle_id=c.id AND o.account_id=r.account_id AND o.state='ACTIVE' WHERE x.record_id=$2 AND 'VIEW'=ANY(m.permissions) ORDER BY ($3=ANY(m.permissions)) DESC LIMIT 1`, account, id, permission).Scan(&owner, &can)
	if errors.Is(e, pgx.ErrNoRows) {
		return r, account, err
	}
	if e != nil {
		return r, account, e
	}
	if !slices.Contains(can, permission) {
		return r, account, apperrors.PermissionDenied("Your role in this group does not allow this.")
	}
	r, err = s.record(ctx, s.RT.Pool, owner, id)
	return r, owner, err
}

// ---------------------------------------------------------------- messages

// Message is a line of a circle's conversation.
type Message struct {
	ID     ids.ID    `json:"id"`
	Author string    `json:"author"`
	Mine   bool      `json:"mine"`
	Kind   string    `json:"kind"`
	Body   string    `json:"body"`
	At     time.Time `json:"at"`
}

// MessageInput is a message or a notice for everybody.
type MessageInput struct {
	Kind string `json:"kind" schema:"required,enum=MESSAGE|NOTICE"`
	Body string `json:"body" schema:"required,max=2000"`
}

func (s *Service) messages(ctx context.Context, c *Call) (Page[Message], error) {
	id, err := c.ID("id")
	if err != nil {
		return Page[Message]{}, err
	}
	if _, err = s.member(ctx, s.RT.Pool, c.Account, id, ""); err != nil {
		return Page[Message]{}, err
	}
	var before *ids.ID
	if v := c.Q("cursor"); v != "" {
		x, err := ids.ParseV7(v)
		if err != nil {
			return Page[Message]{}, bad("cursor", "This cursor cannot be read.")
		}
		before = &x
	}
	// Somebody who joins later reads from the day they joined.
	rows, err := s.RT.Pool.Query(ctx, `SELECT id,author,author_id=$2,kind,body,created_at FROM market_circle_messages WHERE circle_id=$1 AND ($3::uuid IS NULL OR id<$3) AND created_at>=(SELECT joined_at FROM market_circle_members WHERE circle_id=$1 AND account_id=$2 AND state='ACTIVE') ORDER BY id DESC LIMIT 50`, id, c.Account, before)
	if err != nil {
		return Page[Message]{}, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Message])
	out := pageOf(list)
	if len(list) == 50 {
		out.Next = list[49].ID.String()
	}
	return out, err
}

func (s *Service) say(ctx context.Context, tx pgx.Tx, c *Call, in MessageInput) (Done[Message], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[Message]{}, err
	}
	circle, err := s.member(ctx, tx, c.Account, id, "VIEW")
	if err != nil {
		return Done[Message]{}, err
	}
	name, err := person(ctx)
	if err != nil {
		return Done[Message]{}, err
	}
	m := Message{ID: ids.New(), Author: name, Mine: true, Kind: in.Kind, Body: in.Body}
	if err = tx.QueryRow(ctx, `INSERT INTO market_circle_messages(id,circle_id,author_id,author,kind,body) VALUES($1,$2,$3,$4,$5,$6) RETURNING created_at`, m.ID, id, c.Account, name, in.Kind, in.Body).Scan(&m.At); err != nil {
		return Done[Message]{}, err
	}
	if err = s.tellCircle(ctx, tx, id, c.Account, "GROUP_"+in.Kind, m.ID.String(), circle.Name, map[string]any{}); err != nil {
		return Done[Message]{}, err
	}
	return done(m, "market.circle.message", "market_circle", id, map[string]any{"kind": in.Kind})
}

// ---------------------------------------------------------------- expenses

// ExpenseInput splits a cost between members.
type ExpenseInput struct {
	Kind        string        `json:"kind" schema:"required,enum=RENT|DEPOSIT|SERVICE_CHARGE|UTILITY|OTHER"`
	Title       string        `json:"title" schema:"required,max=200"`
	AmountMinor int64         `json:"amount_minor" schema:"required,min=1"`
	Currency    string        `json:"currency" schema:"required,format=currency"`
	DueOn       string        `json:"due_on" schema:"format=date"`
	RecordID    *ids.ID       `json:"record_id"`
	Rule        string        `json:"rule" schema:"required,enum=EQUAL|SHARES|AMOUNTS"`
	Parts       []ExpensePart `json:"parts" schema:"required,items=50"`
	CorrectsID  *ids.ID       `json:"corrects_id"`
}

// ExpensePart is one member's part. Value is a weight for SHARES and minor
// units for AMOUNTS.
type ExpensePart struct {
	MemberID ids.ID `json:"member_id" schema:"required"`
	Value    int64  `json:"value" schema:"min=0"`
}

// split divides an amount so that the parts always add up to it: the units
// that do not divide go to the largest remainders, then to the first named.
func split(amount int64, rule string, parts []ExpensePart) ([]int64, error) {
	out := make([]int64, len(parts))
	var total int64
	weights := make([]int64, len(parts))
	for i, p := range parts {
		weights[i] = p.Value
		if rule == "EQUAL" {
			weights[i] = 1
		}
		if weights[i] < 0 || weights[i] > 1_000_000_000_000_000 {
			return nil, bad("parts", "A part is out of range.")
		}
		total += weights[i]
	}
	if rule == "AMOUNTS" {
		if total != amount {
			return nil, bad("parts", "The parts must add up to the amount.")
		}
		return weights, nil
	}
	if total < 1 || rule == "SHARES" && total > 1_000_000 {
		return nil, bad("parts", "Give weights between 0 and 1000000 in all.")
	}
	type rest struct {
		i int
		r int64
	}
	left, rests := amount, make([]rest, len(parts))
	for i, w := range weights {
		// amount/total and amount%total keep the product inside 64 bits.
		out[i] = amount/total*w + amount%total*w/total
		rests[i] = rest{i, amount % total * w % total}
		left -= out[i]
	}
	slices.SortStableFunc(rests, func(a, b rest) int { return int(b.r - a.r) })
	for i := range left {
		out[rests[i].i]++
	}
	return out, nil
}

// ExpenseShare is what one member bears.
type ExpenseShare struct {
	MemberID     ids.ID `json:"member_id"`
	Name         string `json:"name"`
	Me           bool   `json:"me"`
	AmountMinor  int64  `json:"amount_minor"`
	SettledMinor int64  `json:"settled_minor"`
}

// Expense is a shared cost.
type Expense struct {
	ID          ids.ID         `json:"id"`
	Kind        string         `json:"kind"`
	Title       string         `json:"title"`
	AmountMinor int64          `json:"amount_minor"`
	Currency    string         `json:"currency"`
	DueOn       *string        `json:"due_on"`
	Rule        string         `json:"rule"`
	CorrectsID  *ids.ID        `json:"corrects_id"`
	CorrectedBy *ids.ID        `json:"corrected_by_id"`
	CreatedAt   time.Time      `json:"created_at"`
	Shares      []ExpenseShare `json:"shares"`
}

func (s *Service) expenseList(ctx context.Context, q database.Querier, account, circle ids.ID, only *ids.ID) ([]Expense, error) {
	// Someone who joins later does not see the costs of the time before.
	rows, err := q.Query(ctx, `SELECT e.id,e.kind,e.title,e.amount_minor,e.currency,e.due_on::text,e.rule,e.corrects_id,(SELECT id FROM market_expenses x WHERE x.corrects_id=e.id),e.created_at,
 (SELECT coalesce(jsonb_agg(jsonb_build_object('member_id',h.member_id,'name',m.invited_name,'me',coalesce(m.account_id=$2,false),'amount_minor',h.amount_minor,'settled_minor',h.settled_minor) ORDER BY m.id),'[]') FROM market_expense_shares h JOIN market_circle_members m ON m.id=h.member_id WHERE h.expense_id=e.id)
 FROM market_expenses e WHERE e.circle_id=$1 AND ($3::uuid IS NULL OR e.id=$3) AND (e.created_at>=(SELECT min(joined_at) FROM market_circle_members WHERE circle_id=$1 AND account_id=$2 AND state='ACTIVE')) ORDER BY e.id DESC LIMIT 200`, circle, account, only)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Expense])
}

func (s *Service) expenses(ctx context.Context, c *Call) (Page[Expense], error) {
	id, err := c.ID("id")
	if err != nil {
		return Page[Expense]{}, err
	}
	if _, err = s.member(ctx, s.RT.Pool, c.Account, id, ""); err != nil {
		return Page[Expense]{}, err
	}
	list, err := s.expenseList(ctx, s.RT.Pool, c.Account, id, nil)
	return pageOf(list), err
}

func (s *Service) addExpense(ctx context.Context, tx pgx.Tx, c *Call, in ExpenseInput) (Done[Expense], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[Expense]{}, err
	}
	circle, err := s.member(ctx, tx, c.Account, id, "EXPENSES")
	if err != nil {
		return Done[Expense]{}, err
	}
	amounts, err := split(in.AmountMinor, in.Rule, in.Parts)
	if err != nil {
		return Done[Expense]{}, err
	}
	if in.RecordID != nil {
		var ok bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM market_circle_records WHERE circle_id=$1 AND record_id=$2)`, id, *in.RecordID).Scan(&ok); err != nil {
			return Done[Expense]{}, err
		}
		if !ok {
			return Done[Expense]{}, apperrors.NotFound("RECORD_NOT_FOUND", "Share the record with the group first.")
		}
	}
	if in.CorrectsID != nil {
		var ok bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM market_expenses e WHERE e.id=$1 AND e.circle_id=$2 AND e.currency=$3 AND NOT EXISTS (SELECT 1 FROM market_expenses x WHERE x.corrects_id=e.id))`, *in.CorrectsID, id, in.Currency).Scan(&ok); err != nil {
			return Done[Expense]{}, err
		}
		if !ok {
			return Done[Expense]{}, apperrors.Conflict("CORRECTION_NOT_POSSIBLE", "Correct the newest version of this cost, in the same currency.")
		}
	}
	e := ids.New()
	if _, err = tx.Exec(ctx, `INSERT INTO market_expenses(id,circle_id,record_id,kind,title,amount_minor,currency,due_on,rule,corrects_id,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,nullif($8,'')::date,$9,$10,$11)`, e, id, in.RecordID, in.Kind, in.Title, in.AmountMinor, in.Currency, in.DueOn, in.Rule, in.CorrectsID, c.Account); err != nil {
		return Done[Expense]{}, err
	}
	for i, p := range in.Parts {
		tag, err := tx.Exec(ctx, `INSERT INTO market_expense_shares(expense_id,member_id,amount_minor) SELECT $1,id,$3 FROM market_circle_members WHERE id=$2 AND circle_id=$4 AND state='ACTIVE' ON CONFLICT DO NOTHING`, e, p.MemberID, amounts[i], id)
		if err != nil {
			return Done[Expense]{}, err
		}
		if tag.RowsAffected() == 0 {
			return Done[Expense]{}, bad("parts", "Name each active member once.")
		}
	}
	if err = s.tellCircle(ctx, tx, id, c.Account, "SHARED_COST", e.String(), circle.Name, map[string]any{"currency": in.Currency, "due_on": in.DueOn}); err != nil {
		return Done[Expense]{}, err
	}
	list, err := s.expenseList(ctx, tx, c.Account, id, &e)
	if err != nil {
		return Done[Expense]{}, err
	}
	return done(list[0], "market.circle.expense", "market_circle", id, map[string]any{"expense_id": e, "corrects_id": in.CorrectsID})
}

// SettleInput notes that a member's part was paid.
type SettleInput struct {
	MemberID    ids.ID  `json:"member_id" schema:"required"`
	AmountMinor int64   `json:"amount_minor" schema:"required,min=1"`
	MediaID     *ids.ID `json:"receipt_media_id"`
}

func (s *Service) settle(ctx context.Context, tx pgx.Tx, c *Call, in SettleInput) (Done[Expense], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[Expense]{}, err
	}
	e, err := c.ID("expense_id")
	if err != nil {
		return Done[Expense]{}, err
	}
	if _, err = s.member(ctx, tx, c.Account, id, "EXPENSES"); err != nil {
		return Done[Expense]{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE market_expense_shares h SET settled_minor=settled_minor+$3 FROM market_expenses e WHERE h.expense_id=$1 AND h.member_id=$2 AND e.id=h.expense_id AND e.circle_id=$4 AND h.settled_minor+$3<=h.amount_minor AND NOT EXISTS (SELECT 1 FROM market_expenses x WHERE x.corrects_id=e.id)`, e, in.MemberID, in.AmountMinor, id)
	if err != nil {
		return Done[Expense]{}, err
	}
	if tag.RowsAffected() == 0 {
		return Done[Expense]{}, apperrors.Conflict("SETTLEMENT_NOT_POSSIBLE", "This is more than what is open, or the cost was corrected.")
	}
	if _, err = tx.Exec(ctx, `INSERT INTO market_expense_payments(id,expense_id,member_id,amount_minor,media_id,recorded_by) VALUES($1,$2,$3,$4,$5,$6)`, ids.New(), e, in.MemberID, in.AmountMinor, in.MediaID, c.Account); err != nil {
		return Done[Expense]{}, err
	}
	list, err := s.expenseList(ctx, tx, c.Account, id, &e)
	if err != nil || len(list) == 0 {
		return Done[Expense]{}, errors.Join(err, pgx.ErrNoRows)
	}
	return done(list[0], "market.circle.settled", "market_circle", id, map[string]any{"expense_id": e, "amount_minor": in.AmountMinor})
}
