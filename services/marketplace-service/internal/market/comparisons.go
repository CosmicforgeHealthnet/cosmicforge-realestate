package market

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Comparison is a person's own list of places side by side.
type Comparison struct {
	ID         ids.ID    `json:"id"`
	Title      string    `json:"title"`
	Properties []ids.ID  `json:"property_ids"`
	Version    int64     `json:"version"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

const comparisonFields = `id,title,properties,version,created_at,updated_at`

// ComparisonInput names one to six places.
type ComparisonInput struct {
	Title      string   `json:"title" schema:"required,max=120"`
	Properties []ids.ID `json:"property_ids" schema:"required,items=6"`
	Version    int64    `json:"version"`
}

func (s *Service) checkComparison(ctx context.Context, tx pgx.Tx, in *ComparisonInput) error {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || len(in.Title) > 120 || len(in.Properties) < 1 || len(in.Properties) > 6 {
		return apperrors.InvalidRequest("Give the comparison a title and one to six places.")
	}
	for i, id := range in.Properties {
		if slices.Contains(in.Properties[:i], id) {
			return bad("property_ids", "Name each place once.")
		}
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM market_properties WHERE id=ANY($1)`, in.Properties).Scan(&n); err != nil {
		return err
	}
	if n != len(in.Properties) {
		return apperrors.NotFound("PROPERTY_NOT_FOUND", "One of these places is not on Marketplace.")
	}
	return nil
}

func (s *Service) comparisons(w http.ResponseWriter, r *http.Request) {
	private(w)
	rows, err := s.RT.Pool.Query(r.Context(), `SELECT `+comparisonFields+` FROM market_comparisons WHERE account_id=$1 ORDER BY id DESC`, domainkit.ActorID(r.Context()))
	out := []Comparison{}
	if err == nil {
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Comparison])
	}
	if out == nil {
		out = []Comparison{}
	}
	s.reply(w, r, map[string]any{"items": out}, err)
}

func (s *Service) createComparison(w http.ResponseWriter, r *http.Request) {
	var in ComparisonInput
	s.RT.Command(w, r, "market.comparison.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if err := s.checkComparison(ctx, tx, &in); err != nil {
			return domainkit.Change{}, err
		}
		account := domainkit.ActorID(ctx)
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM market_comparisons WHERE account_id=$1`, account).Scan(&n); err != nil {
			return domainkit.Change{}, err
		}
		if n >= 50 {
			return domainkit.Change{}, apperrors.Conflict("LIST_FULL", "Delete a comparison before you add another.")
		}
		rows, err := tx.Query(ctx, `INSERT INTO market_comparisons(id,account_id,title,properties) VALUES($1,$2,$3,$4) RETURNING `+comparisonFields, ids.New(), account, in.Title, in.Properties)
		if err != nil {
			return domainkit.Change{}, err
		}
		out, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Comparison])
		return domainkit.Change{Status: http.StatusCreated, Body: out, Audit: &audit.Event{Action: "market.comparison.created", TargetType: "comparison", TargetID: out.ID}}, err
	})
}

func (s *Service) changeComparison(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in ComparisonInput
	s.RT.Command(w, r, "market.comparison.change", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if err := s.checkComparison(ctx, tx, &in); err != nil {
			return domainkit.Change{}, err
		}
		rows, err := tx.Query(ctx, `UPDATE market_comparisons SET title=$3,properties=$4,version=version+1,updated_at=now() WHERE id=$1 AND account_id=$2 AND version=$5 RETURNING `+comparisonFields, id, domainkit.ActorID(ctx), in.Title, in.Properties, in.Version)
		if err != nil {
			return domainkit.Change{}, err
		}
		out, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Comparison])
		if errors.Is(err, pgx.ErrNoRows) {
			err = s.missing(ctx, tx, "market_comparisons", id)
		}
		return domainkit.Change{Body: out, Audit: &audit.Event{Action: "market.comparison.changed", TargetType: "comparison", TargetID: id}}, err
	})
}

func (s *Service) deleteComparison(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.RT.Command(w, r, "market.comparison.delete", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		tag, err := tx.Exec(ctx, `DELETE FROM market_comparisons WHERE id=$1 AND account_id=$2`, id, domainkit.ActorID(ctx))
		if err == nil && tag.RowsAffected() == 0 {
			err = apperrors.NotFound("NOT_FOUND", "This does not exist.")
		}
		return domainkit.Change{Body: map[string]any{"removed": true}, Audit: &audit.Event{Action: "market.comparison.deleted", TargetType: "comparison", TargetID: id}}, err
	})
}

// Note is what somebody wrote about a comparison or one place in it.
type Note struct {
	ID         ids.ID    `json:"id"`
	PropertyID *ids.ID   `json:"property_id"`
	Author     string    `json:"author"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
}

// Share is a link to a comparison for somebody else.
type Share struct {
	ID         ids.ID     `json:"id"`
	Label      string     `json:"label"`
	MayComment bool       `json:"may_comment"`
	ExpiresAt  time.Time  `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

func (s *Service) comparison(w http.ResponseWriter, r *http.Request) {
	private(w)
	ctx := r.Context()
	id, err := pathID(r, "id")
	var c Comparison
	if err == nil {
		var rows pgx.Rows
		if rows, err = s.RT.Pool.Query(ctx, `SELECT `+comparisonFields+` FROM market_comparisons WHERE id=$1 AND account_id=$2`, id, domainkit.ActorID(ctx)); err == nil {
			c, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Comparison])
		}
		if errors.Is(err, pgx.ErrNoRows) {
			err = apperrors.NotFound("NOT_FOUND", "This does not exist.")
		}
	}
	var out map[string]any
	if err == nil {
		out, err = s.compare(ctx, c)
	}
	if err == nil {
		var rows pgx.Rows
		if rows, err = s.RT.Pool.Query(ctx, `SELECT id,label,may_comment,expires_at,revoked_at,created_at FROM market_comparison_shares WHERE comparison_id=$1 ORDER BY id DESC`, id); err == nil {
			var shares []Share
			if shares, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Share]); shares == nil {
				shares = []Share{}
			}
			out["shares"] = shares
		}
	}
	s.reply(w, r, out, err)
}

// compare puts places side by side on one basis. What differs in currency
// stays apart, and what nobody stated is named as unknown.
func (s *Service) compare(ctx context.Context, c Comparison) (map[string]any, error) {
	places := []map[string]any{}
	currencies := map[string]bool{}
	for _, id := range c.Properties {
		p, err := s.load(ctx, s.RT.Pool, id)
		if err != nil {
			return nil, err
		}
		if !p.AvailableToSign {
			places = append(places, map[string]any{"property_id": id, "title": p.Title, "live": false, "note": "This place is not offered any more."})
			continue
		}
		currencies[p.Currency] = true
		cost := p.Detail.Cost
		unknown := slices.Clone(cost.UndisclosedOrOpen)
		has := func(part string) (total int64, ok bool) {
			for _, l := range cost.Lines {
				if strings.Contains(l.Code, part) && !l.Optional {
					total, ok = total+l.AmountMinor, true
				}
			}
			return total, ok
		}
		amount := func(part, label string) any {
			if v, ok := has(part); ok {
				return v
			}
			unknown = append(unknown, label+" not stated")
			return nil
		}
		row := map[string]any{"property_id": id, "live": true, "title": p.Title, "journey": p.Journey, "deal": p.Deal, "category": p.Category, "property_type": p.PropertyType, "city": p.City, "area_label": p.Area, "offered_by": p.Organisation, "source": p.Source,
			"currency": p.Currency, "price_minor": p.PriceMinor, "price_period": p.Period, "monthly_equivalent_minor": p.MonthlyMinor, "due_before_start_minor": p.UpfrontMinor, "refundable_minor": cost.RefundableMinor, "recurring_per_period_minor": cost.RecurringMinor, "price_per_sqm_minor": p.PerSqmMinor,
			"bedrooms": p.Bedrooms, "bathrooms": p.Bathrooms, "floor_area_sqm": p.FloorArea, "land_area_sqm": p.LandArea, "furnishing": p.Furnishing, "parking_spaces": p.Parking, "features": p.Features, "authority_verified": p.Verified, "verified_until": p.VerifiedUntil, "verification_level": p.Level,
			"minimum_term_months": p.MinTerm, "available_from": p.AvailableFrom, "rating_average": p.RatingAverage, "rating_count": p.RatingCount, "version": p.Version}
		terms := p.Detail.Terms
		switch p.Deal {
		case "RENT", "COMMERCIAL_LEASE", "LAND_LEASE":
			row["deposit_minor"], row["service_charge_minor"] = amount("DEPOSIT", "deposit"), amount("SERVICE", "service charge")
			row["escalation_bps"], row["rent_free_months"] = terms["escalation_bps"], terms["rent_free_months"]
			row["permitted_use"], row["fit_out"] = p.PermittedUse, p.Detail.FitOut
		case "SALE", "LAND_SALE", "OFF_PLAN":
			row["title_document"], row["fenced"], row["permitted_use"], row["payment_plan"], row["completion_on"], row["stage"] = p.TitleDocument, p.Fenced, p.PermittedUse, p.Detail.PaymentPlan, p.Completion, p.Stage
			if p.TitleDocument == "" {
				unknown = append(unknown, "title document not stated")
			}
		default:
			row["max_guests"], row["check_in_time"], row["check_out_time"], row["minimum_nights"] = p.Guests, p.Detail.CheckIn, p.Detail.CheckOut, p.Detail.MinNights
		}
		if p.FloorArea == nil && p.LandArea == nil {
			unknown = append(unknown, "size not stated")
		}
		area, err := s.areaFacts(ctx, p.Country, p.Region, p.City, p.Area)
		if err != nil {
			return nil, err
		}
		row["area"], row["unknown"] = area, unknown
		places = append(places, row)
	}
	rows, err := s.RT.Pool.Query(ctx, `SELECT id,property_id,author_name,body,created_at FROM market_comparison_notes WHERE comparison_id=$1 ORDER BY id LIMIT 500`, c.ID)
	if err != nil {
		return nil, err
	}
	notes, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Note])
	if notes == nil {
		notes = []Note{}
	}
	basis := []string{"Rents are also shown per month so that monthly and yearly prices can be compared.", "Deposits are refundable and shown apart."}
	if len(currencies) > 1 {
		basis = append(basis, "These places have prices in different currencies; the amounts are not converted.")
	}
	return map[string]any{"comparison": c, "places": places, "notes": notes, "basis": basis, "as_of": s.RT.Now().UTC()}, err
}

// NoteInput is a note on a comparison or on one of its places.
type NoteInput struct {
	PropertyID *ids.ID `json:"property_id"`
	Body       string  `json:"body" schema:"required,max=1000"`
}

// ShareInput describes a link to a comparison.
type ShareInput struct {
	Label      string `json:"label" schema:"max=120"`
	MayComment bool   `json:"may_comment"`
	Hours      int    `json:"expires_in_hours" schema:"max=2160"`
}

// TokenInput carries the secret of a link.
type TokenInput struct {
	Token string `json:"token" schema:"required,min=20,max=200"`
}

// SharedNoteInput is a note by somebody who has the link.
type SharedNoteInput struct {
	Token      string  `json:"token" schema:"required,min=20,max=200"`
	PropertyID *ids.ID `json:"property_id"`
	Body       string  `json:"body" schema:"required,max=1000"`
}

func validNote(body string) bool {
	n := len([]rune(strings.TrimSpace(body)))
	return n > 0 && n <= 1000
}

func (s *Service) writeNote(ctx context.Context, tx pgx.Tx, comparison ids.ID, property *ids.ID, body string) (domainkit.Change, error) {
	if !validNote(body) {
		return domainkit.Change{}, apperrors.InvalidRequest("Write a note of up to 1000 characters.")
	}
	a, ok := domainkit.AccountFrom(ctx)
	if !ok {
		return domainkit.Change{}, apperrors.PermissionDenied("Sign in to write a note.")
	}
	name := strings.TrimSpace(a.DisplayName)
	if name == "" {
		name = "Marketplace customer"
	}
	n := Note{ID: ids.New(), PropertyID: property, Author: name, Body: strings.TrimSpace(body)}
	err := tx.QueryRow(ctx, `INSERT INTO market_comparison_notes(id,comparison_id,property_id,author_id,author_name,body) SELECT $1,c.id,$3,$4,$5,$6 FROM market_comparisons c WHERE c.id=$2 AND ($3::uuid IS NULL OR $3=ANY(c.properties)) AND (SELECT count(*) FROM market_comparison_notes WHERE comparison_id=$2)<500 RETURNING created_at`, n.ID, comparison, property, a.ID, name, n.Body).Scan(&n.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.Conflict("NOTE_NOT_ACCEPTED", "This place is not in the comparison, or it holds no more notes.")
	}
	return domainkit.Change{Status: http.StatusCreated, Body: n, Audit: &audit.Event{Action: "market.comparison.noted", TargetType: "comparison", TargetID: comparison}}, err
}

func (s *Service) addNote(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in NoteInput
	s.RT.Command(w, r, "market.comparison.note", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var mine bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM market_comparisons WHERE id=$1 AND account_id=$2)`, id, domainkit.ActorID(ctx)).Scan(&mine); err != nil {
			return domainkit.Change{}, err
		}
		if !mine {
			return domainkit.Change{}, apperrors.NotFound("NOT_FOUND", "This does not exist.")
		}
		return s.writeNote(ctx, tx, id, in.PropertyID, in.Body)
	})
}

// shareComparison makes a link. The token is shown once and kept as a digest.
func (s *Service) shareComparison(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in ShareInput
	s.RT.Command(w, r, "market.comparison.share", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Hours == 0 {
			in.Hours = 168
		}
		if in.Hours < 1 || in.Hours > 24*90 || len(in.Label) > 120 {
			return domainkit.Change{}, apperrors.InvalidRequest("A link may live between one hour and 90 days.")
		}
		var mine bool
		var open int
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM market_comparisons WHERE id=$1 AND account_id=$2),(SELECT count(*) FROM market_comparison_shares WHERE comparison_id=$1 AND revoked_at IS NULL AND expires_at>now())`, id, domainkit.ActorID(ctx)).Scan(&mine, &open); err != nil {
			return domainkit.Change{}, err
		}
		if !mine {
			return domainkit.Change{}, apperrors.NotFound("NOT_FOUND", "This does not exist.")
		}
		if open >= 20 {
			return domainkit.Change{}, apperrors.Conflict("LIST_FULL", "Withdraw a link before you make another.")
		}
		token := security.RandomToken(32)
		x := Share{ID: ids.New(), Label: in.Label, MayComment: in.MayComment, ExpiresAt: s.RT.Now().UTC().Add(time.Duration(in.Hours) * time.Hour).Truncate(time.Second)}
		err := tx.QueryRow(ctx, `INSERT INTO market_comparison_shares(id,comparison_id,token_hash,label,may_comment,expires_at) VALUES($1,$2,$3,$4,$5,$6) RETURNING created_at`, x.ID, id, security.SHA256Hex([]byte(token)), x.Label, x.MayComment, x.ExpiresAt).Scan(&x.CreatedAt)
		return domainkit.Change{Status: http.StatusCreated, Body: map[string]any{"share": x, "token": token, "note": "The token is shown once. Anyone who has it can read the comparison until it expires or you withdraw it."},
			Audit: &audit.Event{Action: "market.comparison.shared", TargetType: "comparison", TargetID: id, Metadata: map[string]any{"share_id": x.ID, "expires_at": x.ExpiresAt}}}, err
	})
}

func (s *Service) revokeShare(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	share, err2 := pathID(r, "share_id")
	if err = errors.Join(err, err2); err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A valid identifier is required."))
		return
	}
	s.RT.Command(w, r, "market.comparison.unshare", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		tag, err := tx.Exec(ctx, `UPDATE market_comparison_shares x SET revoked_at=coalesce(revoked_at,now()) FROM market_comparisons c WHERE x.id=$1 AND x.comparison_id=$2 AND c.id=$2 AND c.account_id=$3`, share, id, domainkit.ActorID(ctx))
		if err == nil && tag.RowsAffected() == 0 {
			err = apperrors.NotFound("NOT_FOUND", "This does not exist.")
		}
		return domainkit.Change{Body: map[string]any{"revoked": true}, Audit: &audit.Event{Action: "market.comparison.unshared", TargetType: "comparison", TargetID: id, Metadata: map[string]any{"share_id": share}}}, err
	})
}

func (s *Service) byToken(ctx context.Context, q database.Querier, token string) (c Comparison, comment bool, err error) {
	if len(token) < 20 || len(token) > 200 {
		return c, false, apperrors.NotFound("LINK_NOT_VALID", "This link does not work any more.")
	}
	err = q.QueryRow(ctx, `SELECT c.id,c.title,c.properties,c.version,c.created_at,c.updated_at,x.may_comment FROM market_comparison_shares x JOIN market_comparisons c ON c.id=x.comparison_id WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now()`, security.SHA256Hex([]byte(token))).
		Scan(&c.ID, &c.Title, &c.Properties, &c.Version, &c.CreatedAt, &c.UpdatedAt, &comment)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("LINK_NOT_VALID", "This link does not work any more.")
	}
	return c, comment, err
}

// sharedComparison opens a link. The token travels in the body, so that it
// does not end up in address logs.
func (s *Service) sharedComparison(w http.ResponseWriter, r *http.Request) {
	private(w)
	var in TokenInput
	err := httpx.DecodeJSON(w, r, &in, 1024)
	var c Comparison
	var comment bool
	if err == nil {
		c, comment, err = s.byToken(r.Context(), s.RT.Pool, in.Token)
	}
	var out map[string]any
	if err == nil {
		if out, err = s.compare(r.Context(), c); err == nil {
			out["may_comment"] = comment
		}
	}
	s.reply(w, r, out, err)
}

func (s *Service) addSharedNote(w http.ResponseWriter, r *http.Request) {
	var in SharedNoteInput
	s.RT.Command(w, r, "market.comparison.shared-note", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		c, comment, err := s.byToken(ctx, tx, in.Token)
		if err != nil {
			return domainkit.Change{}, err
		}
		if !comment {
			return domainkit.Change{}, apperrors.PermissionDenied("This link only lets you read.")
		}
		return s.writeNote(ctx, tx, c.ID, in.PropertyID, in.Body)
	})
}
