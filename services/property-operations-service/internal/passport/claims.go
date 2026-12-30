package passport

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// claimTTL is how long a claim waits for the claimant.
const claimTTL = 60 * 24 * time.Hour

// Linked is a customer account that the caller linked to their account here.
type Linked struct{ Customer, Link ids.ID }

func customersOf(linked []Linked) []ids.ID {
	out := []ids.ID{}
	for _, l := range linked {
		out = append(out, l.Customer)
	}
	return out
}

// Claim is a buyer's request to receive a purchased place in a workspace.
type Claim struct {
	ID              ids.ID     `json:"id"`
	Acquisition     ids.ID     `json:"acquisition_id"`
	Party           ids.ID     `json:"party_id"`
	Consent         ids.ID     `json:"consent_id"`
	Account         ids.ID     `json:"account_id"`
	Link            ids.ID     `json:"link_id"`
	Workspace       ids.ID     `json:"workspace_id"`
	Origin          string     `json:"origin"`
	SourceAccount   ids.ID     `json:"source_account_id"`
	SourceOrg       *ids.ID    `json:"source_organisation_id"`
	State           string     `json:"state"`
	Missing         []string   `json:"missing"`
	Statement       string     `json:"statement"`
	Evidence        []ids.ID   `json:"evidence"`
	ContestedBy     *string    `json:"contested_by"`
	Contest         string     `json:"contest"`
	ContestEvidence []ids.ID   `json:"contest_evidence"`
	ReasonCode      string     `json:"reason_code"`
	Reason          string     `json:"decision_reason"`
	DecidedBy       *ids.ID    `json:"decided_by"`
	DecidedAt       *time.Time `json:"decided_at"`
	Property        *ids.ID    `json:"attached_property"`
	AttachedAt      *time.Time `json:"attached_at"`
	ExpiresAt       time.Time  `json:"expires_at"`
	Version         int64      `json:"version"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func claims(ctx context.Context, q database.Querier, where string, args ...any) ([]Claim, error) {
	rows, err := q.Query(ctx, `SELECT id,acquisition_id,party_id,consent_id,account_id,link_id,workspace_id,origin,source_account_id,source_organisation_id,state,missing,statement,evidence,contested_by,contest,contest_evidence,reason_code,decision_reason,decided_by,decided_at,attached_property,attached_at,expires_at,version,created_at,updated_at FROM property_operations.property_claims `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Claim])
}

var errNoClaim = apperrors.NotFound("PROPERTY_CLAIM_NOT_FOUND", "There is no such claim of yours.")

func claimFor(ctx context.Context, q database.Querier, id ids.ID, lock string) (Claim, error) {
	list, err := claims(ctx, q, `WHERE id=$1`+lock, id)
	if err != nil {
		return Claim{}, err
	}
	if len(list) == 0 {
		return Claim{}, errNoClaim
	}
	return list[0], nil
}

// lockClaim always takes the purchase first, so that a decision, an answer
// and a second claim about one purchase wait for each other.
func lockClaim(ctx context.Context, tx pgx.Tx, id ids.ID) (Acquisition, Claim, error) {
	c, err := claimFor(ctx, tx, id, "")
	if err != nil {
		return Acquisition{}, c, err
	}
	a, err := acquisition(ctx, tx, c.Acquisition, " FOR UPDATE")
	if err != nil {
		return a, c, err
	}
	c, err = claimFor(ctx, tx, id, " FOR UPDATE")
	return a, c, err
}

func (c Claim) move(ctx context.Context, tx pgx.Tx, to, action string, domain platform.Domain, actor *ids.ID, summary string, now time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE property_operations.property_claims SET state=$2,version=version+1,updated_at=$3 WHERE id=$1`, c.ID, to, now); err != nil {
		return err
	}
	if err := purchaseEvent(ctx, tx, step{acquisition: c.Acquisition, claim: &c.ID, party: &c.Party, action: "CLAIM_" + action, from: c.State, to: to, domain: domain, actor: actor, summary: summary}, now); err != nil {
		return err
	}
	if err := touch(ctx, tx, c.Acquisition, now); err != nil {
		return err
	}
	if domain == platform.DomainPropertyOperations && actor != nil && *actor == c.Account {
		return nil // the person did it themselves
	}
	_, err := tx.Exec(ctx, `INSERT INTO property_operations.claim_notices(id,claim_id,account_id,summary,next_attempt_at,created_at) VALUES($1,$2,$3,$4,$5,$5)`, ids.New(), c.ID, c.Account, claimNotice(to), now)
	return err
}

func claimNotice(state string) string {
	switch state {
	case "ATTACHED":
		return "Your purchased property is now in your Ownesto workspace. Verify your ownership there before you offer it."
	case "REJECTED":
		return "Your property claim was not accepted. Open it to read why and to object."
	case "EVIDENCE_REQUIRED":
		return "Your property claim needs something from you. Open it to see what is missing."
	case "UNDER_REVIEW":
		return "Your property claim is complete and waits for our review."
	case "CONFLICT":
		return "Your property claim was accepted, but the property could not move yet. We are looking at it."
	case "CONTESTED":
		return "Somebody objects to a property claim of yours. We are looking at it."
	}
	return "Your property claim ended. Open it to read why."
}

// Candidate is a purchase that the caller could claim now.
type Candidate struct {
	Ref          ids.ID    `json:"candidate_ref"`
	Consent      ids.ID    `json:"consent_ref"`
	Expected     int64     `json:"expected_version"`
	Title        string    `json:"title"`
	Place        string    `json:"place"`
	Unit         bool      `json:"is_unit"`
	ClosedAt     time.Time `json:"closed_at"`
	Kind         string    `json:"buyer_kind"`
	Name         string    `json:"buyer_name"`
	Registration string    `json:"registration_number"`
	ShareBps     int32     `json:"share_bps"`
	Joint        bool      `json:"joint"`
	TitleState   string    `json:"title_state"`
	Facts        Facts     `json:"facts"`
	Missing      []string  `json:"missing"`
}

// CandidateList also says how many purchases wait for the person's own step
// at Marketplace, without naming them.
type CandidateList struct {
	Items   []Candidate `json:"items"`
	Waiting int         `json:"waiting_at_marketplace"`
}

// Candidates lists what the person's linked customer accounts bought, agreed
// to share and have not claimed. There is no way to ask for anybody else.
func Candidates(ctx context.Context, q database.Querier, linked []Linked, now time.Time) (CandidateList, error) {
	out := CandidateList{Items: []Candidate{}}
	if len(linked) == 0 {
		return out, nil
	}
	who := customersOf(linked)
	list, err := parties(ctx, q, `p WHERE customer_id=ANY($1) AND state IN ('INVITED','CONFIRMED') AND EXISTS (SELECT FROM property_operations.acquisitions a WHERE a.id=p.acquisition_id AND a.state IN ('OPEN','ATTACHED'))
 AND NOT EXISTS (SELECT FROM property_operations.property_claims c WHERE c.party_id=p.id AND c.state NOT IN ('REJECTED','WITHDRAWN','EXPIRED')) ORDER BY created_at,id LIMIT 200`, who)
	if err != nil {
		return out, err
	}
	for _, p := range list {
		c := Candidate{Ref: p.ID, Kind: p.Kind, Name: p.Name, Registration: p.Registration, ShareBps: p.ShareBps, Joint: p.ShareBps < 10000}
		err = q.QueryRow(ctx, `SELECT id FROM property_operations.acquisition_consents WHERE party_id=$1 AND ended_at IS NULL AND expires_at>$2`, p.ID, now).Scan(&c.Consent)
		if errors.Is(err, pgx.ErrNoRows) || p.State == "INVITED" {
			out.Waiting++
			continue
		}
		if err != nil {
			return out, err
		}
		a, err := acquisition(ctx, q, p.Acquisition, "")
		if err != nil {
			return out, err
		}
		c.Expected, c.Title, c.Place, c.Unit, c.ClosedAt, c.TitleState = a.Version, a.Title, a.Place, a.UnitID != nil, a.ClosedAt, a.TitleState
		if err = q.QueryRow(ctx, `SELECT payment,possession,registration FROM property_operations.sale_facts($1,$2)`, a.Source, a.SaleID).Scan(&c.Facts.Payment, &c.Facts.Possession, &c.Facts.Registration); err != nil {
			return out, err
		}
		if c.Missing, err = missing(ctx, q, a); err != nil {
			return out, err
		}
		out.Items = append(out.Items, c)
	}
	return out, nil
}

// missing says what must happen before a person can decide.
func missing(ctx context.Context, q database.Querier, a Acquisition) ([]string, error) {
	out := []string{}
	if a.State == "HELD" {
		out = append(out, "PURCHASE_ON_HOLD")
	}
	if a.TitleState != "CLEARED" {
		out = append(out, "TITLE_REVIEW")
	}
	var others bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM property_operations.acquisition_parties WHERE acquisition_id=$1 AND state='INVITED')`, a.ID).Scan(&others)
	if others {
		out = append(out, "OTHER_BUYERS")
	}
	return out, err
}

// Claimant is what this application proved about the person who claims.
type Claimant struct {
	Account, Workspace, SourceAccount ids.ID
	SourceOrg                         *ids.ID
	Origin                            string // the half that the workspace belongs to
	Registration                      string // of the workspace's company
	Linked                            []Linked
}

// ClaimInput starts a claim for a candidate exactly as it was shown.
type ClaimInput struct {
	Candidate ids.ID `json:"candidate_ref"`
	Workspace ids.ID `json:"workspace_id"`
	Consent   ids.ID `json:"consent_ref"`
	Expected  int64  `json:"expected_version"`
}

// StartClaim records a claim. It gives no access to anything.
func StartClaim(ctx context.Context, tx pgx.Tx, who Claimant, in ClaimInput, now time.Time) (ClaimView, error) {
	unknown := apperrors.NotFound("PURCHASE_NOT_FOUND", "There is no such purchase to claim.")
	list, err := parties(ctx, tx, `WHERE id=$1`, in.Candidate)
	if err != nil {
		return ClaimView{}, err
	}
	if len(list) == 0 {
		return ClaimView{}, unknown
	}
	a, err := acquisition(ctx, tx, list[0].Acquisition, " FOR UPDATE")
	if err != nil {
		return ClaimView{}, err
	}
	if list, err = parties(ctx, tx, `WHERE id=$1 FOR UPDATE`, in.Candidate); err != nil {
		return ClaimView{}, err
	}
	p := list[0]
	i := slices.IndexFunc(who.Linked, func(l Linked) bool { return l.Customer == p.Customer })
	var consent ids.ID
	if i >= 0 {
		err = tx.QueryRow(ctx, `SELECT id FROM property_operations.acquisition_consents WHERE party_id=$1 AND ended_at IS NULL AND expires_at>$2`, p.ID, now).Scan(&consent)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return ClaimView{}, err
		}
	}
	// One answer for every purchase the caller may not see.
	if i < 0 || p.State != "CONFIRMED" || consent.IsZero() || consent != in.Consent {
		return ClaimView{}, unknown
	}
	if err = changedVersion(a.Version, in.Expected); err != nil {
		return ClaimView{}, err
	}
	if a.State != "OPEN" && a.State != "ATTACHED" {
		return ClaimView{}, apperrors.Conflict("PURCHASE_NOT_AVAILABLE", "This purchase is on hold or already moved.")
	}
	if err = who.fits(p); err != nil {
		return ClaimView{}, err
	}
	need, err := missing(ctx, tx, a)
	if err != nil {
		return ClaimView{}, err
	}
	id := ids.New()
	tag, err := tx.Exec(ctx, `INSERT INTO property_operations.property_claims(id,acquisition_id,party_id,consent_id,account_id,link_id,workspace_id,origin,source_account_id,source_organisation_id,state,missing,expires_at,created_at,updated_at)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'REQUESTED',$11,$12,$13,$13 WHERE NOT EXISTS (SELECT FROM property_operations.property_claims WHERE party_id=$3 AND state NOT IN ('REJECTED','WITHDRAWN','EXPIRED'))`,
		id, a.ID, p.ID, consent, who.Account, who.Linked[i].Link, who.Workspace, who.Origin, who.SourceAccount, who.SourceOrg, need, now.Add(claimTTL), now)
	if err != nil {
		return ClaimView{}, err
	}
	if tag.RowsAffected() == 0 {
		return ClaimView{}, apperrors.Conflict("CLAIM_EXISTS", "This share is already claimed.")
	}
	if err = purchaseEvent(ctx, tx, step{acquisition: a.ID, claim: &id, party: &p.ID, action: "CLAIM_REQUESTED", to: "REQUESTED", domain: platform.DomainPropertyOperations, actor: &who.Account, summary: "The buyer asked to receive the property in their workspace."}, now); err != nil {
		return ClaimView{}, err
	}
	return ClaimOf(ctx, tx, id, who.Account)
}

// fits keeps a person's property out of company workspaces and a company's
// purchase with that same company.
func (who Claimant) fits(p Party) error {
	if p.Kind == "PERSON" && who.Origin != "OWNER" {
		return apperrors.Conflict("PERSONAL_PURCHASE", "You bought this yourself. Receive it in your personal workspace; a company needs its own legal title.")
	}
	if p.Kind == "COMPANY" && (who.Origin != "BUSINESS" || who.Registration == "" || Registration(who.Registration) != Registration(p.Registration)) {
		return apperrors.Conflict("COMPANY_MISMATCH", "A company bought this. Choose the workspace of the company with the same registration number.")
	}
	return nil
}

// ClaimView is a claim as the claimant reads it.
type ClaimView struct {
	ID          ids.ID         `json:"id"`
	State       string         `json:"state"`
	Missing     []string       `json:"missing"`
	Workspace   ids.ID         `json:"workspace_id"`
	Title       string         `json:"title"`
	Place       string         `json:"place"`
	Unit        bool           `json:"is_unit"`
	BuyerKind   string         `json:"buyer_kind"`
	BuyerName   string         `json:"buyer_name"`
	ShareBps    int32          `json:"share_bps"`
	TitleState  string         `json:"title_state"`
	Facts       Facts          `json:"facts"`
	Statement   string         `json:"statement"`
	Evidence    []ids.ID       `json:"evidence"`
	Contested   bool           `json:"contested"`
	ReasonCode  string         `json:"reason_code"`
	Reason      string         `json:"decision_reason"`
	Property    *ids.ID        `json:"source_property_id"`
	Origin      string         `json:"origin"`
	NextActions []string       `json:"next_actions"`
	Notice      string         `json:"notice"`
	ExpiresAt   time.Time      `json:"expires_at"`
	Version     int64          `json:"version"`
	UpdatedAt   time.Time      `json:"updated_at"`
	History     []PurchaseStep `json:"history,omitempty"`
}

func (c Claim) view(ctx context.Context, q database.Querier, history bool) (ClaimView, error) {
	a, err := acquisition(ctx, q, c.Acquisition, "")
	if err != nil {
		return ClaimView{}, err
	}
	list, err := parties(ctx, q, `WHERE id=$1`, c.Party)
	if err != nil {
		return ClaimView{}, err
	}
	p := list[0]
	v := ClaimView{ID: c.ID, State: c.State, Missing: c.Missing, Workspace: c.Workspace, Title: a.Title, Place: a.Place, Unit: a.UnitID != nil, BuyerKind: p.Kind, BuyerName: p.Name, ShareBps: p.ShareBps, TitleState: a.TitleState,
		Statement: c.Statement, Evidence: c.Evidence, Contested: c.ContestedBy != nil, ReasonCode: c.ReasonCode, Reason: c.Reason, Property: c.Property, Origin: c.Origin, NextActions: []string{}, Notice: PurchaseNotice, ExpiresAt: c.ExpiresAt, Version: c.Version, UpdatedAt: c.UpdatedAt}
	switch c.State {
	case "REQUESTED":
		v.NextActions = []string{"confirm", "correct", "withdraw"}
	case "EVIDENCE_REQUIRED", "CONFLICT":
		v.NextActions = []string{"correct", "withdraw"}
	case "UNDER_REVIEW":
		v.NextActions = []string{"withdraw"}
	case "REJECTED":
		v.NextActions = []string{"contest"}
	}
	if err = q.QueryRow(ctx, `SELECT payment,possession,registration FROM property_operations.sale_facts($1,$2)`, a.Source, a.SaleID).Scan(&v.Facts.Payment, &v.Facts.Possession, &v.Facts.Registration); err != nil || !history {
		return v, err
	}
	rows, err := q.Query(ctx, `SELECT action,from_state,to_state,CASE WHEN actor_domain='admin' THEN '' ELSE summary END,created_at FROM property_operations.acquisition_events WHERE claim_id=$1 AND NOT staff_only ORDER BY id`, c.ID)
	if err != nil {
		return v, err
	}
	v.History, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PurchaseStep])
	return v, err
}

// ClaimOf is one claim of this account.
func ClaimOf(ctx context.Context, q database.Querier, id, account ids.ID) (ClaimView, error) {
	c, err := claimFor(ctx, q, id, "")
	if err == nil && c.Account != account {
		err = errNoClaim
	}
	if err != nil {
		return ClaimView{}, err
	}
	return c.view(ctx, q, true)
}

// ClaimsOf are the claims of this account, newest first.
func ClaimsOf(ctx context.Context, q database.Querier, account ids.ID) ([]ClaimView, error) {
	list, err := claims(ctx, q, `WHERE account_id=$1 ORDER BY id DESC LIMIT 100`, account)
	out := []ClaimView{}
	for _, c := range list {
		v, err := c.view(ctx, q, false)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, err
}

// ClaimStep is what a claimant or the present holder adds.
type ClaimStep struct {
	Version   int64    `json:"version"`
	Statement string   `json:"statement"`
	Evidence  []ids.ID `json:"evidence"`
}

func (in *ClaimStep) valid(needed bool) error {
	in.Statement = strings.TrimSpace(in.Statement)
	if len(in.Statement) > 2000 || !validFiles(in.Evidence) || needed && len(in.Statement) < 10 {
		return apperrors.InvalidRequest("Explain in 10 to 2000 characters and attach at most 20 documents.")
	}
	return nil
}

// ActOnClaim is confirm, correct, withdraw or contest by the claimant. The
// link and the consent are proven again every time.
func ActOnClaim(ctx context.Context, tx pgx.Tx, id ids.ID, who Claimant, action string, in ClaimStep, now time.Time) (ClaimView, error) {
	a, c, err := lockClaim(ctx, tx, id)
	if err == nil && c.Account != who.Account {
		err = errNoClaim
	}
	if err == nil {
		err = changedVersion(c.Version, in.Version)
	}
	if err == nil {
		err = in.valid(action == "correct" || action == "contest")
	}
	if err != nil {
		return ClaimView{}, err
	}
	allowed := map[string][]string{"confirm": {"REQUESTED"}, "correct": {"REQUESTED", "EVIDENCE_REQUIRED", "CONFLICT"}, "withdraw": {"REQUESTED", "EVIDENCE_REQUIRED", "UNDER_REVIEW", "CONFLICT"}, "contest": {"REJECTED"}}[action]
	if !slices.Contains(allowed, c.State) {
		return ClaimView{}, apperrors.Conflict("INVALID_TRANSITION", "This claim is "+c.State+"; that step is not possible now.")
	}
	if action == "withdraw" {
		if err = c.move(ctx, tx, "WITHDRAWN", "WITHDRAWN", platform.DomainPropertyOperations, &who.Account, "The buyer withdrew the claim.", now); err != nil {
			return ClaimView{}, err
		}
		return ClaimOf(ctx, tx, id, who.Account)
	}
	if err = c.stands(ctx, tx, who.Linked, now); err != nil {
		return ClaimView{}, err
	}
	if action == "contest" {
		var other bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM property_operations.property_claims WHERE party_id=$1 AND id<>$2 AND state NOT IN ('REJECTED','WITHDRAWN','EXPIRED'))`, c.Party, id).Scan(&other); err != nil {
			return ClaimView{}, err
		}
		if other {
			return ClaimView{}, apperrors.Conflict("CLAIM_EXISTS", "You already have a newer claim for this share.")
		}
		if _, err = tx.Exec(ctx, `UPDATE property_operations.property_claims SET contested_by='CLAIMANT',contest=$2,contest_evidence=$3 WHERE id=$1`, id, in.Statement, append([]ids.ID{}, in.Evidence...)); err != nil {
			return ClaimView{}, err
		}
		if err = c.move(ctx, tx, "CONTESTED", "CONTESTED", platform.DomainPropertyOperations, &who.Account, "The buyer objected to the decision.", now); err != nil {
			return ClaimView{}, err
		}
		return ClaimOf(ctx, tx, id, who.Account)
	}
	need, err := missing(ctx, tx, a)
	if err != nil {
		return ClaimView{}, err
	}
	if action == "correct" {
		if _, err = tx.Exec(ctx, `UPDATE property_operations.property_claims SET statement=$2,evidence=$3 WHERE id=$1`, id, in.Statement, append([]ids.ID{}, in.Evidence...)); err != nil {
			return ClaimView{}, err
		}
	}
	to := "UNDER_REVIEW"
	if len(need) > 0 {
		to = "EVIDENCE_REQUIRED"
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.property_claims SET missing=$2,expires_at=$3 WHERE id=$1`, id, need, now.Add(claimTTL)); err != nil {
		return ClaimView{}, err
	}
	if err = c.move(ctx, tx, to, strings.ToUpper(action)+"ED", platform.DomainPropertyOperations, &who.Account, "The buyer confirmed or completed the claim.", now); err != nil {
		return ClaimView{}, err
	}
	return ClaimOf(ctx, tx, id, who.Account)
}

// stands proves again that the claim rests on a live link, a live consent
// and a confirmed share.
func (c Claim) stands(ctx context.Context, q database.Querier, linked []Linked, now time.Time) error {
	list, err := parties(ctx, q, `WHERE id=$1`, c.Party)
	if err != nil {
		return err
	}
	var consent bool
	if err = q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM property_operations.acquisition_consents WHERE party_id=$1 AND ended_at IS NULL AND expires_at>$2)`, c.Party, now).Scan(&consent); err != nil {
		return err
	}
	if len(list) == 0 || list[0].State != "CONFIRMED" || !consent || !slices.ContainsFunc(linked, func(l Linked) bool { return l.Customer == list[0].Customer && l.Link == c.Link }) {
		return apperrors.Conflict("CLAIM_NOT_SUPPORTED", "The account link, the consent or the buyer's share behind this claim ended.")
	}
	return nil
}

// advanceClaims sends waiting claims to review once nothing is missing.
func advanceClaims(ctx context.Context, tx pgx.Tx, id ids.ID, now time.Time) error {
	a, err := acquisition(ctx, tx, id, "")
	if err != nil {
		return err
	}
	need, err := missing(ctx, tx, a)
	if err != nil {
		return err
	}
	list, err := claims(ctx, tx, `WHERE acquisition_id=$1 AND state IN ('EVIDENCE_REQUIRED','UNDER_REVIEW') ORDER BY id FOR UPDATE`, id)
	if err != nil {
		return err
	}
	for _, c := range list {
		left := append([]string{}, need...)
		if slices.Contains(c.Missing, "DOCUMENTS") {
			left = append(left, "DOCUMENTS")
		}
		to := "UNDER_REVIEW"
		if len(left) > 0 {
			to = "EVIDENCE_REQUIRED"
		}
		if _, err = tx.Exec(ctx, `UPDATE property_operations.property_claims SET missing=$2 WHERE id=$1`, c.ID, left); err != nil {
			return err
		}
		if to != c.State {
			if err = c.move(ctx, tx, to, "UPDATED", platform.DomainPropertyOperations, nil, "The review of the purchase changed what is needed.", now); err != nil {
				return err
			}
		}
	}
	return nil
}

// HolderClaim tells the seller that a buyer claims a sold place, and lets
// them object. It names neither the buyer nor their documents.
type HolderClaim struct {
	ID         ids.ID    `json:"id"`
	PropertyID ids.ID    `json:"source_property_id"`
	UnitID     *ids.ID   `json:"source_unit_id"`
	SaleID     ids.ID    `json:"sale_id"`
	Title      string    `json:"title"`
	State      string    `json:"state"`
	CanContest bool      `json:"can_contest"`
	Version    int64     `json:"version"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Seller is one origin identity of the caller that may have sold.
type Seller struct{ Account, Org ids.ID }

// HolderClaims lists claims on what the caller sold.
func HolderClaims(ctx context.Context, q database.Querier, s Seller) ([]HolderClaim, error) {
	rows, err := q.Query(ctx, `SELECT c.id,a.property_id,a.unit_id,a.sale_id,a.title,c.state,c.state IN ('REQUESTED','EVIDENCE_REQUIRED','UNDER_REVIEW','CONFLICT','ATTACHED'),c.version,c.updated_at
 FROM property_operations.property_claims c JOIN property_operations.acquisitions a ON a.id=c.acquisition_id WHERE c.state NOT IN ('WITHDRAWN','EXPIRED') AND `+soldBy+` ORDER BY c.id DESC LIMIT 100`, s.Account, optional(s.Org))
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[HolderClaim])
	return append([]HolderClaim{}, list...), err
}

// soldBy: the person sold it, or the company whose representative asks did.
const soldBy = `(($2::uuid IS NULL AND a.seller_id=$1) OR (a.seller_org=$2 AND EXISTS (SELECT FROM po_business.organisations o WHERE o.id=$2 AND o.representative_account_id=$1)))`

// ObjectAsSeller stops an undecided claim until another person decides. After
// the property moved, it opens a case instead: nothing moves back by itself.
func ObjectAsSeller(ctx context.Context, tx pgx.Tx, id, account ids.ID, s Seller, in ClaimStep, now time.Time) error {
	if err := in.valid(true); err != nil {
		return err
	}
	a, c, err := lockClaim(ctx, tx, id)
	if err != nil {
		return err
	}
	var sold bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM property_operations.acquisitions a WHERE a.id=$3 AND `+soldBy+`)`, s.Account, optional(s.Org), a.ID).Scan(&sold); err != nil {
		return err
	}
	if !sold {
		return errNoClaim
	}
	if err = changedVersion(c.Version, in.Version); err != nil {
		return err
	}
	switch c.State {
	case "REQUESTED", "EVIDENCE_REQUIRED", "UNDER_REVIEW", "CONFLICT":
	case "ATTACHED":
		source := platform.DomainIndividualOwner
		if c.Origin == "BUSINESS" {
			source = platform.DomainBusinessOperations
		}
		var open bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM property_operations.risk_cases WHERE source_domain=$1 AND property_id=$2 AND category='FALSE_OWNERSHIP' AND state NOT IN ('CLEARED','CONFIRMED'))`, source, *c.Property).Scan(&open); err != nil || open {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO property_operations.risk_cases(id,source_domain,property_id,category,state,opened_by,statement,evidence,created_at,updated_at) VALUES($1,$2,$3,'FALSE_OWNERSHIP','OPEN','SYSTEM',$4,$5,$6,$6)`,
			ids.New(), source, *c.Property, in.Statement, append([]ids.ID{}, in.Evidence...), now); err != nil {
			return err
		}
		return purchaseEvent(ctx, tx, step{acquisition: a.ID, claim: &c.ID, action: "SELLER_OBJECTED", from: c.State, to: c.State, domain: platform.DomainPropertyOperations, actor: &account, summary: in.Statement, staff: true}, now)
	default:
		return apperrors.Conflict("INVALID_TRANSITION", "This claim is "+c.State+".")
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.property_claims SET contested_by='HOLDER',contest=$2,contest_evidence=$3 WHERE id=$1`, id, in.Statement, append([]ids.ID{}, in.Evidence...)); err != nil {
		return err
	}
	return c.move(ctx, tx, "CONTESTED", "CONTESTED", platform.DomainPropertyOperations, &account, "The seller objected to the claim.", now)
}

// ClaimQueue is the platform's list, oldest first.
func ClaimQueue(ctx context.Context, q database.Querier, state string, after ids.ID, limit int) ([]Claim, error) {
	list, err := claims(ctx, q, `WHERE state=$1 AND ($2::uuid IS NULL OR id>$2) ORDER BY id LIMIT $3`, state, optional(after), limit)
	return append([]Claim{}, list...), err
}

// ClaimCase is a claim with the purchase behind it.
type ClaimCase struct {
	Claim
	Purchase PurchaseCase `json:"purchase"`
}

// ClaimForReview is everything the reviewer may use.
func ClaimForReview(ctx context.Context, q database.Querier, id ids.ID) (ClaimCase, error) {
	c, err := claimFor(ctx, q, id, "")
	if err != nil {
		return ClaimCase{}, err
	}
	p, err := PurchaseForReview(ctx, q, c.Acquisition)
	return ClaimCase{c, p}, err
}

// ClaimDecision is what the reviewer decides.
type ClaimDecision struct {
	Version    int64  `json:"version"`
	Decision   string `json:"decision"`
	ReasonCode string `json:"reason_code"`
	Reason     string `json:"reason"`
}

// Mover carries out an approved claim at the origins and returns the
// property that the buyer now holds.
type Mover func(ctx context.Context, tx pgx.Tx, a Acquisition, c Claim, h Handover) (ids.ID, error)

// DecideClaim decides a claim. Approval moves the property in the same
// transaction; when the seller's record stands in the way, nothing moves and
// the claim says so until somebody resolves it and approves again.
func DecideClaim(ctx context.Context, tx pgx.Tx, id, reviewer ids.ID, linked []Linked, in ClaimDecision, move Mover, now time.Time) (ClaimCase, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	if len(in.Reason) < 5 || len(in.Reason) > 1000 || len(in.ReasonCode) < 3 || len(in.ReasonCode) > 60 {
		return ClaimCase{}, apperrors.InvalidRequest("A reason and its code are required.")
	}
	a, c, err := lockClaim(ctx, tx, id)
	if err != nil {
		return ClaimCase{}, err
	}
	if err = changedVersion(c.Version, in.Version); err != nil {
		return ClaimCase{}, err
	}
	to := map[string]string{"APPROVE": "APPROVED", "REJECT": "REJECTED", "NEED_EVIDENCE": "EVIDENCE_REQUIRED"}[in.Decision]
	if to == "" {
		return ClaimCase{}, apperrors.InvalidRequest("Decide APPROVE, REJECT or NEED_EVIDENCE.")
	}
	if !slices.Contains([]string{"UNDER_REVIEW", "CONTESTED", "CONFLICT"}, c.State) && (to != "REJECTED" || c.State != "EVIDENCE_REQUIRED") {
		return ClaimCase{}, apperrors.Conflict("INVALID_TRANSITION", "This claim is "+c.State+"; it does not wait for that decision.")
	}
	if c.State == "CONTESTED" && c.DecidedBy != nil && *c.DecidedBy == reviewer {
		return ClaimCase{}, apperrors.PermissionDenied("Another reviewer must decide a contested claim.")
	}
	record := func(state string, code, reason string) error {
		_, err := tx.Exec(ctx, `UPDATE property_operations.property_claims SET reason_code=$2,decision_reason=$3,decided_by=$4,decided_at=$5,missing=CASE WHEN $6='EVIDENCE_REQUIRED' THEN array_append(array_remove(missing,'DOCUMENTS'),'DOCUMENTS') ELSE missing END,expires_at=greatest(expires_at,$7) WHERE id=$1`,
			id, code, reason, reviewer, now, state, now.Add(claimTTL))
		if err != nil {
			return err
		}
		return c.move(ctx, tx, state, in.Decision, platform.DomainAdmin, &reviewer, reason, now)
	}
	if to != "APPROVED" {
		if err = record(to, in.ReasonCode, in.Reason); err != nil {
			return ClaimCase{}, err
		}
		return ClaimForReview(ctx, tx, id)
	}
	need, err := missing(ctx, tx, a)
	if err != nil {
		return ClaimCase{}, err
	}
	if len(need) > 0 || a.State != "OPEN" && a.State != "ATTACHED" {
		return ClaimCase{}, apperrors.Unprocessable("CLAIM_INCOMPLETE", "Finish these first: "+strings.Join(append(need, "purchase "+a.State), ", ")+".")
	}
	if err = c.stands(ctx, tx, linked, now); err != nil {
		return ClaimCase{}, err
	}
	property, err := attach(ctx, tx, a, c, reviewer, move, now)
	var refused *apperrors.Error
	if errors.As(err, &refused) && refused.Status < 500 {
		// The savepoint undid every partial step.
		if err = record("CONFLICT", refused.Code, clipText(in.Reason+" - "+refused.Message, 2000)); err != nil {
			return ClaimCase{}, err
		}
		return ClaimForReview(ctx, tx, id)
	}
	if err != nil {
		return ClaimCase{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.property_claims SET decided_by=$3,attached_property=$2,attached_at=$4,state='ATTACHED' WHERE id=$1`, id, property, reviewer, now); err != nil {
		return ClaimCase{}, err
	}
	if err = record("ATTACHED", in.ReasonCode, in.Reason); err != nil {
		return ClaimCase{}, err
	}
	return ClaimForReview(ctx, tx, id)
}

func clipText(v string, n int) string {
	if len(v) > n {
		return strings.ToValidUTF8(v[:n], "")
	}
	return v
}

func attach(ctx context.Context, tx pgx.Tx, a Acquisition, c Claim, reviewer ids.ID, move Mover, now time.Time) (ids.ID, error) {
	inner, err := tx.Begin(ctx)
	if err != nil {
		return ids.Nil, err
	}
	property, err := attachIn(ctx, inner, a, c, reviewer, move, now)
	if err != nil {
		if e := inner.Rollback(ctx); e != nil {
			return ids.Nil, e
		}
		return ids.Nil, err
	}
	return property, inner.Commit(ctx)
}

func attachIn(ctx context.Context, tx pgx.Tx, a Acquisition, c Claim, reviewer ids.ID, move Mover, now time.Time) (ids.ID, error) {
	list, err := parties(ctx, tx, liveParties, a.ID)
	if err != nil {
		return ids.Nil, err
	}
	h := Handover{Sale: a.SaleID, Property: a.PropertyID, Unit: a.UnitID, Account: c.SourceAccount, Reviewer: reviewer, Joint: len(list) > 1, At: now}
	if c.SourceOrg != nil {
		h.Organisation = *c.SourceOrg
	}
	for _, p := range list {
		h.Parties = append(h.Parties, HandoverParty{ID: p.ID, Name: p.Name, ShareBps: p.ShareBps, Claiming: p.ID == c.Party})
	}
	var documents bool
	if err = tx.QueryRow(ctx, `SELECT documents FROM property_operations.acquisition_consents WHERE id=$1`, c.Consent).Scan(&documents); err != nil {
		return ids.Nil, err
	}
	if documents {
		h.Evidence = a.ReviewEvidence
	}
	first := a.State == "OPEN"
	if !first && (*a.HeldOrigin != "OWNER" || c.Origin != "OWNER") {
		return ids.Nil, apperrors.Conflict("MIXED_HOLDERS", "A person and a company cannot hold one record together here; agree on one holder.")
	}
	var canonical *ids.ID
	if first && a.UnitID == nil {
		err = tx.QueryRow(ctx, `SELECT property_id FROM property_operations.property_origins WHERE origin=$1 AND source_property_id=$2 FOR UPDATE`, a.Origin(), a.PropertyID).Scan(&canonical)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return ids.Nil, err
		}
	}
	property, err := move(ctx, tx, a, c, h)
	if err != nil || !first {
		return property, err
	}
	if canonical != nil {
		if _, err = tx.Exec(ctx, `UPDATE property_operations.property_workspace_grants SET state='REVOKED' WHERE property_id=$1 AND state='ACTIVE'`, *canonical); err != nil {
			return property, err
		}
	}
	if a.UnitID == nil && a.Source == string(platform.DomainBusinessOperations) {
		if err = Transferred(ctx, tx, Property{platform.DomainBusinessOperations, a.PropertyID}, now); err != nil {
			return property, err
		}
	}
	if c.Origin != a.Origin() || property != a.PropertyID {
		relation := "CONTINUES"
		if a.UnitID != nil {
			relation = "SPLIT_FROM"
		}
		if _, err = tx.Exec(ctx, `INSERT INTO property_operations.property_lineage(id,from_origin,from_property,from_unit,to_origin,to_property,relation,claim_id,effective_at,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			ids.New(), a.Origin(), a.PropertyID, a.UnitID, c.Origin, property, relation, c.ID, a.ClosedAt, now); err != nil {
			return property, err
		}
		if canonical != nil {
			if _, err = tx.Exec(ctx, `INSERT INTO property_operations.property_origins(origin,source_property_id,property_id) VALUES($1,$2,$3)`, c.Origin, property, *canonical); err != nil {
				return property, err
			}
		}
	}
	_, err = tx.Exec(ctx, `UPDATE property_operations.acquisitions SET state='ATTACHED',held_origin=$2,held_property=$3,released_at=$4 WHERE id=$1`, a.ID, c.Origin, property, now)
	return property, err
}

// ExpireClaims ends claims that waited too long for the buyer.
func ExpireClaims(ctx context.Context, tx pgx.Tx, limit int, now time.Time) error {
	due, err := claims(ctx, tx, `WHERE state IN ('REQUESTED','EVIDENCE_REQUIRED') AND expires_at<=$1 ORDER BY acquisition_id,id LIMIT $2`, now, limit)
	if err != nil {
		return err
	}
	for _, d := range due {
		_, c, err := lockClaim(ctx, tx, d.ID)
		if err != nil {
			return err
		}
		if c.Version != d.Version {
			continue
		}
		if err = c.move(ctx, tx, "EXPIRED", "EXPIRED", platform.DomainPropertyOperations, nil, "The claim waited too long.", now); err != nil {
			return err
		}
	}
	return nil
}
