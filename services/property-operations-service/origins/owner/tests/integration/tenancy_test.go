package integration

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"strings"
	"time"
)

func withPayment(h *harness) { h.pay = &fakePayment{status: "VERIFIED", match: "MATCH"} }

func (h *harness) admin(method, path string, body any) result {
	h.t.Helper()
	return h.do(call{method: method, path: internal + path, as: platform.AdminService, delegate: adminActor(), key: key(), body: body})
}

func (h *harness) customerMedia(c *serviceauth.Delegation, class string) ids.ID {
	id := ids.New()
	h.media.mu.Lock()
	h.media.files[id] = media.Media{MediaID: id, OwnerDomain: string(platform.DomainMarketplace), OwnerType: "USER", OwnerID: c.ActorID,
		MediaClass: class, Status: "READY", MimeType: "image/jpeg", AccessClassification: "PRIVATE"}
	h.media.mu.Unlock()
	return id
}

func (h *harness) agreementTemplate(kind string, required ...string) ids.ID {
	h.t.Helper()
	var clauses []map[string]any
	for _, c := range required {
		clauses = append(clauses, map[string]any{"code": c, "title": c, "required": true})
	}
	r := h.admin("POST", "/admin/agreement-templates", map[string]any{"code": "NG_" + kind, "country": "NG", "agreement_kind": kind,
		"title": "Standard " + strings.ToLower(kind), "document_media_id": ids.New(), "clauses": clauses})
	h.expect(r, 201, "")
	var v usecases.AgreementTemplateView
	r.data(h.t, &v)
	return v.ID
}

func day(t time.Time, days int) string { return t.AddDate(0, 0, days).Format(time.DateOnly) }

func (h *harness) prepareDraft(o *owner, a usecases.AgreementView, tpl ids.ID, clauses []string) usecases.AgreementView {
	h.t.Helper()
	terms := a.CurrentVersion.Terms
	terms.Clauses = clauses
	doc := h.media.put(o.id, "DOCUMENT", "READY")
	r := h.write(o, "PATCH", "/agreements/"+a.ID.String(), a.Version, map[string]any{"template_id": tpl, "terms": terms, "document_media_id": doc})
	h.expect(r, 200, "")
	r.data(h.t, &a)
	return a
}

func (h *harness) signOffline(o *owner, c *serviceauth.Delegation, a usecases.AgreementView) usecases.AgreementView {
	h.t.Helper()
	apath := "/agreements/" + a.ID.String()
	h.expect(h.post(o, apath+"/submit-review", nil), 200, "")
	h.expect(h.post(o, apath+"/send-for-signature", map[string]any{"method": "OFFLINE"}), 200, "")
	h.get(o, apath).data(h.t, &a)
	for _, p := range a.Participants {
		scan := h.media.put(o.id, "DOCUMENT", "READY")
		h.expect(h.post(o, apath+"/signatures", map[string]any{"participant_id": p.ID, "evidence_media_id": scan, "signed_at": h.clock.now()}), 200, "")
	}
	if c != nil {
		h.expect(h.asCustomer(c, "POST", apath+"/customer-action", map[string]any{"action": "CONFIRM_SIGNATURE"}), 200, "")
	}
	h.get(o, apath).data(h.t, &a)
	if a.Status != "FULLY_SIGNED" {
		h.t.Fatalf("not fully signed: %+v", a.Signatures)
	}
	return a
}

func (h *harness) runJobs(names ...string) {
	h.t.Helper()
	for _, j := range h.app.Service.DomainJobs(usecases.JobConfig{Owner: "test", Batch: 50}) {
		for _, n := range names {
			if j.Name == n {
				if err := j.Run(context.Background()); err != nil {
					h.t.Fatalf("job %s: %v", n, err)
				}
			}
		}
	}
}
