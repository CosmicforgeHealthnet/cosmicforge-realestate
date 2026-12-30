package passport

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// ConsentText is the version of the words a buyer agreed to when sharing a
// purchase with their linked Property Operations account.
const ConsentText = "2026-12-purchase-sharing"

// PurchaseNotice goes with every purchase a customer reads.
const PurchaseNotice = "Payment, handover of keys, the review of your documents and the official registration are separate. A platform review is not a registry entry and does not guarantee title."

// Acquisition is a completed purchase of a Marketplace customer.
type Acquisition struct {
	ID              ids.ID          `json:"id"`
	Source          string          `json:"source_domain"`
	SaleKind        string          `json:"sale_kind"`
	SaleID          ids.ID          `json:"sale_id"`
	PropertyID      ids.ID          `json:"property_id"`
	UnitID          *ids.ID         `json:"unit_id"`
	SellerID        *ids.ID         `json:"seller_id"`
	SellerOrg       *ids.ID         `json:"seller_org"`
	BuyerID         ids.ID          `json:"buyer_id"`
	Title           string          `json:"title"`
	Place           string          `json:"place"`
	AmountMinor     *int64          `json:"amount_minor"`
	Currency        *string         `json:"currency"`
	ClosedAt        time.Time       `json:"closed_at"`
	State           string          `json:"state"`
	HoldReason      string          `json:"hold_reason"`
	TitleState      string          `json:"title_state"`
	BuildState      string          `json:"build_state"`
	BuildUntil      *time.Time      `json:"build_until"`
	ReviewStatement string          `json:"review_statement"`
	ReviewEvidence  []ids.ID        `json:"review_evidence"`
	Review          json.RawMessage `json:"review"`
	ReviewedBy      *ids.ID         `json:"reviewed_by"`
	ReviewedAt      *time.Time      `json:"reviewed_at"`
	HeldOrigin      *string         `json:"held_origin"`
	HeldProperty    *ids.ID         `json:"held_property"`
	ReleasedAt      *time.Time      `json:"released_at"`
	Version         int64           `json:"version"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

const acquisitionFields = `id,source_domain,sale_kind,sale_id,property_id,unit_id,seller_id,seller_org,buyer_id,title,place,amount_minor,currency,closed_at,state,hold_reason,title_state,build_state,build_until,review_statement,review_evidence,review,reviewed_by,reviewed_at,held_origin,held_property,released_at,version,created_at,updated_at`

// Origin is the half of this application that holds the seller's record.
func (a Acquisition) Origin() string {
	if a.Source == string(platform.DomainIndividualOwner) {
		return "OWNER"
	}
	return "BUSINESS"
}

func acquisitions(ctx context.Context, q database.Querier, where string, args ...any) ([]Acquisition, error) {
	rows, err := q.Query(ctx, `SELECT `+acquisitionFields+` FROM property_operations.acquisitions `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Acquisition])
}

var errNoAcquisition = apperrors.NotFound("ACQUISITION_NOT_FOUND", "There is no such purchase of yours.")

func acquisition(ctx context.Context, q database.Querier, id ids.ID, lock string) (Acquisition, error) {
	list, err := acquisitions(ctx, q, `WHERE id=$1`+lock, id)
	if err != nil {
		return Acquisition{}, err
	}
	if len(list) == 0 {
		return Acquisition{}, errNoAcquisition
	}
	return list[0], nil
}

// Party is one buyer of a purchase.
type Party struct {
	ID           ids.ID    `json:"id"`
	Acquisition  ids.ID    `json:"acquisition_id"`
	Kind         string    `json:"kind"`
	Customer     ids.ID    `json:"customer_id"`
	Name         string    `json:"name"`
	Registration string    `json:"registration_number"`
	ShareBps     int32     `json:"share_bps"`
	State        string    `json:"state"`
	Evidence     []ids.ID  `json:"evidence"`
	Version      int64     `json:"version"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func parties(ctx context.Context, q database.Querier, where string, args ...any) ([]Party, error) {
	rows, err := q.Query(ctx, `SELECT id,acquisition_id,kind,customer_id,name,registration_number,share_bps,state,evidence,version,created_at,updated_at FROM property_operations.acquisition_parties `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Party])
}

const liveParties = `WHERE acquisition_id=$1 AND state IN ('INVITED','CONFIRMED') ORDER BY created_at,id`

type step struct {
	acquisition  ids.ID
	claim, party *ids.ID
	action       string
	from, to     string
	domain       platform.Domain
	actor        *ids.ID
	summary      string
	staff        bool
}

func purchaseEvent(ctx context.Context, tx pgx.Tx, s step, now time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO property_operations.acquisition_events(id,acquisition_id,claim_id,party_id,action,from_state,to_state,actor_domain,actor_id,summary,staff_only,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		ids.New(), s.acquisition, s.claim, s.party, s.action, s.from, s.to, s.domain, s.actor, s.summary, s.staff, now)
	return err
}

// SyncPurchases records completed sales that are not recorded yet, of one
// buyer or of everybody, and notices when the seller's own transfer already
// moved the property. It runs before every read and in the worker.
func SyncPurchases(ctx context.Context, tx pgx.Tx, buyer *ids.ID, limit int, now time.Time) (int, error) {
	rows, err := tx.Query(ctx, `SELECT s.source_domain,s.sale_kind,s.sale_id,s.property_id,s.unit_id,s.seller_id,s.seller_org,s.buyer_id,s.title,s.place,s.amount_minor,s.currency,s.closed_at FROM property_operations.closed_sales() s
 WHERE ($1::uuid IS NULL OR s.buyer_id=$1) AND NOT EXISTS (SELECT FROM property_operations.acquisitions a WHERE a.source_domain=s.source_domain AND a.sale_id=s.sale_id) ORDER BY s.closed_at,s.sale_id LIMIT $2`, buyer, limit)
	if err != nil {
		return 0, err
	}
	var list []Acquisition
	for rows.Next() {
		var a Acquisition
		if err = rows.Scan(&a.Source, &a.SaleKind, &a.SaleID, &a.PropertyID, &a.UnitID, &a.SellerID, &a.SellerOrg, &a.BuyerID, &a.Title, &a.Place, &a.AmountMinor, &a.Currency, &a.ClosedAt); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, a)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return 0, err
	}
	for _, a := range list {
		id := ids.New()
		tag, err := tx.Exec(ctx, `INSERT INTO property_operations.acquisitions(id,source_domain,sale_kind,sale_id,property_id,unit_id,seller_id,seller_org,buyer_id,title,place,amount_minor,currency,closed_at,state,created_at,updated_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,'OPEN',$15,$15) ON CONFLICT(source_domain,sale_id) DO NOTHING`, id, a.Source, a.SaleKind, a.SaleID, a.PropertyID, a.UnitID, a.SellerID, a.SellerOrg, a.BuyerID, a.Title, a.Place, a.AmountMinor, a.Currency, a.ClosedAt, now)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		if _, err = tx.Exec(ctx, `INSERT INTO property_operations.acquisition_parties(id,acquisition_id,kind,customer_id,name,share_bps,state,created_at,updated_at) VALUES($1,$2,'PERSON',$3,'Buyer named in the sale',10000,'CONFIRMED',$4,$4)`, ids.New(), id, a.BuyerID, now); err != nil {
			return 0, err
		}
		if err = purchaseEvent(ctx, tx, step{acquisition: id, action: "RECORDED", to: "OPEN", domain: platform.DomainPropertyOperations, summary: "The seller's record says this sale is complete."}, now); err != nil {
			return 0, err
		}
	}
	var transfers bool
	if err = tx.QueryRow(ctx, `SELECT to_regclass('po_owner.ownership_change_cases') IS NOT NULL`).Scan(&transfers); err != nil || !transfers {
		return len(list), err
	}
	moved, err := tx.Query(ctx, `UPDATE property_operations.acquisitions a SET state='TRANSFERRED',held_origin='OWNER',held_property=a.property_id,released_at=c.updated_at,version=a.version+1,updated_at=$2
 FROM po_owner.ownership_change_cases c WHERE a.source_domain='individual-owner' AND a.state IN ('OPEN','HELD') AND a.unit_id IS NULL AND c.sale_id=a.sale_id AND c.status='COMPLETED' AND ($1::uuid IS NULL OR a.buyer_id=$1) RETURNING a.id`, buyer, now)
	if err != nil {
		return 0, err
	}
	done, err := pgx.CollectRows(moved, pgx.RowTo[ids.ID])
	if err != nil {
		return 0, err
	}
	for _, id := range done {
		if err = purchaseEvent(ctx, tx, step{acquisition: id, action: "TRANSFERRED", from: "OPEN", to: "TRANSFERRED", domain: platform.DomainPropertyOperations, summary: "The seller's own reviewed transfer moved the property."}, now); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}

// Facts are what the sale itself says; none of them is an official register.
type Facts struct {
	Payment      string `json:"payment"`
	Possession   string `json:"possession"`
	Registration string `json:"registration"`
}

// Purchase is what a buyer reads about their purchase.
type Purchase struct {
	ID          ids.ID          `json:"id"`
	Source      string          `json:"source_domain"`
	SaleID      ids.ID          `json:"sale_id"`
	PropertyID  ids.ID          `json:"property_id"`
	UnitID      *ids.ID         `json:"unit_id"`
	Title       string          `json:"title"`
	Place       string          `json:"place"`
	AmountMinor *int64          `json:"amount_minor"`
	Currency    *string         `json:"currency"`
	ClosedAt    time.Time       `json:"closed_at"`
	State       string          `json:"state"`
	HoldReason  string          `json:"hold_reason"`
	TitleState  string          `json:"title_state"`
	BuildState  string          `json:"build_state"`
	BuildUntil  *time.Time      `json:"build_until"`
	Facts       Facts           `json:"facts"`
	Checks      json.RawMessage `json:"review"`
	Parties     []PartyView     `json:"parties"`
	Sharing     *Sharing        `json:"sharing"`
	Claim       string          `json:"claim_state"`
	MayChange   bool            `json:"may_change"`
	NextActions []string        `json:"next_actions"`
	Notice      string          `json:"notice"`
	ConsentText string          `json:"consent_text_version"`
	Version     int64           `json:"version"`
	UpdatedAt   time.Time       `json:"updated_at"`
	History     []PurchaseStep  `json:"history,omitempty"`
}

// PartyView shows one buyer to another without their account or documents.
type PartyView struct {
	ID           ids.ID `json:"id"`
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	Registration string `json:"registration_number,omitempty"`
	ShareBps     int32  `json:"share_bps"`
	State        string `json:"state"`
	Mine         bool   `json:"mine"`
}

// Sharing is the consent in force for the caller's own share.
type Sharing struct {
	ID        ids.ID    `json:"id"`
	PartyID   ids.ID    `json:"party_id"`
	Documents bool      `json:"documents"`
	ExpiresAt time.Time `json:"expires_at"`
}

// PurchaseStep is one line of the history.
type PurchaseStep struct {
	Action    string    `json:"action"`
	From      string    `json:"from_state"`
	To        string    `json:"to_state"`
	Summary   string    `json:"summary"`
	CreatedAt time.Time `json:"created_at"`
}

func purchaseView(ctx context.Context, q database.Querier, a Acquisition, customer ids.ID, now time.Time) (Purchase, error) {
	v := Purchase{ID: a.ID, Source: a.Source, SaleID: a.SaleID, PropertyID: a.PropertyID, UnitID: a.UnitID, Title: a.Title, Place: a.Place, ClosedAt: a.ClosedAt, State: a.State, HoldReason: a.HoldReason,
		TitleState: a.TitleState, BuildState: a.BuildState, BuildUntil: a.BuildUntil, Checks: a.Review, Claim: "NONE", NextActions: []string{}, Notice: PurchaseNotice, ConsentText: ConsentText, Version: a.Version, UpdatedAt: a.UpdatedAt}
	if err := q.QueryRow(ctx, `SELECT payment,possession,registration FROM property_operations.sale_facts($1,$2)`, a.Source, a.SaleID).Scan(&v.Facts.Payment, &v.Facts.Possession, &v.Facts.Registration); err != nil {
		return v, err
	}
	list, err := parties(ctx, q, liveParties, a.ID)
	if err != nil {
		return v, err
	}
	confirmed, waiting := false, false
	for _, p := range list {
		mine := p.Customer == customer
		v.Parties = append(v.Parties, PartyView{p.ID, p.Kind, p.Name, p.Registration, p.ShareBps, p.State, mine})
		waiting = waiting || p.State == "INVITED"
		if !mine {
			continue
		}
		if p.State == "INVITED" {
			v.NextActions = append(v.NextActions, "CONFIRM_SHARE", "DECLINE_SHARE")
			continue
		}
		confirmed = true
		var s Sharing
		err = q.QueryRow(ctx, `SELECT id,party_id,documents,expires_at FROM property_operations.acquisition_consents WHERE party_id=$1 AND ended_at IS NULL AND expires_at>$2`, p.ID, now).Scan(&s.ID, &s.PartyID, &s.Documents, &s.ExpiresAt)
		if err == nil {
			v.Sharing = &s
		} else if err != pgx.ErrNoRows {
			return v, err
		}
		if err = q.QueryRow(ctx, `SELECT coalesce((SELECT state FROM property_operations.property_claims WHERE party_id=$1 ORDER BY id DESC LIMIT 1),'NONE')`, p.ID).Scan(&v.Claim); err != nil {
			return v, err
		}
	}
	if a.BuyerID == customer {
		v.AmountMinor, v.Currency = a.AmountMinor, a.Currency
		v.MayChange = a.State == "OPEN" && !slices.Contains([]string{"APPROVED", "ATTACHED"}, v.Claim)
	}
	if confirmed {
		if v.Sharing == nil {
			v.NextActions = append(v.NextActions, "SHARE_WITH_PROPERTY_OPERATIONS")
		} else {
			v.NextActions = append(v.NextActions, "STOP_SHARING")
		}
		if a.BuyerID == customer && !waiting && a.State != "HELD" && slices.Contains([]string{"PENDING", "INSUFFICIENT", "CONTESTED"}, a.TitleState) {
			v.NextActions = append(v.NextActions, "REQUEST_REVIEW")
		}
	}
	return v, nil
}

// Purchases are the purchases of one customer.
func Purchases(ctx context.Context, q database.Querier, customer ids.ID, now time.Time) ([]Purchase, error) {
	list, err := acquisitions(ctx, q, `a WHERE EXISTS (SELECT FROM property_operations.acquisition_parties p WHERE p.acquisition_id=a.id AND p.customer_id=$1 AND p.state IN ('INVITED','CONFIRMED')) ORDER BY closed_at DESC,id DESC LIMIT 200`, customer)
	out := []Purchase{}
	for _, a := range list {
		v, err := purchaseView(ctx, q, a, customer, now)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, err
}

// PurchaseByID is one purchase with its history.
func PurchaseByID(ctx context.Context, q database.Querier, id, customer ids.ID, now time.Time) (Purchase, error) {
	a, err := acquisition(ctx, q, id, "")
	if err != nil {
		return Purchase{}, err
	}
	if _, err = myParties(ctx, q, id, customer); err != nil {
		return Purchase{}, err
	}
	v, err := purchaseView(ctx, q, a, customer, now)
	if err != nil {
		return v, err
	}
	rows, err := q.Query(ctx, `SELECT action,from_state,to_state,summary,created_at FROM property_operations.acquisition_events WHERE acquisition_id=$1 AND NOT staff_only ORDER BY id DESC LIMIT 200`, id)
	if err != nil {
		return v, err
	}
	v.History, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PurchaseStep])
	return v, err
}

func myParties(ctx context.Context, q database.Querier, id, customer ids.ID) ([]Party, error) {
	list, err := parties(ctx, q, `WHERE acquisition_id=$1 AND customer_id=$2 AND state IN ('INVITED','CONFIRMED') ORDER BY created_at,id`, id, customer)
	if err == nil && len(list) == 0 {
		err = errNoAcquisition
	}
	return list, err
}

func changedVersion(have, want int64) error {
	if have != want {
		return apperrors.Conflict("VERSION_CONFLICT", "This record changed. Read it again.")
	}
	return nil
}

func touch(ctx context.Context, tx pgx.Tx, id ids.ID, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE property_operations.acquisitions SET version=version+1,updated_at=$2 WHERE id=$1`, id, now)
	return err
}

// BuyerInput names one buyer. A person speaks for themselves and must
// confirm; the main buyer may also buy for a company they represent.
type BuyerInput struct {
	Kind         string   `json:"kind"`
	Customer     ids.ID   `json:"customer_id"`
	Name         string   `json:"name"`
	Registration string   `json:"registration_number"`
	ShareBps     int32    `json:"share_bps"`
	Evidence     []ids.ID `json:"evidence"`
}

// BuyersInput replaces the buyers of a purchase.
type BuyersInput struct {
	Version int64        `json:"version"`
	Buyers  []BuyerInput `json:"buyers"`
}

// SetBuyers says who bought and in what shares. Nobody else gets anything by
// being named: each person confirms their own share.
func SetBuyers(ctx context.Context, tx pgx.Tx, id, customer ids.ID, in BuyersInput, now time.Time) error {
	a, err := acquisition(ctx, tx, id, " FOR UPDATE")
	if err != nil {
		return err
	}
	if a.BuyerID != customer {
		return errNoAcquisition
	}
	if err = changedVersion(a.Version, in.Version); err != nil {
		return err
	}
	var claimed bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM property_operations.property_claims WHERE acquisition_id=$1 AND state NOT IN ('REJECTED','WITHDRAWN','EXPIRED'))`, id).Scan(&claimed); err != nil {
		return err
	}
	if a.State != "OPEN" || a.TitleState == "UNDER_REVIEW" || claimed {
		return apperrors.Conflict("BUYERS_FIXED", "The buyers cannot change while the purchase is reviewed, claimed or on hold.")
	}
	total, seen, mine := int32(0), map[string]bool{}, false
	for i, b := range in.Buyers {
		b.Name, b.Registration = strings.TrimSpace(b.Name), Registration(b.Registration)
		key := b.Kind + b.Customer.String() + b.Registration
		if b.Kind != "PERSON" && b.Kind != "COMPANY" || b.Customer.ValidateV7() != nil || len(b.Name) < 2 || len(b.Name) > 200 || b.ShareBps < 1 || b.ShareBps > 10000 || !validFiles(b.Evidence) || seen[key] ||
			(b.Kind == "COMPANY") != (b.Registration != "") || len(b.Registration) > 80 {
			return apperrors.InvalidRequest("Name every buyer once, with a full name and a share. A company also needs its registration number.")
		}
		if b.Kind == "COMPANY" && (b.Customer != customer || len(b.Evidence) == 0) {
			return apperrors.InvalidRequest("Only the person who bought for the company may name it, with a document that shows their authority.")
		}
		in.Buyers[i], seen[key], total, mine = b, true, total+b.ShareBps, mine || b.Customer == customer
	}
	if total != 10000 || !mine || len(in.Buyers) > 20 {
		return apperrors.InvalidRequest("The shares of all buyers, with you among them, must add up to exactly 100 percent.")
	}
	before, err := parties(ctx, tx, liveParties, id)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.acquisition_consents c SET ended_at=$2 FROM property_operations.acquisition_parties p WHERE p.id=c.party_id AND p.acquisition_id=$1 AND c.ended_at IS NULL`, id, now); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.acquisition_parties SET state='REMOVED',version=version+1,updated_at=$2 WHERE acquisition_id=$1 AND state IN ('INVITED','CONFIRMED')`, id, now); err != nil {
		return err
	}
	for _, b := range in.Buyers {
		state := "INVITED"
		if b.Customer == customer || slices.ContainsFunc(before, func(p Party) bool {
			return p.State == "CONFIRMED" && p.Kind == b.Kind && p.Customer == b.Customer && p.ShareBps == b.ShareBps && p.Name == b.Name
		}) {
			state = "CONFIRMED"
		}
		if _, err = tx.Exec(ctx, `INSERT INTO property_operations.acquisition_parties(id,acquisition_id,kind,customer_id,name,registration_number,share_bps,state,evidence,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$10)`,
			ids.New(), id, b.Kind, b.Customer, b.Name, b.Registration, b.ShareBps, state, append([]ids.ID{}, b.Evidence...), now); err != nil {
			return err
		}
	}
	// A review looked at other buyers.
	if a.TitleState != "PENDING" {
		if _, err = tx.Exec(ctx, `UPDATE property_operations.acquisitions SET title_state='PENDING',build_state='NOT_ASKED',build_until=NULL,review='{}',reviewed_by=NULL,reviewed_at=NULL WHERE id=$1`, id); err != nil {
			return err
		}
	}
	if err = touch(ctx, tx, id, now); err != nil {
		return err
	}
	return purchaseEvent(ctx, tx, step{acquisition: id, action: "BUYERS_NAMED", from: a.State, to: a.State, domain: platform.DomainMarketplace, actor: &customer, summary: "The buyers and their shares were set."}, now)
}

// Registration compares company numbers without spaces, dashes or case.
func Registration(v string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return r - 32
		}
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, v)
}

// AnswerInput is a co-buyer's answer.
type AnswerInput struct {
	Decision string `json:"decision"`
}

// AnswerShare confirms or declines a share. A declined share holds the
// purchase: two buyers disagree about who bought.
func AnswerShare(ctx context.Context, tx pgx.Tx, id, customer ids.ID, in AnswerInput, now time.Time) error {
	a, err := acquisition(ctx, tx, id, " FOR UPDATE")
	if err != nil {
		return err
	}
	mine, err := myParties(ctx, tx, id, customer)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(mine, func(p Party) bool { return p.State == "INVITED" })
	to := map[string]string{"CONFIRM": "CONFIRMED", "DECLINE": "DECLINED"}[in.Decision]
	if to == "" {
		return apperrors.InvalidRequest("Decide CONFIRM or DECLINE.")
	}
	if i < 0 {
		return apperrors.Conflict("SHARE_ALREADY_ANSWERED", "You already answered.")
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.acquisition_parties SET state=$2,version=version+1,updated_at=$3 WHERE id=$1`, mine[i].ID, to, now); err != nil {
		return err
	}
	if to == "DECLINED" {
		if err = hold(ctx, tx, a, "A named buyer does not recognise their share."); err != nil {
			return err
		}
	}
	if err = touch(ctx, tx, id, now); err != nil {
		return err
	}
	return purchaseEvent(ctx, tx, step{acquisition: id, party: &mine[i].ID, action: "SHARE_" + to, from: "INVITED", to: to, domain: platform.DomainMarketplace, actor: &customer, summary: "A named buyer answered."}, now)
}

func hold(ctx context.Context, tx pgx.Tx, a Acquisition, reason string) error {
	if a.State != "OPEN" {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE property_operations.acquisitions SET state='HELD',hold_reason=$2 WHERE id=$1`, a.ID, reason)
	return err
}

// SharingInput lets the buyer's linked Property Operations account see this
// purchase and, if they want, the documents given with it.
type SharingInput struct {
	Documents bool   `json:"documents"`
	Days      int    `json:"days"`
	Text      string `json:"consent_text_version"`
}

// SharePurchase gives consent for the caller's own confirmed share.
func SharePurchase(ctx context.Context, tx pgx.Tx, id, customer ids.ID, in SharingInput, now time.Time) error {
	if in.Days == 0 {
		in.Days = 180
	}
	if in.Text != ConsentText || in.Days < 1 || in.Days > 365 {
		return apperrors.InvalidRequest("Agree to the current consent text " + ConsentText + " for 1 to 365 days.")
	}
	if _, err := acquisition(ctx, tx, id, " FOR UPDATE"); err != nil {
		return err
	}
	mine, err := myParties(ctx, tx, id, customer)
	if err != nil {
		return err
	}
	shared := false
	for _, p := range mine {
		if p.State != "CONFIRMED" {
			continue
		}
		if _, err = tx.Exec(ctx, `UPDATE property_operations.acquisition_consents SET ended_at=$2 WHERE party_id=$1 AND ended_at IS NULL`, p.ID, now); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO property_operations.acquisition_consents(id,party_id,documents,text_version,expires_at,created_at) VALUES($1,$2,$3,$4,$5,$6)`, ids.New(), p.ID, in.Documents, in.Text, now.AddDate(0, 0, in.Days), now); err != nil {
			return err
		}
		shared = true
	}
	if !shared {
		return apperrors.Conflict("SHARE_NOT_CONFIRMED", "Confirm your share first.")
	}
	return purchaseEvent(ctx, tx, step{acquisition: id, action: "SHARING_STARTED", domain: platform.DomainMarketplace, actor: &customer, summary: "A buyer let their linked Property Operations account see this purchase."}, now)
}

// StopSharing ends the consent. A claim that is not decided stops with it; a
// property already received stays, because that was decided separately.
func StopSharing(ctx context.Context, tx pgx.Tx, id, customer ids.ID, now time.Time) error {
	if _, err := acquisition(ctx, tx, id, " FOR UPDATE"); err != nil {
		return err
	}
	mine, err := myParties(ctx, tx, id, customer)
	if err != nil {
		return err
	}
	for _, p := range mine {
		if _, err = tx.Exec(ctx, `UPDATE property_operations.acquisition_consents SET ended_at=$2 WHERE party_id=$1 AND ended_at IS NULL`, p.ID, now); err != nil {
			return err
		}
		open, err := claims(ctx, tx, `WHERE party_id=$1 AND state IN ('REQUESTED','EVIDENCE_REQUIRED','UNDER_REVIEW','CONFLICT') FOR UPDATE`, p.ID)
		if err != nil {
			return err
		}
		for _, c := range open {
			if err = c.move(ctx, tx, "WITHDRAWN", "SHARING_ENDED", platform.DomainMarketplace, &customer, "The buyer stopped sharing the purchase.", now); err != nil {
				return err
			}
		}
	}
	return purchaseEvent(ctx, tx, step{acquisition: id, action: "SHARING_ENDED", domain: platform.DomainMarketplace, actor: &customer, summary: "A buyer stopped sharing this purchase."}, now)
}

// TitleInput asks the platform to look at the buyer's documents, and whether
// the buyer may build before the property is in a workspace.
type TitleInput struct {
	Version   int64    `json:"version"`
	Statement string   `json:"statement"`
	Evidence  []ids.ID `json:"evidence"`
	Build     bool     `json:"ask_to_build"`
}

// AskReview sends the purchase to a legal reviewer.
func AskReview(ctx context.Context, tx pgx.Tx, id, customer ids.ID, in TitleInput, now time.Time) error {
	a, err := acquisition(ctx, tx, id, " FOR UPDATE")
	if err != nil {
		return err
	}
	if a.BuyerID != customer {
		return errNoAcquisition
	}
	if err = changedVersion(a.Version, in.Version); err != nil {
		return err
	}
	in.Statement = strings.TrimSpace(in.Statement)
	if len(in.Evidence) == 0 || !validFiles(in.Evidence) || len(in.Statement) > 2000 {
		return apperrors.InvalidRequest("Attach between one and 20 documents of the purchase.")
	}
	list, err := parties(ctx, tx, liveParties, id)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(list, func(p Party) bool { return p.State != "CONFIRMED" }) {
		return apperrors.Conflict("OTHER_BUYERS_PENDING", "Every named buyer must confirm their share first.")
	}
	again := a.TitleState == "CLEARED" && in.Build && a.BuildState != "CONFIRMED"
	if a.State == "HELD" || !again && !slices.Contains([]string{"PENDING", "INSUFFICIENT", "CONTESTED"}, a.TitleState) {
		return apperrors.Conflict("INVALID_TRANSITION", "This purchase cannot be sent to review now.")
	}
	build := a.BuildState
	if in.Build {
		build = "ASKED"
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.acquisitions SET title_state='UNDER_REVIEW',build_state=$2,build_until=NULL,review_statement=$3,review_evidence=$4 WHERE id=$1`, id, build, in.Statement, append([]ids.ID{}, in.Evidence...)); err != nil {
		return err
	}
	if err = touch(ctx, tx, id, now); err != nil {
		return err
	}
	return purchaseEvent(ctx, tx, step{acquisition: id, action: "REVIEW_REQUESTED", from: a.TitleState, to: "UNDER_REVIEW", domain: platform.DomainMarketplace, actor: &customer, summary: "The buyer asked for a review of the documents."}, now)
}

// DisputeInput says why the customer does not recognise the purchase.
type DisputeInput struct {
	Statement string `json:"statement"`
}

// Dispute stops everything about a purchase the customer does not recognise
// until a person has looked at it.
func Dispute(ctx context.Context, tx pgx.Tx, id, customer ids.ID, in DisputeInput, now time.Time) error {
	a, err := acquisition(ctx, tx, id, " FOR UPDATE")
	if err != nil {
		return err
	}
	if _, err = myParties(ctx, tx, id, customer); err != nil {
		return err
	}
	in.Statement = strings.TrimSpace(in.Statement)
	if len(in.Statement) < 10 || len(in.Statement) > 1000 {
		return apperrors.InvalidRequest("Describe in 10 to 1000 characters what is wrong.")
	}
	if a.State != "OPEN" {
		return apperrors.Conflict("INVALID_TRANSITION", "This purchase is already "+strings.ToLower(a.State)+".")
	}
	if err = hold(ctx, tx, a, "A buyer reported this purchase as wrong."); err != nil {
		return err
	}
	if err = touch(ctx, tx, id, now); err != nil {
		return err
	}
	return purchaseEvent(ctx, tx, step{acquisition: id, action: "DISPUTED", from: a.State, to: "HELD", domain: platform.DomainMarketplace, actor: &customer, summary: in.Statement, staff: true}, now)
}

// PurchaseQueue is the platform's list: reviews asked for, or purchases held.
func PurchaseQueue(ctx context.Context, q database.Querier, state string, after ids.ID, limit int) ([]Acquisition, error) {
	where := `WHERE title_state=$1 AND ($2::uuid IS NULL OR id>$2) ORDER BY id LIMIT $3`
	if state == "HELD" {
		where = `WHERE state=$1 AND ($2::uuid IS NULL OR id>$2) ORDER BY id LIMIT $3`
	}
	var cursor *ids.ID
	if !after.IsZero() {
		cursor = &after
	}
	list, err := acquisitions(ctx, q, where, state, cursor, limit)
	return append([]Acquisition{}, list...), err
}

// PurchaseCase is a purchase as the reviewer reads it.
type PurchaseCase struct {
	Acquisition
	Facts   Facts        `json:"facts"`
	Parties []Party      `json:"parties"`
	Claims  []Claim      `json:"claims"`
	Signals []Signal     `json:"signals"`
	Steps   []PurchaseAt `json:"steps"`
}

// PurchaseAt is one step with who did it.
type PurchaseAt struct {
	PurchaseStep
	ActorDomain string  `json:"actor_domain"`
	ActorID     *ids.ID `json:"actor_id"`
}

// PurchaseForReview is everything the reviewer may use.
func PurchaseForReview(ctx context.Context, q database.Querier, id ids.ID) (PurchaseCase, error) {
	a, err := acquisition(ctx, q, id, "")
	v := PurchaseCase{Acquisition: a}
	if err != nil {
		return v, err
	}
	if err = q.QueryRow(ctx, `SELECT payment,possession,registration FROM property_operations.sale_facts($1,$2)`, a.Source, a.SaleID).Scan(&v.Facts.Payment, &v.Facts.Possession, &v.Facts.Registration); err != nil {
		return v, err
	}
	if v.Parties, err = parties(ctx, q, `WHERE acquisition_id=$1 ORDER BY id`, id); err != nil {
		return v, err
	}
	if v.Claims, err = claims(ctx, q, `WHERE acquisition_id=$1 ORDER BY id`, id); err != nil {
		return v, err
	}
	if v.Signals, err = purchaseSignals(ctx, q, a); err != nil {
		return v, err
	}
	rows, err := q.Query(ctx, `SELECT action,from_state,to_state,summary,created_at,actor_domain,actor_id FROM property_operations.acquisition_events WHERE acquisition_id=$1 ORDER BY id`, id)
	if err != nil {
		return v, err
	}
	v.Steps, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (s PurchaseAt, err error) {
		err = r.Scan(&s.Action, &s.From, &s.To, &s.Summary, &s.CreatedAt, &s.ActorDomain, &s.ActorID)
		return
	})
	return v, err
}

// purchaseSignals adds to the property's own matches that the same place was
// recorded as sold more than once.
func purchaseSignals(ctx context.Context, q database.Querier, a Acquisition) ([]Signal, error) {
	list, err := Signals(ctx, q, Property{platform.Domain(a.Source), a.PropertyID})
	if err != nil {
		return nil, err
	}
	var other int
	if err = q.QueryRow(ctx, `SELECT count(*) FROM property_operations.acquisitions WHERE source_domain=$1 AND property_id=$2 AND id<>$3 AND released_at IS NULL AND (unit_id IS NULL OR $4::uuid IS NULL OR unit_id=$4)`, a.Source, a.PropertyID, a.ID, a.UnitID).Scan(&other); err != nil {
		return nil, err
	}
	if other > 0 {
		list = append(list, Signal{Code: "SOLD_MORE_THAN_ONCE", Source: a.Source, PropertyID: a.PropertyID})
	}
	return append([]Signal{}, list...), nil
}

// TitleDecision is the reviewer's decision about the documents.
type TitleDecision struct {
	Version     int64         `json:"version"`
	Decision    string        `json:"decision"`
	Checks      []ReviewCheck `json:"checks"`
	Limitations string        `json:"limitations"`
	Reason      string        `json:"reason"`
	Build       string        `json:"build"`
	BuildUntil  *time.Time    `json:"build_until"`
}

// DecidePurchase records what a reviewer decided. Clearing the documents is
// not a registration, and permission to build is decided on its own.
func DecidePurchase(ctx context.Context, tx pgx.Tx, id, reviewer ids.ID, in TitleDecision, now time.Time) (PurchaseCase, error) {
	a, err := acquisition(ctx, tx, id, " FOR UPDATE")
	if err != nil {
		return PurchaseCase{}, err
	}
	if err = changedVersion(a.Version, in.Version); err != nil {
		return PurchaseCase{}, err
	}
	if len(strings.TrimSpace(in.Reason)) < 5 || len(in.Reason) > 1000 || len(in.Limitations) > 2000 {
		return PurchaseCase{}, apperrors.InvalidRequest("A reason is required.")
	}
	was, to := a.TitleState, ""
	switch in.Decision {
	case "CLEAR":
		to = "CLEARED"
	case "INSUFFICIENT":
		to = "INSUFFICIENT"
	case "CONTEST":
		to = "CONTESTED"
	case "HOLD", "RELEASE":
		want, state := "OPEN", "HELD"
		if in.Decision == "RELEASE" {
			want, state = "HELD", "OPEN"
		}
		if a.State != want {
			return PurchaseCase{}, apperrors.Conflict("INVALID_TRANSITION", "This purchase is "+a.State+".")
		}
		note := in.Reason
		if state == "OPEN" {
			note = ""
		}
		if _, err = tx.Exec(ctx, `UPDATE property_operations.acquisitions SET state=$2,hold_reason=$3 WHERE id=$1`, id, state, note); err != nil {
			return PurchaseCase{}, err
		}
		if err = decided(ctx, tx, id, in.Decision, a.State, state, reviewer, in.Reason, now); err != nil {
			return PurchaseCase{}, err
		}
		return PurchaseForReview(ctx, tx, id)
	default:
		return PurchaseCase{}, apperrors.InvalidRequest("Decide CLEAR, INSUFFICIENT, CONTEST, HOLD or RELEASE.")
	}
	if a.State == "HELD" {
		return PurchaseCase{}, apperrors.Conflict("PURCHASE_ON_HOLD", "Decide the hold first.")
	}
	if was != "UNDER_REVIEW" && (to != "CONTESTED" || was != "CLEARED") && (was != "CONTESTED" || to != "CLEARED") {
		return PurchaseCase{}, apperrors.Conflict("INVALID_TRANSITION", "This purchase does not wait for that decision.")
	}
	if was == "CONTESTED" && a.ReviewedBy != nil && *a.ReviewedBy == reviewer {
		return PurchaseCase{}, apperrors.PermissionDenied("Another reviewer must decide a contested purchase.")
	}
	signals, err := purchaseSignals(ctx, tx, a)
	if err != nil {
		return PurchaseCase{}, err
	}
	year := now.AddDate(1, 0, 0)
	rule := ReviewDecision{Checks: in.Checks, Limitations: in.Limitations, Reason: in.Reason, ValidUntil: &year}
	if to == "CLEARED" {
		rule.Decision = "CLEAR"
	}
	if err = rule.valid(len(signals), now); err != nil {
		return PurchaseCase{}, err
	}
	build, until := a.BuildState, a.BuildUntil
	switch {
	case to != "CLEARED":
		until = nil
		if build != "NOT_ASKED" {
			build = "REFUSED"
		}
	case build == "ASKED":
		if in.Build != "CONFIRM" && in.Build != "REFUSE" {
			return PurchaseCase{}, apperrors.InvalidRequest("The buyer asked to build: decide CONFIRM or REFUSE in build.")
		}
		build = "REFUSED"
		if in.Build == "CONFIRM" {
			if in.BuildUntil == nil || !in.BuildUntil.After(now) || in.BuildUntil.After(now.AddDate(3, 0, 1)) {
				return PurchaseCase{}, apperrors.InvalidRequest("Permission to build needs an end within three years.")
			}
			build, until = "CONFIRMED", in.BuildUntil
		}
	}
	review, err := json.Marshal(map[string]any{"checks": append([]ReviewCheck{}, in.Checks...), "limitations": in.Limitations, "notice": ReviewNotice})
	if err != nil {
		return PurchaseCase{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.acquisitions SET title_state=$2,build_state=$3,build_until=$4,review=$5,reviewed_by=$6,reviewed_at=$7 WHERE id=$1`, id, to, build, until, review, reviewer, now); err != nil {
		return PurchaseCase{}, err
	}
	if err = decided(ctx, tx, id, in.Decision, was, to, reviewer, in.Reason, now); err != nil {
		return PurchaseCase{}, err
	}
	return PurchaseForReview(ctx, tx, id)
}

func decided(ctx context.Context, tx pgx.Tx, id ids.ID, action, from, to string, reviewer ids.ID, reason string, now time.Time) error {
	if err := touch(ctx, tx, id, now); err != nil {
		return err
	}
	if err := purchaseEvent(ctx, tx, step{acquisition: id, action: "REVIEW_" + action, from: from, to: to, domain: platform.DomainAdmin, actor: &reviewer, summary: reason}, now); err != nil {
		return err
	}
	return advanceClaims(ctx, tx, id, now)
}
