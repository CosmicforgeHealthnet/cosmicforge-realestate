package customer

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func validCustomerQuotes(v domainkit.CustomerRFQView, buyer, id ids.ID, now time.Time) bool {
	if v.ID != id || v.Buyer == nil || *v.Buyer != buyer || v.Request.Digest(buyer) != v.Digest || v.Version < 1 ||
		!slices.Contains([]string{"OPEN", "CANCELLED", "EXPIRED"}, v.State) || v.Offers == nil || len(v.Offers) > len(v.Request.Products) {
		return false
	}
	if v.State != "OPEN" {
		return len(v.Offers) == 0
	}
	if !v.Request.Valid(now) {
		return false
	}
	seen := map[ids.ID]bool{}
	for _, o := range v.Offers {
		if !slices.Contains(v.Request.Products, o.RFQProduct) || seen[o.RFQProduct.ID] || o.ID.ValidateV7() != nil || o.SKU.ValidateV7() != nil || o.Version < 1 ||
			!domainkit.ValidStockQuantity(o.Quantity, v.Request.Unit) || !o.Expires.After(now) || o.Expires.After(v.Request.Due) || o.Price < 1 || o.Tax < 0 || o.Shipping < 0 || o.Lead < 0 {
			return false
		}
		seen[o.RFQProduct.ID] = true
	}
	return true
}

func (s *svc) buyerRFQ(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if s.deps.Artisans == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Supplier quotations are unavailable."))
			return
		}
		buyer := domainkit.ActorID(r.Context())
		path := "/internal/v1/vendor-artisan/customer-rfqs"
		stale := apperrors.Conflict("RFQ_CHANGED", "Refresh the request and its current offers.")
		if action == "list" {
			var out struct {
				Data struct {
					Items []struct {
						domainkit.CustomerRFQReceipt
						Buyer    *ids.ID   `json:"buyer_id,omitempty"`
						Deadline time.Time `json:"deadline"`
						Budget   int64     `json:"budget_minor"`
						Region   string    `json:"region"`
					} `json:"items"`
					Next *ids.ID `json:"next_before"`
				}
			}
			query := url.Values{}
			cursor := r.URL.Query().Get("before")
			if cursor != "" {
				before, e := ids.ParseV7(cursor)
				if e != nil {
					domainkit.Fail(w, r, apperrors.InvalidRequest("Invalid quote cursor."))
					return
				}
				cursor = before.String()
				query.Set("before", cursor)
			}
			if e := s.deps.Artisans.Do(r.Context(), httpx.Request{Method: "GET", Path: path, Query: query}, &out); e != nil {
				domainkit.Fail(w, r, httpx.ToAppError(e))
				return
			}
			if out.Data.Items == nil || len(out.Data.Items) > 50 {
				domainkit.Fail(w, r, stale)
				return
			}
			for i := range out.Data.Items {
				row := &out.Data.Items[i]
				if row.Buyer == nil || *row.Buyer != buyer || row.ID.ValidateV7() != nil || cursor != "" && row.ID.String() >= cursor || len(row.Digest) != 64 || row.Version < 1 ||
					!slices.Contains([]string{"OPEN", "CANCELLED", "EXPIRED"}, row.State) || row.Budget <= 0 || row.Deadline.IsZero() {
					domainkit.Fail(w, r, stale)
					return
				}
				row.Buyer = nil
				cursor = row.ID.String()
			}
			if out.Data.Next != nil && (len(out.Data.Items) != 50 || out.Data.Next.String() != cursor) {
				domainkit.Fail(w, r, stale)
				return
			}
			domainkit.Data(w, http.StatusOK, out.Data)
			return
		}
		var id ids.ID
		if action != "create" {
			var e error
			id, e = pathID(r)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			path += "/" + id.String()
		}
		if action == "read" {
			var out struct{ Data domainkit.CustomerRFQView }
			if e := s.deps.Artisans.Do(r.Context(), httpx.Request{Method: "GET", Path: path}, &out); e != nil {
				domainkit.Fail(w, r, httpx.ToAppError(e))
				return
			}
			if !validCustomerQuotes(out.Data, buyer, id, s.rt.Now()) {
				domainkit.Fail(w, r, stale)
				return
			}
			out.Data.Buyer = nil
			domainkit.Data(w, http.StatusOK, out.Data)
			return
		}
		var q domainkit.CustomerRFQ
		var cancel domainkit.CustomerRFQCancel
		var body any = &q
		state, status := "OPEN", http.StatusCreated
		if action == "cancel" {
			body = &cancel
			path += "/cancel"
			state, status = "CANCELLED", http.StatusOK
		}
		var out struct{ Data domainkit.CustomerRFQReceipt }
		pre := func(ctx context.Context) error {
			digest := cancel.Digest
			if action == "create" {
				if !q.Valid(s.rt.Now()) {
					return apperrors.InvalidRequest("Choose current RFQ products, a valid quantity and unit, region, budget and future dates.")
				}
				digest = q.Digest(buyer)
			} else if cancel.Version < 1 || len(cancel.Digest) != 64 {
				return apperrors.InvalidRequest("Supply the request version and digest.")
			}
			key := security.SHA256Hex([]byte(buyer.String() + ":" + path + ":" + r.Header.Get("Idempotency-Key")))
			if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: path, IdempotencyKey: key, Body: body}, &out); e != nil {
				return httpx.ToAppError(e)
			}
			v := out.Data
			if v.ID.ValidateV7() != nil || action == "cancel" && v.ID != id || v.State != state || v.Version != cancel.Version+1 || v.Digest != digest {
				return stale
			}
			return nil
		}
		name := "customer.rfq." + action
		s.rt.CommandWithPre(w, r, name, body, pre, func(context.Context, pgx.Tx) (domainkit.Change, error) {
			return domainkit.Change{Status: status, Body: out.Data, Audit: &audit.Event{Action: name, TargetType: "rfq", TargetID: out.Data.ID}}, nil
		})
	}
}
