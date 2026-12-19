package usecases

import (
	"context"
	"encoding/json"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// A remediation examines completed corrective work. It cannot grant a
// financial remedy, reopen a cleared complaint or issue an account sanction.
func validateRemediation(ctx context.Context, tx pgx.Tx, in intakeInput, caller string) error {
	if caller != string(platform.ArtisanService) {
		return apperrors.PermissionDenied("Only the Provider service may submit corrective actions.")
	}
	invalid := apperrors.InvalidRequest("Choose a confirmed report and bind the corrected listing to the proposed actions.")
	var plan domainkit.CorrectivePlan
	raw, e := json.Marshal(in.Attributes["facts"])
	if e != nil || json.Unmarshal(raw, &plan) != nil || !plan.Valid() || in.SourceReference != "remediation:"+plan.ID.String() ||
		in.Attributes["digest"] != plan.Digest() || in.AmountMinor != nil || in.Currency != nil || in.SubjectService != nil || in.SubjectAccountID != nil {
		return invalid
	}
	var valid bool
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM review_cases c LEFT JOIN review_cases a ON a.parent_case_id=c.id AND a.kind='APPEAL'
 WHERE c.id=$1 AND c.source_reference=$2 AND c.source_service='artisan-service' AND c.kind='HIGH_RISK' AND c.state='DECIDED'
 AND c.attributes#>>'{facts,kind}'='REPORT' AND c.attributes#>>'{facts,role}'=$3 AND c.attributes#>>'{facts,listing}'=$4
 AND coalesce(c.attributes#>>'{facts,provenance,service_version}',c.attributes#>>'{facts,provenance,product_version}')=$5::bigint::text
 AND (c.outcome='RESTRICT' AND (a.id IS NULL OR a.outcome='UPHELD') OR c.outcome='CLEARED' AND a.outcome='OVERTURNED'))`,
		plan.SourceCase, "feedback:"+plan.Report.String(), plan.Role, plan.Listing.String(), plan.Original).Scan(&valid)
	if e != nil {
		return e
	}
	if !valid {
		return invalid
	}
	return nil
}
