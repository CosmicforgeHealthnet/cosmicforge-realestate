package finance

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/jackc/pgx/v5"
)

// ConfigureProjectSources pins each approval read to its original service
// audience even when both source identities share a consolidated host.
func (s *Service) ConfigureProjectSources(signer *serviceauth.Signer, owner, business, projects string) error {
	sources := map[platform.Domain]*httpx.Client{}
	for _, source := range []struct {
		domain        platform.Domain
		base, service string
	}{{platform.DomainIndividualOwner, owner, string(platform.IndividualOwnerService)},
		{platform.DomainBusinessOperations, business, string(platform.BusinessOperationsService)},
		{platform.DomainMarketplace, projects, string(platform.PropertyOperationsService)}} {
		if source.base == "" {
			continue
		}
		if signer == nil {
			return errors.New("project source signer required")
		}
		client, err := httpx.NewClient(httpx.ClientConfig{BaseURL: source.base, Audience: source.service, Tokens: signer, MaxResponseBytes: 64 << 10, MaxAttempts: 1, Timeout: 5 * time.Second})
		if err != nil {
			return err
		}
		sources[source.domain] = client
	}
	s.projectSources = sources
	return nil
}

// ProjectPayer verifies both the individual initiating this command and
// the financial principal. A company approval never grants general wallet access.
func ProjectPayer(ctx context.Context, c domainkit.ProjectCharge) error {
	p, err := core.Caller(ctx)
	if err != nil {
		return err
	}
	d := p.Delegation
	if core.DomainCaller(ctx, string(c.Source)) != nil || !d.HasActor() || d.ActorDomain != c.Source || d.ActorID != c.Actor ||
		!(c.Source == platform.DomainBusinessOperations && d.OrganizationID == c.Sponsor && c.Sponsor.ValidateV7() == nil ||
			(c.Source == platform.DomainIndividualOwner || c.Source == platform.DomainMarketplace) && d.OrganizationID.IsZero() && c.Actor == c.Sponsor) {
		return core.Fail(403, "PROJECT_PAYER_SCOPE_REQUIRED")
	}
	return nil
}

func (s *Service) VerifyProjectApproval(ctx context.Context, c domainkit.ProjectCharge) (time.Time, error) {
	if err := ProjectPayer(ctx, c); err != nil {
		return time.Time{}, err
	}
	if !c.Valid(time.Now()) {
		return time.Time{}, core.Fail(409, "PROJECT_CHARGE_CHANGED")
	}
	client := s.projectSources[c.Source]
	if client == nil {
		return time.Time{}, core.Fail(503, "PROJECT_APPROVAL_UNAVAILABLE")
	}
	path := domainkit.OwnerPrefix
	p, _ := core.Caller(ctx)
	ctx = requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(p.Delegation.ActorDomain), ID: p.Delegation.ActorID})
	ctx = requestcontext.WithOrganization(ctx, p.Delegation.OrganizationID)
	if c.Source == platform.DomainBusinessOperations {
		path = domainkit.BusinessPrefix
	} else if c.Source == platform.DomainMarketplace {
		path = domainkit.CustomerProjects
	}
	path += "/project-authorizations/" + c.Grant.String() + "/charges/" + c.ID.String()
	var out struct {
		Data struct {
			domainkit.ProjectCharge
			AuthorizedAt time.Time `json:"authorized_at"`
		} `json:"data"`
	}
	err := client.Do(ctx, httpx.Request{Method: http.MethodGet, Path: path, Query: url.Values{"digest": {c.Digest}, "sponsor_id": {c.Sponsor.String()}}}, &out)
	if err != nil {
		var remote *httpx.RemoteError
		if errors.As(err, &remote) && (remote.Status == 403 || remote.Status == 404 || remote.Status == 409) {
			return time.Time{}, core.Fail(403, "PROJECT_APPROVAL_REQUIRED")
		}
		return time.Time{}, core.Fail(503, "PROJECT_APPROVAL_UNAVAILABLE")
	}
	if !out.Data.Valid(time.Now()) || out.Data.Digest != c.Digest {
		return time.Time{}, core.Fail(409, "PROJECT_CHARGE_CHANGED")
	}
	if c.Mode == domainkit.ProjectExternal && (out.Data.AuthorizedAt.IsZero() || out.Data.AuthorizedAt.After(time.Now()) || !out.Data.AuthorizedAt.Before(c.Expires)) {
		return time.Time{}, core.Fail(403, "PROJECT_APPROVAL_TIME_REQUIRED")
	}
	return out.Data.AuthorizedAt, nil
}

func VerifyProjectWallet(ctx context.Context, db core.WalletReader, c domainkit.ProjectCharge) error {
	var ok bool
	err := db.QueryRow(ctx, `SELECT true FROM wallets w JOIN verification_refs v USING(identity_id)
 WHERE w.wallet_id=$1 AND v.state='VERIFIED' AND v.expires_at>=$2 AND v.expires_at>clock_timestamp() FOR SHARE OF v`, c.PayerWallet, c.Expires).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return core.Fail(403, "VERIFIED_PROJECT_PAYER_REQUIRED")
	}
	return err
}

// The signed source check is repeated for a fresh collection even if the
// quote was valid earlier. The quote row lock serializes different keys.
func (s *Service) authorizeProjectCollection(ctx context.Context, tx pgx.Tx, c domainkit.ProjectCharge) error {
	var reserved bool
	err := tx.QueryRow(ctx, `SELECT true FROM project_charge_bindings b JOIN locked_quotes q USING(quote_id)
 WHERE b.quote_id=$1 AND b.mode='IN_APP' AND b.approval_id=$2 FOR UPDATE OF q`, c.ID, c.Approval).Scan(&reserved)
	if errors.Is(err, pgx.ErrNoRows) {
		return core.Fail(403, "PROJECT_IN_APP_APPROVAL_REQUIRED")
	}
	if err != nil {
		return err
	}
	// Read in a new statement after acquiring the lock. A transaction that was
	// in flight when we requested the lock may already have created its intent.
	var used bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM payment_intents WHERE locked_quote_id=$1)`, c.ID).Scan(&used)
	if used {
		return core.Fail(409, "PROJECT_CHARGE_ALREADY_RESERVED")
	}
	if err != nil {
		return err
	}
	if err = VerifyProjectWallet(ctx, tx, c); err != nil {
		return err
	}
	if c.Phase != "DEPOSIT" {
		var active bool
		err = tx.QueryRow(ctx, `SELECT true FROM beneficiary_authorities a JOIN wallets w USING(wallet_id) JOIN financial_identities i USING(identity_id) JOIN verification_refs v USING(identity_id)
 WHERE authority_id=$1 AND a.source_service=$2 AND NOT a.revoked AND a.expires_at>=$3 AND i.state='ACTIVE'
 AND NOT EXISTS(SELECT FROM wallet_controls x WHERE x.wallet_id=w.wallet_id AND x.state<>'ACTIVE')
 AND v.state='VERIFIED' AND v.expires_at>=$3
 FOR SHARE OF a,w,i,v`, c.ID, string(platform.ArtisanService), c.Expires).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.Fail(403, "CURRENT_BENEFICIARY_AUTHORITY_REQUIRED")
		}
		if err != nil {
			return err
		}
	}
	_, err = s.VerifyProjectApproval(ctx, c)
	return err
}
