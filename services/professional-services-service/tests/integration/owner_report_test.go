package integration

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestOwnerReportEvidenceScope(t *testing.T) {
	k := domaintest.New(t, platform.ProfessionalServicesService, migrations.FS, withoutVerification)
	actor := k.Account("report@owner-pro.test")
	profile, appointment, property := ids.New(), ids.New(), ids.New()
	_, err := k.RT.Pool.Exec(t.Context(), `INSERT INTO professional_profiles(account_id,id,profession,license_number,state,verification_id,verified_at)
 VALUES($1,$2,'SURVEYOR','SV-12345','VERIFIED',$3,now())`, actor, profile, ids.New())
	if err != nil {
		t.Fatal(err)
	}
	h := usecases.OwnerHandler(k.RT)
	deliver := func(status string, version int64) {
		t.Helper()
		e := ownerAppointment(t, appointment, appointmentPayload(appointment, profile, property, status, version))
		if err := k.Deliver(usecases.OwnerConsumer, h, e); err != nil {
			t.Fatal(err)
		}
	}
	deliver("IN_PROGRESS", 1)
	g := k.Actor(actor, "GET", "/owner-engagements", "", nil).Items()[0].(map[string]any)
	id := g["id"].(string)
	report, image, foreign, missing, public := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	var stale atomic.Bool
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		if c.Method != "GET" || c.Caller != platform.ProfessionalServicesService {
			return 403, nil
		}
		file, err := ids.ParseV7(strings.TrimPrefix(c.Path, "/internal/v1/media/"))
		if err != nil {
			return 404, nil
		}
		m := domainkit.MediaRef{ID: file, OwnerDomain: string(platform.DomainProfessionalServices), OwnerType: "USER", OwnerID: actor,
			Class: "DOCUMENT", Classification: "DOMAIN_RESTRICTED", Status: "READY", ScanStatus: "CLEAN"}
		switch file {
		case report:
		case image:
			m.Class = "IMAGE"
			if stale.Load() {
				m.ScanStatus = "INFECTED"
			}
		case foreign:
			m.OwnerID = profile // profile alias is not the uploader
		case public:
			m.Classification = "PUBLIC"
		default:
			return 404, nil
		}
		return 200, m
	}
	send := func(doc, photo ids.ID, want int) domaintest.Response {
		t.Helper()
		in := map[string]any{"type": "REPORT", "report_signed": true, "report_media_id": doc,
			"findings": []map[string]any{{"ref": "F1", "category": "BOUNDARY", "severity": "HIGH", "summary": "Private survey summary", "media_id": photo}}}
		r := k.Actor(actor, "POST", "/owner-engagements/"+id+"/updates", ids.New().String(), in)
		if r.Status != want {
			t.Fatalf("submit got %d want %d: %s", r.Status, want, r.Raw)
		}
		return r
	}
	send(image, image, 422)
	send(public, image, 422)
	send(report, foreign, 422)
	send(report, missing, 422)
	if len(engagementEvents(t, k)) != 0 {
		t.Fatal("invalid upload reached the Owner outbox")
	}
	valid := send(report, image, 201)
	update := valid.Data()["id"].(string)
	read := func(caller platform.Service, gid, uid string, want int) domaintest.Response {
		t.Helper()
		r := k.Service(caller, ids.Nil, "GET", "/professionals/owner-engagements/"+gid+"/updates/"+uid+"/evidence", "", nil)
		if r.Status != want {
			t.Fatalf("read got %d want %d: %s", r.Status, want, r.Raw)
		}
		return r
	}
	owner := platform.IndividualOwnerService
	read(platform.BusinessOperationsService, id, update, 403)
	read(platform.PropertyManagerService, id, update, 403)
	read(owner, id, ids.New().String(), 404)
	read(owner, ids.New().String(), update, 404)
	proof := read(owner, id, update, 200)
	data := proof.Data()
	evs := engagementEvents(t, k)
	if len(evs) != 1 || evs[0]["report_proof_version"] != float64(1) {
		t.Fatal("missing report event version")
	}
	raw, err := json.Marshal(evs[0])
	if err != nil {
		t.Fatal(err)
	}
	if data["update_digest"] != domainkit.OwnerReportDigest(raw) || data["professional_account_id"] != actor.String() || data["professional_ref"] != profile.String() ||
		data["appointment_id"] != appointment.String() || data["update_id"] != update || data["engagement_id"] != id || len(data["files"].([]any)) != 2 ||
		strings.Contains(string(proof.Raw), "Private survey summary") || strings.Contains(string(proof.Raw), "url") {
		t.Fatal("report evidence scope mismatch or private payload disclosure")
	}
	stale.Store(true)
	read(owner, id, update, 422)
	stale.Store(false)
	deliver("CANCELLED", 2)
	read(owner, id, update, 404)
	for _, c := range k.Media.Calls() {
		if c.Method != "GET" {
			t.Fatal("report validation changed Media access")
		}
	}
}
