package integration

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestVerifiedBusinessWorkspaceKeepsStaffAndPropertyAuthoritySeparate(t *testing.T) {
	f, access := identityFixture(t)
	ctx := t.Context()
	representative, staff, org, role, kyb, branch := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	repSource, staffSource, repMember, staffMember := ids.New(), ids.New(), ids.New(), ids.New()
	node, title := ids.New(), ids.New()
	tx, err := f.rt.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("SET LOCAL search_path=po_business")
	exec(`INSERT INTO business_accounts(id,email,display_name) VALUES($1,'rep@fixture.invalid','Representative'),($2,'staff@fixture.invalid','Staff')`, representative, staff)
	exec(`INSERT INTO organisations(id,representative_account_id,name,state) VALUES($1,$2,'Verified company','ACTIVE')`, org, representative)
	exec(`INSERT INTO role_templates(id,organisation_id,role_key,name,version) VALUES($1,$2,$3,'Fixture',1)`, role, org, ids.New())
	exec(`INSERT INTO staff_memberships(id,organisation_id,account_id,role_id,kind,status,effective_at,scope_id)
  VALUES($2,$1,$3,$4,'OWNER','ACTIVE',now(),$1),($5,$1,$6,$4,'EMPLOYEE','ACTIVE',now(),$1)`, org, repMember, representative, role, staffMember, staff)
	exec(`INSERT INTO verification_links(id,organisation_id,case_id,purpose,provider_status,expires_at)
  VALUES($1,$2,$3,'KYB','VERIFIED',now()+interval '1 hour')`, ids.New(), org, kyb)
	exec(`INSERT INTO branches(id,organisation_id,name,timezone,currency) VALUES($1,$2,'Branch','UTC','EUR')`, branch, org)
	exec(`INSERT INTO inventory_nodes(id,organisation_id,branch_id,kind,code,name,state,timezone,currency,created_by,updated_by)
  VALUES($1,$2,$3,'PROPERTY','fixture-property','Hotel','ACTIVE','UTC','EUR',$4,$4)`, node, org, branch, representative)
	exec(`INSERT INTO inventory_verification_links(id,organisation_id,node_id,case_id,provider_status,node_version,provider_updated_at,expires_at)
  VALUES($1,$2,$3,$4,'VERIFIED',1,now(),now()+interval '1 hour')`, ids.New(), org, node, title)
	exec(`INSERT INTO business_sessions(id,account_id,organisation_id,created_at,expires_at,last_refreshed_at,mfa_at)
  VALUES($1,$2,$5,now(),now()+interval '1 hour',now(),now()),($3,$4,$5,now(),now()+interval '1 hour',now(),now())`, repSource, representative, staffSource, staff, org)
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	exchange := func(actor, originSession ids.ID) authority.Session {
		out := f.requestBody(http.MethodPost, app.Prefix+"/auth/exchange", f.gateway, serviceauth.Delegation{},
			map[string]any{"origin": "BUSINESS", "access_token": access(platform.DomainBusinessOperations, actor, originSession, org), "create_account": true}, 200)
		account, err := ids.ParseV7(out["account_id"].(string))
		if err != nil {
			t.Fatal(err)
		}
		session, err := ids.ParseV7(out["session_id"].(string))
		if err != nil {
			t.Fatal(err)
		}
		return authority.Session{AccountID: account, SessionID: session}
	}
	rep, employee := exchange(representative, repSource), exchange(staff, staffSource)
	checkBusinessAdoption(f, rep, employee, org, node, kyb, title, staffMember)
}

func checkBusinessAdoption(f *fixture, rep, staff authority.Session, org, node, kyb, title, staffMember ids.ID) {
	f.t.Helper()
	ctx := f.t.Context()
	store := authority.New(f.rt.Pool)
	repCandidate, err := store.WorkspaceCandidate(ctx, rep, authority.Business)
	if err != nil || repCandidate.Verification != kyb || repCandidate.Role != "REPRESENTATIVE" || repCandidate.Organization != org {
		f.t.Fatalf("representative readback did not match verified organization: %+v %v", repCandidate, err)
	}
	staffCandidate, err := store.WorkspaceCandidate(ctx, staff, authority.Business)
	if err != nil || staffCandidate.Role != "STAFF" {
		f.t.Fatalf("staff readback acquired unexpected authority: %+v %v", staffCandidate, err)
	}
	expires := time.Now().UTC().Add(time.Hour)
	if _, err = store.ImportWorkspace(ctx, staff, staffCandidate, &expires); err != authority.ErrUnavailable {
		f.t.Fatalf("staff provisioned a workspace before the representative: %v", err)
	}
	workspace, err := store.ImportWorkspace(ctx, rep, repCandidate, &expires)
	if err != nil {
		f.t.Fatal(err)
	}
	employee, err := store.ImportWorkspace(ctx, staff, staffCandidate, &expires)
	if err != nil || employee.ID != workspace.ID || employee.Role != "STAFF" {
		f.t.Fatalf("staff was not linked to the exact workspace: %+v %v", employee, err)
	}
	if _, err = store.PropertyCandidate(ctx, staff, workspace.ID, node, authority.Business); err != authority.ErrUnavailable {
		f.t.Fatalf("staff acquired title authority: %v", err)
	}
	p, err := store.PropertyCandidate(ctx, rep, workspace.ID, node, authority.Business)
	if err != nil || p.Verification != title {
		f.t.Fatalf("title did not match: %+v %v", p, err)
	}
	// A persisted Owner alias may have the same legacy UUID. Business
	// adoption must use its own qualified reference and company grant.
	personalProperty := ids.New()
	f.exec("INSERT INTO property_operations.properties(id,state) VALUES($1,'VERIFIED')", personalProperty)
	f.exec("INSERT INTO property_operations.property_origins(origin,source_property_id,property_id) VALUES('OWNER',$1,$2)", node, personalProperty)
	property := concurrentAdoption(f, store, rep, workspace.ID, p, expires)
	if property.ID == personalProperty {
		f.t.Fatal("Business adoption merged another origin's property")
	}
	if _, err := store.Property(ctx, rep, workspace.ID, personalProperty); err != authority.ErrUnavailable {
		f.t.Fatalf("Business adoption granted access to the colliding Owner alias: %v", err)
	}
	scope, err := store.FeatureScope(ctx, rep, workspace.ID, property.ID, authority.Business)
	if err != nil || scope.OrganizationID != org || scope.PropertyID != node {
		f.t.Fatalf("wrong scope returned: %+v %v", scope, err)
	}
	if _, err = store.Property(ctx, staff, workspace.ID, property.ID); err != authority.ErrUnavailable {
		f.t.Fatalf("staff received representative property visibility: %v", err)
	}
	f.exec("UPDATE po_business.staff_memberships SET status='SUSPENDED' WHERE id=$1", staffMember)
	if _, err = store.Workspace(ctx, staff, workspace.ID); err != authority.ErrUnavailable {
		f.t.Fatalf("staff remained authorized after suspension: %v", err)
	}
	f.exec("UPDATE po_business.inventory_verification_links SET provider_status='EXPIRED' WHERE case_id=$1", title)
	if _, err = store.FeatureScope(ctx, rep, workspace.ID, property.ID, authority.Business); err != authority.ErrUnavailable {
		f.t.Fatalf("stale Business title remained authorized: %v", err)
	}
	f.verifyRepresentativeChange(store, rep, staff, workspace.ID, staffCandidate, expires, property, p)
}

func (f *fixture) verifyRepresentativeChange(store *authority.Store, former, incoming authority.Session, workspace ids.ID, source authority.WorkspaceCandidate, expires time.Time, property authority.Property, old authority.PropertyCandidate) {
	f.t.Helper()
	ctx := f.t.Context()
	f.exec("UPDATE po_business.staff_memberships SET status='ACTIVE' WHERE id=$1", source.Member)
	f.exec("UPDATE po_business.organisations SET representative_account_id=$2 WHERE id=$1", source.Organization, source.SourceAccount)
	if _, err := store.Workspace(ctx, former, workspace); err != authority.ErrUnavailable {
		f.t.Fatalf("former representative retained stale representative access: %v", err)
	}
	for _, want := range []struct {
		session authority.Session
		role    string
	}{{former, "STAFF"}, {incoming, "REPRESENTATIVE"}} {
		candidate, err := store.WorkspaceCandidate(ctx, want.session, authority.Business)
		if err != nil {
			f.t.Fatal(err)
		}
		view, err := store.ImportWorkspace(ctx, want.session, candidate, &expires)
		if err != nil || view.ID != workspace || view.Role != want.role || view.Version != 2 {
			f.t.Fatalf("current role was not adopted for the existing workspace: %+v %v", view, err)
		}
		repeat, err := store.ImportWorkspace(ctx, want.session, candidate, &expires)
		if err != nil || repeat != view {
			f.t.Fatalf("repeated import changed membership: %+v %v", repeat, err)
		}
	}
	f.checkRepresentativeTitle(store, former, incoming, workspace, property, old, expires)
	f.exec("UPDATE property_operations.memberships SET state='REVOKED' WHERE workspace_id=$1 AND account_id=$2", workspace, incoming.AccountID)
	candidate, err := store.WorkspaceCandidate(ctx, incoming, authority.Business)
	if err != nil {
		f.t.Fatal(err)
	}
	later := expires.Add(time.Minute)
	if _, err = store.ImportWorkspace(ctx, incoming, candidate, &later); err != authority.ErrUnavailable {
		f.t.Fatalf("source representative reactivated a revoked canonical membership: %v", err)
	}
	var audited int
	var retainedExpiry time.Time
	err = f.rt.Pool.QueryRow(ctx, `SELECT p.verification_expires_at,
	 (SELECT count(*) FROM public.audit_events WHERE action='WORKSPACE_MEMBERSHIP_REFRESHED' AND target_id=$1)
	 FROM property_operations.workspaces w JOIN property_operations.legal_parties p ON p.id=w.party_id WHERE w.id=$1`,
		workspace).Scan(&retainedExpiry, &audited)
	if err != nil || audited != 2 || !retainedExpiry.Equal(expires.Truncate(time.Microsecond)) {
		f.t.Fatalf("expected two refresh audits and unchanged verification expiry after denied reimport: %v %d %v", retainedExpiry, audited, err)
	}
}

func concurrentAdoption(f *fixture, store *authority.Store, session authority.Session, workspace ids.ID, c authority.PropertyCandidate, expiry time.Time) authority.Property {
	f.t.Helper()
	const attempts = 100
	type result struct {
		property authority.Property
		err      error
	}
	done := make(chan result, attempts)
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < attempts; i++ {
		wg.Go(func() {
			item, err := store.ImportProperty(f.t.Context(), session, workspace, c, &expiry)
			done <- result{item, err}
		})
	}
	wg.Wait()
	close(done)
	var property authority.Property
	for got := range done {
		if got.err != nil {
			f.t.Fatal(got.err)
		}
		if property.ID.IsZero() {
			property = got.property
		} else if property != got.property {
			f.t.Fatal("concurrent property adoption returned inconsistent references")
		}
	}
	var audited int
	err := f.rt.Pool.QueryRow(f.t.Context(), `SELECT count(*) FROM audit_events WHERE action='ORIGIN_PROPERTY_ADOPTED' AND target_id=$1`, property.ID).Scan(&audited)
	if err != nil || audited != 1 {
		f.t.Fatalf("concurrent property adoption created %d audit records: %v", audited, err)
	}
	f.t.Logf("%d simultaneous property adoptions resolved to one property and one audit event in %s", attempts, time.Since(start))
	return property
}
