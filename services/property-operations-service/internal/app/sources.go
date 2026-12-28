package app

import (
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/go-chi/chi/v5"
)

// workspaceSources lists the legal contexts a person can import or select.
func (s API) workspaceSources(w http.ResponseWriter, r *http.Request) {
	session, _, ok := s.actor(w, r)
	if !ok {
		return
	}
	items, err := s.store.WorkspaceSources(r.Context(), session)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"items": append([]authority.WorkspaceSource{}, items...)})
}

// propertySources maps original property IDs to canonical ones.
func (s API) propertySources(w http.ResponseWriter, r *http.Request) {
	session, active, ok := s.actor(w, r)
	if !ok {
		return
	}
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil || active != id {
		domainkit.Fail(w, r, apperrors.PermissionDenied("Select this workspace before reading its properties."))
		return
	}
	var after ids.ID
	if raw := r.URL.Query().Get("after"); raw != "" {
		if after, err = ids.ParseV7(raw); err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Use the next cursor from the property list."))
			return
		}
	}
	items, err := s.store.PropertySources(r.Context(), session, id, after)
	if err != nil {
		s.inaccessible(w, r, err)
		return
	}
	view := struct {
		Items      []authority.PropertySource `json:"items"`
		NextCursor string                     `json:"next_cursor,omitempty"`
	}{Items: append([]authority.PropertySource{}, items...)}
	if len(items) > 50 {
		view.Items = items[:50]
		view.NextCursor = items[49].Source.String()
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, view)
}
