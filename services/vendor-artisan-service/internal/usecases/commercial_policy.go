package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

const FinancialPolicyConsumer = "artisan-service-financial-policy"
const FinancialPolicyEvent = "admin.financial_policy.updated.v1"

func lockPolicyFamily(ctx context.Context, tx pgx.Tx, key string) error {
	_, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('commercial-policy:'||$1::text,0))", key)
	return e
}

// Replays can only advance an existing policy reference. Events carry no
// executable terms and cannot activate, modify or revoke a Payment lock.
func FinancialPolicyHandler(ctx context.Context, tx pgx.Tx, ev events.Envelope) error {
	var v struct {
		ID                                                ids.ID `json:"policy_version_id"`
		Payment                                           ids.ID `json:"payment_policy_id"`
		Key                                               string `json:"policy_key"`
		Contract                                          string `json:"contract_type"`
		Label                                             string `json:"version_label"`
		Currency, Jurisdiction, Product, State, Operation string
		Version                                           int64
	}
	bad := func() error { return events.Permanent(errors.New("invalid Admin financial policy reference")) }
	if ev.Producer != string(platform.AdminService) || ev.EventType != FinancialPolicyEvent || ev.AggregateType != "financial_policy" || json.Unmarshal(ev.Payload, &v) != nil {
		return bad()
	}
	state, ok := map[string]string{"ACTIVATED": "ACTIVE", "SUPERSEDED": "SUPERSEDED", "REVOKED": "REVOKED"}[v.Operation]
	if !ok {
		return nil
	}
	if v.State != state || ev.AggregateID != v.ID || v.ID != v.Payment || v.ID.ValidateV7() != nil || v.Version < 1 || v.Label == "" {
		return bad()
	}
	switch v.Key {
	case "VENDOR_GOODS", "ARTISAN_SERVICE", "VENDOR_RENTAL", "VENDOR_WHOLESALE", "ARTISAN_RECURRING", "ARTISAN_MANPOWER", "ARTISAN_TRADE", "VENDOR_MANUFACTURING", "MIXED_GOODS_SERVICES":
	default:
		return nil
	}
	if v.Currency == "" || v.Product == "" || v.Contract == "" || v.Jurisdiction == "" {
		return bad()
	}
	if e := lockPolicyFamily(ctx, tx, v.Key); e != nil {
		return e
	}
	tag, e := tx.Exec(ctx, `INSERT INTO provider_commercial_policy_refs AS old
 (policy_id,policy_key,currency,jurisdiction,contract_type,product,version_label,admin_version,state,event_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
 ON CONFLICT(policy_id) DO UPDATE SET admin_version=excluded.admin_version,state=excluded.state,event_id=excluded.event_id,observed_at=clock_timestamp()
 WHERE old.admin_version<excluded.admin_version AND old.policy_key=excluded.policy_key AND old.version_label=excluded.version_label
 AND old.currency=excluded.currency AND old.jurisdiction=excluded.jurisdiction AND old.contract_type=excluded.contract_type AND old.product=excluded.product`,
		v.ID, v.Key, v.Currency, v.Jurisdiction, v.Contract, v.Product, v.Label, v.Version, v.State, ev.EventID)
	if e != nil || tag.RowsAffected() == 0 {
		return e
	}
	_, e = tx.Exec(ctx, `UPDATE provider_fee_previews SET invalidated_at=clock_timestamp()
 WHERE invalidated_at IS NULL AND (policy_id=$1 OR ($2='ACTIVE' AND policy_key=$3))`, v.ID, v.State, v.Key)
	return e
}

// No purchase or paid-placement route exists. This release intentionally
// grants no commercial entitlement from a role, payment or subscription.
func (s *svc) commercialFeatures(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"items": []map[string]any{
		{"feature": "SUBSCRIPTIONS", "state": "DISABLED", "required": false, "purchase_available": false},
		{"feature": "SPONSORED_PLACEMENTS", "state": "DISABLED", "required": false, "purchase_available": false, "ranking_override": false},
	}})
}
