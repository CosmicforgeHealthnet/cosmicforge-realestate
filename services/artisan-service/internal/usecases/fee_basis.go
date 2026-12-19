package usecases

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"github.com/jackc/pgx/v5"
)

type feeBasis struct {
	Category                         string
	Key, Product, Contract, Currency string
	Expires                          time.Time
	Amounts                          [3]int64
	Job                              bool
}

func (s *svc) previewBasis(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id ids.ID, key string) (feeBasis, error) {
	b := feeBasis{Key: key}
	actor, now := domainkit.ActorID(ctx), s.rt.Now()
	switch key {
	case "VENDOR_GOODS", "VENDOR_WHOLESALE":
		b.Product, b.Contract = "GOODS", "READY_STOCK"
		if key == "VENDOR_WHOLESALE" {
			b.Contract = "WHOLESALE"
		}
		e := db.QueryRow(ctx, `SELECT (v.snapshot->>'subtotal_minor')::bigint,b.currency,v.expires_at,coalesce(cat.category_key,'')
 FROM vendor_price_previews v JOIN vendor_price_books b ON b.id=v.price_book_id
 JOIN vendor_products p ON p.id=b.product_id AND p.version=b.product_version
 LEFT JOIN vendor_publication_reviews pr ON pr.product_id=p.id AND pr.version=p.version AND pr.decision='KEEP'
 LEFT JOIN provider_category_verification_cases cat ON cat.id=pr.category_case_id AND cat.workspace_id=p.workspace_id AND cat.provider_role='VENDOR'
 JOIN provider_workspace_memberships m ON m.workspace_id=p.workspace_id AND m.account_id=v.created_by AND m.membership='OWNER'
 WHERE v.id=$1 AND v.created_by=$2 AND b.wholesale=$4 AND p.state<>'ARCHIVED' AND v.expires_at>$3
 AND NOT EXISTS (SELECT 1 FROM vendor_price_books n WHERE n.sku_id=b.sku_id AND n.version>b.version)`, id, actor, now, key == "VENDOR_WHOLESALE").Scan(&b.Amounts[0], &b.Currency, &b.Expires, &b.Category)
		return b, e
	case "ARTISAN_RECURRING", "ARTISAN_MANPOWER", "ARTISAN_TRADE":
		b.Product, b.Currency, b.Contract = "SERVICE", "NGN", domainkit.ServicePeriod
		if key == "ARTISAN_MANPOWER" {
			b.Contract = domainkit.StaffedShift
		} else if key == "ARTISAN_TRADE" {
			b.Contract = domainkit.TradeMilestone
		}
		e := db.QueryRow(ctx, `SELECT p.labour_minor,p.materials_minor,p.expires_at FROM artisan_booking_payments p
 JOIN provider_workspace_memberships m ON m.workspace_id=p.workspace_id AND m.account_id=p.owner_id AND m.membership='OWNER'
 JOIN artisan_service_bookings v ON v.id=p.booking_id AND v.version=p.version AND v.report_digest=p.report_digest
 WHERE p.id=$1 AND p.owner_id=$2 AND p.expires_at>$3 AND p.model=$4 AND p.state='READY'
 AND v.state='CONFIRMED' AND v.visit_state='COMPLETED' AND p.callout_minor=0`, id, actor, now, b.Contract).Scan(&b.Amounts[0], &b.Amounts[1], &b.Expires)
		if key != "ARTISAN_TRADE" || !errors.Is(e, pgx.ErrNoRows) {
			return b, e
		}
		fallthrough
	case "ARTISAN_SERVICE":
		b.Job = true
		if key == "ARTISAN_SERVICE" {
			b.Product, b.Contract = "SERVICE", "VISIT"
		}
		var q domainkit.JobQuote
		e := db.QueryRow(ctx, `SELECT terms FROM artisan_job_quotes q
 JOIN artisan_job_requests j ON j.id=q.request_id
 JOIN artisan_services s ON s.id=j.service_id AND s.version=j.service_version
 JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id AND m.membership='OWNER'
 WHERE q.id=$1 AND m.account_id=$2 AND j.state='QUOTED' AND q.valid_until>$3
 AND NOT EXISTS(SELECT FROM artisan_job_quotes n WHERE n.request_id=j.id AND n.revision>q.revision
 AND (q.terms->>'option_group_id' IS NULL OR n.terms->>'option_group_id' IS DISTINCT FROM q.terms->>'option_group_id'))
 AND NOT EXISTS(SELECT FROM project_supply_requests WHERE job_id=j.id)`, id, actor, now).Scan(&q)
		if e != nil {
			return b, e
		}
		if (key == "ARTISAN_TRADE") != (q.Milestone != "") {
			return b, pgx.ErrNoRows
		}
		b.Currency, b.Expires = q.Currency, q.Until
		remaining := q.Total
		for _, item := range q.Lines {
			kind := slices.Index([]string{"LABOUR", "MATERIAL", "CALL_OUT"}, item.Kind)
			if kind < 0 || item.Quantity <= 0 || item.Rate <= 0 || item.Rate > remaining/item.Quantity {
				return b, pgx.ErrNoRows
			}
			value := item.Quantity * item.Rate
			b.Amounts[kind] += value
			remaining -= value
		}
		if remaining != 0 || b.Amounts[0] <= 0 {
			return b, pgx.ErrNoRows
		}
		return b, nil
	}
	return b, pgx.ErrNoRows
}

type displayPolicy struct {
	materialPolicy
	Approval     string `json:"approval_ref"`
	Refund       string `json:"refund_policy_ref"`
	Cancellation string `json:"cancellation_policy_ref"`
}

func (b feeBasis) display(id ids.ID, p displayPolicy, now time.Time) (map[string]any, time.Time, error) {
	bad := errors.New("invalid or incomplete approved policy")
	until := b.Expires
	if p.Until != nil && p.Until.Before(until) {
		until = *p.Until
	}
	if p.ID.ValidateV7() != nil || p.Version == "" || p.Key != b.Key || p.Currency != b.Currency || p.Jurisdiction != "NG" || p.Product != b.Product || p.Contract != b.Contract || !p.Active || p.From.IsZero() || p.From.After(now) || !now.Before(until) || p.Approval == "" || p.Refund == "" || p.Cancellation == "" || !slices.Contains(p.Schedules, "ONE_TIME") {
		return nil, until, bad
	}
	components := []string{"GOODS"}
	if b.Key == "COMMERCE_DELIVERY" {
		components = []string{"DELIVERY"}
	} else if b.Key == "ARTISAN_SERVICE" {
		components = []string{"LABOUR", "MATERIALS", "CALL_OUT"}
	} else if b.Key == "ARTISAN_TRADE" {
		components = []string{"MILESTONE", "MATERIALS"}
	} else if b.Key == "ARTISAN_RECURRING" {
		components = []string{"LABOUR", "MATERIALS"}
	} else if b.Key == "ARTISAN_MANPOWER" {
		components = []string{"MANPOWER"}
	}
	rates := func(list []materialRate, bearer string) (map[string]*money.Rate, error) {
		out := map[string]*money.Rate{}
		for _, f := range list {
			if _, e := f.Rate.Apply(0); e != nil || f.Bearer != bearer || f.Base != "COMPONENT_GROSS" || !slices.Contains(components, f.Component) || out[f.Component] != nil || bearer == "BENEFICIARY" && f.Rate.BPS == 0 {
				return nil, bad
			}
			if !domainkit.ValidCategoryRates(b.Key, b.Contract, b.Product, f.Component, f.Categories) {
				return nil, bad
			}
			rate, err := domainkit.CategoryRateFor(f.Component, b.Category, f.Rate, f.Categories)
			if err != nil {
				return nil, bad
			}
			out[f.Component] = &rate
		}
		return out, nil
	}
	fees, e := rates(p.Fees, "BENEFICIARY")
	if e != nil {
		return nil, until, e
	}
	taxes, e := rates(p.Taxes, "PAYER")
	if e != nil {
		return nil, until, e
	}
	var gross, fee, tax int64
	lines := []map[string]any{}
	for i, name := range components {
		n := b.Amounts[i]
		if n == 0 {
			continue
		}
		if n < 0 || n > 9000000000000000-gross || taxes[name] == nil {
			return nil, until, bad
		}
		add, e := taxes[name].Apply(n)
		if e != nil {
			return nil, until, e
		}
		var cost int64
		if f := fees[name]; f != nil {
			cost, e = f.Apply(n)
			if e != nil || cost >= n {
				return nil, until, bad
			}
		}
		gross += n
		fee += cost
		tax += add
		lines = append(lines, map[string]any{"component": name, "gross_minor": n, "base": "COMPONENT_GROSS", "bearer": "BENEFICIARY", "rate": fees[name], "fee_minor": cost, "tax_rate": taxes[name], "tax_bearer": "PAYER", "tax_minor": add, "after_fee_minor": n - cost})
	}
	if gross <= 0 {
		return nil, until, bad
	}
	out := map[string]any{"preview_id": id, "policy_key": p.Key, "policy_id": p.ID, "policy_version": p.Version, "effective_from": p.From.UTC(), "expires_at": until.UTC(), "currency": p.Currency, "contract_type": p.Contract, "product": p.Product, "refund_policy_ref": p.Refund, "cancellation_policy_ref": p.Cancellation, "lines": lines, "gross_minor": gross, "fee_minor": fee, "tax_minor": tax, "after_fee_minor": gross - fee, "payer_total_minor": gross + tax, "locked": false}
	if b.Key == "VENDOR_GOODS" || b.Key == "VENDOR_WHOLESALE" {
		if b.Category != "" {
			out["category_key"] = b.Category
		}
		for k, v := range lines[0] {
			out[k] = v
		}
	}
	return out, until, nil
}
