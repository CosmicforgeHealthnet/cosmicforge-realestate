package integration

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestCompanyEvidenceScopeAndReplay(t *testing.T) {
	for _, typ := range []string{"BUSINESS", "OPERATING_CAPACITY"} {
		t.Run(typ, func(t *testing.T) {
			h := newHarness(t)
			org, other, actor, staff := ids.New(), ids.New(), ids.New(), ids.New()
			const path = "/internal/v1/verifications"
			as := func(account, company ids.ID) *serviceauth.Delegation {
				return &serviceauth.Delegation{ActorDomain: platform.DomainBusinessOperations, ActorID: account, OrganizationID: company}
			}
			post := func(suffix string, body any) call {
				return call{method: "POST", as: platform.BusinessOperationsService, actor: as(actor, org), path: path + suffix, key: ids.New().String(), body: body}
			}
			expect := func(req call, status int) result {
				t.Helper()
				r := h.do(req)
				if r.status != status {
					t.Fatalf("response %d %s, expected %d", r.status, r.code(), status)
				}
				if status >= 400 && (r.header.Get("Idempotent-Replayed") != "" || strings.Contains(string(r.body), other.String()) || strings.Contains(string(r.body), staff.String())) {
					t.Fatal("denial exposed or replayed another party's evidence")
				}
				return r
			}
			ref := "business-kyb:" + org.String()
			if typ == "OPERATING_CAPACITY" {
				ref = "capacity:HOSPITALITY"
			}
			create := post("", map[string]any{"verification_type": typ, "caller_reference": ref, "subject": map[string]any{"subject_type": "BUSINESS", "subject_domain": "business-operations", "subject_id": org}})
			var c caseView
			expect(create, 201).data(t, &c)
			suffix := "/" + c.VerificationID.String()
			file := func(kind string, owner ids.ID) media.Info {
				return media.Info{MediaID: ids.New(), OwnerType: kind, OwnerDomain: string(platform.DomainBusinessOperations), OwnerID: owner, Status: "READY", AccessClassification: "ADMIN_RESTRICTED", ChecksumSHA256: strings.Repeat("a", 64)}
			}
			attach := func(m media.Info) call {
				h.media.put(m)
				return post(suffix+"/evidence", map[string]any{"media_id": m.MediaID, "evidence_type": "INCORPORATION_CERTIFICATE"})
			}
			public := file("USER", actor)
			public.AccessClassification = "PUBLIC"
			foreign := file("USER", actor)
			foreign.OwnerDomain = string(platform.DomainIndividualOwner)
			for _, m := range []media.Info{file("USER", staff), file("BUSINESS", other), file("ORGANIZATION", other), file("PROPERTY", org), public, foreign} {
				expect(attach(m), 422)
			}
			own := file("USER", actor)
			req := attach(own)
			mismatch := own
			mismatch.MediaID = ids.New()
			h.media.mu.Lock()
			h.media.items[own.MediaID] = mismatch
			h.media.mu.Unlock()
			expect(req, 422)
			if h.count("SELECT count(*) FROM verification_evidence_refs WHERE verification_id=$1", c.VerificationID) != 0 {
				t.Fatal("foreign attachment persisted")
			}
			h.media.put(own)
			req.key = ids.New().String()
			expect(req, 201)
			sameActorWrongCompany := func(cmd call) {
				t.Helper()
				before := h.count("SELECT count(*) FROM idempotency_records")
				admin := cmd
				admin.as = platform.AdminService
				expect(admin, 403)
				for _, d := range []*serviceauth.Delegation{as(actor, other), as(actor, ids.Nil), nil, {ActorID: actor, ActorDomain: platform.DomainIndividualOwner, OrganizationID: org}} {
					bad := cmd
					bad.actor = d
					expect(bad, 403)
				}
				if h.count("SELECT count(*) FROM idempotency_records") != before {
					t.Fatal("denial reached command store")
				}
			}
			sameActorWrongCompany(req)
			if expect(req, 201).header.Get("Idempotent-Replayed") == "" {
				t.Fatal("authorized replay missing")
			}
			for _, kind := range []string{"BUSINESS", "ORGANIZATION"} {
				expect(attach(file(kind, org)), 201)
			}
			submit := post(suffix+"/submit", map[string]any{})
			switched := submit
			switched.actor = as(staff, org)
			expect(switched, 422)

			// Revalidate all old references at submission. An ownership
			// mismatch or a missing Media response must leave the case draft.
			changed := own
			changed.OwnerID = staff
			h.media.put(changed)
			expect(submit, 422)
			h.media.put(own)
			h.media.mu.Lock()
			h.media.down = true
			h.media.mu.Unlock()
			submit.key = ids.New().String()
			expect(submit, 503)
			h.media.mu.Lock()
			h.media.down = false
			h.media.mu.Unlock()
			submit.key = ids.New().String()
			expect(submit, 200)
			sameActorWrongCompany(submit)
			if expect(submit, 200).header.Get("Idempotent-Replayed") == "" {
				t.Fatal("authorized submit replay missing")
			}
			if h.count("SELECT count(*) FROM verification_evidence_refs WHERE verification_id=$1", c.VerificationID) != 3 {
				t.Fatal("unexpected application evidence count")
			}
		})
	}
}

func TestBusinessPropertyEvidenceKeepsOriginalAuthority(t *testing.T) {
	h := newHarness(t)
	post := func(path string, body any, want int) result {
		t.Helper()
		r := h.do(call{method: "POST", as: platform.BusinessOperationsService, path: "/internal/v1/verifications" + path, key: ids.New().String(), body: body})
		if r.status != want {
			t.Fatalf("property command: %d %s", r.status, r.code())
		}
		return r
	}
	property := ids.New()
	var c caseView
	post("", map[string]any{"verification_type": "PROPERTY_AUTHORITY", "subject": map[string]any{"subject_type": "PROPERTY", "subject_domain": "business-operations", "subject_id": property}}, 201).data(t, &c)
	evidence := media.Info{MediaID: ids.New(), OwnerType: "PROPERTY", OwnerDomain: "business-operations", OwnerID: property, Status: "READY", AccessClassification: "ADMIN_RESTRICTED", ChecksumSHA256: strings.Repeat("b", 64)}
	h.media.put(evidence)
	base := "/" + c.VerificationID.String()
	unbound := evidence
	unbound.MediaID, unbound.OwnerID, unbound.OwnerType = ids.New(), ids.New(), "USER"
	h.media.put(unbound)
	post(base+"/evidence", map[string]any{"media_id": unbound.MediaID, "evidence_type": "TITLE_DEED"}, 422)
	post(base+"/evidence", map[string]any{"media_id": evidence.MediaID, "evidence_type": "TITLE_DEED"}, 201)
	post(base+"/submit", map[string]any{}, 200)
}

func TestBusinessTitleEvidenceBindsCompanyAndProperty(t *testing.T) {
	h := newHarness(t)
	property, sibling, org, otherOrg, account, otherAccount := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	principal := serviceauth.Delegation{ActorDomain: platform.DomainBusinessOperations, ActorID: account, OrganizationID: org}
	post := func(suffix string, body any) call {
		return call{method: "POST", path: "/internal/v1/verifications" + suffix, as: platform.BusinessOperationsService,
			actor: &principal, key: ids.New().String(), body: body}
	}
	check := func(req call, want int) result {
		t.Helper()
		r := h.do(req)
		if r.status != want {
			t.Fatalf("title evidence command: %d %s, expected %d", r.status, r.code(), want)
		}
		return r
	}
	var c caseView
	check(post("", map[string]any{"verification_type": "PROPERTY_AUTHORITY",
		"subject": map[string]any{"subject_type": "PROPERTY", "subject_domain": "business-operations", "subject_id": property}}), 201).data(t, &c)
	base := "/" + c.VerificationID.String()
	attach := func(kind string, owner ids.ID) call {
		m := media.Info{MediaID: ids.New(), OwnerType: kind, OwnerDomain: "business-operations", OwnerID: owner,
			Status: "READY", AccessClassification: "ADMIN_RESTRICTED", ChecksumSHA256: strings.Repeat("b", 64)}
		h.media.put(m)
		return post(base+"/evidence", map[string]any{"media_id": m.MediaID, "evidence_type": "TITLE_DEED"})
	}
	check(attach("PROPERTY", sibling), 422)
	check(attach("ORGANIZATION", otherOrg), 422)
	check(attach("USER", otherAccount), 422)
	propertyDeed := attach("PROPERTY", property)
	check(propertyDeed, 201)
	check(attach("BUSINESS", org), 201)
	check(attach("USER", account), 201)
	before := h.count("SELECT count(*) FROM idempotency_records")
	wrongCompany := principal
	wrongCompany.OrganizationID = otherOrg
	bad := propertyDeed
	bad.actor = &wrongCompany
	check(bad, 403)
	if h.count("SELECT count(*) FROM idempotency_records") != before {
		t.Fatal("a foreign company reached the title evidence command store")
	}
	submit := post(base+"/submit", nil)
	check(submit, 200)
	submit.actor = &wrongCompany
	check(submit, 403)
}
