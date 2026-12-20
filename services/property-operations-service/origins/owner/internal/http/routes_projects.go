package http

import (
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
)

func projectRoutes() []Route {
	const base = "/project-authorizations/{id}"
	const tag = "Project authority"
	photo := Query(base+"/handover/evidence", "readProjectPhoto", tag, "Review a photograph for the inspected report before accepting handover", func(c *Call, in *domainkit.ProjectPhoto) (domainkit.VisitLink, error) {
		return c.S.ProjectPhoto(c.Ctx, c.Subj, c.ID("id"), *in)
	})
	handler := photo.handler
	photo.handler = func(h *Handler, rt Route) http.HandlerFunc {
		next := handler(h, rt)
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			next(w, r)
		}
	}
	read := func(c *Call) (domainkit.ProjectGrant, error) { return c.S.ReadProject(c.Ctx, c.Subj, c.ID("id")) }
	schedule := func(c *Call) (domainkit.ProjectSchedule, error) {
		return c.S.ProjectSchedule(c.Ctx, c.Subj, c.ID("id"), c.Query("digest"))
	}
	return []Route{
		Get("/managed-supply/{id}", "readManagedSupply", "_Supply authority", "Assigned supply command for the signed Artisan service", func(c *Call) (domainkit.ManagedGrant, error) { return c.S.ManagedSupply(c.Ctx, c.Subj, c.ID("id")) }).Internal(),
		Command("POST", "/project-authorizations", "proposeProject", tag, "Propose a property project and request the other principals' consent", 201, func(c *Call, in *usecases.ProjectProposal) (domainkit.ProjectGrant, error) {
			return c.S.ProposeProject(c.Ctx, c.Subj, *in)
		}).SteppedUp(),
		Get(base, "readProject", tag, "Review an exact project proposal or decision", read),
		photo,
		Command("POST", base+"/approve", "approveProject", tag, "Approve the exact scope and commit one spending ceiling", 200, func(c *Call, in *usecases.ProjectDecision) (domainkit.ProjectGrant, error) {
			return c.S.DecideProject(c.Ctx, c.Subj, c.ID("id"), *in, false)
		}).SteppedUp(),
		Command("POST", base+"/revoke", "revokeProject", tag, "Revoke project authority without erasing commitments", 200, func(c *Call, in *usecases.ProjectDecision) (domainkit.ProjectGrant, error) {
			return c.S.DecideProject(c.Ctx, c.Subj, c.ID("id"), *in, true)
		}).SteppedUp(),
		Get(base+"/defect-authority", "readProjectDefectAuthority", "_Project authority", "Professional Services only. Confirm an accepted handover without spending access", func(c *Call) (domainkit.DefectAuthority, error) {
			return c.S.ProjectDefectAuthority(c.Ctx, c.Subj, c.ID("id"))
		}).Internal(),
		Get(base+"/handover/defects", "readProjectDefects", tag, "Read current principal-contractor defects and independent findings", func(c *Call) (domainkit.ProjectDefects, error) {
			return c.S.ProjectDefects(c.Ctx, c.Subj, c.ID("id"), nil, "", c.Query("before"))
		}).Q(Param{Name: "before"}),
		CommandPre("POST", base+"/handover/defects", "reportProjectDefect", tag, "Report a general construction defect against the accepted handover", 200,
			func(c *Call, in *domainkit.ProjectDefectInput) (domainkit.ProjectDefects, error) {
				return c.S.ProjectDefects(c.Ctx, c.Subj, c.ID("id"), in, c.DownstreamKey("property-project-defect"), "")
			},
			func(c *Call, in *domainkit.ProjectDefectInput, out domainkit.ProjectDefects) (domainkit.ProjectDefects, error) {
				return c.S.BindProjectDefect(c.Ctx, c.Subj, c.ID("id"), out)
			}).SteppedUp(),
		Get(base+"/handover/aftercare", "readProjectAftercare", tag, "Read current cleaning and preventive maintenance after acceptance", func(c *Call) (domainkit.ProjectAftercare, error) {
			return c.S.ProjectAftercare(c.Ctx, c.Subj, c.ID("id"), nil)
		}),
		Command("POST", base+"/handover/aftercare", "linkProjectAftercare", tag, "Link cleaning and preventive work opened for this property after acceptance", 201, func(c *Call, in *domainkit.ProjectAftercareInput) (domainkit.ProjectAftercare, error) {
			return c.S.ProjectAftercare(c.Ctx, c.Subj, c.ID("id"), in)
		}).SteppedUp(),
		Get(base+"/handover", "reviewProjectHandover", tag, "Review inspected supply totals and completed site evidence or read a prior acceptance", func(c *Call) (domainkit.ProjectReceipt, error) { return c.S.ProjectHandover(c.Ctx, c.Subj, c.ID("id")) }),
		CommandPre("POST", base+"/handover", "acceptProjectHandover", tag, "Accept exact independent findings and close project spending authority", 200,
			func(c *Call, in *usecases.ProjectDecision) (domainkit.ProjectReceipt, error) {
				return c.S.ProjectHandover(c.Ctx, c.Subj, c.ID("id"))
			},
			func(c *Call, in *usecases.ProjectDecision, receipt domainkit.ProjectReceipt) (domainkit.ProjectReceipt, error) {
				return c.S.AcceptProjectHandover(c.Ctx, c.Subj, c.ID("id"), *in, receipt)
			}).SteppedUp(),
		Get(base+"/schedule", "reviewProjectSchedule", tag, "Review the inspector-checked bill of quantities", schedule),
		CommandPre("POST", base+"/schedule", "approveProjectSchedule", tag, "Approve the exact version and digest of the inspector-checked schedule", 200,
			func(c *Call, in *usecases.ProjectDecision) (domainkit.ProjectSchedule, error) {
				return c.S.ProjectSchedule(c.Ctx, c.Subj, c.ID("id"), in.Digest)
			},
			func(c *Call, in *usecases.ProjectDecision, p domainkit.ProjectSchedule) (domainkit.ProjectSchedule, error) {
				return c.S.ApproveSchedule(c.Ctx, c.Subj, c.ID("id"), *in, p)
			}).SteppedUp(),
		Get(base, "professionalReadGrant", "_Project authority", "Professional Services only. Read current property authority and consent", read).Internal(),
		Get(base+"/schedule", "professionalReadSchedule", "_Project authority", "Professional Services only. Check the owner-approved schedule digest", schedule).Internal().Q(Param{Name: "digest", Required: true}),
	}
}
