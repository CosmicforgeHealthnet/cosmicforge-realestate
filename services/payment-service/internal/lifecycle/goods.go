package lifecycle

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// A Provider commitment confirms reserved stock and the beneficiary split.
// Only the delegated buyer's source can separately initiate a charge.
type GoodsCommitment struct {
	Categories  map[string]string       `json:"component_categories,omitempty"`
	Maintenance bool                    `json:"maintenance,omitempty"`
	Wholesale   bool                    `json:"wholesale,omitempty"`
	Labour      *InstallationCommitment `json:"labour,omitempty"`
	Quote       ids.ID                  `json:"quote_id"`
	Hold        ids.ID                  `json:"hold_ref"`
	Checkout    ids.ID                  `json:"checkout_ref"`
	Digest      string                  `json:"terms_digest"`
	Amount      int64                   `json:"amount_minor"`
	Recipients  map[string]int64        `json:"net_goods_by_order"`
}
type InstallationCommitment struct {
	Booking ids.ID `json:"booking_id"`
	Amount  int64  `json:"labour_minor"`
	Fee     int64  `json:"service_fee_minor"`
	Tax     int64  `json:"tax_minor"`
}
type GoodsCollection struct {
	Quote      ids.ID    `json:"quote_id"`
	Business   string    `json:"business_ref"`
	Digest     string    `json:"terms_digest"`
	Amount     int64     `json:"amount_minor"`
	Currency   string    `json:"currency"`
	Expires    time.Time `json:"expires_at"`
	Hold       *ids.ID   `json:"hold_ref,omitempty"`
	Intent     *ids.ID   `json:"intent_id,omitempty"`
	Allocation *ids.ID   `json:"allocation_id,omitempty"`
	State      string    `json:"state"`
}

func (s *Service) goods(ctx context.Context, tx pgx.Tx, id ids.ID) (Quote, error) {
	var q Quote
	err := tx.QueryRow(ctx, `SELECT q.snapshot FROM locked_quotes q JOIN financial_policies p USING(policy_id)
 WHERE q.quote_id=$1 AND q.source_service=$2 AND q.source_domain='marketplace' AND ((p.policy_key='VENDOR_GOODS' AND p.contract_type='READY_STOCK' AND p.product='GOODS') OR (p.policy_key='VENDOR_WHOLESALE' AND p.contract_type='WHOLESALE' AND p.product='GOODS') OR (p.policy_key='MIXED_GOODS_SERVICES' AND p.contract_type IN ('SUPPLY_AND_INSTALL','SUPPLY_AND_MAINTAIN') AND p.product='PACKAGE'))
 FOR UPDATE OF q`, id, string(platform.MarketplaceService)).Scan(&q)
	if errors.Is(err, pgx.ErrNoRows) {
		return q, core.Fail(404, "GOODS_QUOTE_NOT_FOUND")
	}
	if err != nil {
		return q, err
	}
	if q.ExpiresAt == nil || q.PayerType != "CUSTOMER" || q.Currency != "NGN" || q.Schedule != "ONE_TIME" {
		return q, fail("LOCKED_QUOTE_REQUIRED")
	}
	return q, nil
}

func (s *Service) CommitGoods(ctx context.Context, in GoodsCommitment) (GoodsCollection, error) {
	var out GoodsCollection
	if err := core.Require(ctx, platform.ArtisanService); err != nil {
		return out, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	q, err := s.goods(ctx, tx, in.Quote)
	if err != nil {
		return out, err
	}
	if in.Hold.ValidateV7() != nil || in.Checkout.ValidateV7() != nil || q.BusinessRef != "commerce:"+in.Checkout.String() || q.QuoteVersion != in.Digest || q.AmountMinor != in.Amount || !q.ExpiresAt.After(time.Now()) {
		return out, fail("GOODS_COMMITMENT_MISMATCH")
	}
	var family, contract string
	if err = tx.QueryRow(ctx, "SELECT policy_key,contract_type FROM financial_policies WHERE policy_id=$1", q.PolicyID).Scan(&family, &contract); err != nil {
		return out, err
	}
	if (contract == "SUPPLY_AND_MAINTAIN") != in.Maintenance {
		return out, fail("MAINTENANCE_COMMITMENT_MISMATCH")
	}
	if (family == "VENDOR_WHOLESALE") != in.Wholesale {
		return out, fail("WHOLESALE_COMMITMENT_MISMATCH")
	}
	if (family == "MIXED_GOODS_SERVICES") != (in.Labour != nil) {
		return out, fail("INSTALLATION_COMMITMENT_REQUIRED")
	}
	var work *InstallationCommitment
	var tax int64
	expected := map[string]int64{}
	matched := 0
	for _, line := range q.Components {
		if line.Category != "" {
			if in.Categories[line.Ref] != line.Category {
				return out, fail("CATEGORY_COMMITMENT_MISMATCH")
			}
			matched++
		}
		if line.Kind == "LABOUR" {
			if in.Labour == nil || work != nil || line.Beneficiary == nil || line.Ref != "labour-"+line.Beneficiary.String() {
				return out, fail("INSTALLATION_COMMITMENT_MISMATCH")
			}
			work = &InstallationCommitment{Booking: *line.Beneficiary, Amount: line.AmountMinor, Fee: line.FeeMinor}
			continue
		}
		if line.Kind == "TAX" {
			if in.Labour != nil && line.TaxBaseRef == "labour-"+in.Labour.Booking.String() {
				tax += line.AmountMinor
			}
			continue
		}
		if line.Kind != "GOODS" || line.Beneficiary == nil {
			return out, fail("GOODS_COMMITMENT_MISMATCH")
		}
		expected[line.Beneficiary.String()] += line.AmountMinor - line.FeeMinor
	}
	if len(in.Categories) != matched {
		return out, fail("CATEGORY_COMMITMENT_MISMATCH")
	}
	if in.Labour != nil {
		if work == nil {
			return out, fail("INSTALLATION_COMMITMENT_REQUIRED")
		}
		work.Tax = tax
		if *in.Labour != *work || expected[work.Booking.String()] != 0 {
			return out, fail("INSTALLATION_COMMITMENT_MISMATCH")
		}
	}
	if len(expected) == 0 || len(expected) != len(in.Recipients) {
		return out, fail("GOODS_COMMITMENT_MISMATCH")
	}
	for order, net := range expected {
		if net <= 0 || in.Recipients[order] != net {
			return out, fail("GOODS_COMMITMENT_MISMATCH")
		}
	}
	if err = validateRecipients(ctx, tx, Policy{Key: family}, q); err != nil {
		return out, err
	}
	fp := core.Fingerprint(in)
	tag, err := tx.Exec(ctx, `INSERT INTO goods_commitments(quote_id,hold_ref,fingerprint) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, q.ID, in.Hold, fp)
	if err != nil {
		return out, err
	}
	if tag.RowsAffected() == 0 {
		var same bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM goods_commitments WHERE quote_id=$1 AND fingerprint=$2)`, q.ID, fp).Scan(&same); err != nil {
			return out, err
		}
		if !same {
			return out, core.Fail(409, "GOODS_COMMITMENT_MISMATCH")
		}
	} else if err = s.Audit(ctx, tx, "goods.committed", q.ID.String(), in); err != nil {
		return out, err
	}
	if err = tx.Commit(ctx); err != nil {
		return out, err
	}
	return s.GoodsStatus(ctx, q.ID)
}

// The same quote lock fences an expired, unattempted checkout against a
// concurrent initialization. Never infer failure from a missing response.
func (s *Service) GoodsStatus(ctx context.Context, id ids.ID) (GoodsCollection, error) {
	var out GoodsCollection
	p, err := core.Caller(ctx)
	if err != nil {
		return out, err
	}
	if p.Service != platform.ArtisanService && p.Service != platform.MarketplaceService {
		return out, core.Fail(403, "SOURCE_NOT_AUTHORIZED")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	q, err := s.goods(ctx, tx, id)
	if err != nil {
		return out, err
	}
	if p.Service == platform.MarketplaceService {
		if _, err = s.OwnWalletWith(ctx, tx, q.PayerWalletID); err != nil {
			return out, err
		}
	}
	out = GoodsCollection{Quote: q.ID, Business: q.BusinessRef, Digest: q.QuoteVersion, Amount: q.AmountMinor, Currency: q.Currency, Expires: *q.ExpiresAt}
	err = tx.QueryRow(ctx, `SELECT g.hold_ref,i.intent_id,a.allocation_id,
 coalesce(i.state,CASE WHEN $2::timestamptz<=clock_timestamp() THEN 'EXPIRED' WHEN g.quote_id IS NULL THEN 'UNCOMMITTED' ELSE 'READY' END)
 FROM locked_quotes q LEFT JOIN goods_commitments g USING(quote_id) LEFT JOIN payment_intents i ON i.locked_quote_id=q.quote_id
 LEFT JOIN allocation_snapshots a ON a.intent_id=i.intent_id WHERE q.quote_id=$1 ORDER BY a.version DESC LIMIT 1`, id, out.Expires).Scan(&out.Hold, &out.Intent, &out.Allocation, &out.State)
	if err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}
