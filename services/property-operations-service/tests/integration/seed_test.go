package integration

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"

type workspaceData struct {
	person, session, personal, business, other, property, businessProperty ids.ID
}

func (f *fixture) seedWorkspaces() workspaceData {
	d := workspaceData{ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()}
	otherPerson := ids.New()
	pp, bp, op := ids.New(), ids.New(), ids.New()
	f.exec("INSERT INTO property_operations.accounts(id,state) VALUES($1,'ACTIVE'),($2,'ACTIVE')", d.person, otherPerson)
	f.exec("INSERT INTO property_operations.sessions(id,account_id,expires_at) VALUES($1,$2,now()+interval '1 hour')", d.session, d.person)
	f.exec(`INSERT INTO property_operations.legal_parties(id,kind,person_id,state,verification_ref)
 VALUES($1,'INDIVIDUAL',$2,'VERIFIED',$3),($4,'BUSINESS',NULL,'VERIFIED',$5),($6,'BUSINESS',NULL,'VERIFIED',$7)`,
		pp, d.person, ids.New(), bp, ids.New(), op, ids.New())
	f.exec(`INSERT INTO property_operations.workspaces(id,kind,party_id,name,state) VALUES
 ($1,'INDIVIDUAL',$2,'Personal','ACTIVE'),($3,'BUSINESS',$4,'Our business','ACTIVE'),($5,'BUSINESS',$6,'Other business','ACTIVE')`, d.personal, pp, d.business, bp, d.other, op)
	f.exec(`INSERT INTO property_operations.memberships(workspace_id,account_id,role,state)
 VALUES($1,$2,'OWNER','ACTIVE'),($3,$2,'STAFF','ACTIVE'),($4,$5,'OWNER','ACTIVE')`, d.personal, d.person, d.business, d.other, otherPerson)
	f.exec("INSERT INTO property_operations.properties(id,state) VALUES($1,'VERIFIED'),($2,'VERIFIED')", d.property, d.businessProperty)
	sourceID := ids.New()
	f.exec("INSERT INTO property_operations.property_origins(origin,source_property_id,property_id) VALUES('OWNER',$1,$2),('BUSINESS',$1,$3)", sourceID, d.property, d.businessProperty)
	f.exec("INSERT INTO property_operations.property_workspace_grants(property_id,workspace_id,authority_ref,state) VALUES($1,$2,$3,'ACTIVE'),($4,$5,$6,'ACTIVE')", d.property, d.personal, ids.New(), d.businessProperty, d.business, ids.New())
	f.exec("INSERT INTO property_operations.account_origins(origin,source_account_id,state) VALUES('OWNER',$1,'UNLINKED'),('BUSINESS',$1,'QUARANTINED')", sourceID)
	return d
}
