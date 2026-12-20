//go:build property_operations_fixture

package app

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/logging"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Use the same short-lived, fully migrated PostgreSQL fixture as the origin
// checks. Mount only the selected real in-process source and canonical routes.
func propertyReadRouter(t *testing.T, origin authority.Origin) (*pgxpool.Pool, *serviceauth.Signer, http.Handler) {
	t.Helper()
	u, err := url.Parse(os.Getenv("PROPERTY_OPERATIONS_FIXTURE_URL"))
	if err != nil || u.Scheme != "postgres" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User.String() != "po_rehearsal" || u.Path != "/property_operations_db" || u.RawQuery != "sslmode=disable" || u.Fragment != "" {
		t.Fatal("use the disposable Property Operations migration sandbox")
	}
	pool, err := pgxpool.New(t.Context(), u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	schema := owner.Schema
	if origin == authority.Business {
		schema = business.Schema
	}
	scoped, err := pgxpool.New(t.Context(), u.String()+"&search_path="+schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(scoped.Close)
	gw := testkit.SigningKey(t, "gateway")
	registry := serviceauth.NewRegistry()
	if err := registry.Add(platform.APIGateway, gw.KID, gw.PublicKey()); err != nil {
		t.Fatal(err)
	}
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: platform.APIGateway, Key: gw})
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.PropertyOperationsService, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	rt := &domainkit.Runtime{Pool: pool, Cfg: &domainkit.Config{Identity: &serviceauth.Identity{Verifier: verifier}}}
	key, access := testkit.SigningKey(t, "source"), testkit.SigningKey(t, "access")
	trusted, err := json.Marshal([]map[string]any{{"service": platform.APIGateway, "keys": []map[string]string{{"kid": gw.KID, "public_key": security.EncodeEd25519PublicKey(gw.PublicKey())}}}})
	if err != nil {
		t.Fatal(err)
	}
	mux := chi.NewRouter()
	if origin == authority.Business {
		loader := config.FromMap(map[string]string{
			"APP_ENV": "test", "SERVICE_AUTH_KEY_ID": key.KID, "SERVICE_AUTH_PRIVATE_KEY": security.EncodeEd25519Seed(key.PrivateKey),
			"SERVICE_AUTH_TRUSTED_KEYS": string(trusted), "BUSINESS_ACCESS_KEY_ID": access.KID, "BUSINESS_ACCESS_PRIVATE_KEY": security.EncodeEd25519Seed(access.PrivateKey),
			"BUSINESS_CODE_PEPPER": strings.Repeat("x", 40), "BUSINESS_MFA_KEY_ID": "fixture", "BUSINESS_MFA_KEY": base64.StdEncoding.EncodeToString(access.PrivateKey.Seed()),
			"NOTIFICATION_SERVICE_URL": "http://127.0.0.1:1", "VERIFICATION_SERVICE_URL": "http://127.0.0.1:1",
		})
		enterprise, err := business.NewAPI(t.Context(), scoped, loader, logging.Discard())
		if err != nil {
			t.Fatal(err)
		}
		mountFeatureViews(mux, rt, nil, enterprise)
		return pool, signer, mux
	}
	loader := config.FromMap(map[string]string{
		"DATABASE_URL": u.String(), "NOTIFICATION_SERVICE_URL": "http://127.0.0.1:1",
		"SERVICE_AUTH_KEY_ID": key.KID, "SERVICE_AUTH_PRIVATE_KEY": security.EncodeEd25519Seed(key.PrivateKey), "SERVICE_AUTH_TRUSTED_KEYS": string(trusted),
		"OWNER_ACCESS_TOKEN_KEY_ID": access.KID, "OWNER_ACCESS_TOKEN_PRIVATE_KEY": security.EncodeEd25519Seed(access.PrivateKey),
		"OWNER_CODE_PEPPER": strings.Repeat("x", 40), "OWNER_MFA_ENCRYPTION_KEY_ID": "fixture",
		"OWNER_MFA_ENCRYPTION_KEY": base64.StdEncoding.EncodeToString(access.PrivateKey.Seed()),
	})
	personal, err := owner.NewAPI(t.Context(), scoped, loader, logging.Discard())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(personal.Close)
	mountFeatureViews(mux, rt, personal, nil)
	return pool, signer, mux
}

func TestCanonicalMaintenanceOriginFixture(t *testing.T) {
	pool, gateway, router := propertyReadRouter(t, authority.Owner)
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	source, other, canonical := ids.New(), ids.New(), ids.New()
	exec("INSERT INTO property_operations.properties(id,state) VALUES($1,'VERIFIED')", canonical)
	exec("INSERT INTO property_operations.property_origins(origin,source_property_id,property_id) VALUES('OWNER',$1,$2)", source, canonical)
	// Explicit grants, including one for a representative. Neither a grant
	// nor a workspace role confers any extra source capability.
	access := func(person ids.ID) serviceauth.Delegation {
		t.Helper()
		session, party, workspace := ids.New(), ids.New(), ids.New()
		exec(`INSERT INTO po_owner.owner_accounts
   (account_id,status,email,email_verified_at,display_name,password_hash,password_changed_at,mfa_enabled,status_changed_at,created_at,updated_at)
   VALUES($1,'ACTIVE',$2,now(),'Synthetic principal','$argon2id$fixture',now(),true,now(),now(),now())`, person, person.String()+"@example.invalid")
		exec(`INSERT INTO po_owner.auth_sessions(id,account_id,created_at,expires_at,last_refreshed_at,auth_method,authenticated_at,mfa_method)
   VALUES($1,$2,now(),now()+interval '1 hour',now(),'PASSWORD',now(),'TOTP')`, session, person)
		issued, err := authority.New(pool).Exchange(ctx, authority.OriginProof{Origin: authority.Owner, AccountID: person, SessionID: session, TokenID: ids.New(), ExpiresAt: time.Now().Add(time.Minute)}, time.Hour, true)
		if err != nil {
			t.Fatal(err)
		}
		account := issued.Session.Subject
		exec(`INSERT INTO property_operations.legal_parties(id,kind,person_id,state,verification_ref) VALUES($1,'INDIVIDUAL',$2,'VERIFIED',$3)`, party, account, ids.New())
		exec(`INSERT INTO property_operations.workspaces(id,kind,party_id,name,state) VALUES($1,'INDIVIDUAL',$2,'Personal','ACTIVE')`, workspace, party)
		exec(`INSERT INTO property_operations.memberships(workspace_id,account_id,role,state) VALUES($1,$2,'OWNER','ACTIVE')`, workspace, account)
		exec(`INSERT INTO property_operations.property_workspace_grants(property_id,workspace_id,authority_ref,state) VALUES($1,$2,$3,'ACTIVE')`, canonical, workspace, ids.New())
		return serviceauth.Delegation{ActorDomain: platform.DomainPropertyOperations, ActorID: account, ActorSessionID: issued.Session.ID, OrganizationID: workspace}
	}
	person, rep := ids.New(), ids.New()
	principal, limited := access(person), access(rep)
	type records struct{ account, meter, bill, observation, schedule ids.ID }
	seed := func(property ids.ID) records {
		t.Helper()
		row := records{ids.New(), ids.New(), ids.New(), ids.New(), ids.New()}
		exec(`INSERT INTO po_owner.properties(id,owner_account_id,status,category,property_type,title,timezone,created_at,updated_at)
   VALUES($1,$2,'ACTIVE','RESIDENTIAL','HOUSE','Synthetic title','UTC',now(),now())`, property, person)
		exec(`INSERT INTO po_owner.utility_accounts(id,property_id,utility_type,provider_name,meter_type,responsibility,status,created_at,updated_at)
   VALUES($1,$2,'WATER','Fixture','POSTPAID','OWNER','ACTIVE',now(),now())`, row.account, property)
		exec(`INSERT INTO po_owner.meter_readings(id,utility_account_id,property_id,reading_type,value,unit,read_at,recorded_by_party,created_at)
   VALUES($1,$2,$3,'PERIODIC',2,'M3',now(),'OWNER',now())`, row.meter, row.account, property)
		exec(`INSERT INTO po_owner.utility_bills(id,utility_account_id,property_id,period_start,period_end,amount_minor,currency,status,created_at,updated_at)
   VALUES($1,$2,$3,current_date-30,current_date,1000,'NGN','RECORDED',now(),now())`, row.bill, row.account, property)
		exec(`INSERT INTO po_owner.property_observations(id,property_id,kind,category,summary,reported_via,reporter_ref,status,created_at,updated_at)
   VALUES($1,$2,'LAND_ISSUE','WATER','Test issue','OWNER',$3,'OPEN',now(),now())`, row.observation, property, person)
		exec(`INSERT INTO po_owner.preventive_schedules(id,property_id,title,category,interval_days,next_due_on,created_at,updated_at)
   VALUES($1,$2,'Water','WATER',30,current_date+30,now(),now())`, row.schedule, property)
		return row
	}
	item, foreign := seed(source), seed(other)
	title, party, verification := ids.New(), ids.New(), ids.New()
	exec(`INSERT INTO po_owner.ownership_records(id,property_id,claimant_account_id,claim_type,status,is_primary,verification_id,verified_at,created_at,updated_at)
  VALUES($1,$2,$3,'SOLE','VERIFIED',true,$4,now(),now(),now())`, title, source, person, verification)
	exec(`INSERT INTO po_owner.ownership_parties(id,ownership_record_id,property_id,party_role,account_id,display_name,capabilities,status,valid_until,created_at,updated_at)
  VALUES($1,$2,$3,'AUTHORIZED_REPRESENTATIVE',$4,'Limited',ARRAY['property.view'],'ACTIVE',now()+interval '1 hour',now(),now())`, party, title, source, rep)
	check := func(actor serviceauth.Delegation, path string, status int, expected ...ids.ID) {
		t.Helper()
		token, err := gateway.TokenFor(string(platform.PropertyOperationsService), actor)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodGet, Prefix+"/personal/properties/"+canonical.String()+"/"+path, nil)
		req.Header.Set(serviceauth.HeaderServiceAuthorization, "Bearer "+token)
		req.Header.Set("X-Workspace-ID", principal.OrganizationID.String())
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		if out.Code != status {
			t.Fatalf("%s: got %d, want %d, body %s", path, out.Code, status, out.Body)
		}
		header := out.Header().Get("X-Canonical-Property-ID")
		if status != http.StatusOK {
			if header != "" || strings.Contains(out.Body.String(), item.account.String()) {
				t.Fatalf("scope disclosure on denied %s", path)
			}
			return
		}
		var result struct {
			Data []struct{ ID ids.ID }
			Page *struct {
				More bool `json:"has_more"`
			}
		}
		if header != canonical.String() || out.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(out.Body.Bytes(), &result) != nil || result.Page == nil || result.Page.More || result.Data == nil || len(result.Data) != len(expected) {
			t.Fatalf("invalid property envelope for %s: %v %s", path, out.Header(), out.Body)
		}
		for i, id := range expected {
			if result.Data[i].ID != id {
				t.Fatalf("source selection failed on %s", path)
			}
		}
	}
	wrong := principal
	wrong.OrganizationID = limited.OrganizationID
	for path, id := range map[string]ids.ID{"utilities": item.account, "meter-readings": item.meter, "utility-bills": item.bill, "observations": item.observation, "preventive-schedules": item.schedule} {
		check(principal, path, 200, id)
		check(wrong, path, 404)
		if path != "observations" {
			check(limited, path, 403)
		}
	}
	// These existing aliases also return the Owner collection envelope,
	// including empty selections.
	for _, path := range []string{"assets", "history?limit=5", "units", "parcels"} {
		check(principal, path, 200)
	}
	check(limited, "assets", 403)
	check(limited, "observations?kind=LAND_ISSUE", 200, item.observation)
	check(limited, "observations?kind=LAND_INSPECTION", 200)
	check(limited, "observations?kind=", 400)
	check(principal, "utilities?property_id="+other.String(), 400)
	for path, id := range map[string]ids.ID{"meter-readings": item.meter, "utility-bills": item.bill} {
		filter := path + "?utility_account_id="
		check(principal, filter+item.account.String(), 200, id)
		check(principal, filter+foreign.account.String(), 200)
		check(principal, filter+item.account.String()+"&utility_account_id="+foreign.account.String(), 400)
	}
	// Add title provenance to the owner's grant only. The representative's
	// independent grant remains subject to their own live source relationship.
	exec(`INSERT INTO po_owner.verification_links
   (id,verification_id,verification_type,subject_type,subject_id,account_id,property_id,ownership_record_id,status,decided_at,expires_at,last_synced_at,created_at)
   VALUES($1,$2,'PROPERTY_AUTHORITY','PROPERTY',$3,$4,$3,$5,'VERIFIED',now(),now()+interval '1 hour',now(),now())`, ids.New(), verification, source, person, title)
	grantRef := func(id ids.ID) {
		exec("UPDATE property_operations.property_workspace_grants SET authority_ref=$3 WHERE property_id=$1 AND workspace_id=$2", canonical, principal.OrganizationID, id)
	}
	grantRef(verification)
	exec(`INSERT INTO property_operations.property_grant_sources
   (property_id,workspace_id,origin,source_property_id,source_account_id,verification_id)
   VALUES($1,$2,'OWNER',$3,$4,$5)`, canonical, principal.OrganizationID, source, person, verification)
	store := authority.New(pool)
	session := authority.Session{AccountID: principal.ActorID, SessionID: principal.ActorSessionID}
	t.Run("project_payment_scope", func(t *testing.T) {
		// A pending project has no approved schedule. A correctly bound
		// request reaches the Owner decision but cannot contact Payment.
		g := domainkit.ProjectGrant{ID: ids.New(), Source: platform.DomainIndividualOwner, Property: source, Project: ids.New(), Contract: ids.New(), Approval: ids.New(),
			Inspector: ids.New(), Contractor: ids.New(), Budget: 50000, Currency: "NGN", Scope: "Roof repairs", Version: 1, State: "PENDING", Expires: time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)}
		g.Digest = g.ComputeDigest()
		exec(`INSERT INTO po_owner.verification_links
            (id,verification_id,verification_type,subject_type,subject_id,account_id,status,decided_at,expires_at,last_synced_at,created_at)
            VALUES($1,$2,'IDENTITY','USER',$3,$3,'VERIFIED',now(),now()+interval '1 hour',now(),now())`, ids.New(), ids.New(), person)
		exec(`INSERT INTO po_owner.owner_project_authorizations
            (id,owner_id,property_id,authority_id,authority_version,project_id,contract_id,approval_id,grant_data,state,created_at)
            SELECT $1,claimant_account_id,property_id,id,version,$2,$3,$4,$5,'PENDING',now()
            FROM po_owner.ownership_records WHERE id=$6`, g.ID, g.Project, g.Contract, g.Approval, g, title)
		var originalSession ids.ID
		if err := pool.QueryRow(ctx, "SELECT id FROM po_owner.auth_sessions WHERE account_id=$1", person).Scan(&originalSession); err != nil {
			t.Fatal(err)
		}
		scope, bound, err := store.ProjectPaymentScope(ctx, session, principal.OrganizationID, g.ID, authority.Owner)
		if err != nil || bound != canonical || scope.AccountID != person || scope.PropertyID != source || scope.OrganizationID != ids.Nil || scope.SessionID != originalSession {
			t.Fatalf("wrong project scope %+v, property %s: %v", scope, bound, err)
		}
		request := func(as serviceauth.Delegation, root ids.ID, suffix string, want int) {
			t.Helper()
			token, err := gateway.TokenFor(string(platform.PropertyOperationsService), as)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodGet, Prefix+"/personal/project-authorizations/"+root.String()+"/payments/"+suffix, nil)
			req.Header.Set(serviceauth.HeaderServiceAuthorization, "Bearer "+token)
			out := httptest.NewRecorder()
			router.ServeHTTP(out, req)
			if out.Code != want || out.Header().Get("X-Canonical-Property-ID") != "" || strings.Contains(out.Body.String(), person.String()) ||
				(want == 409 && !strings.Contains(out.Body.String(), "PROJECT_CHARGE_CHANGED")) {
				t.Fatalf("project payment scope returned %d, want %d: %s", out.Code, want, out.Body)
			}
		}
		request(principal, g.ID, "payables", 409)
		request(principal, g.ID, "payables?property_id="+other.String(), 400)
		request(principal, canonical, "payables", 404)
		request(principal, source, "payables", 404)
		request(wrong, g.ID, "payables", 404)
		request(limited, g.ID, "payables", 404)
		grantRef(ids.New())
		defer grantRef(verification)
		request(principal, g.ID, "payables", 404)
	})
	denied := func() {
		t.Helper()
		check(principal, "utilities", 404)
		if _, err := store.Property(ctx, session, principal.OrganizationID, canonical); err != authority.ErrUnavailable {
			t.Fatalf("invalid source evidence permitted detail: %v", err)
		}
		if items, err := store.Properties(ctx, session, principal.OrganizationID, ids.Nil); err != nil || len(items) != 0 {
			t.Fatalf("invalid evidence visible in list: %v %v", items, err)
		}
	}
	check(principal, "utilities", 200, item.account)
	grantRef(ids.New())
	denied()
	check(limited, "observations", 200, item.observation)
	grantRef(verification)
	// An ambiguous alias, then reassignment to a second property of the same
	// person, must not substitute the second property's utility records.
	second := ids.New()
	exec("INSERT INTO property_operations.properties(id,state) VALUES($1,'VERIFIED')", second)
	exec("INSERT INTO property_operations.property_origins(origin,source_property_id,property_id) VALUES('OWNER',$1,$2)", other, canonical)
	check(principal, "utilities", 404)
	move := func(id, target ids.ID) {
		exec("UPDATE property_operations.property_origins SET property_id=$2 WHERE origin='OWNER' AND source_property_id=$1", id, target)
	}
	move(source, second)
	denied()
	move(other, second)
	move(source, canonical)
	check(principal, "utilities", 200, item.account)
	exec("UPDATE po_owner.ownership_parties SET status='REVOKED',revoked_at=now() WHERE id=$1", party)
	check(limited, "observations", 404)
	exec("UPDATE property_operations.property_workspace_grants SET state='REVOKED' WHERE property_id=$1 AND workspace_id=$2", canonical, principal.OrganizationID)
	check(principal, "utilities", 404)
}
