package usecases

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const propertyMatch = "PROPERTY_MATCH"

// The source service owns authority on both sides. A user delegation or a
// single organisation is insufficient to raise or read a cross-origin case.
func matchSourceAllowed(r *http.Request) bool {
	p, ok := serviceauth.PrincipalFrom(r.Context())
	d := p.Delegation
	return ok && p.Service == platform.PropertyOperationsService && d.ActorID.IsZero() &&
		d.ActorSessionID.IsZero() && d.ActorDomain == "" && d.OrganizationID.IsZero()
}

func matchIdentifier(raw string) bool {
	id, err := ids.ParseV7(raw)
	return err == nil && id.String() == raw
}

func matchReference(ref string) bool {
	v, ok := strings.CutPrefix(ref, "property-match:")
	return ok && matchIdentifier(v)
}

// The digest pins a review to an ordered Owner and Business pair. The two
// legacy identifiers may collide across namespaces. A separate comparison
// evidence ID is mandatory. A digest authenticates no title by itself.
func matchEvidence(ref string, attrs map[string]any) bool {
	fields := [...]string{
		"owner_property_id", "owner_source_property_id", "owner_workspace_id", "owner_title_case_id",
		"business_property_id", "business_source_property_id", "business_workspace_id", "business_title_case_id",
		"match_evidence_id", "owner_version", "business_version",
	}
	if !matchReference(ref) || len(attrs) != len(fields)+1 {
		return false
	}
	values := []string{"property-match-v1", ref}
	for _, key := range fields {
		value, ok := attrs[key].(string)
		if !ok {
			return false
		}
		if strings.HasSuffix(key, "_version") {
			version, err := strconv.ParseInt(value, 10, 64)
			if err != nil || version < 1 || strconv.FormatInt(version, 10) != value {
				return false
			}
		} else if !matchIdentifier(value) {
			return false
		}
		values = append(values, value)
	}
	if attrs["owner_property_id"] == attrs["business_property_id"] ||
		attrs["owner_workspace_id"] == attrs["business_workspace_id"] ||
		attrs["owner_title_case_id"] == attrs["business_title_case_id"] {
		return false
	}
	evidence := attrs["match_evidence_id"].(string)
	for _, key := range fields {
		if key != "match_evidence_id" && attrs[key] == evidence {
			return false
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(values, "\n")))
	return ref != "property-match:"+evidence && attrs["digest"] == hex.EncodeToString(sum[:])
}

func validateMatchIntake(in intakeInput, caller string) error {
	if (caller == string(platform.PropertyOperationsService)) != (in.Kind == propertyMatch) {
		return apperrors.PermissionDenied("Property Operations can submit only its own property match reviews.")
	}
	if in.Kind == propertyMatch && (in.Title != "Property match review" || in.Summary != "" ||
		in.SubjectService != nil || in.SubjectAccountID != nil || in.AmountMinor != nil || in.Currency != nil ||
		!matchEvidence(in.SourceReference, in.Attributes)) {
		return apperrors.InvalidRequest("Supply the exact property pair, title cases, comparison evidence and digest.")
	}
	return nil
}

func (c Case) checkMatchBasis(in versionInput) error {
	if c.Kind != propertyMatch {
		return nil
	}
	if in.Version != c.Version || in.EvidenceDigest == "" || in.EvidenceDigest != c.Attributes["digest"] ||
		c.SourceService != string(platform.PropertyOperationsService) || !matchEvidence(c.SourceReference, c.Attributes) {
		return apperrors.Conflict("PROPERTY_MATCH_CHANGED", "Confirm the exact case version and property evidence digest.")
	}
	return nil
}

// Signed polling needs the bound evidence, status and two reviewer IDs, not
// the private review notes or either staff member's free-text rationale.
func (c Case) sourceReceipt() Case {
	if c.Kind != propertyMatch && c.Kind != companyWorkspace {
		return c
	}
	receipt := c.staffReceipt()
	receipt.Attributes = c.Attributes
	receipt.OrganisationID = c.OrganisationID
	return receipt
}
