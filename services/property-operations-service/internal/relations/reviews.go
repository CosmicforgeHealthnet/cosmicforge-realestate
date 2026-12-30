package relations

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
)

// Review is a customer's word about a deal that took place.
type Review struct {
	ID             ids.ID     `json:"id"`
	Source         string     `json:"source_domain"`
	Kind           string     `json:"kind"`
	RecordID       ids.ID     `json:"record_id"`
	ListingID      *ids.ID    `json:"listing_id"`
	Property       ids.ID     `json:"property_id"`
	Overall        int        `json:"overall"`
	Accuracy       *int       `json:"accuracy"`
	Communication  *int       `json:"communication"`
	Cleanliness    *int       `json:"cleanliness"`
	Maintenance    *int       `json:"maintenance"`
	Safety         *int       `json:"safety"`
	Value          *int       `json:"value"`
	Service        *int       `json:"service"`
	Body           string     `json:"body"`
	Benefit        string     `json:"benefit"`
	State          string     `json:"state"`
	Response       string     `json:"response"`
	RespondedAt    *time.Time `json:"responded_at"`
	Challenge      string     `json:"challenge"`
	ChallengeNote  string     `json:"challenge_note"`
	DecisionReason string     `json:"decision_reason"`
	Appeal         string     `json:"appeal"`
	CanAppeal      bool       `json:"can_appeal"`
	Version        int64      `json:"version"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

const reviewFields = `v.id,v.source_domain,v.kind,v.record_id,v.listing_id,v.property_id,v.overall,v.accuracy,v.communication,v.cleanliness,v.maintenance,v.safety,v.value,v.service,v.body,v.benefit,v.state,v.response,v.responded_at,v.challenge,v.challenge_note,v.decision_reason,v.appeal,v.state='REMOVED' AND NOT v.appeal_closed,v.version,v.created_at,v.updated_at`

// PublicReview is what everybody reads. It names neither the customer nor
// what the parties told the platform.
type PublicReview struct {
	ID            ids.ID     `json:"id"`
	Deal          string     `json:"deal"`
	Overall       int        `json:"overall"`
	Accuracy      *int       `json:"accuracy"`
	Communication *int       `json:"communication"`
	Cleanliness   *int       `json:"cleanliness"`
	Maintenance   *int       `json:"maintenance"`
	Safety        *int       `json:"safety"`
	Value         *int       `json:"value"`
	Service       *int       `json:"service"`
	Body          string     `json:"body"`
	Benefit       string     `json:"benefit"`
	Challenged    bool       `json:"challenged"`
	Response      string     `json:"response"`
	RespondedAt   *time.Time `json:"responded_at"`
	CreatedAt     time.Time  `json:"created_at"`
}

// Score adds the visible reviews of a place up.
type Score struct {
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

// PlaceReviews is a page of what customers say about one place.
type PlaceReviews struct {
	Score Score          `json:"score"`
	Items []PublicReview `json:"items"`
	Next  *ids.ID        `json:"next_before"`
}

// done are the deals that took place, by kind and state.
const done = `((d.kind='viewing' AND d.state IN ('COMPLETED','ATTENDED')) OR (d.kind='tenancy' AND d.state IN ('ACTIVE','RENEWAL_PENDING','TERMINATION_PENDING','MOVE_OUT_PENDING','NOTICE_GIVEN','ENDED','TERMINATED'))
 OR (d.kind='shortlet' AND d.state IN ('CHECKED_OUT','COMPLETED')) OR (d.kind IN ('sale','sale_transaction','land_transaction') AND d.state='COMPLETED') OR (d.kind='development_allocation' AND d.state='HANDED_OVER'))`

// ReviewInput is what the customer says. Benefit tells readers what the
// customer received for writing, if anything; nothing depends on the rating.
type ReviewInput struct {
	Source        string `json:"source_domain"`
	Kind          string `json:"kind"`
	Record        ids.ID `json:"record_id"`
	Overall       int    `json:"overall"`
	Accuracy      *int   `json:"accuracy"`
	Communication *int   `json:"communication"`
	Cleanliness   *int   `json:"cleanliness"`
	Maintenance   *int   `json:"maintenance"`
	Safety        *int   `json:"safety"`
	Value         *int   `json:"value"`
	Service       *int   `json:"service"`
	Body          string `json:"body"`
	Benefit       string `json:"benefit"`
}

// Write publishes a review of a deal that took place, once.
func Write(ctx context.Context, tx pgx.Tx, who ids.ID, in ReviewInput, now time.Time) (Review, error) {
	in.Body, in.Benefit = strings.TrimSpace(in.Body), strings.TrimSpace(in.Benefit)
	for _, n := range []*int{&in.Overall, in.Accuracy, in.Communication, in.Cleanliness, in.Maintenance, in.Safety, in.Value, in.Service} {
		if n != nil && (*n < 1 || *n > 5) {
			return Review{}, apperrors.InvalidRequest("Rate from 1 to 5.")
		}
	}
	if len(in.Body) > 4000 || len(in.Benefit) > 300 {
		return Review{}, apperrors.InvalidRequest("Write up to 4000 characters.")
	}
	if mail.MatchString(in.Body) || phone.MatchString(in.Body) {
		return Review{}, apperrors.InvalidRequest("Leave phone numbers and email addresses out: everybody can read a review.")
	}
	var listing, property *ids.ID
	var took bool
	err := tx.QueryRow(ctx, `SELECT d.listing_id,d.property_id,`+done+` FROM property_operations.deal_customer_records($1) d WHERE d.source_domain=$2 AND d.kind=$3 AND d.id=$4`, who, in.Source, in.Kind, in.Record).Scan(&listing, &property, &took)
	if errors.Is(err, pgx.ErrNoRows) {
		return Review{}, apperrors.NotFound("RECORD_NOT_FOUND", "You have no such record with an owner or a company.")
	}
	if err != nil {
		return Review{}, err
	}
	if !took || property == nil {
		return Review{}, apperrors.Conflict("NOTHING_TO_REVIEW", "Review a viewing, a stay, a tenancy or a purchase after it took place.")
	}
	id := ids.New()
	_, err = tx.Exec(ctx, `INSERT INTO property_operations.place_reviews(id,customer_id,source_domain,kind,record_id,listing_id,property_id,overall,accuracy,communication,cleanliness,maintenance,safety,value,service,body,benefit,created_at,updated_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$18)`, id, who, in.Source, in.Kind, in.Record, listing, *property, in.Overall, in.Accuracy, in.Communication, in.Cleanliness, in.Maintenance, in.Safety, in.Value, in.Service, in.Body, in.Benefit, now)
	if database.IsUniqueViolation(err, "place_reviews_customer_id_source_domain_kind_record_id_key") {
		return Review{}, apperrors.Conflict("REVIEW_EXISTS", "You reviewed this already.")
	}
	if err == nil {
		err = step(ctx, tx, id, Customer, who, "WRITTEN", "", now)
	}
	if err != nil {
		return Review{}, err
	}
	return review(ctx, tx, `v.id=$1`, id)
}

func step(ctx context.Context, tx pgx.Tx, id ids.ID, role string, who ids.ID, action, note string, now time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO property_operations.place_review_events(id,review_id,actor_role,actor_id,action,note,created_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, ids.New(), id, role, who, action, note, now)
	return err
}

var errNoReview = apperrors.NotFound("REVIEW_NOT_FOUND", "There is no such review.")

func review(ctx context.Context, q database.Querier, where string, args ...any) (Review, error) {
	list, err := all[Review](ctx, q, `SELECT `+reviewFields+` FROM property_operations.place_reviews v WHERE `+where, args...)
	if err == nil && len(list) == 0 {
		err = errNoReview
	}
	if err != nil {
		return Review{}, err
	}
	return list[0], nil
}

// Written are the reviews of one customer, also the removed ones.
func Written(ctx context.Context, q database.Querier, who ids.ID) ([]Review, error) {
	return all[Review](ctx, q, `SELECT `+reviewFields+` FROM property_operations.place_reviews v WHERE v.customer_id=$1 ORDER BY v.id DESC LIMIT 200`, who)
}

// About reads the visible reviews of one place.
func About(ctx context.Context, q database.Querier, source string, property ids.ID, before *ids.ID, limit int) (PlaceReviews, error) {
	var out PlaceReviews
	scores, err := all[Score](ctx, q, `SELECT count(*),avg(overall)::float8,avg(accuracy)::float8,avg(communication)::float8,avg(cleanliness)::float8,avg(maintenance)::float8,avg(safety)::float8,avg(value)::float8,avg(service)::float8
 FROM property_operations.place_reviews WHERE source_domain=$1 AND property_id=$2 AND state IN ('PUBLISHED','CHALLENGED')`, source, property)
	if err != nil {
		return out, err
	}
	out.Score = scores[0]
	out.Items, err = all[PublicReview](ctx, q, `SELECT id,kind,overall,accuracy,communication,cleanliness,maintenance,safety,value,service,body,benefit,state='CHALLENGED',response,responded_at,created_at FROM property_operations.place_reviews
 WHERE source_domain=$1 AND property_id=$2 AND state IN ('PUBLISHED','CHALLENGED') AND ($3::uuid IS NULL OR id<$3) ORDER BY id DESC LIMIT $4`, source, property, before, limit+1)
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = &out.Items[limit-1].ID
	}
	return out, err
}

const holds = `EXISTS (SELECT FROM property_operations.place_holder(v.source_domain,v.property_id) h WHERE h.account_id=$1 OR h.organisation_id=$2)`

// HeldReviews are the reviews of a place its holder may answer.
func HeldReviews(ctx context.Context, q database.Querier, p Party, property ids.ID) ([]Review, error) {
	return all[Review](ctx, q, `SELECT `+reviewFields+` FROM property_operations.place_reviews v WHERE `+holds+` AND v.property_id=$3 ORDER BY v.id DESC LIMIT 200`, p.Account, p.Org, property)
}

// HeldReview finds one of them; the caller needs its place to check a right.
func HeldReview(ctx context.Context, q database.Querier, p Party, id ids.ID) (Review, error) {
	return review(ctx, q, holds+` AND v.id=$3`, p.Account, p.Org, id)
}

// Reply is the holder's public answer or challenge.
type Reply struct {
	Version int64  `json:"version"`
	Action  string `json:"action"`
	Reason  string `json:"reason"`
	Text    string `json:"text"`
}

// Answer lets the holder respond in public once, or challenge a review with
// the platform. A challenge hides nothing: only the platform removes.
func Answer(ctx context.Context, tx pgx.Tx, p Party, id ids.ID, in Reply, now time.Time) (Review, error) {
	in.Text = strings.TrimSpace(in.Text)
	if len(in.Text) < 3 || len(in.Text) > 2000 {
		return Review{}, apperrors.InvalidRequest("Write between 3 and 2000 characters.")
	}
	if _, err := HeldReview(ctx, tx, p, id); err != nil {
		return Review{}, err
	}
	var sql string
	switch in.Action {
	case "RESPOND":
		if mail.MatchString(in.Text) || phone.MatchString(in.Text) {
			return Review{}, apperrors.InvalidRequest("Leave phone numbers and email addresses out: everybody can read a response.")
		}
		sql, in.Reason = `response=$3,responded_at=$4 WHERE id=$1 AND version=$2 AND response='' AND state IN ('PUBLISHED','CHALLENGED') AND $5=''`, ""
	case "CHALLENGE":
		if !slices.Contains([]string{"FACTUALLY_WRONG", "NOT_THIS_PLACE", "ABUSIVE", "PRIVATE_DATA", "FRAUDULENT"}, in.Reason) {
			return Review{}, apperrors.InvalidRequest("Say why: FACTUALLY_WRONG, NOT_THIS_PLACE, ABUSIVE, PRIVATE_DATA or FRAUDULENT. A low rating alone is no reason.")
		}
		sql = `state='CHALLENGED',challenge_note=$3,challenged_at=$4,challenge=$5 WHERE id=$1 AND version=$2 AND state='PUBLISHED' AND challenge=''`
	default:
		return Review{}, apperrors.InvalidRequest("RESPOND or CHALLENGE.")
	}
	tag, err := tx.Exec(ctx, `UPDATE property_operations.place_reviews SET version=version+1,updated_at=$4,`+sql, id, in.Version, in.Text, now, in.Reason)
	if err == nil && tag.RowsAffected() == 0 {
		err = apperrors.Conflict("REVIEW_CHANGED", "The review changed, or you did this already.")
	}
	if err == nil {
		err = step(ctx, tx, id, Holder, p.Actor, in.Action, in.Text, now)
	}
	if err != nil {
		return Review{}, err
	}
	return review(ctx, tx, `v.id=$1`, id)
}

// AppealInput asks for a second look at a removal.
type AppealInput struct {
	Version   int64  `json:"version"`
	Statement string `json:"statement"`
}

// AppealReview is the customer's appeal against the removal, once.
func AppealReview(ctx context.Context, tx pgx.Tx, id, who ids.ID, in AppealInput, now time.Time) (Review, error) {
	in.Statement = strings.TrimSpace(in.Statement)
	if len(in.Statement) < 10 || len(in.Statement) > 2000 {
		return Review{}, apperrors.InvalidRequest("Explain in 10 to 2000 characters.")
	}
	if _, err := review(ctx, tx, `v.id=$1 AND v.customer_id=$2`, id, who); err != nil {
		return Review{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE property_operations.place_reviews SET state='APPEALED',appeal=$4,version=version+1,updated_at=$5 WHERE id=$1 AND customer_id=$2 AND version=$3 AND state='REMOVED' AND NOT appeal_closed`, id, who, in.Version, in.Statement, now)
	if err == nil && tag.RowsAffected() == 0 {
		err = apperrors.Conflict("REVIEW_CHANGED", "Only a removed review can be appealed, once.")
	}
	if err == nil {
		err = step(ctx, tx, id, Customer, who, "APPEALED", in.Statement, now)
	}
	if err != nil {
		return Review{}, err
	}
	return review(ctx, tx, `v.id=$1`, id)
}

// Queue is what the platform must decide, oldest first.
func Queue(ctx context.Context, q database.Querier, state string, after *ids.ID, limit int) ([]Review, error) {
	return all[Review](ctx, q, `SELECT `+reviewFields+` FROM property_operations.place_reviews v WHERE v.state=$1 AND ($2::uuid IS NULL OR v.id>$2) ORDER BY v.id LIMIT $3`, state, after, limit)
}

// Moderation is the platform's decision.
type Moderation struct {
	Version  int64  `json:"version"`
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

// Decide keeps or removes a challenged review, and settles an appeal by
// another person than the one who removed it.
func Decide(ctx context.Context, tx pgx.Tx, id, by ids.ID, in Moderation, now time.Time) (Review, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Decision != "KEEP" && in.Decision != "REMOVE" || len(in.Reason) < 10 || len(in.Reason) > 2000 {
		return Review{}, apperrors.InvalidRequest("Decide KEEP or REMOVE and explain it in 10 to 2000 characters.")
	}
	var state string
	var version int64
	var first *ids.ID
	err := tx.QueryRow(ctx, `SELECT state,version,decided_by FROM property_operations.place_reviews WHERE id=$1 FOR UPDATE`, id).Scan(&state, &version, &first)
	if errors.Is(err, pgx.ErrNoRows) {
		return Review{}, errNoReview
	}
	if err != nil {
		return Review{}, err
	}
	if version != in.Version || state != "CHALLENGED" && state != "APPEALED" {
		return Review{}, apperrors.Conflict("REVIEW_CHANGED", "Read the review again before you decide.")
	}
	if state == "APPEALED" && first != nil && *first == by {
		return Review{}, apperrors.PermissionDenied("Another person decides the appeal.")
	}
	to := map[string]string{"KEEP": "PUBLISHED", "REMOVE": "REMOVED"}[in.Decision]
	if _, err = tx.Exec(ctx, `UPDATE property_operations.place_reviews SET state=$2,decision_reason=$3,decided_by=$4,decided_at=$5,appeal_closed=appeal_closed OR state='APPEALED',version=version+1,updated_at=$5 WHERE id=$1`, id, to, in.Reason, by, now); err != nil {
		return Review{}, err
	}
	if err = step(ctx, tx, id, "PLATFORM", by, in.Decision, in.Reason, now); err != nil {
		return Review{}, err
	}
	return review(ctx, tx, `v.id=$1`, id)
}

// ReviewCustomer names who wrote a review.
func ReviewCustomer(ctx context.Context, q database.Querier, id ids.ID) (who ids.ID, err error) {
	err = q.QueryRow(ctx, `SELECT customer_id FROM property_operations.place_reviews WHERE id=$1`, id).Scan(&who)
	return who, err
}
