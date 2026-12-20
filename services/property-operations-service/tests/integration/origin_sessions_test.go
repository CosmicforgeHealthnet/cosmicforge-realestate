package integration

import (
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"net/http"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	business "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/migrations"
	owner "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func identityFixture(t *testing.T) (*fixture, func(platform.Domain, ids.ID, ids.ID, ...ids.ID) string) {
	t.Helper()
	issuers := make(map[platform.Domain]*auth.Issuer)
	var trust []auth.TrustedIssuerSpec
	for _, domain := range []platform.Domain{platform.DomainIndividualOwner, platform.DomainBusinessOperations} {
		signer := testkit.SigningKey(t, string(domain))
		issuer, err := auth.NewIssuer(auth.IssuerConfig{Issuer: string(domain), Key: signer, TTL: time.Minute})
		if err != nil {
			t.Fatal(err)
		}
		issuers[domain] = issuer
		trust = append(trust, auth.TrustedIssuerSpec{Issuer: string(domain), Domain: domain,
			Keys: []auth.PublicKeySpec{{KID: signer.KID, PublicKey: base64.RawURLEncoding.EncodeToString(signer.PublicKey())}}})
	}
	trustJSON, err := json.Marshal(trust)
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, func(rt *domainkit.Runtime) domainkit.App {
		rt.Cfg.Loader = config.FromMap(map[string]string{"PROPERTY_OPERATIONS_ORIGIN_TRUSTED_ISSUERS": string(trustJSON)})
		a, err := app.Configure(rt)
		if err != nil {
			t.Fatal(err)
		}
		return a
	})
	for schema, chain := range map[string]fs.FS{"po_owner": owner.FS, "po_business": business.FS} {
		f.exec("CREATE SCHEMA " + schema)
		c, err := pgx.ParseConfig(f.rt.Cfg.DatabaseURL.Reveal())
		if err != nil {
			t.Fatal(err)
		}
		c.RuntimeParams["search_path"] = schema
		db := stdlib.OpenDB(*c)
		err = migrate.Up(t.Context(), db, chain)
		db.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	return f, func(domain platform.Domain, actor, session ids.ID, org ...ids.ID) string {
		in := auth.IssueRequest{Subject: actor, SessionID: session}
		if len(org) > 0 {
			in.OrganizationID = org[0]
		}
		access, _, err := issuers[domain].Issue(in)
		if err != nil {
			t.Fatal(err)
		}
		return access
	}
}

func TestOriginSessionsRequireVerifiedProofAndPreserveWorkspaceSeparation(t *testing.T) {
	f, access := identityFixture(t)
	person, os, bs := ids.New(), ids.New(), ids.New()
	f.exec(`INSERT INTO po_owner.owner_accounts
	 (account_id,status,email,email_verified_at,display_name,password_hash,password_changed_at,mfa_enabled,status_changed_at,created_at,updated_at)
	 VALUES($1,'ACTIVE','test@example.invalid',now(),'Local fixture','$argon2id$fixture',now(),true,now(),now(),now())`, person)
	f.exec(`INSERT INTO po_owner.auth_sessions
	 (id,account_id,created_at,expires_at,last_refreshed_at,auth_method,authenticated_at)
	 VALUES($1,$2,now(),now()+interval '1 hour',now(),'PASSWORD',now())`, os, person)
	f.exec("INSERT INTO po_business.business_accounts(id,email,display_name) VALUES($1,'test@example.invalid','Different alias')", person)
	f.exec(`INSERT INTO po_business.business_sessions(id,account_id,created_at,expires_at,last_refreshed_at,mfa_at)
	 VALUES($1,$2,now(),now()+interval '1 hour',now(),now())`, bs, person)
	post := func(route string, actor serviceauth.Delegation, body any, status int) map[string]any {
		return f.requestBody(http.MethodPost, app.Prefix+"/auth/"+route, f.gateway, actor, body, status)
	}
	anonymous := serviceauth.Delegation{}
	ownerToken := access(platform.DomainIndividualOwner, person, os)
	post("exchange", anonymous, map[string]any{"origin": "OWNER", "access_token": ownerToken, "create_account": true}, 401)
	f.exec("UPDATE po_owner.auth_sessions SET mfa_method='TOTP' WHERE id=$1", os)
	post("exchange", anonymous, map[string]any{"origin": "BUSINESS", "access_token": ownerToken, "create_account": true}, 401)
	post("exchange", anonymous, map[string]any{"origin": "OWNER", "access_token": ownerToken}, 401)
	out := post("exchange", anonymous, map[string]any{"origin": "OWNER", "access_token": ownerToken, "create_account": true}, 200)
	post("exchange", anonymous, map[string]any{"origin": "OWNER", "access_token": ownerToken}, 401)

	account, err := ids.ParseV7(out["account_id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	session, err := ids.ParseV7(out["session_id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	actor := serviceauth.Delegation{ActorDomain: platform.DomainPropertyOperations, ActorID: account, ActorSessionID: session}
	secondary := access(platform.DomainBusinessOperations, person, bs)
	post("exchange", anonymous, map[string]any{"origin": "BUSINESS", "access_token": secondary}, 401)
	post("link", actor, map[string]any{"origin": "BUSINESS", "access_token": secondary}, 400)
	f.exec("INSERT INTO property_operations.account_origins(origin,source_account_id,state) VALUES('BUSINESS',$1,'QUARANTINED')", person)
	post("link", actor, map[string]any{"origin": "BUSINESS", "access_token": secondary, "consent": true}, 403)
	f.exec("UPDATE property_operations.account_origins SET state='UNLINKED' WHERE origin='BUSINESS' AND source_account_id=$1", person)
	post("link", actor, map[string]any{"origin": "BUSINESS", "access_token": secondary, "consent": true}, 204)
	post("link", actor, map[string]any{"origin": "BUSINESS", "access_token": secondary, "consent": true}, 403)
	rows := f.request(http.MethodGet, app.Prefix+"/workspaces", f.gateway, actor, 200)["items"].([]any)
	if len(rows) != 0 {
		t.Fatal("verified account linking created workspace authority")
	}
	businessTokens := post("exchange", anonymous, map[string]any{
		"origin": "BUSINESS", "access_token": access(platform.DomainBusinessOperations, person, bs)}, 200)
	if businessTokens["account_id"] != account.String() {
		t.Fatal("distinct aliases didn't resolve to the verified account")
	}
	if _, err := f.rt.Pool.Exec(t.Context(), "DELETE FROM property_operations.origin_link_decisions"); err == nil {
		t.Fatal("account link evidence can be deleted")
	}
	f.verifyWorkspaceImport(authority.Session{AccountID: account, SessionID: session}, person)
	refreshed := post("refresh", anonymous, map[string]any{"refresh_token": out["refresh_token"]}, 200)
	post("refresh", anonymous, map[string]any{"refresh_token": out["refresh_token"]}, 401)
	post("refresh", anonymous, map[string]any{"refresh_token": refreshed["refresh_token"]}, 401)
	f.request(http.MethodGet, app.Prefix+"/workspaces", f.gateway, actor, 401)
	f.exec("UPDATE po_business.business_sessions SET revoked_at=now() WHERE id=$1", bs)
	post("refresh", anonymous, map[string]any{"refresh_token": businessTokens["refresh_token"]}, 401)
}

func (f *fixture) verifyWorkspaceImport(session authority.Session, sourceAccount ids.ID) {
	f.t.Helper()
	ctx := f.t.Context()
	s := authority.New(f.rt.Pool)
	if _, err := s.WorkspaceCandidate(ctx, session, authority.Owner); err != authority.ErrUnavailable {
		f.t.Fatalf("identity case absent, expected denial, got %v", err)
	}
	caseID := ids.New()
	f.exec(`INSERT INTO po_owner.verification_links
	 (id,verification_id,verification_type,subject_type,subject_id,account_id,status,decided_at,expires_at,last_synced_at,created_at)
	 VALUES($1,$2,'IDENTITY','USER',$3,$3,'VERIFIED',now(),now()+interval '1 hour',now(),now())`, ids.New(), caseID, sourceAccount)
	candidate, err := s.WorkspaceCandidate(ctx, session, authority.Owner)
	if err != nil || candidate.Verification != caseID || candidate.Role != "OWNER" {
		f.t.Fatalf("wrong verified workspace candidate: %+v %v", candidate, err)
	}
	expiry := time.Now().Add(time.Hour)
	workspace, err := s.ImportWorkspace(ctx, session, candidate, &expiry)
	if err != nil {
		f.t.Fatal(err)
	}
	repeat, err := s.ImportWorkspace(ctx, session, candidate, &expiry)
	if err != nil || repeat != workspace {
		f.t.Fatalf("workspace import did not replay safely: %+v %v", repeat, err)
	}
	sourceProperty, title, titleCase := ids.New(), ids.New(), ids.New()
	f.exec(`INSERT INTO po_owner.properties(id,owner_account_id,status,category,property_type,title,timezone,created_at,updated_at)
	 VALUES($1,$2,'ACTIVE','RESIDENTIAL','HOUSE','Synthetic title','UTC',now(),now())`, sourceProperty, sourceAccount)
	if _, err := s.PropertyCandidate(ctx, session, workspace.ID, sourceProperty, authority.Owner); err != authority.ErrUnavailable {
		f.t.Fatalf("unverified title accepted: %v", err)
	}
	f.exec(`INSERT INTO po_owner.ownership_records
	  (id,property_id,claimant_account_id,claim_type,status,is_primary,verification_id,verified_at,created_at,updated_at)
	  VALUES($1,$2,$3,'SOLE','VERIFIED',true,$4,now(),now(),now())`, title, sourceProperty, sourceAccount, titleCase)
	f.exec(`INSERT INTO po_owner.verification_links
	  (id,verification_id,verification_type,subject_type,subject_id,account_id,property_id,ownership_record_id,status,decided_at,expires_at,last_synced_at,created_at)
	  VALUES($1,$2,'PROPERTY_AUTHORITY','PROPERTY',$3,$4,$3,$5,'VERIFIED',now(),now()+interval '1 hour',now(),now())`,
		ids.New(), titleCase, sourceProperty, sourceAccount, title)
	p, err := s.PropertyCandidate(ctx, session, workspace.ID, sourceProperty, authority.Owner)
	if err != nil || p.Verification != titleCase {
		f.t.Fatalf("wrong property verification: %+v %v", p, err)
	}
	imported, err := s.ImportProperty(ctx, session, workspace.ID, p, &expiry)
	if err != nil {
		f.t.Fatal(err)
	}
	property := imported.ID
	repeatProperty, err := s.ImportProperty(ctx, session, workspace.ID, p, &expiry)
	if err != nil || repeatProperty != imported || property == sourceProperty {
		f.t.Fatalf("property did not preserve qualified alias: %+v %v", repeatProperty, err)
	}
	scope, err := s.FeatureScope(ctx, session, workspace.ID, property, authority.Owner)
	if err != nil || scope.PropertyID != sourceProperty || scope.AccountID != sourceAccount || !scope.OrganizationID.IsZero() {
		f.t.Fatalf("origin scope used wrong authority: %+v %v", scope, err)
	}
	if _, err := s.FeatureScope(ctx, session, workspace.ID, property, authority.Business); err != authority.ErrUnavailable {
		f.t.Fatalf("Owner property mapped to Business: %v", err)
	}
	f.exec("UPDATE po_owner.verification_links SET status='EXPIRED' WHERE verification_id=$1", titleCase)
	if _, err := s.Property(ctx, session, workspace.ID, property); err != authority.ErrUnavailable {
		f.t.Fatalf("expired title did not revoke property access: %v", err)
	}
	if items, err := s.Properties(ctx, session, workspace.ID, ids.Nil); err != nil || len(items) != 0 {
		f.t.Fatalf("expired title remained in listing: %+v %v", items, err)
	}
	f.exec("UPDATE po_owner.verification_links SET status='EXPIRED' WHERE verification_id=$1", caseID)
	if _, err := s.FeatureScope(ctx, session, workspace.ID, property, authority.Owner); err != authority.ErrUnavailable {
		f.t.Fatalf("expired authority resolved an origin property: %v", err)
	}
}
