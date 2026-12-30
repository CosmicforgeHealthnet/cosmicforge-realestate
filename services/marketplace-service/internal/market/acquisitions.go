package market

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// What a customer bought. Property Operations keeps the purchase, its buyers
// and the review of its documents; nothing of it is copied here except the
// line in the customer's transactions.

const purchasesPath = deskPrefix + "/purchases"

// Acquisition keeps paying, taking possession, the review of the title
// documents and the official registration apart.
type Acquisition struct {
	ID          ids.ID            `json:"id"`
	Source      string            `json:"source_domain"`
	SaleID      ids.ID            `json:"sale_id"`
	PropertyID  ids.ID            `json:"property_id"`
	UnitID      *ids.ID           `json:"unit_id"`
	Title       string            `json:"title"`
	Place       string            `json:"place"`
	AmountMinor *int64            `json:"amount_minor"`
	Currency    *string           `json:"currency"`
	ClosedAt    time.Time         `json:"closed_at"`
	State       string            `json:"state"`
	HoldReason  string            `json:"hold_reason"`
	TitleState  string            `json:"title_state"`
	BuildState  string            `json:"build_state"`
	BuildUntil  *time.Time        `json:"build_until"`
	Facts       AcquisitionFacts  `json:"facts"`
	Review      json.RawMessage   `json:"review"`
	Parties     []AcquisitionPart `json:"parties"`
	Sharing     *AcquisitionShare `json:"sharing"`
	Claim       string            `json:"claim_state"`
	MayChange   bool              `json:"may_change"`
	NextActions []string          `json:"next_actions"`
	Notice      string            `json:"notice"`
	ConsentText string            `json:"consent_text_version"`
	Version     int64             `json:"version"`
	UpdatedAt   time.Time         `json:"updated_at"`
	History     []AcquisitionStep `json:"history,omitempty"`
}

// AcquisitionFacts says what the selling side recorded about each question.
type AcquisitionFacts struct {
	Payment      string `json:"payment"`
	Possession   string `json:"possession"`
	Registration string `json:"registration"`
}

// AcquisitionPart is one buyer, without their contacts or documents.
type AcquisitionPart struct {
	ID           ids.ID `json:"id"`
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	Registration string `json:"registration_number,omitempty"`
	ShareBps     int32  `json:"share_bps"`
	State        string `json:"state"`
	Mine         bool   `json:"mine"`
}

// AcquisitionShare is the consent that lets the linked Property Operations
// account of the same person find the purchase.
type AcquisitionShare struct {
	ID        ids.ID    `json:"id"`
	PartyID   ids.ID    `json:"party_id"`
	Documents bool      `json:"documents"`
	ExpiresAt time.Time `json:"expires_at"`
}

// AcquisitionStep is one line of the history, which is never rewritten.
type AcquisitionStep struct {
	Action    string    `json:"action"`
	From      string    `json:"from_state"`
	To        string    `json:"to_state"`
	Summary   string    `json:"summary"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Service) acquisitions(ctx context.Context, c *Call) (Page[Acquisition], error) {
	var out Page[Acquisition]
	err := s.call(ctx, c.Account, ids.Nil, http.MethodGet, purchasesPath, "", nil, &out)
	if out.Items == nil {
		out.Items = []Acquisition{}
	}
	return out, err
}

func (s *Service) acquisition(ctx context.Context, c *Call) (Acquisition, error) {
	var out Acquisition
	id, err := c.ID("id")
	if err != nil {
		return out, err
	}
	err = s.purchase(ctx, c, http.MethodGet, id, "", "", nil, &out)
	return out, err
}

func (s *Service) acquisitionHistory(ctx context.Context, c *Call) (Page[AcquisitionStep], error) {
	a, err := s.acquisition(ctx, c)
	if a.History == nil {
		a.History = []AcquisitionStep{}
	}
	return Page[AcquisitionStep]{Items: a.History}, err
}

func (s *Service) purchase(ctx context.Context, c *Call, method string, id ids.ID, step, key string, body any, out *Acquisition) error {
	if out == nil {
		out = &Acquisition{}
	}
	return s.call(ctx, c.Account, ids.Nil, method, purchasesPath+"/"+id.String()+step, key, body, out)
}

// purchaseStep sends one decision of the customer to where the purchase is kept.
func purchaseStep[In any](s *Service, step string, body func(ctx context.Context, c *Call, in In) (any, error)) func(ctx context.Context, c *Call, in In, key string) (Acquisition, error) {
	return func(ctx context.Context, c *Call, in In, key string) (Acquisition, error) {
		var out Acquisition
		id, err := c.ID("id")
		if err != nil {
			return out, err
		}
		b, err := body(ctx, c, in)
		if err != nil {
			return out, err
		}
		err = s.purchase(ctx, c, http.MethodPost, id, step, key, b, &out)
		return out, err
	}
}

// purchased records the step here and has the customer's list read again.
func purchased[In any](action string) func(ctx context.Context, tx pgx.Tx, c *Call, in In, a Acquisition) (Done[Acquisition], error) {
	return func(ctx context.Context, tx pgx.Tx, c *Call, _ In, a Acquisition) (Done[Acquisition], error) {
		if err := markRecords(ctx, tx, c.Account); err != nil {
			return Done[Acquisition]{}, err
		}
		return done(a, "market.acquisition."+action, "acquisition", a.ID, map[string]any{"state": a.State, "title_state": a.TitleState})
	}
}

// AcquisitionBuyersInput names everybody who bought and what part is theirs.
// Another person is named by their membership in a group of the caller, never
// by a name, an e-mail address or a phone number.
type AcquisitionBuyersInput struct {
	Version int64              `json:"version" schema:"min=1"`
	GroupID *ids.ID            `json:"group_id"`
	Buyers  []AcquisitionBuyer `json:"buyers" schema:"required,items=20"`
}

// AcquisitionBuyer leaves member_id out for the caller themselves.
type AcquisitionBuyer struct {
	Member       *ids.ID  `json:"member_id"`
	Kind         string   `json:"kind" schema:"required,enum=PERSON|COMPANY"`
	Name         string   `json:"name" schema:"required,max=200"`
	Registration string   `json:"registration_number" schema:"max=80"`
	ShareBps     int32    `json:"share_bps" schema:"min=1,max=10000"`
	Evidence     []ids.ID `json:"evidence" schema:"items=10"`
}

func (s *Service) acquisitionBuyers(ctx context.Context, c *Call, in AcquisitionBuyersInput) (any, error) {
	members := map[ids.ID]ids.ID{}
	if in.GroupID != nil {
		if _, err := s.member(ctx, s.RT.Pool, c.Account, *in.GroupID, "VIEW"); err != nil {
			return nil, err
		}
		rows, err := s.RT.Pool.Query(ctx, `SELECT id,account_id FROM market_circle_members WHERE circle_id=$1 AND state='ACTIVE' AND account_id IS NOT NULL`, in.GroupID)
		if err != nil {
			return nil, err
		}
		var member, account ids.ID
		if _, err = pgx.ForEachRow(rows, []any{&member, &account}, func() error { members[member] = account; return nil }); err != nil {
			return nil, err
		}
	}
	buyers := []map[string]any{}
	for _, b := range in.Buyers {
		who := c.Account
		if b.Member != nil {
			account, ok := members[*b.Member]
			if !ok {
				return nil, bad("member_id", "Name somebody who joined the group in group_id.")
			}
			who = account
		}
		if err := s.lend(ctx, c.Account, b.Evidence); err != nil {
			return nil, err
		}
		buyers = append(buyers, map[string]any{"kind": b.Kind, "customer_id": who, "name": b.Name, "registration_number": b.Registration, "share_bps": b.ShareBps, "evidence": append([]ids.ID{}, b.Evidence...)})
	}
	return map[string]any{"version": in.Version, "buyers": buyers}, nil
}

// AcquisitionAnswer is a co-buyer's own word about their share.
type AcquisitionAnswer struct {
	Decision string `json:"decision" schema:"required,enum=CONFIRM|DECLINE"`
}

// AcquisitionSharingInput gives the consent. documents also hands over the
// papers of the purchase, so that they need not be given again.
type AcquisitionSharingInput struct {
	Documents bool   `json:"documents"`
	Days      int    `json:"days" schema:"max=365"`
	Text      string `json:"consent_text_version" schema:"required,max=80"`
}

// AcquisitionReviewInput sends the papers to the reviewers of Ownesto. They
// read documents; they do not register a title.
type AcquisitionReviewInput struct {
	Version   int64    `json:"version" schema:"min=1"`
	Statement string   `json:"statement" schema:"max=2000"`
	Evidence  []ids.ID `json:"evidence" schema:"required,items=20"`
	Build     bool     `json:"ask_to_build"`
}

func (s *Service) acquisitionReview(ctx context.Context, c *Call, in AcquisitionReviewInput) (any, error) {
	return in, s.lend(ctx, c.Account, in.Evidence)
}

// AcquisitionDispute stops a purchase that the customer does not recognise.
type AcquisitionDispute struct {
	Statement string `json:"statement" schema:"required,max=2000"`
}

func asIs[In any](_ context.Context, _ *Call, in In) (any, error) { return in, nil }

func (s *Service) acquisitionRoutes() []Route {
	const tag = "Acquisitions"
	return []Route{
		get("/acquisitions", tag, "What I bought, with payment, possession, title review and registration kept apart", s.acquisitions),
		get("/acquisitions/{id}", tag, "One purchase, its buyers, its review and what I can do next", s.acquisition),
		get("/acquisitions/{id}/history", tag, "Every step of a purchase", s.acquisitionHistory),
		remote(s, "POST", "/acquisitions/{id}/buyers", tag, "Name the buyers and their shares: a person, joint buyers or a company. Each other person confirms their own share", purchaseStep(s, "/buyers", s.acquisitionBuyers), purchased[AcquisitionBuyersInput]("buyers")),
		remote(s, "POST", "/acquisitions/{id}/answer", tag, "Confirm or decline a share that another buyer named", purchaseStep(s, "/answer", asIs[AcquisitionAnswer]), purchased[AcquisitionAnswer]("answer")),
		remote(s, "POST", "/acquisitions/{id}/reviews", tag, "Have the documents reviewed, and ask for the right to build", purchaseStep(s, "/review", s.acquisitionReview), purchased[AcquisitionReviewInput]("review")),
		remote(s, "POST", "/acquisitions/{id}/sharing-consents", tag, "Let my linked Property Operations account find this purchase", purchaseStep(s, "/sharing", asIs[AcquisitionSharingInput]), purchased[AcquisitionSharingInput]("sharing")),
		remote(s, "DELETE", "/acquisitions/{id}/sharing-consents", tag, "Stop sharing. An ownership that was already decided stays", func(ctx context.Context, c *Call, _ None, key string) (Acquisition, error) {
			return purchaseStep(s, "/sharing/end", func(context.Context, *Call, None) (any, error) { return map[string]any{}, nil })(ctx, c, None{}, key)
		}, purchased[None]("sharing_end")),
		remote(s, "POST", "/acquisitions/{id}/disputes", tag, "Say that a purchase is wrong or not mine. It is held until a person decided", purchaseStep(s, "/dispute", asIs[AcquisitionDispute]), purchased[AcquisitionDispute]("dispute")),
	}
}

// actOnPurchase serves the two answers that the transaction list offers.
func (s *Service) actOnPurchase(ctx context.Context, c *Call, r Record, action, key string) error {
	return s.purchase(ctx, c, http.MethodPost, r.SourceID, "/answer", key, map[string]any{"decision": strings.TrimSuffix(action, "_SHARE")}, nil)
}
