package market

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// What a buyer follows until they have the keys, the times to visit, and
// somebody they trust who knows where they are.

// DealStep is one part of a purchase that the seller recorded.
type DealStep struct {
	Part      string     `json:"part" schema:"enum=CLOSING|CONDITION|CONSTRUCTION|VARIATION"`
	ID        ids.ID     `json:"id"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	State     string     `json:"state"`
	StartsAt  *time.Time `json:"starts_at"`
	DueAt     *time.Time `json:"due_at"`
	Promised  *time.Time `json:"promised_at"`
	Amount    *int64     `json:"amount_minor"`
	Currency  *string    `json:"currency"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// DealDelay compares the date that was fixed with my unit with the date that
// the developer states now.
type DealDelay struct {
	Promised *time.Time `json:"promised_at"`
	Expected *time.Time `json:"expected_at"`
	Days     int        `json:"late_days"`
}

// DealFile is a document that the seller shared with me for this deal only.
type DealFile struct {
	ID        ids.ID     `json:"id"`
	Category  string     `json:"category"`
	Title     string     `json:"title"`
	ExpiresAt *time.Time `json:"expires_at"`
	Reads     int64      `json:"reads"`
	LastRead  *time.Time `json:"last_read_at"`
	Room      string     `json:"kept_in" schema:"enum=SHARED_FILES|SELLER_DATA_ROOM"`
}

// Progress is one deal as I follow it. The dates and states are the
// seller's. The platform forecasts and guarantees nothing.
type Progress struct {
	Record Record     `json:"record"`
	Steps  []DealStep `json:"steps"`
	Delay  DealDelay  `json:"delay"`
	Files  []DealFile `json:"files"`
	Notice string     `json:"notice"`
}

type sourceProgress struct {
	Steps []DealStep `json:"steps"`
	Delay DealDelay  `json:"delay"`
	Files []DealFile `json:"files"`
	Room  *ids.ID    `json:"owner_data_room_id"`
}

type sellerRoom struct {
	Documents []struct {
		ID       ids.ID `json:"id"`
		Category string `json:"category"`
		Title    string `json:"title"`
	} `json:"documents"`
}

func (s *Service) dealSource(ctx context.Context, c *Call) (Record, ids.ID, sourceProgress, error) {
	var in sourceProgress
	id, err := c.ID("id")
	if err != nil {
		return Record{}, ids.Nil, in, err
	}
	r, holder, err := s.reach(ctx, c.Account, id, "VIEW")
	if err == nil {
		err = s.call(ctx, holder, ids.Nil, http.MethodGet, deskPrefix+"/deals/"+domainOf(r.Source)+"/"+url.PathEscape(r.Kind)+"/"+r.SourceID.String(), "", nil, &in)
	}
	return r, holder, in, err
}

func (s *Service) progress(ctx context.Context, c *Call) (Progress, error) {
	r, holder, in, err := s.dealSource(ctx, c)
	if err != nil {
		return Progress{}, err
	}
	out := Progress{Record: r, Steps: in.Steps, Delay: in.Delay, Files: in.Files, Notice: "Dates and states are what the seller recorded."}
	if out.Steps == nil {
		out.Steps = []DealStep{}
	}
	if out.Files == nil {
		out.Files = []DealFile{}
	}
	for i := range out.Files {
		out.Files[i].Room = "SHARED_FILES"
	}
	if in.Room != nil {
		var room sellerRoom
		if err = s.call(ctx, holder, ids.Nil, http.MethodGet, personalPrefix+"/data-rooms/"+in.Room.String(), "", nil, &room); err != nil {
			return Progress{}, err
		}
		for _, d := range room.Documents {
			out.Files = append(out.Files, DealFile{ID: d.ID, Category: d.Category, Title: d.Title, Room: "SELLER_DATA_ROOM"})
		}
	}
	return out, nil
}

// dealFile opens one file. The seller sees that it was read.
func (s *Service) dealFile(w http.ResponseWriter, r *http.Request) {
	private(w)
	c := callOf(r)
	link, err := func() (json.RawMessage, error) {
		file, err := c.ID("file_id")
		if err != nil {
			return nil, err
		}
		_, holder, in, err := s.dealSource(r.Context(), c)
		if err != nil {
			return nil, err
		}
		for _, f := range in.Files {
			if f.ID != file {
				continue
			}
			var found struct {
				Media ids.ID `json:"media_id"`
			}
			if err = s.call(r.Context(), holder, ids.Nil, http.MethodPost, deskPrefix+"/deal-files/"+file.String()+"/read", "read:"+ids.New().String(), map[string]any{}, &found); err != nil {
				return nil, err
			}
			return s.handedOver(r.Context(), found.Media, c.Account)
		}
		if in.Room == nil {
			return nil, apperrors.NotFound("FILE_NOT_FOUND", "There is no such file, or it is no longer shared.")
		}
		var out json.RawMessage
		err = s.call(r.Context(), holder, ids.Nil, http.MethodGet, personalPrefix+"/data-rooms/"+in.Room.String()+"/documents/"+file.String()+"/download-url", "", nil, &out)
		return out, err
	}()
	s.reply(w, r, link, err)
}

// ---------------------------------------------------------------- remedies

// Remedy is what I ask for when a promise is not kept.
type Remedy struct {
	ID        ids.ID          `json:"id"`
	Record    *ids.ID         `json:"record_id"`
	Title     string          `json:"title"`
	Reason    string          `json:"reason" schema:"enum=DELAY|VARIATION|CANCELLATION|UNMET_CONDITION"`
	Wanted    string          `json:"wanted" schema:"enum=REFUND|COMPENSATION|NEW_DATE|OTHER_UNIT|REPAIR|CANCEL_WITH_REFUND"`
	Statement string          `json:"statement"`
	Facts     json.RawMessage `json:"facts"`
	Qualifies bool            `json:"facts_support_it"`
	State     string          `json:"state" schema:"enum=ASKED|OFFERED|ACCEPTED|REFUSED|DONE|CONFIRMED|ESCALATED|WITHDRAWN"`
	Answer    string          `json:"answer"`
	Amount    *int64          `json:"amount_minor"`
	Currency  *string         `json:"currency"`
	DueOn     *time.Time      `json:"due_on"`
	Reference string          `json:"reference"`
	AnswerBy  time.Time       `json:"answer_by"`
	Version   int64           `json:"version"`
	CreatedAt time.Time       `json:"created_at"`
	History   []WayInStep     `json:"history"`
}

type sourceRemedy struct {
	Remedy
	Domain string `json:"source_domain"`
	Kind   string `json:"kind"`
	Of     ids.ID `json:"record_id"`
}

func (s *Service) remedy(ctx context.Context, account ids.ID, in sourceRemedy) Remedy {
	out := in.Remedy
	out.Record = s.named(ctx, account, in.Domain, in.Kind, in.Of)
	if out.History == nil {
		out.History = []WayInStep{}
	}
	return out
}

func (s *Service) remedies(ctx context.Context, c *Call) (Page[Remedy], error) {
	var in Page[sourceRemedy]
	if err := s.call(ctx, c.Account, ids.Nil, http.MethodGet, deskPrefix+"/remedies", "", nil, &in); err != nil {
		return Page[Remedy]{}, err
	}
	out := make([]Remedy, 0, len(in.Items))
	for _, v := range in.Items {
		out = append(out, s.remedy(ctx, c.Account, v))
	}
	return pageOf(out), nil
}

// RemedyInput asks the other side of one of my records for a remedy.
type RemedyInput struct {
	Record    ids.ID `json:"record_id" schema:"required"`
	Reason    string `json:"reason" schema:"required,enum=DELAY|VARIATION|CANCELLATION|UNMET_CONDITION"`
	Wanted    string `json:"wanted" schema:"required,enum=REFUND|COMPENSATION|NEW_DATE|OTHER_UNIT|REPAIR|CANCEL_WITH_REFUND"`
	Statement string `json:"statement" schema:"required,min=10,max=2000"`
}

func (s *Service) askRemedy(ctx context.Context, c *Call, in RemedyInput, key string) (Remedy, error) {
	r, holder, err := s.reach(ctx, c.Account, in.Record, "ACT")
	if err != nil {
		return Remedy{}, err
	}
	var out sourceRemedy
	if err = s.call(ctx, holder, ids.Nil, http.MethodPost, deskPrefix+"/remedies", key, map[string]any{"source_domain": domainOf(r.Source), "kind": r.Kind, "record_id": r.SourceID, "reason": in.Reason, "wanted": in.Wanted, "statement": in.Statement}, &out); err != nil {
		return Remedy{}, err
	}
	return s.remedy(ctx, holder, out), nil
}

// ---------------------------------------------------------------- visits

// VisitTimes are the times that the owner opened. Without one, or where a
// company answers each request, ask for another time.
type VisitTimes struct {
	Slots   []VisitTime `json:"slots"`
	AnyTime bool        `json:"another_time_can_be_asked"`
}

// VisitTime is one open time.
type VisitTime struct {
	ID       ids.ID    `json:"id"`
	Mode     string    `json:"mode" schema:"enum=PHYSICAL|VIRTUAL_LIVE|OPEN_HOUSE"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Left     int       `json:"places_left"`
}

func (s *Service) visitTimes(ctx context.Context, c *Call) (VisitTimes, error) {
	out := VisitTimes{Slots: []VisitTime{}, AnyTime: true}
	id, err := c.ID("id")
	if err != nil {
		return out, err
	}
	p, err := s.load(ctx, s.RT.Pool, id)
	if err != nil || p.State != "LIVE" {
		if err == nil {
			err = apperrors.NotFound("PROPERTY_NOT_FOUND", "This place is not offered now.")
		}
		return out, err
	}
	if p.Source == "COMPANY" || p.ListingID.IsZero() {
		return out, nil
	}
	var in struct {
		Items []VisitTime `json:"items"`
	}
	if err = s.call(ctx, c.Account, ids.Nil, http.MethodGet, deskPrefix+"/viewing-slots/"+p.ListingID.String(), "", nil, &in); err == nil && in.Items != nil {
		out.Slots = in.Items
	}
	return out, err
}

// SafetyShare tells somebody I trust about a visit.
type SafetyShare struct {
	ID       ids.ID     `json:"id"`
	Record   ids.ID     `json:"record_id"`
	Contact  string     `json:"contact_name"`
	Note     string     `json:"note"`
	SafeBy   time.Time  `json:"safe_by"`
	State    string     `json:"state" schema:"enum=WATCHING|OVERDUE|SAFE|HELP|WITHDRAWN"`
	OpenedAt *time.Time `json:"opened_at"`
	Created  time.Time  `json:"created_at"`
}

const safetyFields = `id,record_id,contact_name,note,safe_by,state,opened_at,created_at`

func (s *Service) safetyShares(ctx context.Context, c *Call) (Page[SafetyShare], error) {
	list, err := rowsOf[SafetyShare](ctx, s.RT.Pool, `SELECT `+safetyFields+` FROM market_safety_shares WHERE account_id=$1 ORDER BY id DESC LIMIT 100`, c.Account)
	return pageOf(list), err
}

// SafetyInput says who knows, and when I should be back.
type SafetyInput struct {
	Record  ids.ID    `json:"record_id" schema:"required"`
	Contact string    `json:"contact_name" schema:"required,min=2,max=120"`
	Note    string    `json:"note" schema:"max=500"`
	SafeBy  time.Time `json:"safe_by" schema:"required"`
}

// NewSafetyShare carries the token once. I send the link myself.
type NewSafetyShare struct {
	Share  SafetyShare `json:"share"`
	Token  string      `json:"token"`
	Notice string      `json:"notice"`
}

func (s *Service) shareVisit(ctx context.Context, c *Call, in SafetyInput) (NewSafetyShare, error) {
	now := s.RT.Now()
	r, err := s.record(ctx, s.RT.Pool, c.Account, in.Record)
	if err != nil {
		return NewSafetyShare{}, err
	}
	if r.Kind != "viewing" && r.Family != "STAY" || r.StartsAt == nil {
		return NewSafetyShare{}, apperrors.Conflict("NOT_A_VISIT", "Share a viewing or a stay that has a time.")
	}
	if !in.SafeBy.After(now) || in.SafeBy.After(now.AddDate(0, 0, 60)) {
		return NewSafetyShare{}, bad("safe_by", "Choose a time within 60 days.")
	}
	token := security.RandomToken(32)
	list, err := rowsOf[SafetyShare](ctx, s.RT.Pool, `INSERT INTO market_safety_shares(id,account_id,record_id,token_hash,contact_name,note,safe_by) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING `+safetyFields, ids.New(), c.Account, in.Record, security.SHA256Hex([]byte(token)), in.Contact, in.Note, in.SafeBy)
	if err != nil {
		return NewSafetyShare{}, err
	}
	return NewSafetyShare{Share: list[0], Token: token, Notice: "The token is shown once. Who has it sees this visit until a day after safe_by, or until you withdraw it."}, nil
}

// SafetyState answers for a visit.
type SafetyState struct {
	State string `json:"state" schema:"required,enum=SAFE|HELP|WITHDRAWN"`
	Note  string `json:"note" schema:"max=500"`
}

func (s *Service) setSafety(ctx context.Context, tx pgx.Tx, c *Call, in SafetyState) (Done[SafetyShare], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[SafetyShare]{}, err
	}
	list, err := rowsOf[SafetyShare](ctx, tx, `UPDATE market_safety_shares SET state=$3,updated_at=$4 WHERE id=$1 AND account_id=$2 AND state IN ('WATCHING','OVERDUE','HELP') RETURNING `+safetyFields, id, c.Account, in.State, s.RT.Now())
	if err == nil && len(list) == 0 {
		err = apperrors.NotFound("SHARE_NOT_FOUND", "There is no such open share.")
	}
	if err == nil && in.State == "HELP" {
		statement := strings.TrimSpace(in.Note)
		if len(statement) < 3 {
			statement = "I asked for help during a visit."
		}
		_, err = s.openCase(ctx, tx, c.Account, newCase{area: "SAFETY", category: "EMERGENCY", record: &list[0].Record, statement: statement})
	}
	if err != nil {
		return Done[SafetyShare]{}, err
	}
	return done(list[0], "market.safety_share.changed", "safety_share", id, map[string]any{"state": in.State})
}

// Visit is what the trusted person sees. The other side is not named.
type Visit struct {
	Who      string     `json:"who"`
	Title    string     `json:"title"`
	StartsAt *time.Time `json:"starts_at"`
	EndsAt   *time.Time `json:"ends_at"`
	Note     string     `json:"note"`
	SafeBy   time.Time  `json:"safe_by"`
	State    string     `json:"state" schema:"enum=WATCHING|OVERDUE|SAFE|HELP|WITHDRAWN"`
	Advice   string     `json:"advice"`
}

// VisitToken carries a token in the body, so that it is in no log.
type VisitToken struct {
	Token string `json:"token" schema:"required,min=20,max=200"`
}

func (s *Service) openVisit(ctx context.Context, _ *Call, in VisitToken) (Visit, error) {
	var out Visit
	now := s.RT.Now()
	err := s.RT.Pool.QueryRow(ctx, `UPDATE market_safety_shares x SET opened_at=coalesce(x.opened_at,$2),state=CASE WHEN x.state='WATCHING' AND x.safe_by<$2 THEN 'OVERDUE' ELSE x.state END FROM market_records r JOIN domain_accounts a ON a.id=r.account_id
 WHERE x.token_hash=$1 AND r.id=x.record_id AND x.state<>'WITHDRAWN' AND x.safe_by>$2::timestamptz-interval '1 day' RETURNING split_part(coalesce(a.display_name,''),' ',1),r.title,r.starts_at,r.ends_at,x.note,x.safe_by,x.state`, security.SHA256Hex([]byte(in.Token)), now).
		Scan(&out.Who, &out.Title, &out.StartsAt, &out.EndsAt, &out.Note, &out.SafeBy, &out.State)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, apperrors.NotFound("SHARE_NOT_FOUND", "This link is wrong or ended.")
	}
	if out.State == "OVERDUE" || out.State == "HELP" {
		out.Advice = "Call them. If you cannot reach them and believe that they are in danger, call 112."
	}
	return out, err
}

// SweepSafety reminds somebody who did not say that they are back.
func (s *Service) SweepSafety(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.RT.Pool, func(tx pgx.Tx) error {
		type late struct {
			ID, Account, Record ids.ID
			Contact             string
		}
		list, err := rowsOf[late](ctx, tx, `UPDATE market_safety_shares SET state='OVERDUE',updated_at=$1 WHERE id IN (SELECT id FROM market_safety_shares WHERE state='WATCHING' AND safe_by<$1 ORDER BY safe_by LIMIT 100 FOR UPDATE SKIP LOCKED) RETURNING id,account_id,record_id,contact_name`, s.RT.Now())
		for _, v := range list {
			if err == nil {
				err = raise(ctx, tx, v.Account, "SAFETY_CHECK", "safety:"+v.ID.String(), nil, "safety_share", &v.ID, "Are you safe?", map[string]any{"record_id": v.Record, "contact_name": v.Contact}, true)
			}
		}
		return err
	})
}

func (s *Service) dealRoutes() []Route {
	const deals, safety, bills = "Purchases and remedies", "Safe visits", "Payments to owners"
	return []Route{
		get("/transactions/{id}/progress", deals, "Closing, conditions, building progress, approved changes, delay and shared documents of one deal", s.progress),
		route("GET", "/transactions/{id}/files/{file_id}/link", deals, "A short-lived link to a document that the seller shared. The seller sees that it was read, and pictures carry a mark with the time and the reader", nil, typeOf[FileLink](), s.dealFile),
		get("/transactions/{id}/payment", bills, "What I owe on a rent, a deposit, a purchase step or a stay, its parts, and how its payment stands at the payment service", s.bill, q("step_id", "Of a purchase: the CLOSING step of its progress that I pay")),
		remote(s, "POST", "/transactions/{id}/payment", bills, "Open the payment page for a bill. A bill has one payment, however often this is asked. Returning from the page proves nothing: read the bill again", s.payBill, s.billOpened),
		get("/remedies", deals, "What I asked for when a promise was not kept. Answer through the transaction", s.remedies),
		remote(s, "POST", "/remedies", deals, "Ask for a refund, compensation, another date, another unit or a repair. The recorded facts go with it; the other side has 14 days", s.askRemedy, func(ctx context.Context, tx pgx.Tx, c *Call, in RemedyInput, v Remedy) (Done[Remedy], error) {
			if err := markRecords(ctx, tx, c.Account); err != nil {
				return Done[Remedy]{}, err
			}
			return done(v, "market.remedy.asked", "remedy", v.ID, map[string]any{"reason": in.Reason})
		}, created),
		get("/properties/{id}/viewing-slots", safety, "Open times to visit, and whether another time can be asked", s.visitTimes),
		get("/safety-shares", safety, "Who knows about my visits", s.safetyShares),
		route("POST", "/safety-shares", safety, "Let somebody I trust follow a visit. The token is shown once and I send it myself", typeOf[SafetyInput](), typeOf[NewSafetyShare](), ask(s, s.shareVisit), keyless),
		command(s, "POST", "/safety-shares/{id}/state", safety, "Say that I am safe, ask for help, or end the link. HELP opens an urgent case; in danger call 112", s.setSafety),
		route("POST", "/safety-shares/open", safety, "What the trusted person sees with the token", typeOf[VisitToken](), typeOf[Visit](), ask(s, s.openVisit), keyless, everyone),
	}
}
