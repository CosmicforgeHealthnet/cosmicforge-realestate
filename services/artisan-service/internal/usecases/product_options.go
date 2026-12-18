package usecases

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
	"net/http"
	"slices"
	"strings"
)

func validGTIN(raw string) bool {
	if !slices.Contains([]int{8, 12, 13, 14}, len(raw)) {
		return false
	}
	sum, mul := 0, 1
	for i := len(raw) - 1; i >= 0; i-- {
		if raw[i] < '0' || raw[i] > '9' {
			return false
		}
		sum += int(raw[i]-'0') * mul
		mul = 4 - mul
	}
	return sum > 0 && sum%10 == 0
}

func (d productDraft) validateSupply() error {
	if s := d.Supply; s != nil {
		if s.LeadDays < 0 || s.LeadDays > 730 || len(s.Handling) > 600 || len(s.Restrictions) > 600 ||
			(s.Backorder != "DENY" && (s.Backorder != "REQUEST_QUOTE" || !slices.Contains(d.Modes, "RFQ") || s.LeadDays == 0)) {
			return apperrors.Unprocessable("INVALID_SUPPLY_TERMS", "Backorders require a new request for quote, a lead time and RFQ mode.")
		}
	}
	seen := map[string]bool{}
	for _, v := range d.Variants {
		o := v.Options
		if o == nil {
			continue
		}
		if !slices.Contains([]string{"STANDARD", "BUNDLE", "SAMPLE", "ACCESSORY", "ALTERNATIVE"}, o.Kind) ||
			(o.GTIN != "" && (!validGTIN(o.GTIN) || seen[o.GTIN])) || len(o.Contents) > 30 ||
			o.Kind == "BUNDLE" && len(o.Contents) < 2 || o.Kind != "BUNDLE" && len(o.Contents) > 0 ||
			(o.Kind == "ACCESSORY" || o.Kind == "ALTERNATIVE") && strings.TrimSpace(o.Compatibility) == "" {
			return apperrors.Unprocessable("INVALID_VARIANT", "Check GTIN, compatibility and bundle contents for the selected variant.")
		}
		seen[o.GTIN] = true
		for _, s := range append([]string{o.Finish, o.Colour, o.Size, o.Model, o.Compatibility}, o.Contents...) {
			if s != strings.TrimSpace(s) || len(s) > 160 {
				return apperrors.Unprocessable("INVALID_VARIANT", "Use short, trimmed variant descriptions.")
			}
		}
		for _, part := range o.Contents {
			if part == "" {
				return apperrors.Unprocessable("INVALID_VARIANT", "List every bundled item.")
			}
		}
	}
	return nil
}

func (s *svc) productChanged(ctx context.Context, tx pgx.Tx, p productView) error {
	variants := make([]ids.ID, 0, len(p.Variants))
	for _, v := range p.Variants {
		if v.ID != nil {
			variants = append(variants, *v.ID)
		}
	}
	return s.emit(ctx, tx, "artisan.product.changed.v1", "product", p.ID, map[string]any{"id": p.ID, "version": p.Version, "state": p.State, "variant_ids": variants})
}

// Derive the queue from effective policy and immutable versions so a
// delayed worker cannot silently leave a product on an obsolete schema.
func (s *svc) productRevisions(w http.ResponseWriter, r *http.Request) {
	workspace, e := ids.ParseV7(r.URL.Query().Get("workspace_id"))
	if e != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
		return
	}
	rows, e := s.rt.Pool.Query(r.Context(), `SELECT p.id,p.version,v.schema_version,(policy->>'schema_version')::int,rule.id,
 CASE WHEN (policy->>'retired')::boolean THEN 'RETIRED' WHEN (policy->>'schema_version')::int<>v.schema_version THEN 'SCHEMA' ELSE 'REVIEW' END
 FROM vendor_products p JOIN provider_workspace_memberships m ON m.workspace_id=p.workspace_id AND m.account_id=$2 AND m.membership='OWNER'
 JOIN vendor_product_versions v ON v.product_id=p.id AND p.version=v.version
 LEFT JOIN vendor_publication_reviews pr ON pr.product_id=p.id AND pr.version=p.version
 CROSS JOIN LATERAL (SELECT id,policy FROM provider_publication_policies WHERE type_id=p.category_type_id AND effective_at<=now() ORDER BY revision DESC LIMIT 1) rule
 WHERE p.workspace_id=$1 AND p.state<>'ARCHIVED' AND ((policy->>'retired')::boolean OR (policy->>'schema_version')::int<>v.schema_version OR pr.policy_id<>rule.id)
 ORDER BY p.id LIMIT 100`, workspace, domainkit.ActorID(r.Context()))
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	type item struct {
		ID      ids.ID `json:"id"`
		Version int64  `json:"version"`
		From    int    `json:"schema_version"`
		To      int    `json:"required_schema_version"`
		Policy  ids.ID `json:"policy_id"`
		Reason  string `json:"reason"`
	}
	items, e := pgx.CollectRows(rows, pgx.RowToStructByPos[item])
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items})
}
