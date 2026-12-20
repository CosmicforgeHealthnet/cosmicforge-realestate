package usecases

import (
	"context"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func (c Case) privateCase() bool {
	if c.Kind == propertyMatch || c.Kind == companyWorkspace {
		return true
	}
	if c.SourceService != string(platform.ArtisanService) {
		return false
	}
	appellant, _ := c.Attributes["appellant_reference"].(string)
	return c.Kind == "PROVIDER_REMEDIATION" || c.Kind == "MODERATION" || strings.HasPrefix(c.SourceReference, "feedback:") || c.Kind == "APPEAL" && strings.HasPrefix(appellant, "feedback:")
}

// Keep private evidence, free text and rationales out of lists and replayable
// staff command receipts. The originating service still sees its signed case.
func (c Case) staffReceipt() Case {
	if !c.privateCase() {
		return c
	}
	return Case{ID: c.ID, Kind: c.Kind, ReviewOnly: c.ReviewOnly, SourceService: c.SourceService, SourceReference: c.SourceReference,
		ParentCaseID: c.ParentCaseID, State: c.State, AssigneeID: c.AssigneeID, ProposedBy: c.ProposedBy,
		ProposedOutcome: c.ProposedOutcome, DecidedBy: c.DecidedBy, Outcome: c.Outcome, DecidedAt: c.DecidedAt,
		Version: c.Version, CreatedAt: c.CreatedAt, Attributes: map[string]any{}}
}

// The reviewer must claim this exact case first. A supervisor can inspect
// a submitted proposal, then only its actual checker retains checker access.
func (c Case) authorizeEvidence(ctx context.Context) error {
	if !c.privateCase() {
		return nil
	}
	a, ok := domainkit.AccountFrom(ctx)
	if ok && a.HasRole(RoleReviewer) && c.AssigneeID != nil && *c.AssigneeID == a.ID {
		return nil
	}
	if ok && a.HasRole(RoleSupervisor) && c.ProposedBy != nil && *c.ProposedBy != a.ID {
		if c.State == "PROPOSED" || c.State == "DECIDED" && c.DecidedBy != nil && *c.DecidedBy == a.ID {
			return nil
		}
	}
	return apperrors.PermissionDenied("Claim this case or review its submitted proposal to access evidence.")
}
