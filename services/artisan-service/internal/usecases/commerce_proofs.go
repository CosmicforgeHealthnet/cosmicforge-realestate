package usecases

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// Resolve only the evidence referenced by the approved publication. Marketplace
// supplies no seller identity, case identifiers or verification status.
type saleScope struct {
	Product, Workspace, Category, Legal, CategoryProof, LegalProof, Subject, Policy ids.ID
	Requirement, Key                                                                string
}

const saleScopeSQL = `SELECT p.id,p.workspace_id,c.id,l.id,c.verification_id,l.verification_id,l.subject_id,pr.policy_id,l.requirement_key,c.category_key
 FROM vendor_products p
 JOIN vendor_publication_reviews pr ON pr.product_id=p.id AND pr.version=p.version AND pr.decision='KEEP'
 JOIN provider_eligibility_reviews r ON r.category_case_id=pr.category_case_id AND r.state='APPROVED' AND r.expires_at>clock_timestamp()
 JOIN provider_category_verification_cases c ON c.id=r.category_case_id AND c.workspace_id=p.workspace_id
 AND c.provider_role='VENDOR' AND c.verification_id=r.category_verification_id
 JOIN provider_workspace_verification_cases l ON l.id=r.legal_case_id AND l.workspace_id=p.workspace_id AND l.verification_id=r.legal_verification_id
 JOIN provider_category_grants cg ON cg.category_case_id=c.id AND cg.state='ACTIVE' AND cg.workspace_id=p.workspace_id AND cg.category_key=c.category_key
 JOIN provider_role_grants g ON g.id=cg.role_id AND g.role='VENDOR' AND g.state='ACTIVE'
 JOIN provider_workspaces w ON w.id=p.workspace_id
 JOIN provider_taxonomy_schema_drafts draft ON draft.node_id=p.category_type_id
 JOIN provider_publication_policies policy ON policy.id=pr.policy_id AND policy.type_id=draft.node_id AND policy.schema_version=draft.version
 JOIN domain_accounts a ON a.id=w.created_by AND a.status='ACTIVE'
 WHERE p.id=ANY($1::uuid[]) AND p.state='PUBLISHED' AND p.recall_state=''
 AND policy.id=(SELECT id FROM provider_publication_policies WHERE type_id=p.category_type_id
 AND effective_at<=statement_timestamp() ORDER BY revision DESC LIMIT 1)
 ORDER BY p.id`

func saleScopes(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, lines []domainkit.QuotedLine, lock bool) ([]saleScope, error) {
	products := make(map[ids.ID]bool)
	var keys []ids.ID
	for _, line := range lines {
		if !products[line.Product] {
			products[line.Product] = true
			keys = append(keys, line.Product)
		}
	}
	sql := saleScopeSQL
	if lock {
		sql += " FOR SHARE OF p,pr,g,cg,r,l,c,w,a,draft"
	}
	rows, err := db.Query(ctx, sql, keys)
	if err != nil {
		return nil, err
	}
	scopes, err := pgx.CollectRows(rows, pgx.RowToStructByPos[saleScope])
	if err == nil && (len(scopes) != len(keys) || len(keys) == 0) {
		err = staleSale()
	}
	return scopes, err
}

func quoteCategories(q domainkit.CommerceQuote, scopes []saleScope) map[string]string {
	keys := make(map[ids.ID]string, len(scopes))
	for _, scope := range scopes {
		keys[scope.Product] = scope.Key
	}
	out := make(map[string]string, len(q.Lines)+1)
	for _, line := range q.Lines {
		out[line.Variant.String()] = keys[line.Product]
	}
	if q.Visit != nil {
		out["labour-"+q.Visit.Booking.String()] = q.Visit.Terms.Service.Category
	}
	return out
}

func staleSale() error {
	return apperrors.Conflict("SALE_CHANGED", "Seller eligibility, product terms or price changed. Request a new quote.")
}

type saleChecks struct {
	scopes     []saleScope
	validUntil time.Time
}

func (s *svc) verifySale(ctx context.Context, q domainkit.CommerceQuote) (saleChecks, error) {
	scopes, err := saleScopes(ctx, s.rt.Pool, q.Lines, false)
	checks := saleChecks{scopes, q.Expires}
	if err != nil {
		return checks, err
	}
	if q.Visit != nil {
		if err = s.verifyInstallation(ctx, q, scopes); err != nil {
			return checks, err
		}
	}
	return s.verifyScopes(ctx, checks, vendorRole)
}

func (s *svc) verifyScopes(ctx context.Context, checks saleChecks, role string) (saleChecks, error) {
	seen := map[ids.ID]bool{}
	for _, v := range checks.scopes {
		var e error
		checks.validUntil, e = s.requiredCover(ctx, v, checks.validUntil)
		if e != nil {
			return checks, e
		}
		proofs := []workspaceVerification{
			{ID: v.Legal, WorkspaceID: v.Workspace, Requirement: v.Requirement, VerificationID: &v.LegalProof, subjectID: v.Subject},
			{ID: v.Category, WorkspaceID: v.Workspace, Requirement: categoryEligibility, Role: role, Category: v.Key, VerificationID: &v.CategoryProof, subjectID: v.Category},
		}
		for _, p := range proofs {
			if seen[p.ID] {
				continue
			}
			if err := s.readWorkspaceVerification(ctx, &p); err != nil {
				return checks, err
			}
			if p.Status != "VERIFIED" || p.ExpiresAt == nil || p.Requirement == "BUSINESS_REGISTRATION" && p.RegistryStatus != "REGISTERED" {
				return checks, staleSale()
			}
			if p.ExpiresAt.Before(checks.validUntil) {
				checks.validUntil = *p.ExpiresAt
			}
			seen[p.ID] = true
		}
	}
	return checks, nil
}

func (checks saleChecks) lock(ctx context.Context, tx pgx.Tx, q domainkit.CommerceQuote) error {
	scopes, err := saleScopes(ctx, tx, q.Lines, true)
	if err != nil {
		return err
	}
	if q.Visit != nil {
		if e := lockInstallation(ctx, tx, q, scopes); e != nil {
			return e
		}
	}
	if !slices.Equal(scopes, checks.scopes) || len(q.Categories) > 0 && !maps.Equal(q.Categories, quoteCategories(q, scopes)) {
		return staleSale()
	}
	return nil
}
