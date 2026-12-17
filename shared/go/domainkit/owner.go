package domainkit

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// OwnerPrefix is the Individual Owner internal API prefix.
const OwnerPrefix = "/internal/v1/owner"

// OwnerMaintenancePayment is the provider-safe view of an assigned Owner job.
// Online states are sourced from Payment readback. Offline acknowledgements
// are separate and do not represent platform funding.
type OwnerMaintenancePayment struct {
	JobID                ids.ID     `json:"job_id"`
	RequestID            ids.ID     `json:"request_id"`
	AmountMinor          int64      `json:"approved_amount_minor"`
	Currency             string     `json:"currency"`
	CollectionMode       string     `json:"collection_mode"`
	CollectionState      string     `json:"collection_state,omitempty"`
	SettlementState      string     `json:"settlement_state,omitempty"`
	FundingConfirmed     bool       `json:"funding_confirmed"`
	ReversedMinor        int64      `json:"reversed_minor"`
	ProviderAcknowledged bool       `json:"provider_acknowledged"`
	ConfirmedRefundMinor int64      `json:"confirmed_refund_minor"`
	RefundPending        bool       `json:"refund_pending"`
	RefundObservedAt     *time.Time `json:"refund_observed_at,omitempty"`
}

// CallOwner performs a signed call to Individual Owner delegating actor (an
// account of this domain, e.g. the manager named on an owner assignment);
// Owner re-authorizes that actor against its own live policy. out receives
// the "data" member. Owner 4xx decisions propagate as they are; outages and
// unknown outcomes become 503 (retry with the same key replays safely).
func (rt *Runtime) CallOwner(ctx context.Context, actor ids.ID, method, path, key string, body, out any) error {
	if rt.Owner == nil {
		return apperrors.Unavailable("Individual Owner is not configured.")
	}
	v := requestcontext.From(ctx)
	v.Actor, v.OrganizationID = requestcontext.Actor{Domain: string(rt.Cfg.Domain), ID: actor}, ids.Nil
	ctx = requestcontext.With(ctx, v)
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	req := httpx.Request{Method: method, Path: OwnerPrefix + path, Body: body, IdempotencyKey: key}
	if p, raw, ok := strings.Cut(path, "?"); ok {
		q, err := url.ParseQuery(raw)
		if err != nil {
			return apperrors.InvalidRequest("Invalid Owner query.")
		}
		req.Path, req.Query = OwnerPrefix+p, q
	}
	if err := rt.Owner.Do(ctx, req, &env); err != nil {
		return httpx.ToAppError(err)
	}
	if out != nil && len(env.Data) > 0 {
		return json.Unmarshal(env.Data, out)
	}
	return nil
}
