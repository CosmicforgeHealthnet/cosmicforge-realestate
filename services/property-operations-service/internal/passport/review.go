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

// ReviewNotice goes with every clearance that anybody outside reads.
const ReviewNotice = "A reviewer of the platform read the documents named here. This is not a registry search, a guarantee of title or legal advice."

// ReviewCheck is one thing the reviewer looked at, and how.
type ReviewCheck struct {
	Code      string `json:"code"`
	Outcome   string `json:"outcome"`
	Method    string `json:"method"`
	Reference string `json:"reference,omitempty"`
	Note      string `json:"note,omitempty"`
}

var (
	reviewCodes    = []string{"HOLDER_IDENTITY", "AUTHORITY_TO_OFFER", "TITLE_DOCUMENT", "DUPLICATES_AND_CONFLICTS", "ENCUMBRANCES", "PLANNING_AND_USE", "BOUNDARY", "CONTENT_ACCURACY"}
	reviewNeeded   = []string{"HOLDER_IDENTITY", "AUTHORITY_TO_OFFER", "TITLE_DOCUMENT", "DUPLICATES_AND_CONFLICTS"}
	reviewOutcomes = []string{"SATISFIED", "CONCERN", "NOT_APPLICABLE", "NOT_CHECKED"}
	reviewMethods  = []string{"DOCUMENT_REVIEW", "IDENTITY_RECORD", "PROFESSIONAL_REPORT", "REGISTRY_EXTRACT_SUPPLIED", "PLATFORM_RECORDS", "NONE"}
	reviewUses     = []string{"RENT", "SALE", "SHORT_LET", "LEASE", "OFF_PLAN"}
)

// Signal is a match that the reviewer must explain.
type Signal struct {
	Code       string `json:"code"`
	Source     string `json:"other_source"`
	PropertyID ids.ID `json:"other_property"`
}

// Review is one legal review of a property.
type Review struct {
	ID          ids.ID        `json:"id"`
	Source      string        `json:"source_domain"`
	PropertyID  ids.ID        `json:"property_id"`
	HolderID    ids.ID        `json:"holder_id"`
	HolderOrg   *ids.ID       `json:"holder_org"`
	State       string        `json:"state"`
	IntendedUse string        `json:"intended_use"`
	Evidence    []ids.ID      `json:"evidence"`
	Note        string        `json:"note"`
	Signals     []Signal      `json:"signals"`
	Checks      []ReviewCheck `json:"checks"`
	Limitations string        `json:"limitations"`
	Reason      string        `json:"reason"`
	DecidedBy   *ids.ID       `json:"decided_by"`
	DecidedAt   *time.Time    `json:"decided_at"`
	ValidUntil  *time.Time    `json:"valid_until"`
	Version     int64         `json:"version"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

const reviewFields = `id,source_domain,property_id,holder_id,holder_org,state,intended_use,evidence,note,signals,checks,limitations,reason,decided_by,decided_at,valid_until,version,created_at,updated_at`

// ForHolder hides who decided and what other holders' records matched.
func (r Review) ForHolder() Review {
	r.DecidedBy, r.HolderOrg = nil, nil
	for i := range r.Signals {
		r.Signals[i] = Signal{Code: r.Signals[i].Code}
	}
	return r
}

// Clearance is what the public may read about a cleared property.
type Clearance struct {
	Kind        string        `json:"kind"`
	ReviewedAt  time.Time     `json:"reviewed_at"`
	ValidUntil  time.Time     `json:"valid_until"`
	IntendedUse string        `json:"intended_use"`
	Checks      []ReviewCheck `json:"checks"`
	Limitations string        `json:"limitations"`
	Notice      string        `json:"notice"`
}

func reviews(ctx context.Context, q database.Querier, where string, args ...any) ([]Review, error) {
	rows, err := q.Query(ctx, `SELECT `+reviewFields+` FROM property_operations.legal_reviews `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Review])
}

// LegalReview is the clearance in force, or nil.
func LegalReview(ctx context.Context, q database.Querier, p Property, now time.Time) (*Clearance, error) {
	if ok, err := Installed(ctx, q); err != nil || !ok {
		return nil, err
	}
	list, err := reviews(ctx, q, `WHERE source_domain=$1 AND property_id=$2 AND state='CLEARED' AND valid_until>$3`, p.Source, p.ID, now)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	r := list[0]
	out := &Clearance{Kind: "PLATFORM_LEGAL_REVIEW", ReviewedAt: *r.DecidedAt, ValidUntil: *r.ValidUntil, IntendedUse: r.IntendedUse, Limitations: r.Limitations, Notice: ReviewNotice}
	for _, c := range r.Checks {
		out.Checks = append(out.Checks, ReviewCheck{Code: c.Code, Outcome: c.Outcome, Method: c.Method})
	}
	return out, nil
}

// SetRule writes the deployment's rule. A rule that becomes stricter gives
// live listings until grace ends.
func SetRule(ctx context.Context, q database.Querier, required bool, grace time.Duration, now time.Time) error {
	_, err := q.Exec(ctx, `INSERT INTO property_operations.publication_rules AS r VALUES(true,$1,$2,$3) ON CONFLICT (only_row) DO UPDATE SET legal_review_required=excluded.legal_review_required,
 applies_to_live_from=CASE WHEN r.legal_review_required THEN r.applies_to_live_from ELSE excluded.applies_to_live_from END,updated_at=excluded.updated_at WHERE r.legal_review_required<>excluded.legal_review_required`, required, now.Add(grace), now)
	return err
}

// ReviewInput asks for a review, or answers the reviewer.
type ReviewInput struct {
	IntendedUse string   `json:"intended_use"`
	Evidence    []ids.ID `json:"evidence"`
	Note        string   `json:"note"`
}

func validFiles(list []ids.ID) bool {
	return len(list) <= 20 && !slices.ContainsFunc(list, func(id ids.ID) bool { return id.ValidateV7() != nil })
}

// RequestReview opens a review or adds what the reviewer asked for. A
// clearance stays in force while its renewal is looked at.
func RequestReview(ctx context.Context, tx pgx.Tx, h Holder, in ReviewInput, now time.Time) (Review, error) {
	in.Note = strings.TrimSpace(in.Note)
	if !slices.Contains(reviewUses, in.IntendedUse) || len(in.Evidence) == 0 || !validFiles(in.Evidence) || len(in.Note) > 2000 {
		return Review{}, apperrors.InvalidRequest("Name the intended use and attach between one and 20 documents.")
	}
	signals, err := Signals(ctx, tx, h.Property)
	if err != nil {
		return Review{}, err
	}
	var org *ids.ID
	if !h.Org.IsZero() {
		org = &h.Org
	}
	open, err := reviews(ctx, tx, `WHERE source_domain=$1 AND property_id=$2 AND state IN ('REQUESTED','INFORMATION_NEEDED') FOR UPDATE`, h.Source, h.ID)
	if err != nil {
		return Review{}, err
	}
	var out Review
	from, action := "", "REQUESTED"
	if len(open) > 0 {
		out, from, action = open[0], open[0].State, "INFORMATION_ADDED"
		if from == "REQUESTED" {
			return Review{}, apperrors.Conflict("REVIEW_ALREADY_OPEN", "The legal team is already looking at this property.")
		}
		for _, f := range in.Evidence {
			if !slices.Contains(out.Evidence, f) {
				out.Evidence = append(out.Evidence, f)
			}
		}
		if len(out.Evidence) > 20 {
			return Review{}, apperrors.InvalidRequest("A review holds at most 20 documents.")
		}
		_, err = tx.Exec(ctx, `UPDATE property_operations.legal_reviews SET state='REQUESTED',intended_use=$2,evidence=$3,note=$4,signals=$5,version=version+1,updated_at=$6 WHERE id=$1`, out.ID, in.IntendedUse, out.Evidence, in.Note, signals, now)
	} else {
		out.ID = ids.New()
		_, err = tx.Exec(ctx, `INSERT INTO property_operations.legal_reviews(id,source_domain,property_id,holder_id,holder_org,state,intended_use,evidence,note,signals,created_at,updated_at) VALUES($1,$2,$3,$4,$5,'REQUESTED',$6,$7,$8,$9,$10,$10)`,
			out.ID, h.Source, h.ID, h.Actor, org, in.IntendedUse, in.Evidence, in.Note, signals, now)
		if database.IsUniqueViolation(err, "legal_reviews_open") {
			return out, apperrors.Conflict("REVIEW_ALREADY_OPEN", "The legal team is already looking at this property.")
		}
	}
	if err != nil {
		return out, err
	}
	if err = findings(ctx, tx, h.Property, signals, now); err != nil {
		return out, err
	}
	if err = reviewEvent(ctx, tx, out.ID, action, from, "REQUESTED", h.Source, h.Actor, "Asked by the holder", now); err != nil {
		return out, err
	}
	list, err := reviews(ctx, tx, `WHERE id=$1`, out.ID)
	if err != nil || len(list) == 0 {
		return out, errors.Join(err, pgx.ErrNoRows)
	}
	return list[0], nil
}

func reviewEvent(ctx context.Context, tx pgx.Tx, review ids.ID, action, from, to string, domain platform.Domain, actor ids.ID, reason string, now time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO property_operations.legal_review_events(id,review_id,action,from_state,to_state,actor_domain,actor_id,reason,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, ids.New(), review, action, from, to, domain, actor, reason, now)
	return err
}

// Reviews are the reviews of one property, newest first.
func Reviews(ctx context.Context, q database.Querier, p Property) ([]Review, error) {
	list, err := reviews(ctx, q, `WHERE source_domain=$1 AND property_id=$2 ORDER BY created_at DESC,id DESC LIMIT 50`, p.Source, p.ID)
	for i := range list {
		list[i] = list[i].ForHolder()
	}
	return append([]Review{}, list...), err
}

// ReviewQueue is the reviewer's list, oldest first.
func ReviewQueue(ctx context.Context, q database.Querier, state string, after ids.ID, limit int) ([]Review, error) {
	list, err := reviews(ctx, q, `WHERE state=$1 AND ($2::uuid IS NULL OR (created_at,id)>(SELECT created_at,id FROM property_operations.legal_reviews WHERE id=$2)) ORDER BY created_at,id LIMIT $3`, state, optional(after), limit)
	return append([]Review{}, list...), err
}

func optional(id ids.ID) *ids.ID {
	if id.IsZero() {
		return nil
	}
	return &id
}

// ReviewByID is one review as the reviewer sees it.
func ReviewByID(ctx context.Context, q database.Querier, id ids.ID) (Review, error) {
	list, err := reviews(ctx, q, `WHERE id=$1`, id)
	if err != nil {
		return Review{}, err
	}
	if len(list) == 0 {
		return Review{}, apperrors.NotFound("LEGAL_REVIEW_NOT_FOUND", "This legal review does not exist.")
	}
	return list[0], nil
}

// ReviewDecision is what the legal reviewer decides.
type ReviewDecision struct {
	Version     int64         `json:"version"`
	Decision    string        `json:"decision"`
	Checks      []ReviewCheck `json:"checks"`
	Limitations string        `json:"limitations"`
	ValidUntil  *time.Time    `json:"valid_until"`
	Reason      string        `json:"reason"`
}

func (in ReviewDecision) valid(signals int, now time.Time) error {
	seen := map[string]ReviewCheck{}
	for _, c := range in.Checks {
		if !slices.Contains(reviewCodes, c.Code) || !slices.Contains(reviewOutcomes, c.Outcome) || !slices.Contains(reviewMethods, c.Method) || seen[c.Code].Code != "" || len(c.Reference) > 200 || len(c.Note) > 1000 ||
			c.Outcome == "SATISFIED" && c.Method == "NONE" {
			return apperrors.InvalidRequest("Each check needs a known code, an outcome and how it was checked, once.")
		}
		seen[c.Code] = c
	}
	if len(strings.TrimSpace(in.Reason)) < 5 || len(in.Reason) > 1000 || len(in.Limitations) > 2000 {
		return apperrors.InvalidRequest("A reason is required.")
	}
	if in.Decision != "CLEAR" {
		return nil
	}
	for _, code := range reviewNeeded {
		if seen[code].Outcome != "SATISFIED" {
			return apperrors.Unprocessable("REVIEW_INCOMPLETE", "A clearance needs identity, authority, title and duplicate checks that were satisfied.")
		}
	}
	for _, c := range in.Checks {
		if c.Outcome == "CONCERN" && len(strings.TrimSpace(in.Limitations)) < 10 {
			return apperrors.Unprocessable("LIMITATION_REQUIRED", "Say in the limitations what the concern means for a customer.")
		}
	}
	if signals > 0 && len(strings.TrimSpace(seen["DUPLICATES_AND_CONFLICTS"].Note)) < 10 {
		return apperrors.Unprocessable("SIGNALS_UNEXPLAINED", "Explain why the matches found do not stand in the way.")
	}
	if in.ValidUntil == nil || !in.ValidUntil.After(now) || in.ValidUntil.After(now.AddDate(1, 0, 1)) {
		return apperrors.InvalidRequest("A clearance lasts at most one year.")
	}
	return nil
}

// DecideReview records the reviewer's decision.
func DecideReview(ctx context.Context, tx pgx.Tx, id, reviewer ids.ID, in ReviewDecision, now time.Time) (Review, error) {
	list, err := reviews(ctx, tx, `WHERE id=$1 FOR UPDATE`, id)
	if err != nil {
		return Review{}, err
	}
	if len(list) == 0 {
		return Review{}, apperrors.NotFound("LEGAL_REVIEW_NOT_FOUND", "This legal review does not exist.")
	}
	r := list[0]
	if r.Version != in.Version {
		return r, apperrors.Conflict("VERSION_CONFLICT", "The review changed. Read it again.")
	}
	to := map[string]string{"CLEAR": "CLEARED", "REFUSE": "REFUSED", "NEED_INFORMATION": "INFORMATION_NEEDED", "REVOKE": "REVOKED"}[in.Decision]
	if to == "" {
		return r, apperrors.InvalidRequest("Decide CLEAR, REFUSE, NEED_INFORMATION or REVOKE.")
	}
	if to == "REVOKED" && r.State != "CLEARED" || to != "REVOKED" && r.State != "REQUESTED" {
		return r, apperrors.Conflict("INVALID_TRANSITION", "This review cannot take that decision now.")
	}
	if to == "CLEARED" {
		// Look again: a match may have appeared while the case waited.
		if r.Signals, err = Signals(ctx, tx, Property{platform.Domain(r.Source), r.PropertyID}); err != nil {
			return r, err
		}
	}
	if err = in.valid(len(r.Signals), now); err != nil {
		return r, err
	}
	if to == "CLEARED" {
		var held bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM property_operations.risk_cases WHERE source_domain=$1 AND property_id=$2 AND held)`, r.Source, r.PropertyID).Scan(&held); err != nil {
			return r, err
		}
		if held {
			return r, apperrors.Conflict("PROPERTY_HELD", "Decide the case that holds this property first.")
		}
		if _, err = tx.Exec(ctx, `UPDATE property_operations.legal_reviews SET state='REPLACED',version=version+1,updated_at=$3 WHERE source_domain=$1 AND property_id=$2 AND state='CLEARED'`, r.Source, r.PropertyID, now); err != nil {
			return r, err
		}
	}
	checks, until := in.Checks, in.ValidUntil
	if to == "REVOKED" {
		checks, until, in.Limitations = r.Checks, r.ValidUntil, r.Limitations
	} else if to != "CLEARED" {
		until = nil
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.legal_reviews SET state=$2,signals=$3,checks=$4,limitations=$5,reason=$6,decided_by=$7,decided_at=CASE WHEN $2='REVOKED' THEN decided_at ELSE $8 END,valid_until=$9,version=version+1,updated_at=$8 WHERE id=$1`,
		id, to, append([]Signal{}, r.Signals...), append([]ReviewCheck{}, checks...), in.Limitations, in.Reason, reviewer, now, until); err != nil {
		return r, err
	}
	if err = reviewEvent(ctx, tx, id, in.Decision, r.State, to, platform.DomainAdmin, reviewer, in.Reason, now); err != nil {
		return r, err
	}
	return ReviewByID(ctx, tx, id)
}

// endReviews closes the reviews of a holder who gave the property away.
func endReviews(ctx context.Context, tx pgx.Tx, p Property, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE property_operations.legal_reviews SET state='REPLACED',reason='The property changed hands',version=version+1,updated_at=$3 WHERE source_domain=$1 AND property_id=$2 AND state IN ('CLEARED','REQUESTED','INFORMATION_NEEDED')`, p.Source, p.ID, now)
	return err
}
