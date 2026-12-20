package app

import (
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/go-chi/chi/v5"
)

func (s API) properties(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	session, active, ok := s.actor(w, r)
	if !ok {
		return
	}
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A workspace UUID is required."))
		return
	}
	if active.IsZero() || active != id {
		domainkit.Fail(w, r, apperrors.PermissionDenied("Select this workspace before reading its properties."))
		return
	}
	var after ids.ID
	if raw := r.URL.Query().Get("after"); raw != "" {
		after, err = ids.ParseV7(raw)
		if err != nil || len(r.URL.Query()["after"]) != 1 {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Use the next cursor from the property list."))
			return
		}
	}
	items, err := s.store.Properties(r.Context(), session, active, after)
	if err != nil {
		s.inaccessible(w, r, err)
		return
	}
	view := struct {
		Items      []authority.Property `json:"items"`
		NextCursor string               `json:"next_cursor,omitempty"`
	}{Items: items}
	if len(items) > 50 {
		view.Items = items[:50]
		view.NextCursor = items[49].ID.String()
	}
	domainkit.Data(w, http.StatusOK, view)
}
