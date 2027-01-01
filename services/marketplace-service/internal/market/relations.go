package market

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Conversations and reviews of places are kept by Property Operations, where
// the owner or the company answers them. Marketplace speaks for the customer
// and keeps no copy of what was said.

const (
	talksPath   = deskPrefix + "/conversations"
	reviewsPath = deskPrefix + "/reviews"

	// CustomerRecordsConsumer reads that something of a customer changed at
	// Property Operations.
	CustomerRecordsConsumer = "marketplace-service-customer-records"
)

// CustomerRecordEvents say whose records must be read again, and no more.
var CustomerRecordEvents = []string{"property_operations.customer_record.changed.v1"}

// OnCustomerRecord marks the customer's records as due.
func OnCustomerRecord(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
	var p struct {
		Customer ids.ID `json:"customer_id"`
	}
	if err := e.DecodePayload(&p); err != nil || p.Customer.IsZero() {
		return events.Permanent(errors.New("the event names no customer"))
	}
	return markRecords(ctx, tx, p.Customer)
}

// Conversation is about one matter with an owner or a company.
type Conversation struct {
	ID       ids.ID  `json:"id"`
	Record   *ids.ID `json:"record_id"`
	Kind     string  `json:"kind"`
	Source   string  `json:"source" schema:"enum=OWNER|COMPANY"`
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

// TalkMessage is one text. A warning PAYMENT_OUTSIDE means that the text asks for
// money outside the platform; CONTACT_DETAILS that contacts were hidden.
type TalkMessage struct {
	ID        ids.ID    `json:"id"`
	Side      string    `json:"side" schema:"enum=CUSTOMER|HOLDER"`
	Mine      bool      `json:"mine"`
	Body      string    `json:"body"`
	Files     int       `json:"files"`
	Warnings  []string  `json:"warnings"`
	CreatedAt time.Time `json:"created_at"`
}

// TalkCall is a request to talk at a time.
type TalkCall struct {
	ID       ids.ID    `json:"id"`
	AskedBy  string    `json:"asked_by" schema:"enum=CUSTOMER|HOLDER"`
	Mode     string    `json:"mode" schema:"enum=VOICE|VIDEO"`
	StartsAt time.Time `json:"starts_at"`
	Topic    string    `json:"topic"`
	State    string    `json:"state" schema:"enum=ASKED|AGREED|DECLINED|CANCELLED"`
	Version  int64     `json:"version"`
}

// ConversationPage is a conversation with its last messages, newest first.
type ConversationPage struct {
	Conversation Conversation  `json:"conversation"`
	Messages     []TalkMessage `json:"messages"`
	Next         *ids.ID       `json:"next_before"`
	Calls        []TalkCall    `json:"calls"`
}

// talk is a conversation as Property Operations tells it.
type talk struct {
	Conversation
	Domain   string `json:"source_domain"`
	SourceID ids.ID `json:"record_id"`
}

type talkPage struct {
	Conversation talk          `json:"conversation"`
	Messages     []TalkMessage `json:"messages"`
	Next         *ids.ID       `json:"next_before"`
	Calls        []TalkCall    `json:"calls"`
}

func sourceOf(domain string) string {
	if domain == "business-operations" {
		return "COMPANY"
	}
	return "OWNER"
}

func domainOf(source string) string {
	if source == "COMPANY" {
		return "business-operations"
	}
	return "individual-owner"
}

// known finds the customer's own record for one of the origin.
func (s *Service) known(ctx context.Context, account ids.ID, domain, kind string, id ids.ID) (*ids.ID, error) {
	var out ids.ID
	err := s.RT.Pool.QueryRow(ctx, `SELECT id FROM market_records WHERE account_id=$1 AND source=$2 AND kind=$3 AND source_id=$4`, account, sourceOf(domain), kind, id).Scan(&out)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &out, err
}

func (s *Service) told(ctx context.Context, account ids.ID, t talk) (Conversation, error) {
	record, err := s.known(ctx, account, t.Domain, t.Kind, t.SourceID)
	t.Conversation.Record, t.Conversation.Source = record, sourceOf(t.Domain)
	return t.Conversation, err
}

func (s *Service) toldPage(ctx context.Context, account ids.ID, p talkPage) (ConversationPage, error) {
	c, err := s.told(ctx, account, p.Conversation)
	return ConversationPage{Conversation: c, Messages: p.Messages, Next: p.Next, Calls: p.Calls}, err
}

func (s *Service) conversations(ctx context.Context, c *Call) (Page[Conversation], error) {
	var in Page[talk]
	if err := s.call(ctx, c.Account, ids.Nil, http.MethodGet, talksPath, "", nil, &in); err != nil {
		return Page[Conversation]{}, err
	}
	out := make([]Conversation, 0, len(in.Items))
	for _, t := range in.Items {
		v, err := s.told(ctx, c.Account, t)
		if err != nil {
			return Page[Conversation]{}, err
		}
		out = append(out, v)
	}
	return pageOf(out), nil
}

// window passes a page of the origin on.
func window(c *Call) (string, error) {
	v := url.Values{}
	if x := c.Q("limit"); x != "" {
		if n, err := strconv.Atoi(x); err != nil || n < 1 || n > 100 {
			return "", apperrors.InvalidRequest("Use a limit of 1 to 100.")
		}
		v.Set("limit", x)
	}
	if x := c.Q("before"); x != "" {
		if _, err := ids.ParseV7(x); err != nil {
			return "", apperrors.InvalidRequest("Use next_before of the page you read.")
		}
		v.Set("before", x)
	}
	if len(v) == 0 {
		return "", nil
	}
	return "?" + v.Encode(), nil
}

func (s *Service) conversation(ctx context.Context, c *Call) (ConversationPage, error) {
	id, err := c.ID("id")
	if err != nil {
		return ConversationPage{}, err
	}
	query, err := window(c)
	var in talkPage
	if err == nil {
		err = s.call(ctx, c.Account, ids.Nil, http.MethodGet, talksPath+"/"+id.String()+query, "", nil, &in)
	}
	if err != nil {
		return ConversationPage{}, err
	}
	return s.toldPage(ctx, c.Account, in)
}

// ConversationInput starts a conversation about one of my records.
type ConversationInput struct {
	Record ids.ID   `json:"record_id" schema:"required"`
	Name   string   `json:"customer_name" schema:"required,min=1,max=120"`
	Text   string   `json:"text" schema:"required,min=1,max=4000"`
	Files  []ids.ID `json:"files" schema:"items=5"`
}

func (s *Service) openConversation(ctx context.Context, c *Call, in ConversationInput, key string) (ConversationPage, error) {
	r, err := s.record(ctx, s.RT.Pool, c.Account, in.Record)
	if err == nil {
		err = s.lend(ctx, c.Account, in.Files)
	}
	var out talkPage
	if err == nil {
		err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, talksPath, key, map[string]any{"source_domain": domainOf(r.Source), "kind": r.Kind, "record_id": r.SourceID, "customer_name": in.Name, "text": in.Text, "files": append([]ids.ID{}, in.Files...)}, &out)
	}
	if err != nil {
		return ConversationPage{}, err
	}
	return s.toldPage(ctx, c.Account, out)
}

// TalkMessageInput is one text with up to five of my files.
type TalkMessageInput struct {
	Text  string   `json:"text" schema:"required,min=1,max=4000"`
	Files []ids.ID `json:"files" schema:"items=5"`
}

// SeenInput names the last message I read.
type SeenInput struct {
	Message ids.ID `json:"message_id" schema:"required"`
}

// ContactInput is my direct contact; empty takes it back.
type ContactInput struct {
	Contact string `json:"contact" schema:"max=200"`
}

// CallInput asks for a call.
type CallInput struct {
	Mode     string    `json:"mode" schema:"required,enum=VOICE|VIDEO"`
	StartsAt time.Time `json:"starts_at" schema:"required"`
	Topic    string    `json:"topic" schema:"required,min=3,max=300"`
}

// CallAnswerInput answers a request, or cancels a call.
type CallAnswerInput struct {
	Version  int64  `json:"version" schema:"required"`
	Decision string `json:"decision" schema:"required,enum=AGREE|DECLINE|CANCEL"`
}

// talkStep passes one step on. files are lent to the other side first.
func talkStep[In any](s *Service, step func(c *Call) (string, error), files func(In) []ids.ID) func(context.Context, *Call, In, string) (ConversationPage, error) {
	return func(ctx context.Context, c *Call, in In, key string) (ConversationPage, error) {
		id, err := c.ID("id")
		var path string
		if err == nil {
			path, err = step(c)
		}
		if err == nil && files != nil {
			err = s.lend(ctx, c.Account, files(in))
		}
		var out talkPage
		if err == nil {
			err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, talksPath+"/"+id.String()+path, key, in, &out)
		}
		if err != nil {
			return ConversationPage{}, err
		}
		return s.toldPage(ctx, c.Account, out)
	}
}

func fixed(path string) func(*Call) (string, error) {
	return func(*Call) (string, error) { return path, nil }
}

func talked[In any](action string) func(context.Context, pgx.Tx, *Call, In, ConversationPage) (Done[ConversationPage], error) {
	return func(ctx context.Context, tx pgx.Tx, c *Call, _ In, p ConversationPage) (Done[ConversationPage], error) {
		if err := markRecords(ctx, tx, c.Account); err != nil {
			return Done[ConversationPage]{}, err
		}
		return done(p, "market.conversation."+action, "conversation", p.Conversation.ID, nil)
	}
}

func (s *Service) talkFile(w http.ResponseWriter, r *http.Request) {
	private(w)
	c := callOf(r)
	link, err := func() (json.RawMessage, error) {
		id, err := c.ID("id")
		if err != nil {
			return nil, err
		}
		message, err := c.ID("message_id")
		if err != nil {
			return nil, err
		}
		n, err := strconv.Atoi(c.Param("position"))
		if err != nil || n < 0 || n > 4 {
			return nil, apperrors.InvalidRequest("Name a file by its position, from 0.")
		}
		var found struct {
			Media ids.ID `json:"media_id"`
		}
		if err = s.call(r.Context(), c.Account, ids.Nil, http.MethodGet, talksPath+"/"+id.String()+"/messages/"+message.String()+"/files/"+strconv.Itoa(n), "", nil, &found); err != nil {
			return nil, err
		}
		return s.RT.MediaLink(r.Context(), found.Media, "VIEW")
	}()
	s.reply(w, r, link, err)
}

// ---------------------------------------------------------------- reviews of places

// PlaceRatings are kept apart: a dear place can be clean, and a kind owner
// slow to repair.
type PlaceRatings struct {
	Overall       int  `json:"overall" schema:"required,min=1,max=5"`
	Accuracy      *int `json:"accuracy" schema:"min=1,max=5"`
	Communication *int `json:"communication" schema:"min=1,max=5"`
	Cleanliness   *int `json:"cleanliness" schema:"min=1,max=5"`
	Maintenance   *int `json:"maintenance" schema:"min=1,max=5"`
	Safety        *int `json:"safety" schema:"min=1,max=5"`
	Value         *int `json:"value" schema:"min=1,max=5"`
	Service       *int `json:"service" schema:"min=1,max=5"`
}

// PlaceReviewInput reviews a deal of mine that took place.
type PlaceReviewInput struct {
	Record ids.ID `json:"record_id" schema:"required"`
	PlaceRatings
	Body    string `json:"body" schema:"max=4000"`
	Benefit string `json:"benefit" schema:"max=300"`
}

// MyPlaceReview is my review with what became of it.
type MyPlaceReview struct {
	ID     ids.ID  `json:"id"`
	Record *ids.ID `json:"record_id"`
	Source string  `json:"source" schema:"enum=OWNER|COMPANY"`
	Kind   string  `json:"kind"`
	PlaceRatings
	Body           string     `json:"body"`
	Benefit        string     `json:"benefit"`
	State          string     `json:"state" schema:"enum=PUBLISHED|CHALLENGED|REMOVED|APPEALED"`
	Response       string     `json:"response"`
	RespondedAt    *time.Time `json:"responded_at"`
	Challenge      string     `json:"challenge"`
	DecisionReason string     `json:"decision_reason"`
	Appeal         string     `json:"appeal"`
	CanAppeal      bool       `json:"can_appeal"`
	Version        int64      `json:"version"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type heldReview struct {
	MyPlaceReview
	Domain   string `json:"source_domain"`
	SourceID ids.ID `json:"record_id"`
}

func (s *Service) mineReview(ctx context.Context, account ids.ID, v heldReview) (MyPlaceReview, error) {
	record, err := s.known(ctx, account, v.Domain, v.Kind, v.SourceID)
	v.MyPlaceReview.Record, v.MyPlaceReview.Source = record, sourceOf(v.Domain)
	return v.MyPlaceReview, err
}

func (s *Service) myPlaceReviews(ctx context.Context, c *Call) (Page[MyPlaceReview], error) {
	var in Page[heldReview]
	if err := s.call(ctx, c.Account, ids.Nil, http.MethodGet, reviewsPath, "", nil, &in); err != nil {
		return Page[MyPlaceReview]{}, err
	}
	out := make([]MyPlaceReview, 0, len(in.Items))
	for _, x := range in.Items {
		v, err := s.mineReview(ctx, c.Account, x)
		if err != nil {
			return Page[MyPlaceReview]{}, err
		}
		out = append(out, v)
	}
	return pageOf(out), nil
}

func (s *Service) reviewPlace(ctx context.Context, c *Call, in PlaceReviewInput, key string) (MyPlaceReview, error) {
	r, err := s.record(ctx, s.RT.Pool, c.Account, in.Record)
	var out heldReview
	if err == nil {
		err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, reviewsPath, key, struct {
			PlaceRatings
			Domain  string `json:"source_domain"`
			Kind    string `json:"kind"`
			Record  ids.ID `json:"record_id"`
			Body    string `json:"body"`
			Benefit string `json:"benefit"`
		}{in.PlaceRatings, domainOf(r.Source), r.Kind, r.SourceID, in.Body, in.Benefit}, &out)
	}
	if err != nil {
		return MyPlaceReview{}, err
	}
	return s.mineReview(ctx, c.Account, out)
}

// ReviewAppealInput asks for a second look at a removal.
type ReviewAppealInput struct {
	Version   int64  `json:"version" schema:"required"`
	Statement string `json:"statement" schema:"required,min=10,max=2000"`
}

func (s *Service) appealPlaceReview(ctx context.Context, c *Call, in ReviewAppealInput, key string) (MyPlaceReview, error) {
	id, err := c.ID("id")
	var out heldReview
	if err == nil {
		err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, reviewsPath+"/"+id.String()+"/appeal", key, in, &out)
	}
	if err != nil {
		return MyPlaceReview{}, err
	}
	return s.mineReview(ctx, c.Account, out)
}

func reviewed[In any](action string) func(context.Context, pgx.Tx, *Call, In, MyPlaceReview) (Done[MyPlaceReview], error) {
	return func(_ context.Context, _ pgx.Tx, _ *Call, _ In, v MyPlaceReview) (Done[MyPlaceReview], error) {
		return done(v, "market.place_review."+action, "place_review", v.ID, map[string]any{"state": v.State})
	}
}

// PlaceScore are the averages of all visible reviews. A rating that nobody
// gave is null, never zero.
type PlaceScore struct {
	Count         int64    `json:"count"`
	Overall       *float64 `json:"overall"`
	Accuracy      *float64 `json:"accuracy"`
	Communication *float64 `json:"communication"`
	Cleanliness   *float64 `json:"cleanliness"`
	Maintenance   *float64 `json:"maintenance"`
	Safety        *float64 `json:"safety"`
	Value         *float64 `json:"value"`
	Service       *float64 `json:"service"`
}

// PlaceReview is what everybody reads. It does not name who wrote it.
type PlaceReview struct {
	ID   ids.ID `json:"id"`
	Deal string `json:"deal"`
	PlaceRatings
	Body        string     `json:"body"`
	Benefit     string     `json:"benefit"`
	Challenged  bool       `json:"challenged"`
	Response    string     `json:"response"`
	RespondedAt *time.Time `json:"responded_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

// PlaceReviews is one page of what customers say about a place.
type PlaceReviews struct {
	Score PlaceScore    `json:"score"`
	Items []PlaceReview `json:"items"`
	Next  *ids.ID       `json:"next_before"`
}

func (s *Service) placeReviews(w http.ResponseWriter, r *http.Request) {
	c := callOf(r)
	out := PlaceReviews{Items: []PlaceReview{}}
	id, err := c.ID("id")
	var query string
	if err == nil {
		query, err = window(c)
	}
	var p Property
	if err == nil {
		p, err = s.load(r.Context(), s.RT.Pool, id)
	}
	if err == nil && p.PropertyRef != nil {
		err = s.call(r.Context(), ids.Nil, ids.Nil, http.MethodGet, deskPrefix+"/places/"+domainOf(p.Source)+"/"+p.PropertyRef.String()+"/reviews"+query, "", nil, &out)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteData(w, http.StatusOK, out)
}

func (s *Service) relationRoutes() []Route {
	const talks, reviews = "Conversations", "Reviews of places"
	window := []option{q("before", "next_before of the previous page"), q("limit", "Page size (1-100)")}
	return []Route{
		get("/conversations", talks, "My conversations with owners and companies, the last changed first", s.conversations),
		remote(s, "POST", "/conversations", talks, "Write to the owner or the company about one of my records. A second start continues the first", s.openConversation, talked[ConversationInput]("opened"), created),
		get("/conversations/{id}", talks, "One conversation, newest message first. Contacts stay hidden until both sides share theirs; PAYMENT_OUTSIDE warns of a request to pay outside the platform", s.conversation, window...),
		remote(s, "POST", "/conversations/{id}/messages", talks, "Write a message, with files of mine that the other side may then open", talkStep(s, fixed("/messages"), func(in TalkMessageInput) []ids.ID { return in.Files }), talked[TalkMessageInput]("message")),
		remote(s, "POST", "/conversations/{id}/read", talks, "Mark everything up to a message as read", talkStep[SeenInput](s, fixed("/read"), nil), talked[SeenInput]("read")),
		remote(s, "POST", "/conversations/{id}/contact", talks, "Share my direct contact, or take it back with an empty one. It is shown when both sides shared", talkStep[ContactInput](s, fixed("/contact"), nil), talked[ContactInput]("contact")),
		remote(s, "POST", "/conversations/{id}/calls", talks, "Ask for a call at a time", talkStep[CallInput](s, fixed("/calls"), nil), talked[CallInput]("call_asked")),
		remote(s, "POST", "/conversations/{id}/calls/{call_id}/answer", talks, "Agree to a call, decline it or cancel it", talkStep[CallAnswerInput](s, func(c *Call) (string, error) {
			id, err := c.ID("call_id")
			return "/calls/" + id.String() + "/answer", err
		}, nil), talked[CallAnswerInput]("call_answered")),
		route("GET", "/conversations/{id}/messages/{message_id}/files/{position}/link", talks, "A short-lived link to a file of a message; the first file has position 0", nil, typeOf[anything](), s.talkFile),

		route("GET", "/properties/{id}/reviews", reviews, "What customers say after a deal that took place, with separate averages. Challenged reviews stay visible and are marked", nil, typeOf[PlaceReviews](), s.placeReviews, append([]option{everyone}, window...)...),
		get("/place-reviews", reviews, "The reviews I wrote, also removed ones", s.myPlaceReviews),
		remote(s, "POST", "/place-reviews", reviews, "Review a viewing, tenancy, stay or purchase of mine after it took place. benefit tells readers what I received for it, if anything", s.reviewPlace, reviewed[PlaceReviewInput]("written"), created),
		remote(s, "POST", "/place-reviews/{id}/appeal", reviews, "Ask once for another person to look at the removal of my review", s.appealPlaceReview, reviewed[ReviewAppealInput]("appealed")),
	}
}
