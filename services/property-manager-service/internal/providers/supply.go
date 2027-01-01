package providers

import (
	"net/http"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func (m *Module) supplyOffers(vendors bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		md, e := m.liveMandate(r.Context(), r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		capability := "maintenance.approve"
		if md.Source == "BUSINESS" {
			capability = "maintenance:write"
		}
		if !slices.Contains(md.Capabilities, capability) {
			domainkit.Fail(w, r, apperrors.PermissionDenied("Supply authority is required for supplier discovery."))
			return
		}
		kind := r.URL.Query().Get("kind")
		if vendors {
			kind = "VENDORS"
		} else if kind == "" {
			kind = "GOODS"
		}
		directory := map[string]string{"VENDORS": "vendors", "GOODS": "products", "SERVICE": "services", "RENTAL": "equipment"}[kind]
		if directory == "" {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose GOODS, SERVICE or RENTAL."))
			return
		}
		q := r.URL.Query()
		if len(q["cursor"]) > 1 || len(q.Get("q")) > 100 || len(q.Get("region")) > 50 {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Check the supplier search and page."))
			return
		}
		cursor := q.Get("cursor")
		if cursor != "" {
			if _, err := ids.ParseV7(cursor); err != nil {
				domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a valid supplier page."))
				return
			}
		}
		if m.artisans == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("The provider directory is not configured."))
			return
		}
		var env struct {
			Data struct {
				Items []map[string]any `json:"items"`
				Next  string           `json:"next_cursor"`
			} `json:"data"`
		}
		search := filters(q, "q", "region", "cursor")
		// Delegated requests open a job for quotation. A fixed booking or
		// emergency callout requires a different authority and demand.
		if kind == "SERVICE" {
			search.Set("mode", "QUOTE")
		}
		e = m.artisans.Do(r.Context(), httpx.Request{Method: http.MethodGet, Path: "/internal/v1/vendor-artisan/managed-supply/" + directory, Query: search}, &env)
		if e != nil {
			domainkit.Fail(w, r, httpx.ToAppError(e))
			return
		}
		items := env.Data.Items
		if kind == "SERVICE" {
			eligible := items[:0]
			for _, item := range items {
				if item["mode"] == "QUOTE" {
					eligible = append(eligible, item)
				}
			}
			items = eligible
		}
		if items == nil {
			items = []map[string]any{}
		}
		next := env.Data.Next
		// These directories use the last published ID as a strict > cursor
		// and have no next_cursor field. A full page may be the last one.
		if len(items) == 50 && (kind == "RENTAL" || kind == "VENDORS") {
			key := "id"
			if kind == "VENDORS" {
				key = "product_id"
			}
			next, _ = items[len(items)-1][key].(string)
		}
		if next != "" {
			if _, err := ids.ParseV7(next); err != nil || next == cursor {
				domainkit.Fail(w, r, apperrors.Unavailable("The supplier page could not be verified."))
				return
			}
		}
		var version int64
		if md.PermissionVersion != nil {
			version = *md.PermissionVersion
		} else if e = m.rt.Pool.QueryRow(r.Context(), "SELECT business_version FROM mandates WHERE id=$1", md.ID).Scan(&version); e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		result := map[string]any{"items": items, "mandate_id": md.ID, "source_version": version, "kind": kind, "source": "artisan-service"}
		if next != "" {
			result["next_cursor"] = next
		}
		domainkit.Data(w, http.StatusOK, result)
	}
}
