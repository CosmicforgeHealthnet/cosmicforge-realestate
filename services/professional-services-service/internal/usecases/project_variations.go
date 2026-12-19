package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
)

// Sealing is monotonic. If the remote response is lost, re-submission uses
// the same key. The superseded schedule cannot acquire new invitations.
func (s *svc) prepareProjectSchedule(ctx context.Context, g domainkit.ProjectGrant, in projectBOQInput) (domainkit.ProjectSchedule, error) {
	var p domainkit.ProjectSchedule
	var state string
	var previous *domainkit.ProjectSchedule
	e := s.rt.Pool.QueryRow(ctx, `SELECT c.state,c.boq_version,b.schedule FROM professional_supply_contracts c
 LEFT JOIN professional_supply_boq b ON b.contract_id=c.id AND b.revision=c.boq_version
 WHERE c.id=$1 AND c.version=$2 AND c.grant_digest=$3`, g.Contract, in.Version, g.Digest).Scan(&state, &p.Version, &previous)
	if e != nil {
		return p, projectErr(e)
	}
	if in.Digest != "" || in.Reason != "" || in.Decision != "" || (state != "ACCEPTED" && state != "RETURNED" && state != "APPROVED") {
		return p, projectChanged()
	}
	p.Version++
	p.Grant, p.Lines, p.Variation = g, in.Lines, in.Variation
	p.Digest = p.ComputeDigest()
	if !p.Valid(s.rt.Now()) {
		return p, apperrors.InvalidRequest("Supply distinct material, trade or equipment lines within the approved budget.")
	}
	if state == "RETURNED" && previous != nil && previous.Variation != nil {
		e = s.rt.Pool.QueryRow(ctx, `SELECT b.schedule FROM professional_supply_boq b JOIN professional_supply_reviews r USING(contract_id,revision)
 WHERE b.contract_id=$1 AND b.digest=$2 AND r.decision='APPROVED'`, g.Contract, previous.Variation.Previous).Scan(&previous)
		if e != nil {
			return p, projectErr(e)
		}
	} else if state != "APPROVED" {
		previous = nil
	}
	if !p.Replaces(previous) {
		return p, projectChanged()
	}
	if state != "APPROVED" {
		return p, nil
	}
	if s.provider == nil {
		return p, apperrors.Unavailable("Vendor and Artisan supply is unavailable.")
	}
	seal := domainkit.ProjectSeal{Contract: g.Contract, Digest: previous.Digest, Revision: previous.Version}
	var env struct{ Data domainkit.ProjectSeal }
	e = s.provider.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/project-supply/seal", IdempotencyKey: "boq-seal-" + seal.Digest, Body: seal}, &env)
	if e != nil {
		return p, httpx.ToAppError(e)
	}
	if env.Data != seal {
		return p, projectChanged()
	}
	return p, nil
}
