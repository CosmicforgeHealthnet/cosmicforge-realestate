// Package relations keeps what customers and the holders of places say to
// each other: conversations about a record of theirs, and reviews of deals
// that took place. It decides nothing about the deals themselves.
package relations

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Changed tells other services to read a customer's records again. It names
// the customer and nothing of what was said.
const Changed = "property_operations.customer_record.changed.v1"

// Sides of a conversation.
const (
	Customer = "CUSTOMER"
	Holder   = "HOLDER"
)

// Party is who speaks. A holder is named by the owner account or the company
// whose place it is; Actor is the person.
type Party struct {
	Side                string
	Actor, Account, Org ids.ID
	// Member is the person's account at the company, which owns what they
	// upload there.
	Member ids.ID
}

// Uploader is the account that owns the files of this side.
func (p Party) Uploader() ids.ID {
	if !p.Member.IsZero() {
		return p.Member
	}
	return p.Account
}

// Thread is a conversation as one side reads it.
type Thread struct {
	ID       ids.ID  `json:"id"`
	Source   string  `json:"source_domain"`
	Kind     string  `json:"kind"`
	RecordID ids.ID  `json:"record_id"`
	Property ids.ID  `json:"property_id"`
	Title    string  `json:"title"`
	Customer string  `json:"customer_name"`
	Unread   int64   `json:"unread"`
	Mine     bool    `json:"i_shared_contact"`
	Theirs   bool    `json:"they_shared_contact"`
	Contact  *string `json:"their_contact"`
	// Open says whether something new can be said.
	Open      bool      `json:"open"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Message is one text. Direct contact details are hidden until both sides
// agreed to share theirs.
type Message struct {
	ID        ids.ID    `json:"id"`
	Side      string    `json:"side"`
	Mine      bool      `json:"mine"`
	Body      string    `json:"body"`
	Files     int       `json:"files"`
	Warnings  []string  `json:"warnings"`
	CreatedAt time.Time `json:"created_at"`
}

// Call is a request to talk at a time. The call itself is made in CF Meet.
type Call struct {
	ID       ids.ID    `json:"id"`
	AskedBy  string    `json:"asked_by"`
	Mode     string    `json:"mode"`
	StartsAt time.Time `json:"starts_at"`
	Topic    string    `json:"topic"`
	State    string    `json:"state"`
	Version  int64     `json:"version"`
}

// ThreadPage is a conversation with its last messages, newest first.
type ThreadPage struct {
	Thread   Thread    `json:"conversation"`
	Messages []Message `json:"messages"`
	Next     *ids.ID   `json:"next_before"`
	Calls    []Call    `json:"calls"`
}

const threadFields = `t.id,t.source_domain,t.kind,t.record_id,t.property_id,t.title,t.customer_name,
 (SELECT count(*) FROM property_operations.customer_thread_messages m WHERE m.thread_id=t.id AND m.side<>$1 AND m.id>coalesce(CASE WHEN $1='CUSTOMER' THEN t.customer_read ELSE t.holder_read END,'00000000-0000-0000-0000-000000000000')),
 (CASE WHEN $1='CUSTOMER' THEN t.customer_contact ELSE t.holder_contact END) IS NOT NULL,(CASE WHEN $1='CUSTOMER' THEN t.holder_contact ELSE t.customer_contact END) IS NOT NULL,
 CASE WHEN t.customer_contact IS NOT NULL AND t.holder_contact IS NOT NULL THEN CASE WHEN $1='CUSTOMER' THEN t.holder_contact ELSE t.customer_contact END END,
 EXISTS (SELECT FROM property_operations.deal_customer_records(t.customer_id) d WHERE d.source_domain=t.source_domain AND d.kind=t.kind AND d.id=t.record_id),
 t.version,t.created_at,t.updated_at`

// mine limits a customer to their own conversations about records they still
// have, and a holder to the places they hold now.
const mine = ` (CASE WHEN $1='CUSTOMER' THEN t.customer_id=$2 AND EXISTS (SELECT FROM property_operations.deal_customer_records($2) d WHERE d.source_domain=t.source_domain AND d.kind=t.kind AND d.id=t.record_id)
 ELSE EXISTS (SELECT FROM property_operations.place_holder(t.source_domain,t.property_id) h WHERE h.account_id=$3 OR h.organisation_id=$4) END)`

func (p Party) args() []any { return []any{p.Side, p.Actor, p.Account, p.Org} }

func threads(ctx context.Context, q database.Querier, p Party, where string, args ...any) ([]Thread, error) {
	return all[Thread](ctx, q, `SELECT `+threadFields+` FROM property_operations.customer_threads t WHERE `+mine+` AND `+where, append(p.args(), args...)...)
}

// Threads are the conversations of one side, the last changed first. A
// holder names the property; a company's staff see only those of a property
// they may work on.
func Threads(ctx context.Context, q database.Querier, p Party, property ids.ID, limit int) ([]Thread, error) {
	return threads(ctx, q, p, `($5::uuid='00000000-0000-0000-0000-000000000000' OR t.property_id=$5) ORDER BY t.updated_at DESC,t.id LIMIT $6`, property, limit)
}

var errNoThread = apperrors.NotFound("CONVERSATION_NOT_FOUND", "There is no such conversation, or your access to it ended.")

// Find reads one conversation of one side.
func Find(ctx context.Context, q database.Querier, p Party, id ids.ID) (Thread, error) {
	list, err := threads(ctx, q, p, `t.id=$5`, id)
	if err == nil && len(list) == 0 {
		err = errNoThread
	}
	if err != nil {
		return Thread{}, err
	}
	return list[0], nil
}

// Read is a conversation with one page of its messages.
func Read(ctx context.Context, q database.Querier, p Party, id, before ids.ID, limit int) (ThreadPage, error) {
	t, err := Find(ctx, q, p, id)
	if err != nil {
		return ThreadPage{}, err
	}
	out := ThreadPage{Thread: t}
	var from *ids.ID
	if !before.IsZero() {
		from = &before
	}
	out.Messages, err = all[Message](ctx, q, `SELECT id,side,side=$2,body,cardinality(files),warnings,created_at FROM property_operations.customer_thread_messages WHERE thread_id=$1 AND ($3::uuid IS NULL OR id<$3) ORDER BY id DESC LIMIT $4`, id, p.Side, from, limit+1)
	if err != nil {
		return out, err
	}
	if len(out.Messages) > limit {
		out.Messages = out.Messages[:limit]
		out.Next = &out.Messages[limit-1].ID
	}
	if t.Contact == nil {
		for i := range out.Messages {
			if !out.Messages[i].Mine {
				out.Messages[i].Body = hideContacts(out.Messages[i].Body)
			}
		}
	}
	out.Calls, err = all[Call](ctx, q, `SELECT id,asked_by,mode,starts_at,topic,state,version FROM property_operations.customer_calls WHERE thread_id=$1 ORDER BY id DESC LIMIT 20`, id)
	return out, err
}

// Opening starts the conversation about one record.
type Opening struct {
	Source string   `json:"source_domain"`
	Kind   string   `json:"kind"`
	Record ids.ID   `json:"record_id"`
	Name   string   `json:"customer_name"`
	Text   string   `json:"text"`
	Files  []ids.ID `json:"files"`
}

// Open starts or continues the customer's conversation about a record. The
// holder cannot start one: they answer whoever has a matter with them.
func Open(ctx context.Context, tx pgx.Tx, who ids.ID, in Opening, now time.Time) (ids.ID, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 120 {
		return ids.Nil, apperrors.InvalidRequest("Say under which name you write, up to 120 characters.")
	}
	var property *ids.ID
	var title string
	err := tx.QueryRow(ctx, `SELECT property_id,left(coalesce(title,''),300) FROM property_operations.deal_customer_records($1) WHERE source_domain=$2 AND kind=$3 AND id=$4`, who, in.Source, in.Kind, in.Record).Scan(&property, &title)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && property == nil {
		return ids.Nil, apperrors.NotFound("RECORD_NOT_FOUND", "You have no such record with an owner or a company.")
	}
	if err != nil {
		return ids.Nil, err
	}
	var id ids.ID
	err = tx.QueryRow(ctx, `INSERT INTO property_operations.customer_threads(id,customer_id,source_domain,kind,record_id,property_id,title,customer_name,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$9)
 ON CONFLICT (customer_id,source_domain,kind,record_id) DO UPDATE SET customer_name=excluded.customer_name RETURNING id`, ids.New(), who, in.Source, in.Kind, in.Record, *property, title, in.Name, now).Scan(&id)
	if err != nil {
		return ids.Nil, err
	}
	return id, Say(ctx, tx, Party{Side: Customer, Actor: who}, id, Text{Text: in.Text, Files: in.Files}, now)
}

// Text is one message.
type Text struct {
	Text  string   `json:"text"`
	Files []ids.ID `json:"files"`
}

func locked(ctx context.Context, tx pgx.Tx, p Party, id ids.ID) (Thread, error) {
	if _, err := tx.Exec(ctx, `SELECT FROM property_operations.customer_threads WHERE id=$1 FOR UPDATE`, id); err != nil {
		return Thread{}, err
	}
	t, err := Find(ctx, tx, p, id)
	if err == nil && !t.Open {
		err = apperrors.Conflict("CONVERSATION_ENDED", "The customer no longer has this record; the conversation can only be read.")
	}
	return t, err
}

// Say adds a message. It is never edited or taken back.
func Say(ctx context.Context, tx pgx.Tx, p Party, id ids.ID, in Text, now time.Time) error {
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" || len(in.Text) > 4000 || len(in.Files) > 5 {
		return apperrors.InvalidRequest("Write up to 4000 characters and add up to 5 files.")
	}
	if _, err := locked(ctx, tx, p, id); err != nil {
		return err
	}
	var recent int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM property_operations.customer_thread_messages WHERE thread_id=$1 AND author_id=$2 AND created_at>$3`, id, p.Actor, now.Add(-time.Minute)).Scan(&recent); err != nil {
		return err
	}
	if recent >= 20 {
		return apperrors.New(429, "TOO_MANY_MESSAGES", "Wait a minute before you write again.")
	}
	message := ids.New()
	if _, err := tx.Exec(ctx, `INSERT INTO property_operations.customer_thread_messages(id,thread_id,side,author_id,body,files,warnings,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
		message, id, p.Side, p.Actor, in.Text, append([]ids.ID{}, in.Files...), warnings(in.Text), now); err != nil {
		return err
	}
	// Who writes has read what stands above.
	_, err := tx.Exec(ctx, `UPDATE property_operations.customer_threads SET last_customer=CASE WHEN $2='CUSTOMER' THEN $3 ELSE last_customer END,customer_read=CASE WHEN $2='CUSTOMER' THEN $3 ELSE customer_read END,
 last_holder=CASE WHEN $2='HOLDER' THEN $3 ELSE last_holder END,holder_read=CASE WHEN $2='HOLDER' THEN $3 ELSE holder_read END,version=version+1,updated_at=$4 WHERE id=$1`, id, p.Side, message, now)
	return err
}

// Seen marks everything up to a message as read by one side.
func Seen(ctx context.Context, tx pgx.Tx, p Party, id, message ids.ID, now time.Time) error {
	if _, err := Find(ctx, tx, p, id); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE property_operations.customer_threads SET customer_read=CASE WHEN $2='CUSTOMER' THEN greatest(customer_read,$3) ELSE customer_read END,holder_read=CASE WHEN $2='HOLDER' THEN greatest(holder_read,$3) ELSE holder_read END,version=version+1,updated_at=$4
 WHERE id=$1 AND EXISTS (SELECT FROM property_operations.customer_thread_messages WHERE id=$3 AND thread_id=$1)`, id, p.Side, message, now)
	if err == nil && tag.RowsAffected() == 0 {
		err = apperrors.InvalidRequest("Name a message of this conversation.")
	}
	return err
}

// Contact is how to reach this side directly; empty takes it back.
type Contact struct {
	Contact string `json:"contact"`
}

// ShareContact gives or takes back this side's direct contact.
func ShareContact(ctx context.Context, tx pgx.Tx, p Party, id ids.ID, in Contact, now time.Time) error {
	var give *string
	if in.Contact = strings.TrimSpace(in.Contact); in.Contact != "" {
		if len(in.Contact) < 5 || len(in.Contact) > 200 {
			return apperrors.InvalidRequest("Give a phone number or an email address, or nothing to take it back.")
		}
		give = &in.Contact
		if _, err := locked(ctx, tx, p, id); err != nil {
			return err
		}
	} else if _, err := Find(ctx, tx, p, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE property_operations.customer_threads SET customer_contact=CASE WHEN $2='CUSTOMER' THEN $3 ELSE customer_contact END,holder_contact=CASE WHEN $2='HOLDER' THEN $3 ELSE holder_contact END,version=version+1,updated_at=$4 WHERE id=$1`, id, p.Side, give, now)
	return err
}

// CallInput asks for a call.
type CallInput struct {
	Mode     string    `json:"mode"`
	StartsAt time.Time `json:"starts_at"`
	Topic    string    `json:"topic"`
}

// AskCall proposes a time. One question is open at a time.
func AskCall(ctx context.Context, tx pgx.Tx, p Party, id ids.ID, in CallInput, now time.Time) error {
	in.Topic = strings.TrimSpace(in.Topic)
	if in.Mode != "VOICE" && in.Mode != "VIDEO" || len(in.Topic) < 3 || len(in.Topic) > 300 || !in.StartsAt.After(now) || in.StartsAt.After(now.AddDate(0, 3, 0)) {
		return apperrors.InvalidRequest("Ask for VOICE or VIDEO at a time in the next three months and say what it is about.")
	}
	if _, err := locked(ctx, tx, p, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO property_operations.customer_calls(id,thread_id,asked_by,mode,starts_at,topic,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$7)`, ids.New(), id, p.Side, in.Mode, in.StartsAt, in.Topic, now)
	if database.IsUniqueViolation(err, "customer_calls_one_open") {
		return apperrors.Conflict("CALL_ALREADY_ASKED", "Answer or cancel the open request first.")
	}
	if err != nil {
		return err
	}
	return touch(ctx, tx, id, now)
}

// CallAnswer agrees, declines or cancels.
type CallAnswer struct {
	Version  int64  `json:"version"`
	Decision string `json:"decision"`
}

// AnswerCall is the other side's answer, or either side's cancellation.
func AnswerCall(ctx context.Context, tx pgx.Tx, p Party, id, call ids.ID, in CallAnswer, now time.Time) error {
	if _, err := locked(ctx, tx, p, id); err != nil {
		return err
	}
	state := map[string]string{"AGREE": "AGREED", "DECLINE": "DECLINED", "CANCEL": "CANCELLED"}[in.Decision]
	if state == "" {
		return apperrors.InvalidRequest("Decide AGREE, DECLINE or CANCEL.")
	}
	tag, err := tx.Exec(ctx, `UPDATE property_operations.customer_calls SET state=$3,version=version+1,updated_at=$4 WHERE id=$1 AND thread_id=$2 AND version=$5
 AND CASE WHEN $3='CANCELLED' THEN state IN ('ASKED','AGREED') AND (state='AGREED' OR asked_by=$6) ELSE state='ASKED' AND asked_by<>$6 AND ($3<>'AGREED' OR starts_at>$4) END`, call, id, state, now, in.Version, p.Side)
	if err == nil && tag.RowsAffected() == 0 {
		err = apperrors.Conflict("CALL_CHANGED", "This request changed, is over, or is not yours to answer.")
	}
	if err != nil {
		return err
	}
	return touch(ctx, tx, id, now)
}

func touch(ctx context.Context, tx pgx.Tx, id ids.ID, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE property_operations.customer_threads SET version=version+1,updated_at=$2 WHERE id=$1`, id, now)
	return err
}

// File says which file stands at a place of a message, and who added it.
func File(ctx context.Context, q database.Querier, p Party, id, message ids.ID, n int) (file ids.ID, side, source string, err error) {
	t, err := Find(ctx, q, p, id)
	if err != nil {
		return file, "", "", err
	}
	var found *ids.ID
	err = q.QueryRow(ctx, `SELECT files[$3],side FROM property_operations.customer_thread_messages WHERE id=$1 AND thread_id=$2`, message, id, n+1).Scan(&found, &side)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && found == nil {
		return file, "", "", apperrors.NotFound("FILE_NOT_FOUND", "There is no such file in this conversation.")
	}
	if err != nil {
		return file, "", "", err
	}
	return *found, side, t.Source, nil
}

// CustomerOf names whose conversation it is.
func CustomerOf(ctx context.Context, q database.Querier, id ids.ID) (who ids.ID, err error) {
	err = q.QueryRow(ctx, `SELECT customer_id FROM property_operations.customer_threads WHERE id=$1`, id).Scan(&who)
	return who, err
}

var (
	mail     = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+\s*(?:@|\(at\)|\[at\])\s*[a-z0-9\-]+(?:\.[a-z0-9\-]+)+`)
	phone    = regexp.MustCompile(`(?:\+|\b00)\d[\d\s().\-]{7,17}\d|\b0[789][01]\d?[\s.\-]?\d{3,4}[\s.\-]?\d{4}\b`)
	account  = regexp.MustCompile(`\b\d{10}\b`)
	iban     = regexp.MustCompile(`\b[A-Z]{2}\d{2}[A-Z0-9]{11,30}\b`)
	bankWord = regexp.MustCompile(`(?i)\b(?:bank|account|acct|a/c|transfer|nuban|opay|palmpay|moniepoint|kuda|zenith|gtb|gtbank|uba|fcmb|crypto|usdt|bitcoin|western union|moneygram)\b`)
	outside  = regexp.MustCompile(`(?i)\b(?:pay|send|transfer|wire)\b[^.!?\n]{0,60}\b(?:directly|direct to|in cash|outside|off[ -]platform|into my|to my)\b`)
)

func warnings(text string) []string {
	out := []string{}
	if iban.MatchString(text) || outside.MatchString(text) || account.MatchString(text) && bankWord.MatchString(text) {
		out = append(out, "PAYMENT_OUTSIDE")
	}
	if mail.MatchString(text) || phone.MatchString(text) {
		out = append(out, "CONTACT_DETAILS")
	}
	return out
}

func hideContacts(text string) string {
	return phone.ReplaceAllString(mail.ReplaceAllString(text, "[hidden until you both share contacts]"), "[hidden until you both share contacts]")
}

func all[T any](ctx context.Context, q database.Querier, sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	if list == nil {
		list = []T{}
	}
	return list, err
}
