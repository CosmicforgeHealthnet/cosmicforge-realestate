package usecases

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const companyWorkspace = "COMPANY_WORKSPACE"

// The Business source attests its current primary representative, membership,
// verification references and company mapping. A service-only token, caller-
// supplied actor or actor of another domain cannot replace that delegation.
func companyDelegation(ctx context.Context) (serviceauth.Delegation, bool) {
	p, ok := serviceauth.PrincipalFrom(ctx)
	d := p.Delegation
	return d, ok && p.Service == platform.BusinessOperationsService && d.ActorDomain == platform.DomainBusinessOperations &&
		d.ActorID.ValidateV7() == nil && d.OrganizationID.ValidateV7() == nil
}

func companyReference(ref string) bool {
	id, ok := strings.CutPrefix(ref, "company-workspace:")
	return ok && companyID(id)
}

// The digest pins a review to an ordered snapshot. It proves neither title
// nor representative authority and confers no account or workspace powers.
func companyEvidence(ref string, org ids.ID, attrs map[string]any) bool {
	fields := [...]string{
		"organisation_id", "workspace_id", "party_id", "representative_account_id",
		"membership_id", "kyb_case_id", "evidence_id",
	}
	if !companyReference(ref) || len(attrs) != len(fields)+3 || attrs["organisation_id"] != org.String() || attrs["reason_code"] != "PROTECTIVE_REVIEW_REQUEST" {
		return false
	}
	values := []string{"company-workspace-v1", ref}
	seen := map[string]bool{strings.TrimPrefix(ref, "company-workspace:"): true}
	for _, key := range fields {
		value, ok := attrs[key].(string)
		if !ok || !companyID(value) || seen[value] {
			return false
		}
		values = append(values, value)
		seen[value] = true
	}
	raw, ok := attrs["source_version"].(string)
	version, err := strconv.ParseInt(raw, 10, 64)
	if !ok || err != nil || version < 1 || strconv.FormatInt(version, 10) != raw {
		return false
	}
	values = append(values, raw, "PROTECTIVE_REVIEW_REQUEST")
	sum := sha256.Sum256([]byte(strings.Join(values, "\n")))
	return attrs["digest"] == hex.EncodeToString(sum[:])
}

func validateCompanyIntake(ctx context.Context, in intakeInput) error {
	if in.Kind != companyWorkspace {
		return nil
	}
	d, ok := companyDelegation(ctx)
	if !ok || in.Attributes["representative_account_id"] != d.ActorID.String() || in.Attributes["organisation_id"] != d.OrganizationID.String() {
		return apperrors.PermissionDenied("Only the requesting Business representative can open this company review.")
	}
	if in.Title != "Company workspace review" || in.Summary != "" || in.AmountMinor != nil || in.Currency != nil || in.SubjectService != nil || in.SubjectAccountID != nil ||
		!companyEvidence(in.SourceReference, d.OrganizationID, in.Attributes) {
		return apperrors.InvalidRequest("Supply the exact company, representative, source evidence and version for review.")
	}
	return nil
}

func (c Case) validCompanyEvidence() bool {
	return c.SourceService == string(platform.BusinessOperationsService) && c.OrganisationID != nil &&
		companyEvidence(c.SourceReference, *c.OrganisationID, c.Attributes)
}

func (c Case) matchesRepresentative(ctx context.Context) bool {
	if c.Kind != companyWorkspace {
		return true
	}
	d, ok := companyDelegation(ctx)
	return ok && c.validCompanyEvidence() && d.OrganizationID == *c.OrganisationID && c.Attributes["representative_account_id"] == d.ActorID.String()
}

func (c Case) checkReviewBasis(in versionInput) error {
	if c.Kind != companyWorkspace {
		return nil
	}
	if in.Version != c.Version || in.EvidenceDigest == "" || in.EvidenceDigest != c.Attributes["digest"] || !c.validCompanyEvidence() {
		return apperrors.Conflict("COMPANY_WORKSPACE_CHANGED", "Confirm the exact company case version and evidence digest.")
	}
	return nil
}

func companyID(raw string) bool {
	id, err := ids.ParseV7(raw)
	return err == nil && id.String() == raw
}

// The signed source receipt preserves its binding and decisions. Staff
// rationales remain accessible through the existing Admin case detail.
func (c Case) sourceReceipt() Case {
	if c.Kind != companyWorkspace {
		return c
	}
	receipt := c.staffReceipt()
	receipt.Attributes = c.Attributes
	receipt.OrganisationID = c.OrganisationID
	return receipt
}
