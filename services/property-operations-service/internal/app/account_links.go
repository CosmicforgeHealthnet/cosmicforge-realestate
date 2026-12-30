package app

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// links are the canonical accounts as linked accounts know them. Name,
// contact points and identity check belong to the person's own account; one
// that only has a company sign-in from before is known by that.
type links struct {
	rt    *domainkit.Runtime
	store *authority.Store
}

func enableLinks(rt *domainkit.Runtime, owner *config.Loader) error {
	id, err := serviceauth.LoadIdentity(owner, platform.IndividualOwnerService)
	if err != nil {
		return err
	}
	rt.Links = rt.AccountLinksFor(rt.Pool, platform.DomainPropertyOperations, platform.DomainIndividualOwner, links{rt, authority.New(rt.Pool)})
	rt.Links.NotifyThrough(owner, id)
	return nil
}

func (l links) Profile(ctx context.Context, account ids.ID) (p domainkit.LinkProfile, err error) {
	var state, own string
	var person *ids.ID
	err = l.rt.Pool.QueryRow(ctx, `SELECT c.state,coalesce(o.status,CASE WHEN b.status='DISABLED' THEN 'SUSPENDED' ELSE b.status END,''),coalesce(o.display_name,b.display_name,''),
 CASE WHEN o.account_id IS NULL THEN coalesce(b.email,'') WHEN o.email_verified_at IS NOT NULL THEN o.email ELSE '' END,CASE WHEN o.phone_verified_at IS NOT NULL THEN o.phone_e164 ELSE '' END,o.account_id
 FROM property_operations.accounts c
 LEFT JOIN property_operations.account_origins lo ON lo.account_id=c.id AND lo.origin='OWNER' AND lo.state='LINKED'
 LEFT JOIN po_owner.owner_accounts o ON o.account_id=lo.source_account_id
 LEFT JOIN property_operations.account_origins lb ON lb.account_id=c.id AND lb.origin='BUSINESS' AND lb.state='LINKED'
 LEFT JOIN po_business.business_accounts b ON b.id=lb.source_account_id
 WHERE c.id=$1`, account).Scan(&state, &own, &p.Name, &p.Email, &p.Phone, &person)
	if err != nil {
		return p, err
	}
	if p.State = domainkit.LinkState(own); own == "" || p.State == "" {
		p.State = "" // nobody has finished opening it
	} else if state != "ACTIVE" && p.State == "ACTIVE" {
		p.State = domainkit.LinkState(state)
	}
	if person != nil {
		p.Recipient, p.Identity = *person, &domainkit.LinkIdentity{Domain: platform.DomainIndividualOwner, ID: *person}
	}
	return p, nil
}

// Confirmed looks at the person's own session behind the canonical one.
func (l links) Confirmed(ctx context.Context, account, session ids.ID) (at time.Time, method string, ok bool, err error) {
	scope, err := l.store.IdentityScope(ctx, authority.Session{AccountID: account, SessionID: session}, authority.Owner)
	if errors.Is(err, authority.ErrUnavailable) {
		return at, "", false, nil
	}
	if err != nil {
		return at, "", false, err
	}
	err = l.rt.Pool.QueryRow(ctx, `SELECT greatest(authenticated_at,step_up_at),coalesce(CASE WHEN step_up_at>authenticated_at THEN step_up_method END,mfa_method,'SIGN_IN')
 FROM po_owner.auth_sessions WHERE id=$1 AND account_id=$2 AND revoked_at IS NULL`, scope.SessionID, scope.AccountID).Scan(&at, &method)
	if errors.Is(err, pgx.ErrNoRows) {
		return at, "", false, nil
	}
	return at, method, err == nil, err
}

// Notice finds personal accounts that changed since the last look. The two
// parts of this service do not write into each other's tables.
func (l links) Notice(ctx context.Context) error {
	_, err := l.rt.Pool.Exec(ctx, `UPDATE ownesto_profiles p SET source_at=o.updated_at,revision=p.revision+1,attempts=0,next_attempt_at=now(),updated_at=now()
 FROM po_owner.owner_accounts o JOIN property_operations.account_origins l ON l.origin='OWNER' AND l.source_account_id=o.account_id AND l.state='LINKED'
 WHERE p.account_id=l.account_id AND o.updated_at>coalesce((SELECT max(source_at) FROM ownesto_profiles),'-infinity')-interval '10 minutes' AND p.source_at IS DISTINCT FROM o.updated_at`)
	return err
}

func (h identities) linkActor(r *http.Request) (domainkit.LinkActor, error) {
	p, ok := serviceauth.PrincipalFrom(r.Context())
	if !ok || p.Delegation.ActorDomain != platform.DomainPropertyOperations || p.Delegation.ActorID.ValidateV7() != nil || p.Delegation.ActorSessionID.ValidateV7() != nil {
		return domainkit.LinkActor{}, apperrors.AuthenticationRequired()
	}
	who := domainkit.LinkActor{Account: p.Delegation.ActorID, Session: p.Delegation.ActorSessionID}
	err := h.store.SessionActive(r.Context(), authority.Session{AccountID: who.Account, SessionID: who.Session})
	if errors.Is(err, authority.ErrUnavailable) {
		err = apperrors.AuthenticationRequired()
	}
	return who, err
}
