//go:build property_operations_fixture

package business

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func exerciseProfessionalGrant(t *testing.T, api *API, execute func(string, ...any), org, property, creator ids.ID) {
	t.Helper()
	actor, appointment, other, room, grant := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	for _, id := range []ids.ID{appointment, other} {
		execute(`INSERT INTO professional_appointments(id,organisation_id,scope_kind,scope_id,property_id,kind,state,title,counterparty_reference,created_by)
     VALUES($1,$2,'PROPERTY',$3,$3,'SURVEYOR','ACCEPTED','Survey',$4,$5)`, id, org, property, businesshttp.PartnerReference(platform.ProfessionalServicesService, actor), creator)
	}
	execute(`INSERT INTO data_rooms(id,organisation_id,scope_kind,scope_id,property_id,kind,state,title,created_by)
  VALUES($1,$2,'PROPERTY',$3,$3,'DUE_DILIGENCE','OPEN','Property records',$4)`, room, org, property, creator)
	execute(`INSERT INTO data_room_grants(id,organisation_id,scope_kind,scope_id,property_id,parent_id,subject_id,kind,state,title,ends_at,attributes,created_by)
  VALUES($1,$2,'PROPERTY',$3,$3,$4,$5,'VIEW_ONLY','ACTIVE','Survey evidence',now()+interval '1 hour','{"purpose":"Survey"}',$6)`, grant, org, property, appointment, room, creator)
	check := func(company, user ids.ID, suffix string, status int, want bool) {
		t.Helper()
		path := "/internal/v1/business-supply/data-room-grants/" + grant.String() + "/authorization?account_id=" + user.String() + suffix
		req := canonicalRequest(t, platform.ProfessionalServicesService, serviceauth.Delegation{OrganizationID: company}, "GET", path, "")
		rr := httptest.NewRecorder()
		api.ServeInternal(rr, req)
		if rr.Code != status {
			t.Fatalf("appointment binding status %d, want %d", rr.Code, status)
		}
		if status != 200 {
			return
		}
		var data struct {
			Data struct {
				Grant       ids.ID `json:"grant_id"`
				Appointment ids.ID `json:"appointment_id"`
				Allowed     *bool  `json:"allowed"`
				Purpose     string `json:"purpose"`
			} `json:"data"`
		}
		if json.Unmarshal(rr.Body.Bytes(), &data) != nil || data.Data.Grant != grant || data.Data.Appointment != appointment || data.Data.Purpose != "Survey" || data.Data.Allowed == nil || *data.Data.Allowed != want {
			t.Fatal("grant scope or authorization mismatch")
		}
	}
	exact := "&appointment_id=" + appointment.String()
	check(org, actor, exact, 200, true)
	check(org, actor, "", 400, false)
	check(org, actor, exact+exact, 400, false)
	check(org, actor, "&appointment_id="+other.String(), 404, false)
	check(org, ids.New(), exact, 404, false)
	check(ids.New(), actor, exact, 404, false)
	execute("UPDATE data_room_grants SET state='REVOKED',version=version+1 WHERE id=$1", grant)
	check(org, actor, exact, 200, false)
}
