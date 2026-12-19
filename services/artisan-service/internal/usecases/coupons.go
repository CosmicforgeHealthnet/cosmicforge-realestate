package usecases

import (
	"context"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) listCoupons(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT c.id,jsonb_build_object('id',c.id,'promotion_id',p.id,'variant_id',p.variant_id,
 'primary',c.id=p.id,'issued_at',c.issued_at,'retired_at',c.retired_at,'starts_at',p.starts_at,'ends_at',p.ends_at,
 'withdrawn_at',p.withdrawn_at,'uses',u.uses,'committed_minor',u.uses*p.discount_minor)
 FROM vendor_coupon_codes c JOIN vendor_promotions p ON p.id=c.promotion_id
 JOIN provider_workspaces w ON w.id=p.workspace_id
 CROSS JOIN LATERAL (SELECT count(*) uses`+spendFrom+`p.id AND c.id=coalesce(
 (SELECT coupon_id FROM vendor_quote_coupons qc WHERE qc.quote_id=q.id AND qc.promotion_id=p.id),p.id)) u
 WHERE w.created_by=$1 AND ($2::uuid IS NULL OR c.id<$2) ORDER BY c.id DESC LIMIT 51`)
}

func (s *svc) issueCoupon(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Promotion ids.ID `json:"promotion_id"`
		Code      string `json:"code"`
	}
	s.rt.Command(w, r, "coupon.issue", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		if !promoCode.MatchString(strings.ToUpper(strings.TrimSpace(in.Code))) {
			return domainkit.Change{}, apperrors.InvalidRequest("Specify a unique coupon code of 4 to 48 characters.")
		}
		id := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_coupon_codes(id,promotion_id,variant_id,code_digest)
 SELECT $1,p.id,p.variant_id,$2 FROM vendor_promotions p JOIN provider_workspaces w ON w.id=p.workspace_id
 JOIN vendor_products v ON v.id=p.product_id AND v.version=p.product_version AND v.state='PUBLISHED' AND v.recall_state=''
 JOIN provider_role_grants g ON g.workspace_id=w.id AND g.role='VENDOR' AND g.state='ACTIVE'
 WHERE p.id=$3 AND w.created_by=$4 AND p.withdrawn_at IS NULL AND p.ends_at>clock_timestamp() AND w.closed_at IS NULL
 FOR SHARE OF p,v,w,g ON CONFLICT DO NOTHING`, id, promoKey(in.Code), in.Promotion, domainkit.ActorID(ctx))
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, promoChanged()
		}
		return couponChange(id, in.Promotion, "issued", 201), nil
	})
}

func (s *svc) retireCoupon(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.rt.Command(w, r, "coupon.retire", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		var promotion ids.ID
		e := tx.QueryRow(ctx, `UPDATE vendor_coupon_codes c SET retired_at=clock_timestamp()
 FROM vendor_promotions p JOIN provider_workspaces w ON w.id=p.workspace_id
 WHERE c.id=$1 AND c.promotion_id=p.id AND w.created_by=$2 AND c.retired_at IS NULL RETURNING p.id`, id, domainkit.ActorID(ctx)).Scan(&promotion)
		if e == pgx.ErrNoRows {
			return domainkit.Change{}, promoChanged()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		return couponChange(id, promotion, "retired", 200), nil
	})
}
func couponChange(id, promotion ids.ID, action string, status int) domainkit.Change {
	return domainkit.Change{Status: status, Body: map[string]any{"id": id, "promotion_id": promotion, "action": action}, Audit: &audit.Event{Action: "coupon." + action, TargetType: "promotion_coupon", TargetID: id}}
}
