package integration

import (
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func (f *fixture) checkTitleRefresh(s *authority.Store, session authority.Session, workspace, property ids.ID, previous authority.PropertyCandidate) {
	t := f.t
	t.Helper()
	ctx := t.Context()
	reject := func(c authority.PropertyCandidate) {
		t.Helper()
		if _, err := s.ImportProperty(ctx, session, workspace, c, nil); err != authority.ErrUnavailable {
			t.Fatalf("expected refusal, got %v", err)
		}
	}
	// An independently rechecked case is needed to replace expired evidence.
	f.exec("UPDATE property_operations.property_workspace_grants SET expires_at=now() WHERE property_id=$1", property)
	reject(previous)
	replacement := ids.New()
	f.exec("UPDATE po_owner.verification_links SET status='EXPIRED' WHERE verification_id=$1", previous.Verification)
	f.exec("UPDATE po_owner.ownership_records SET verification_id=$2 WHERE property_id=$1", previous.SourceProperty, replacement)
	f.exec(`INSERT INTO po_owner.verification_links
 (id,verification_id,verification_type,subject_type,subject_id,account_id,property_id,ownership_record_id,status,decided_at,expires_at,last_synced_at,created_at)
 SELECT $1,$2,verification_type,subject_type,subject_id,account_id,property_id,ownership_record_id,'VERIFIED',now(),NULL,now(),now()
 FROM po_owner.verification_links WHERE verification_id=$3`, ids.New(), replacement, previous.Verification)
	current, err := s.PropertyCandidate(ctx, session, workspace, previous.SourceProperty, authority.Owner)
	if err != nil || current.Verification != replacement {
		t.Fatalf("wrong replacement case: %+v %v", current, err)
	}
	reject(previous)
	// A valid new case cannot repair mismatched old authority or a reassigned alias.
	other := ids.New()
	f.exec("UPDATE property_operations.property_workspace_grants SET authority_ref=$2 WHERE property_id=$1", property, other)
	reject(current)
	f.exec("UPDATE property_operations.property_workspace_grants SET authority_ref=$2 WHERE property_id=$1", property, previous.Verification)
	f.exec("INSERT INTO property_operations.properties(id,state) VALUES($1,'VERIFIED')", other)
	f.exec("UPDATE property_operations.property_origins SET property_id=$2 WHERE property_id=$1", property, other)
	reject(current)
	f.exec("UPDATE property_operations.property_origins SET property_id=$2 WHERE property_id=$1", other, property)
	f.exec("UPDATE property_operations.properties SET state='RESTRICTED' WHERE id=$1", property)
	reject(current)
	var unchanged bool
	err = f.rt.Pool.QueryRow(ctx, `SELECT g.authority_ref=$2 AND e.verification_id=$2 AND g.expires_at<=now()
   AND NOT EXISTS(SELECT FROM public.audit_events WHERE action='ORIGIN_PROPERTY_REFRESHED' AND target_id=$1)
   FROM property_operations.property_workspace_grants g JOIN property_operations.property_grant_sources e USING(property_id,workspace_id)
   WHERE g.property_id=$1`, property, previous.Verification).Scan(&unchanged)
	if err != nil || !unchanged {
		t.Fatalf("failed refresh changed evidence: %v", err)
	}
	f.exec("UPDATE property_operations.properties SET state='VERIFIED' WHERE id=$1", property)
	cutoff := time.Now().UTC().Add(20 * time.Minute).Truncate(time.Microsecond)
	later := cutoff.Add(time.Hour)
	for _, deadline := range []*time.Time{nil, nil, &cutoff, nil, &later} {
		p, err := s.ImportProperty(ctx, session, workspace, current, deadline)
		if err != nil || p.ID != property {
			t.Fatalf("title renewal changed identity: %+v %v", p, err)
		}
	}
	var exact bool
	err = f.rt.Pool.QueryRow(ctx, `SELECT g.authority_ref=$2 AND e.verification_id=$2 AND g.expires_at=$3
   AND (SELECT count(*) FROM public.audit_events WHERE action='ORIGIN_PROPERTY_REFRESHED' AND target_id=$1)=2
   AND EXISTS(SELECT FROM public.audit_events WHERE action='ORIGIN_PROPERTY_REFRESHED' AND target_id=$1
      AND (metadata->>'previous_verification_id')::uuid=$4 AND (metadata->>'verification_id')::uuid=$2
      AND metadata->>'expires_at' IS NULL)
   FROM property_operations.property_workspace_grants g JOIN property_operations.property_grant_sources e USING(property_id,workspace_id)
   WHERE g.property_id=$1`, property, replacement, cutoff, previous.Verification).Scan(&exact)
	if err != nil || !exact {
		t.Fatalf("wrong grant, deadline or refresh audit: %v", err)
	}
}

func (f *fixture) checkRepresentativeTitle(s *authority.Store, former, incoming authority.Session, workspace ids.ID, property authority.Property, old authority.PropertyCandidate, expiry time.Time) {
	t := f.t
	t.Helper()
	ctx := t.Context()
	f.exec("UPDATE po_business.inventory_verification_links SET provider_status='VERIFIED' WHERE case_id=$1", old.Verification)
	current, err := s.PropertyCandidate(ctx, incoming, workspace, old.SourceProperty, authority.Business)
	if err != nil || current.SourceAccount == old.SourceAccount || current.Verification != old.Verification {
		t.Fatalf("candidate for new representative: %+v %v", current, err)
	}
	if _, err = s.ImportProperty(ctx, former, workspace, old, nil); err != authority.ErrUnavailable {
		t.Fatalf("former representative renewed authority: %v", err)
	}
	if _, err = s.Property(ctx, incoming, workspace, property.ID); err != authority.ErrUnavailable {
		t.Fatalf("representative switched without verified import: %v", err)
	}
	for range 2 {
		got, err := s.ImportProperty(ctx, incoming, workspace, current, nil)
		if err != nil || got != property {
			t.Fatalf("representative refresh: %+v %v", got, err)
		}
	}
	scope, err := s.FeatureScope(ctx, incoming, workspace, property.ID, authority.Business)
	if err != nil || scope.AccountID != current.SourceAccount || scope.OrganizationID != current.Organization || scope.PropertyID != old.SourceProperty {
		t.Fatalf("wrong successor scope: %+v %v", scope, err)
	}
	if _, err = s.Property(ctx, former, workspace, property.ID); err != authority.ErrUnavailable {
		t.Fatalf("former representative retained a grant: %v", err)
	}
	f.checkIndependentGrant(s, incoming, workspace, current)
	f.exec("UPDATE property_operations.property_workspace_grants SET state='REVOKED' WHERE property_id=$1", property.ID)
	renewed := ids.New()
	f.exec("UPDATE po_business.inventory_verification_links SET case_id=$2 WHERE case_id=$1", old.Verification, renewed)
	next, err := s.PropertyCandidate(ctx, incoming, workspace, old.SourceProperty, authority.Business)
	if err != nil || next.Verification != renewed {
		t.Fatalf("new case not available: %v", err)
	}
	if _, err = s.ImportProperty(ctx, incoming, workspace, next, nil); err != authority.ErrUnavailable {
		t.Fatalf("reactivated a revoked grant: %v", err)
	}
	var exact bool
	err = f.rt.Pool.QueryRow(ctx, `SELECT g.state='REVOKED' AND g.authority_ref=$2 AND e.verification_id=$2
   AND g.expires_at=$3 AND e.source_account_id=$4
   AND (SELECT count(*) FROM public.audit_events WHERE action='ORIGIN_PROPERTY_REFRESHED' AND target_id=$1)=1
   AND EXISTS(SELECT FROM public.audit_events WHERE action='ORIGIN_PROPERTY_REFRESHED' AND target_id=$1
     AND actor_id=$5 AND (metadata->>'previous_source_account_id')::uuid=$6 AND (metadata->>'source_account_id')::uuid=$4)
   FROM property_operations.property_workspace_grants g JOIN property_operations.property_grant_sources e USING(property_id,workspace_id)
   WHERE g.property_id=$1`, property.ID, old.Verification, expiry, current.SourceAccount, incoming.AccountID, old.SourceAccount).Scan(&exact)
	if err != nil || !exact {
		t.Fatalf("grant or audit changed after revocation: %v", err)
	}
}

func (f *fixture) checkIndependentGrant(s *authority.Store, session authority.Session, workspace ids.ID, source authority.PropertyCandidate) {
	t := f.t
	t.Helper()
	ctx := t.Context()
	legacy, title, canonical, authorityRef := ids.New(), ids.New(), ids.New(), ids.New()
	tx, err := f.rt.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SET LOCAL search_path=po_business"); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO po_business.inventory_nodes(id,organisation_id,branch_id,kind,code,name,state,timezone,currency,created_by,updated_by)
  SELECT $1,organisation_id,branch_id,'PROPERTY','independent','Independent title','ACTIVE',timezone,currency,$2,$2
  FROM po_business.inventory_nodes WHERE id=$3`, legacy, source.SourceAccount, source.SourceProperty); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO po_business.inventory_verification_links(id,organisation_id,node_id,case_id,provider_status,node_version,provider_updated_at,expires_at)
  VALUES($1,$2,$3,$4,'VERIFIED',1,now(),now()+interval '1 hour')`, ids.New(), source.Organization, legacy, title); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	f.exec("INSERT INTO property_operations.properties(id,state) VALUES($1,'VERIFIED')", canonical)
	f.exec("INSERT INTO property_operations.property_origins(origin,source_property_id,property_id) VALUES('BUSINESS',$1,$2)", legacy, canonical)
	f.exec(`INSERT INTO property_operations.property_workspace_grants(property_id,workspace_id,authority_ref,state)
  VALUES($1,$2,$3,'ACTIVE')`, canonical, workspace, authorityRef)
	candidate, err := s.PropertyCandidate(ctx, session, workspace, legacy, authority.Business)
	if err != nil || candidate.Verification != title {
		t.Fatalf("expected a verified source: %v", err)
	}
	cutoff := time.Now().UTC().Add(20 * time.Minute)
	got, err := s.ImportProperty(ctx, session, workspace, candidate, &cutoff)
	if err != nil || got.ID != canonical {
		t.Fatalf("independent access changed: %+v %v", got, err)
	}
	var untouched bool
	err = f.rt.Pool.QueryRow(ctx, `SELECT authority_ref=$3 AND expires_at IS NULL
  AND NOT EXISTS(SELECT FROM property_operations.property_grant_sources WHERE property_id=$1)
  AND NOT EXISTS(SELECT FROM public.audit_events WHERE target_id=$1)
  FROM property_operations.property_workspace_grants WHERE property_id=$1 AND workspace_id=$2`,
		canonical, workspace, authorityRef).Scan(&untouched)
	if err != nil || !untouched {
		t.Fatalf("independent authority overwritten: %v", err)
	}
	f.exec("UPDATE property_operations.property_workspace_grants SET expires_at=now() WHERE property_id=$1", canonical)
	if _, err = s.ImportProperty(ctx, session, workspace, candidate, &cutoff); err != authority.ErrUnavailable {
		t.Fatalf("title revived independent authority: %v", err)
	}
}
