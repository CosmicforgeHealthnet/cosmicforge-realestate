package businesshttp

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"net/http"
)

func (h *Handler) projectDefectAuthority(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	p, e := h.projectSnapshotFor(r.Context(), id, true, true)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	a, e := domainkit.AcceptedProject(p.Grant, p.Schedule, p.Receipt, h.Auth.Service.Now())
	a.Organization = p.Organisation.String()
	reply(w, r, 200, a, e)
}

func (h *Handler) projectDefects(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	p, e := h.projectSnapshotFor(r.Context(), id, false, true)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	write, cap := r.Method == "POST", "projects:read"
	if write {
		cap = "projects:write"
	}
	t, _, e := h.authorize(r.Context(), h.Auth.Service.Pool, cap, "PROPERTY", p.Grant.Property, write)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	if t.Organisation != p.Organisation {
		reply(w, r, 0, nil, projectMissing())
		return
	}
	a, e := domainkit.AcceptedProject(p.Grant, p.Schedule, p.Receipt, h.Auth.Service.Now())
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	a.Organization = t.Organisation.String()
	ctx := requestcontext.WithOrganization(requestcontext.WithActor(r.Context(), requestcontext.Actor{Domain: string(platform.DomainBusinessOperations), ID: t.Account}), t.Organisation)
	var in *domainkit.ProjectDefectInput
	var key string
	if write {
		in = &domainkit.ProjectDefectInput{}
		if !decode(w, r, in) {
			return
		}
		k := r.Header.Get("Idempotency-Key")
		if len(k) < 8 || len(k) > 128 {
			reply(w, r, 0, nil, projectConflict())
			return
		}
		key = security.SHA256Hex([]byte(t.Organisation.String() + "|" + t.Account.String() + "|project-defect|" + id.String() + "|" + k))
	}
	out, e := a.Defects(ctx, h.Projects, in, key, r.URL.Query().Get("before"))
	reply(w, r, 200, out, e)
}
