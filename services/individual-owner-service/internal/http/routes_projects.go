package http

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/individual-owner-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
)

func projectRoutes() []Route {
	const base = "/project-authorizations/{id}"
	const tag = "Project authority"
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
		Command("POST", base+"/approve", "approveProject", tag, "Approve the exact scope and commit one spending ceiling", 200, func(c *Call, in *usecases.ProjectDecision) (domainkit.ProjectGrant, error) {
			return c.S.DecideProject(c.Ctx, c.Subj, c.ID("id"), *in, false)
		}).SteppedUp(),
		Command("POST", base+"/revoke", "revokeProject", tag, "Revoke project authority without erasing commitments", 200, func(c *Call, in *usecases.ProjectDecision) (domainkit.ProjectGrant, error) {
			return c.S.DecideProject(c.Ctx, c.Subj, c.ID("id"), *in, true)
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
