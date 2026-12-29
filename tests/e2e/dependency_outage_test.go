package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// asking is one party of the outage test: who they are, the command that
// needs the missing service, and how their own service shows the decision.
type asking struct {
	name, token, path string
	body              any
	state             func() string
	refresh           string
	key               string
}

// TestDependencyOutagesFailClosedRealProcess takes the Verification, Media
// and Notification services away one after the other. An owner, a company, a
// property manager, an artisan and a professional each get an honest refusal,
// nobody becomes verified, and the same command finishes once the service is
// back, without being applied twice.
func TestDependencyOutagesFailClosedRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("requires the consolidated owner and company sources")
	}
	p := startCrossPlatform(t)
	checked := func(token, method, path string, body any) fields {
		t.Helper()
		r := p.as(token, method, path, body)
		if r.status >= 300 {
			t.Fatalf("%s %s: %d %s", method, path, r.status, r.body)
		}
		return dataMap(t, r, r.status)
	}
	proof := func(token, name, kind string) ids.ID {
		t.Helper()
		return p.upload(token, "VERIFICATION_DOCUMENT", name+".pdf", "application/pdf", pdf(name+ids.New().String()), fields{"document_type": kind, "access_classification": "DOMAIN_RESTRICTED"})
	}
	status := func(token, path, field string) func() string {
		return func() string {
			t.Helper()
			r := p.as(token, "GET", path, nil)
			if r.status == 404 || r.status == 503 {
				return "NONE" // a view that needs the missing service says so
			}
			s, _ := dataMap(t, r, 200)[field].(string)
			return s
		}
	}

	// Everybody is ready to submit their proof.
	const owner, manager, artisan, professional = "/api/v1/owner", "/api/v1/property-manager", "/api/v1/artisan", "/api/v1/professional-services"
	ownerTok, _ := p.activeOwner(t)
	managerTok, _ := p.domainAccount(platform.DomainPropertyManager, "outage@pm.cross")
	artisanTok, _ := p.domainAccount(platform.DomainArtisan, "outage@artisan.cross")
	expert := p.expert("outage@pro.cross")
	b, _ := prepareBusinessWithApprover(t, p, "Outage Homes")

	kase := manager + "/verification-cases/" + idIn(checked(managerTok, "POST", manager+"/verification-cases", fields{"verification_type": "IDENTITY"}))
	checked(managerTok, "POST", kase+"/evidence", fields{"media_id": proof(managerTok, "manager", "NATIONAL_ID"), "evidence_type": "ID_DOCUMENT_FRONT"})
	checked(artisanTok, "PUT", artisan+"/profile", fields{"display_name": "Outage Mason", "trades": []string{"MASONRY"}, "regions": []string{"NG-LA"}, "skills": []string{"blocks"}, "availability": "AVAILABLE"})
	credential := professional + "/credentials/" + idIn(expert.ok("POST", "/credentials", fields{"profession": "SURVEYOR", "licence_number": "LIC-OUT", "issuing_body": "Professional Council", "jurisdiction": "NG", "practice_address": "1 Broad Street"}))
	b.must(b.owner, "PATCH", "/organisation", fields{"version": 1, "registered_name": "Outage Homes Limited", "registration_number": "RC7788991", "jurisdiction": "NG"}, 200)

	identity := func() string {
		t.Helper()
		r := p.as(ownerTok, "GET", owner+"/verification", nil)
		if r.status != 503 {
			mustStatus(t, r, 200)
		}
		if strings.Contains(string(r.body), `"status":"VERIFIED"`) {
			return "VERIFIED"
		}
		return "OPEN"
	}
	parties := []asking{
		{name: "owner", token: ownerTok, path: owner + "/verification", state: identity,
			body: fields{"evidence": []fields{{"media_id": proof(ownerTok, "owner", "NATIONAL_ID"), "evidence_type": "ID_DOCUMENT_FRONT"}}}},
		{name: "manager", token: managerTok, path: kase + "/submit", state: status(managerTok, kase, "status"), body: fields{"version": checked(managerTok, "GET", kase, nil)["version"]}},
		{name: "artisan", token: artisanTok, path: artisan + "/profile/verification", state: status(artisanTok, artisan+"/profile", "state"), refresh: artisan + "/profile/verification/refresh",
			body: fields{"media_id": proof(artisanTok, "trade", "PROFESSIONAL_LICENSE")}},
		{name: "professional", token: expert.token, path: credential + "/submit", state: status(expert.token, credential, "state"), refresh: credential + "/refresh",
			body: fields{"version": checked(expert.token, "GET", credential, nil)["version"], "evidence": []fields{{"media_id": proof(expert.token, "licence", "PROFESSIONAL_LICENSE"), "kind": "PROFESSIONAL_LICENSE"}}}},
	}
	company := func() string {
		t.Helper()
		s, _ := dataMap(t, b.call(b.owner, "GET", "/organisation", nil), 200)["state"].(string)
		return s
	}
	unavailable := func(who string, r response) {
		t.Helper()
		if r.status != 502 && r.status != 503 && r.status != 504 {
			t.Errorf("%s: %d %s, want an honest refusal", who, r.status, r.body)
		}
	}
	unproven := func(when string) {
		t.Helper()
		for _, a := range parties {
			if s := a.state(); s == "VERIFIED" || s == "ACTIVE" {
				t.Errorf("%s became %s %s", a.name, s, when)
			}
		}
		if s := company(); s == "ACTIVE" || s == "VERIFIED" {
			t.Errorf("the company became %s %s", s, when)
		}
	}
	// The command keeps its key, so that asking again is the same request.
	for i := range parties {
		parties[i].key = "outage-" + ids.New().String()
	}
	attempt := func(a asking) response {
		t.Helper()
		return p.asUser(a.token, "POST", a.path, a.body, a.key)
	}
	unproven("before asking")

	t.Run("verification", func(t *testing.T) {
		p.t = t
		p.stopAPI(platform.VerificationService)
		for _, a := range parties {
			unavailable(a.name, attempt(a))
		}
		unavailable("company", b.call(b.owner, "POST", "/organisation/verification", fields{}))
		unproven("without Verification")
		p.startAPI(platform.VerificationService)
	})
	p.t = t

	t.Run("media", func(t *testing.T) {
		p.t = t
		p.stopAPI(platform.MediaDocumentService)
		unavailable("upload", p.as(ownerTok, "POST", "/api/v1/media/uploads", fields{"media_class": "DOCUMENT", "filename": "a.pdf", "mime_type": "application/pdf", "size_bytes": 10, "checksum_sha256": strings.Repeat("0", 64)}))
		for _, a := range parties {
			if a.name != "manager" { // their evidence is already attached
				unavailable(a.name, attempt(a))
			}
		}
		unproven("without their files")
		p.startAPI(platform.MediaDocumentService)
	})
	p.t = t

	// Both are back: the same requests go through, once.
	for _, a := range parties {
		eventually(t, 60*time.Second, a.name+" is accepted", func() bool {
			r := attempt(a)
			if r.status >= 400 && r.status < 500 && r.status != 409 {
				t.Fatalf("%s: %d %s", a.name, r.status, r.body)
			}
			return r.status < 300
		})
		eventually(t, 90*time.Second, a.name+" is verified", func() bool {
			if a.refresh != "" {
				p.as(a.token, "POST", a.refresh, nil)
			}
			return a.state() == "VERIFIED"
		})
	}

	b.must(b.owner, "POST", "/organisation/verification", fields{}, 202)

	t.Run("notification", func(t *testing.T) {
		p.t = t
		p.stopAPI(platform.NotificationService)
		p.killWorker(platform.NotificationService)
		prefixes := []string{artisan, professional, "/api/v1/marketplace", "/api/v1/property-operations"}
		register := func(prefix string) response {
			email := "quiet" + strings.ReplaceAll(prefix, "/", "-") + "@out.cross"
			return p.asUser("", "POST", prefix+"/auth/register", fields{"email": email, "phone": testPhone(email), "display_name": "Quiet Person"}, "quiet"+strings.ReplaceAll(prefix, "/", "-"))
		}
		for _, prefix := range prefixes {
			r := register(prefix)
			if r.status != 202 && r.status < 500 || strings.Contains(string(r.body), "access_token") {
				t.Errorf("%s without messages: %d %s", prefix, r.status, r.body)
			}
		}
		p.startAPI(platform.NotificationService)
		p.restartWorker(platform.NotificationService)
		for _, prefix := range prefixes {
			email := "quiet" + strings.ReplaceAll(prefix, "/", "-") + "@out.cross"
			eventually(t, 150*time.Second, "a code reaches "+email, func() bool {
				if p.lastCode(email) != "" {
					return true
				}
				register(prefix)
				time.Sleep(time.Second)
				return p.lastCode(email) != ""
			})
		}
	})
	p.t = t
}
