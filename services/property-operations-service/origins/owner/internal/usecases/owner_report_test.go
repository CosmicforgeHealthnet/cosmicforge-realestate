package usecases

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

type legacySurveyMedia struct {
	media.API
	reads int
	owner ids.ID
}

func (m *legacySurveyMedia) Get(_ context.Context, id ids.ID) (media.Media, error) {
	m.reads++
	return media.Media{MediaID: id, OwnerDomain: string(platform.DomainProfessionalServices), OwnerID: m.owner, MediaClass: "DOCUMENT", Status: "READY"}, nil
}

func TestOwnerReportEvidenceTrust(t *testing.T) {
	profile, actor, engagement, appointment, update, file := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	key := testkit.SigningKey(t, "report-readback")
	registry := serviceauth.NewRegistry()
	if err := registry.Add(platform.IndividualOwnerService, key.KID, key.PublicKey()); err != nil {
		t.Fatal(err)
	}
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: platform.IndividualOwnerService, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.ProfessionalServicesService, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	legacy := &legacySurveyMedia{owner: profile}
	s := &Service{Deps: Deps{Authz: authz.New(authz.Config{Rules: authz.PropertyRules()}), Media: legacy}}
	subj := serviceActor(platform.ProfessionalServicesService, platform.DomainProfessionalServices, profile)
	body := map[string]any{"appointment_id": appointment, "professional_ref": profile, "external_ref": update, "type": "REPORT", "report_signed": true, "report_media_id": file,
		"findings": []map[string]any{{"ref": "F1", "category": "BOUNDARY", "severity": "HIGH", "summary": "Boundary to inspect"}}, "report_proof_version": 1}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	e := events.Envelope{AggregateID: engagement, AggregateType: "owner_engagement", Payload: raw}
	var p ProfessionalUpdateEvent
	if err = json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	valid := domainkit.OwnerReportProof{EngagementID: engagement, AppointmentID: appointment, UpdateID: update, ProfessionalRef: profile, AccountID: actor, Digest: domainkit.OwnerReportDigest(raw)}
	test := func(name string, change func(*domainkit.OwnerReportProof)) {
		t.Run(name, func(t *testing.T) {
			proof := valid
			proof.Files = []domainkit.MediaRef{{ID: file, OwnerDomain: string(platform.DomainProfessionalServices), OwnerType: "USER", OwnerID: actor, Class: "DOCUMENT", Classification: "PRIVATE", Status: "READY", ScanStatus: "CLEAN"}}
			if change != nil {
				change(&proof)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				principal, err := verifier.Verify(r.Context(), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
				if err != nil || principal.Service != platform.IndividualOwnerService || r.Method != "GET" ||
					r.URL.RequestURI() != "/internal/v1/professionals/owner-engagements/"+engagement.String()+"/updates/"+update.String()+"/evidence" {
					t.Error("unexpected evidence requester or request scope")
					w.WriteHeader(403)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if err := json.NewEncoder(w).Encode(map[string]any{"data": proof}); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			svc := &Service{Deps: s.Deps}
			client, err := httpx.NewClient(httpx.ClientConfig{BaseURL: server.URL, Audience: string(platform.ProfessionalServicesService), Tokens: signer, MaxAttempts: 1})
			if err != nil {
				t.Fatal(err)
			}
			svc.Projects = client
			got, err := svc.professionalReportEvidence(t.Context(), subj, e, p)
			if change == nil {
				if err != nil || got.require(file) != nil || got.checked[file].OwnerID != actor {
					t.Fatalf("valid report refused: %v", err)
				}
			} else if err == nil {
				t.Fatal("mismatched evidence accepted")
			}
		})
	}
	test("valid", nil)
	test("wrong appointment", func(p *domainkit.OwnerReportProof) { p.AppointmentID = ids.New() })
	test("wrong update", func(p *domainkit.OwnerReportProof) { p.UpdateID = ids.New() })
	test("wrong professional", func(p *domainkit.OwnerReportProof) { p.ProfessionalRef = ids.New() })
	test("wrong uploader", func(p *domainkit.OwnerReportProof) { p.Files[0].OwnerID = profile })
	test("missing", func(p *domainkit.OwnerReportProof) { p.Files = nil })
	test("swapped file", func(p *domainkit.OwnerReportProof) { p.Files[0].ID = ids.New() })
	test("stale", func(p *domainkit.OwnerReportProof) { p.Files[0].Status = "DELETED" })
	test("changed finding", func(p *domainkit.OwnerReportProof) {
		p.Digest = domainkit.OwnerReportDigest([]byte(strings.Replace(string(raw), "Boundary to inspect", "Modified", 1)))
	})
	if _, err := s.professionalReportEvidence(t.Context(), subj, e, p); err == nil || legacy.reads != 0 {
		t.Fatal("marked report fell back to legacy Media")
	}
	delete(body, "report_proof_version")
	e.Payload, err = json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.professionalReportEvidence(t.Context(), subj, e, p); err != nil || legacy.reads != 1 {
		t.Fatalf("historical Media check was lost: %v", err)
	}
}
