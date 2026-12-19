package usecases

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

var promoCode = regexp.MustCompile("^[A-Z0-9_-]{4,48}$")

func promoKey(code string) string {
	return security.SHA256Hex([]byte(strings.ToUpper(strings.TrimSpace(code))))
}
func promoChanged() error {
	return apperrors.Conflict("PROMOTION_UNAVAILABLE", "Check the discount code, product version, dates and remaining uses.")
}

type promotion struct {
	SKU      ids.ID    `json:"variant_id"`
	Revision int64     `json:"product_version"`
	Code     string    `json:"code"`
	Minimum  int64     `json:"minimum_minor"`
	Discount int64     `json:"discount_minor"`
	Budget   int64     `json:"budget_minor"`
	Uses     int64     `json:"max_uses"`
	Limit    int64     `json:"per_buyer"`
	Start    time.Time `json:"starts_at"`
	End      time.Time `json:"ends_at"`
}

func (s *svc) newPromotion(w http.ResponseWriter, r *http.Request) {
	var in promotion
	s.rt.Command(w, r, "promotion.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		if !promoCode.MatchString(strings.ToUpper(strings.TrimSpace(in.Code))) || in.Minimum <= in.Discount || in.Minimum > maxCash || in.Discount < 1 || in.Budget < in.Discount || in.Budget > maxCash || in.Uses < 1 || in.Uses > 1000000 || in.Limit < 1 || in.Limit > in.Uses || in.Start.IsZero() || !in.End.After(in.Start) || !in.End.After(s.rt.Now()) {
			return domainkit.Change{}, apperrors.InvalidRequest("Specify a unique 4–48 character code, dates, NGN minimum, discount, budget and usage limits.")
		}
		id := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_promotions(id,workspace_id,product_id,product_version,variant_id,code_digest,minimum_minor,discount_minor,budget_minor,max_uses,per_buyer,starts_at,ends_at)
 SELECT $1,w.id,p.id,p.version,k.variant_id,$5,$6,$7,$8,$9,$10,$11,$12 FROM vendor_product_skus k
 JOIN vendor_products p ON p.id=k.product_id AND p.state='PUBLISHED' AND p.recall_state=''
 JOIN provider_workspaces w ON w.id=k.workspace_id JOIN provider_role_grants g ON g.workspace_id=w.id AND g.role='VENDOR' AND g.state='ACTIVE'
 WHERE k.variant_id=$2 AND p.version=$3 AND w.created_by=$4 FOR SHARE OF g,p,w ON CONFLICT DO NOTHING`, id, in.SKU, in.Revision, domainkit.ActorID(ctx), promoKey(in.Code), in.Minimum, in.Discount, in.Budget, in.Uses, in.Limit, in.Start, in.End)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, promoChanged()
		}
		tag, e = tx.Exec(ctx, `INSERT INTO vendor_coupon_codes(id,promotion_id,variant_id,code_digest)
        SELECT id,id,variant_id,code_digest FROM vendor_promotions WHERE id=$1 ON CONFLICT DO NOTHING`, id)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, promoChanged()
		}
		return s.promotionChanged(ctx, tx, id, "created", 201)
	})
}
func (s *svc) withdrawPromotion(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	s.rt.Command(w, r, "promotion.withdraw", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, `UPDATE vendor_promotions p SET withdrawn_at=clock_timestamp() FROM provider_workspaces w
 WHERE p.id=$1 AND w.id=p.workspace_id AND w.created_by=$2 AND p.withdrawn_at IS NULL`, id, domainkit.ActorID(ctx))
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, promoChanged()
		}
		return s.promotionChanged(ctx, tx, id, "withdrawn", 200)
	})
}
func (s *svc) promotionChanged(ctx context.Context, tx pgx.Tx, id ids.ID, action string, status int) (domainkit.Change, error) {
	body := map[string]any{"id": id, "action": action}
	e := s.emit(ctx, tx, "artisan.promotion.changed.v1", "promotion", id, body)
	return domainkit.Change{Body: body, Status: status, Audit: &audit.Event{Action: "promotion." + action, TargetType: "promotion", TargetID: id}}, e
}

const spendFrom = ` FROM vendor_promotion_uses u JOIN vendor_checkout_holds h ON h.id=u.hold_id
 JOIN vendor_commerce_quotes q ON q.id=h.quote_id WHERE h.state NOT IN ('CANCELLED','EXPIRED')
 AND (h.state<>'HELD' OR q.expires_at>clock_timestamp()) AND u.promotion_id=`

func (s *svc) listPromotions(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT p.id,jsonb_build_object('id',p.id,'workspace_id',w.id,'product_id',p.product_id,'product_version',p.product_version,'variant_id',p.variant_id,
 'minimum_minor',p.minimum_minor,'discount_minor',p.discount_minor,'budget_minor',p.budget_minor,'max_uses',p.max_uses,'per_buyer',p.per_buyer,
 'starts_at',p.starts_at,'ends_at',p.ends_at,'withdrawn_at',p.withdrawn_at,'uses',s.used,'committed_minor',s.used*p.discount_minor)
 FROM vendor_promotions p JOIN provider_workspaces w ON w.id=p.workspace_id
 CROSS JOIN LATERAL (SELECT count(*) used`+spendFrom+`p.id) s
 WHERE w.created_by=$1 AND ($2::uuid IS NULL OR p.id<$2) ORDER BY p.id DESC LIMIT 51`)
}

func discountLine(ctx context.Context, tx pgx.Tx, line *domainkit.QuotedLine, buyer ids.ID, code string, expected *ids.ID, until time.Time, hold *ids.ID, quote ids.ID) error {
	var id ids.ID
	var amount, budget, uses, limit int64
	sql := `SELECT p.id,p.discount_minor,p.budget_minor,p.max_uses,p.per_buyer FROM vendor_promotions p
 JOIN vendor_coupon_codes c ON c.promotion_id=p.id AND c.variant_id=p.variant_id
 WHERE p.variant_id=$1 AND p.product_version=$2 AND p.minimum_minor<=$3 AND p.starts_at<=clock_timestamp()
 AND p.ends_at>=$4 AND p.withdrawn_at IS NULL AND c.retired_at IS NULL
 AND (CASE WHEN $5::uuid IS NULL THEN c.code_digest=$6 ELSE p.id=$5 AND c.id=coalesce(
 (SELECT coupon_id FROM vendor_quote_coupons WHERE quote_id=$7 AND promotion_id=p.id),p.id) END)`
	if hold != nil {
		sql += " FOR UPDATE OF p FOR SHARE OF c"
	} else {
		sql += " FOR SHARE OF p,c"
	}
	e := tx.QueryRow(ctx, sql, line.Variant, line.Revision, line.Amount, until, expected, promoKey(code), quote).Scan(&id, &amount, &budget, &uses, &limit)
	if errors.Is(e, pgx.ErrNoRows) {
		return promoChanged()
	}
	if e != nil {
		return e
	}
	var used, byBuyer int64
	e = tx.QueryRow(ctx, "SELECT count(*),count(*) FILTER(WHERE q.buyer_ref=$2)"+spendFrom+"$1", id, buyer).Scan(&used, &byBuyer)
	if e != nil {
		return e
	}
	if used >= uses || byBuyer >= limit || used >= budget/amount {
		return promoChanged()
	}
	if hold != nil {
		if _, e = tx.Exec(ctx, "INSERT INTO vendor_promotion_uses(hold_id,promotion_id) VALUES($1,$2)", *hold, id); e != nil {
			return e
		}
	}
	line.Amount -= amount
	line.Promotion = &id
	line.Discount = amount
	return nil
}

// An existing hold retains the negotiated price, even after withdrawal.
func heldDiscount(ctx context.Context, tx pgx.Tx, hold ids.ID, current *domainkit.QuotedLine, id ids.ID) error {
	e := tx.QueryRow(ctx, `SELECT p.discount_minor FROM vendor_promotion_uses u JOIN vendor_promotions p ON p.id=u.promotion_id
 WHERE u.hold_id=$1 AND p.id=$2 AND p.variant_id=$3 AND p.product_version=$4 AND p.minimum_minor<=$5`, hold, id, current.Variant, current.Revision, current.Amount).Scan(&current.Discount)
	if errors.Is(e, pgx.ErrNoRows) {
		return promoChanged()
	}
	if e != nil {
		return e
	}
	current.Amount -= current.Discount
	current.Promotion = &id
	return nil
}
