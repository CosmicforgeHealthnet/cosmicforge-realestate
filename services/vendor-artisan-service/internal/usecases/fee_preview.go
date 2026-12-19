package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

const displayEpoch = `SELECT coalesce(sum(admin_version),0)::text FROM provider_commercial_policy_refs WHERE policy_key=$1`

// No stored display or Admin notification substitutes for live Payment terms.
// Resolve without holding database locks, then reject a changed policy epoch,
// withdrawn quote or stale price book before recording the observation.
func (s *svc) feePreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	id, e := ids.ParseV7(r.URL.Query().Get("preview_id"))
	key := r.URL.Query().Get("kind")
	if key == "" {
		key = "VENDOR_GOODS"
	}
	if e != nil || key != "VENDOR_GOODS" && key != "VENDOR_WHOLESALE" && key != "ARTISAN_SERVICE" && key != "ARTISAN_RECURRING" && key != "ARTISAN_MANPOWER" && key != "ARTISAN_TRADE" {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a price preview, job quote or eligible service payment."))
		return
	}
	basis, e := s.previewBasis(ctx, s.rt.Pool, id, key)
	if errors.Is(e, pgx.ErrNoRows) {
		e = apperrors.NotFound("PREVIEW_NOT_CURRENT", "Choose a current price or service quote.")
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	unavailable := apperrors.Unavailable("Current approved fees and taxes are unavailable.")
	var epoch string
	if s.payment == nil || basis.Currency != "NGN" || s.rt.Pool.QueryRow(ctx, displayEpoch, key).Scan(&epoch) != nil {
		domainkit.Fail(w, r, unavailable)
		return
	}
	var env struct{ Data displayPolicy }
	e = s.payment.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/financial-policies/resolve", Body: map[string]any{
		"policy_key": key, "currency": basis.Currency, "jurisdiction": "NG", "contract_type": basis.Contract, "product": basis.Product, "effective_at": s.rt.Now().UTC(),
	}}, &env)
	if e != nil {
		domainkit.Fail(w, r, unavailable)
		return
	}
	out, expires, e := basis.display(id, env.Data, s.rt.Now())
	if e != nil {
		domainkit.Fail(w, r, unavailable)
		return
	}
	ref, e := s.recordFee(ctx, id, basis, epoch, env.Data, expires, out)
	if e != nil {
		domainkit.Fail(w, r, unavailable)
		return
	}
	out["fee_preview_id"] = ref
	domainkit.Data(w, http.StatusOK, out)
}
func (s *svc) recordFee(ctx context.Context, id ids.ID, basis feeBasis, epoch string, p displayPolicy, expires time.Time, body map[string]any) (ids.ID, error) {
	raw, e := json.Marshal(body)
	if e != nil {
		return ids.Nil, e
	}
	digest := security.SHA256Hex(raw)
	actor := domainkit.ActorID(ctx)
	var price, job, booking *ids.ID
	if basis.Key == "VENDOR_GOODS" || basis.Key == "VENDOR_WHOLESALE" {
		price = &id
	} else if basis.Job {
		job = &id
	} else {
		booking = &id
	}
	var ref ids.ID
	e = pgx.BeginFunc(ctx, s.rt.Pool, func(tx pgx.Tx) error {
		if e := lockPolicyFamily(ctx, tx, p.Key); e != nil {
			return e
		}
		var current string
		if e := tx.QueryRow(ctx, displayEpoch, p.Key).Scan(&current); e != nil {
			return e
		}
		refreshed, e := s.previewBasis(ctx, tx, id, basis.Key)
		if e != nil {
			return e
		}
		if current != epoch || refreshed != basis || !expires.After(s.rt.Now()) {
			return errors.New("pricing changed during readback")
		}
		if _, e = tx.Exec(ctx, `UPDATE provider_fee_previews SET invalidated_at=clock_timestamp()
 WHERE created_by=$1 AND (price_preview_id=$2 OR job_quote_id=$3 OR booking_payment_id=$5) AND digest<>$4 AND invalidated_at IS NULL`, actor, price, job, digest, booking); e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO provider_fee_previews(id,created_by,price_preview_id,job_quote_id,policy_id,policy_key,policy_version,payload,digest,expires_at,booking_payment_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT(created_by,digest) WHERE invalidated_at IS NULL DO NOTHING`, ids.New(), actor, price, job, p.ID, p.Key, p.Version, body, digest, expires, booking)
		if e != nil {
			return e
		}
		return tx.QueryRow(ctx, "SELECT id FROM provider_fee_previews WHERE created_by=$1 AND digest=$2 AND invalidated_at IS NULL", actor, digest).Scan(&ref)
	})
	return ref, e
}
