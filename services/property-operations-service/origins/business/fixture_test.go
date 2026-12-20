//go:build property_operations_fixture

package business

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	origin "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// This opt-in test only accepts the isolated, synthetic migration sandbox.
// There is deliberately no fallback to DATABASE_URL or a shared database.
func TestBusinessOriginDatabaseFixture(t *testing.T) {
	u, err := url.Parse(os.Getenv("PROPERTY_OPERATIONS_FIXTURE_URL"))
	if err != nil || u.Scheme != "postgres" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User.String() != "po_rehearsal" ||
		u.Path != "/property_operations_db" || u.RawQuery != "sslmode=disable" || u.Fragment != "" {
		t.Fatal("PROPERTY_OPERATIONS_FIXTURE_URL must point to the disposable Property Operations sandbox")
	}
	open := func(path string, drift bool) *pgxpool.Pool {
		t.Helper()
		cfg, err := pgxpool.ParseConfig(u.String())
		if err != nil {
			t.Fatal("invalid sandbox database configuration")
		}
		cfg.MaxConns = 2
		cfg.ConnConfig.RuntimeParams["search_path"] = path
		if drift {
			cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
				_, err := conn.Exec(ctx, "SET search_path=po_owner")
				return err
			}
		}
		pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
		if err != nil {
			t.Fatal("unable to open sandbox pool")
		}
		t.Cleanup(pool.Close)
		return pool
	}
	loader, signer := testIdentity(t)
	worker := config.FromMap(map[string]string{"APP_ENV": "test", "NATS_URL": "nats://invalid.test"})
	for _, bad := range []*pgxpool.Pool{open("po_business,public", false), open("po_owner", false), open(Schema, true)} {
		if _, err := NewAPI(t.Context(), bad, loader, slog.Default()); !errors.Is(err, origin.ErrDatabaseBoundary) {
			t.Fatalf("off-path API %v", err)
		}
		if _, err := NewWorker(t.Context(), bad, worker, slog.Default()); !errors.Is(err, origin.ErrDatabaseBoundary) {
			t.Fatalf("off-path worker %v", err)
		}
	}
	pool := open(Schema, false)
	router, err := NewAPI(t.Context(), pool, loader, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := NewWorker(t.Context(), pool, worker, slog.Default())
	if err != nil || jobs.started.Load() {
		t.Fatal("worker must be dormant before fencing")
	}
	key := ids.New().String()
	submit := func(base, name string, status int) businessauth.Registered {
		t.Helper()
		body, err := json.Marshal(businessauth.Registration{Email: key + "@example.test", Password: "rehearsal " + key, DisplayName: "Fixture", OrganisationName: name})
		if err != nil {
			t.Fatal(err)
		}
		token, err := signer.Token(t.Context(), string(platform.BusinessOperationsService))
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", base+"/auth/register", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set(serviceauth.HeaderServiceAuthorization, "Bearer "+token)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		if rr.Code != status {
			t.Fatalf("registration status %d want %d", rr.Code, status)
		}
		var v struct {
			Data businessauth.Registered `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v.Data
	}
	first := submit("/api/v1/business", "Rehearsal", 201)
	second := submit("/api/v1/business-operations", "Rehearsal", 201)
	if first != second || first.OrganisationState != "DRAFT" || first.AccountID.IsZero() || first.OrganisationID.IsZero() {
		t.Fatal("alias replay changed registration")
	}
	submit("/api/v1/business-operations", "Changed", 409)
	var receipts, members, events int
	err = pool.QueryRow(t.Context(), `SELECT
        (SELECT count(*) FROM po_business.business_registration_keys WHERE account_id=$1 AND organisation_id=$2),
        (SELECT count(*) FROM po_business.staff_memberships WHERE account_id=$1 AND organisation_id=$2 AND kind='OWNER' AND status='ACTIVE'),
        (SELECT count(*) FROM po_business.outbox_events WHERE producer='business-operations-service' AND event_type='business.account.registered.v1' AND aggregate_id=$1 AND published_at IS NULL)`, first.AccountID, first.OrganisationID).Scan(&receipts, &members, &events)
	if err != nil || receipts != 1 || members != 1 || events != 1 {
		t.Fatalf("registration receipts=%d active memberships=%d events=%d err=%v", receipts, members, events, err)
	}

	exerciseBridge(t, pool, router, first)
}

func exerciseBridge(t *testing.T, pool *pgxpool.Pool, api *API, registration businessauth.Registered) {
	t.Helper()
	session, account, org := ids.New(), registration.AccountID, registration.OrganisationID
	execute := func(sql string, args ...any) {
		t.Helper()
		tag, err := pool.Exec(t.Context(), sql, args...)
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("fixture update %v %v", tag, err)
		}
	}
	execute(`INSERT INTO business_sessions(id,account_id,organisation_id,created_at,last_refreshed_at,expires_at)
        VALUES($1,$2,$3,now(),now(),now()+interval '10 minutes')`, session, account, org)
	canonical := gatewayActor()
	check := func(id, sid, company ids.ID, method, body string, want int) {
		t.Helper()
		r := canonicalRequest(t, platform.APIGateway, canonical, method, "/api/v1/business/organisation", body)
		r.Header.Set("X-Request-ID", "bridge-audit-proof")
		w := httptest.NewRecorder()
		api.ServeCanonical(w, r, id, sid, company)
		if w.Code != want {
			t.Fatalf("Business bridge %s got %d want %d", method, w.Code, want)
		}
	}
	branch, property, assignment := ids.New(), ids.New(), ids.New()
	execute(`INSERT INTO branches(id,organisation_id,name,timezone,currency) VALUES($1,$2,'Rehearsal','Europe/Rome','EUR')`, branch, org)
	execute(`INSERT INTO inventory_nodes(id,organisation_id,branch_id,kind,code,name,timezone,currency,created_by,updated_by)
        VALUES($1,$2,$3,'PROPERTY','TEST','Rehearsal property','Europe/Rome','EUR',$4,$4)`, property, org, branch, account)
	execute(`INSERT INTO manager_assignment_refs(id,organisation_id,scope_kind,scope_id,property_id,kind,state,title,counterparty_reference,ends_at,attributes,created_by)
        VALUES($1,$2,'PROPERTY',$3,$3,'PROPERTY_MANAGER','ACTIVE','Fixture grant','pm:fixture',now()+interval '1 hour','{"capabilities":["maintenance:read"]}',$4)`, assignment, org, property, account)
	detailCheck := func(company ids.ID, want int) {
		t.Helper()
		detail := canonicalRequest(t, platform.APIGateway, canonical, "GET", "/api/v1/business/properties/"+property.String(), "")
		response := httptest.NewRecorder()
		api.ServeCanonical(response, detail, account, session, company)
		var node struct {
			Data struct {
				ID ids.ID `json:"id"`
			} `json:"data"`
		}
		if response.Code != want {
			t.Fatalf("detail got %d want %d", response.Code, want)
		}
		if want != 200 {
			if bytes.Contains(response.Body.Bytes(), []byte(property.String())) {
				t.Fatal("property identity disclosed")
			}
			return
		}
		if json.Unmarshal(response.Body.Bytes(), &node) != nil || node.Data.ID != property {
			t.Fatalf("exact property status %d, returned property %v", response.Code, node.Data.ID)
		}

	}
	detailCheck(org, 200)
	detailCheck(ids.New(), 403)
	exerciseProfessionalGrant(t, api, execute, org, property, account)
	manager := func(caller platform.Service, company, scope ids.ID, capability string, status int, allowed bool) {
		t.Helper()
		target := "/internal/v1/business-supply/manager-authorizations/" + assignment.String() + "?property_id=" + scope.String() + "&capability=" + capability
		req := canonicalRequest(t, caller, serviceauth.Delegation{OrganizationID: company}, "GET", target, "")
		reply := httptest.NewRecorder()
		api.ServeInternal(reply, req)
		if reply.Code != status {
			t.Fatalf("manager status %d want %d", reply.Code, status)
		}
		if status == 200 {
			var result struct {
				Data struct {
					Assignment ids.ID `json:"assignment_id"`
					Allowed    *bool  `json:"allowed"`
				} `json:"data"`
			}
			if json.Unmarshal(reply.Body.Bytes(), &result) != nil || result.Data.Assignment != assignment || result.Data.Allowed == nil || *result.Data.Allowed != allowed {
				t.Fatal("unexpected delegated permission result")
			}
		}
	}
	manager(platform.PropertyManagerService, org, property, "maintenance:read", 200, true)
	manager(platform.PropertyManagerService, org, property, "maintenance:write", 200, false)
	manager(platform.PropertyManagerService, org, ids.New(), "maintenance:read", 200, false)
	manager(platform.MediaDocumentService, org, property, "maintenance:read", 403, false)
	manager(platform.PropertyManagerService, ids.New(), property, "maintenance:read", 404, false)
	execute("UPDATE manager_assignment_refs SET state='REVOKED',version=version+1 WHERE id=$1", assignment)
	manager(platform.PropertyManagerService, org, property, "maintenance:read", 200, false)
	check(account, session, org, "GET", "", 200)
	check(ids.New(), session, org, "GET", "", 403)
	check(account, session, ids.New(), "GET", "", 403)
	check(account, ids.New(), org, "GET", "", 403)
	check(account, session, org, "PATCH", `{"version":1,"name":"Verified rehearsal"}`, 200)
	var audited int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_events WHERE action='ORGANISATION_PROFILE_UPDATED'
        AND actor_id=$1 AND organisation_id=$2 AND correlation_id='bridge-audit-proof'`, account, org).Scan(&audited); err != nil || audited != 1 {
		t.Fatalf("source identity was not audited: %v", err)
	}
	for _, test := range []struct {
		id   ids.ID
		want int
	}{{ids.New(), 403}, {org, 404}} {
		r := canonicalRequest(t, platform.MarketplaceService, serviceauth.Delegation{OrganizationID: test.id}, "POST", "/internal/v1/business-supply/channel-receipts",
			`{"organisation_id":"`+org.String()+`","connection_id":"`+ids.New().String()+`"}`)
		w := httptest.NewRecorder()
		api.ServeInternal(w, r)
		if w.Code != test.want {
			t.Fatalf("receiver delegation got %d want %d", w.Code, test.want)
		}
	}
	execute("UPDATE staff_memberships SET status='SUSPENDED' WHERE account_id=$1 AND organisation_id=$2", account, org)
	check(account, session, org, "GET", "", 403)
	detailCheck(org, 403)
	execute("UPDATE staff_memberships SET status='ACTIVE' WHERE account_id=$1 AND organisation_id=$2", account, org)
	check(account, session, org, "GET", "", 200)
	execute("UPDATE business_sessions SET revoked_at=now() WHERE id=$1", session)
	check(account, session, org, "GET", "", 403)
	detailCheck(org, 403)
}
