package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

var stopCode = regexp.MustCompile(`with the code ([A-Z2-7]{4}(?:-[A-Z2-7]{4}){3})`)

// recovery is one person who lost their address, in one service.
type recovery struct {
	domain           platform.Domain
	lost, next       string
	account, session string
	token            string
}

// recover calls a public recovery step through the gateway.
func (p *crossEnv) recover(r *recovery, step string, body fields, status int) fields {
	p.t.Helper()
	path := "/api/v1/" + string(r.domain) + "/auth/identity-recovery" + step
	res := mustStatus(p.t, send(p.t, "POST", p.gateway+path, "", "", body, ""), status)
	out := fields{}
	if status != http.StatusNoContent {
		res.data(p.t, &out)
	}
	return out
}

// submitRecovery proves the new address and uploads both files to storage.
func (p *crossEnv) submitRecovery(r *recovery) {
	p.t.Helper()
	sent := p.recover(r, "", fields{"account": fields{"email": r.lost}, "contact": fields{"email": r.next}}, 202)
	r.token = p.recover(r, "/verify", fields{"challenge_id": sent["challenge_id"], "code": p.capturedCode(r.next)}, 200)["recovery_token"].(string)
	for _, kind := range []string{"IDENTITY_DOCUMENT", "PHOTO_WITH_DOCUMENT"} {
		file := pdf(kind + " " + r.lost)
		sum := sha256.Sum256(file)
		up := p.recover(r, "/evidence", fields{"recovery_token": r.token, "evidence_type": kind, "filename": "id.pdf", "mime_type": "application/pdf", "size_bytes": len(file), "checksum_sha256": hex.EncodeToString(sum[:])}, 201)
		to := up["upload"].(fields)
		req, _ := http.NewRequest(to["method"].(string), to["url"].(string), bytes.NewReader(file))
		for k, v := range to["headers"].(fields) {
			req.Header.Set(k, v.(string))
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != 200 {
			p.t.Fatalf("upload to storage: %v %v", err, res)
		}
		res.Body.Close()
		p.recover(r, "/evidence/complete", fields{"recovery_token": r.token, "media_id": up["media_id"]}, 204)
	}
	eventually(p.t, 30*time.Second, "evidence scanned", func() bool {
		res := send(p.t, "POST", p.gateway+"/api/v1/"+string(r.domain)+"/auth/identity-recovery/submit", "", "", fields{"recovery_token": r.token, "full_name": "Ada Person"}, "")
		if res.status != 202 && res.status != 409 {
			p.t.Fatalf("submit: %d %s", res.status, res.body)
		}
		return res.status == 202
	})
}

func (p *crossEnv) recoveryStatus(r *recovery) string {
	p.t.Helper()
	s, _ := p.recover(r, "/status", fields{"recovery_token": r.token}, 200)["status"].(string)
	return s
}

// TestAccountRecoveryAcrossServices recovers an account of every service with
// real codes, files, checks and administration: staff approve one person in
// each, refuse another, and a third is stopped by the person who still reads
// the old address.
func TestAccountRecoveryAcrossServices(t *testing.T) {
	p := startCrossPlatformWithOwner(t, true)
	domains := []platform.Domain{platform.DomainPropertyOperations, platform.DomainMarketplace, platform.DomainPropertyManager, platform.DomainArtisan, platform.DomainProfessionalServices}
	open := func(domain platform.Domain, name string) *recovery {
		r := &recovery{domain: domain, lost: name + "@" + string(domain) + ".cross", next: name + ".new@" + string(domain) + ".cross"}
		if domain == platform.DomainPropertyOperations {
			r.session = p.personAt(r.lost, "Ada Person").session
		} else {
			token, id := p.domainUser(domain, r.lost)
			r.session, r.account = token, id.String()
		}
		p.submitRecovery(r)
		return r
	}
	var approved []*recovery
	for _, d := range domains {
		approved = append(approved, open(d, "ada"))
	}
	refused, stopped := open(platform.DomainMarketplace, "bola"), open(platform.DomainMarketplace, "chi")
	p.recover(stopped, "/cancel", fields{"cancel_code": p.captured(stopped.lost, stopCode)}, 204)
	if s := p.recoveryStatus(stopped); s != "CANCELLED" {
		t.Fatalf("stopped: %s", s)
	}

	decide := p.recoveryReviewer(t)
	for _, r := range approved {
		decide(r, "VERIFIED")
	}
	decide(refused, "REJECTED")
	eventually(t, 4*time.Minute, "every recovery ends", func() bool {
		if p.recoveryStatus(refused) != "REFUSED" {
			return false
		}
		for _, r := range approved {
			if p.recoveryStatus(r) != "COMPLETED" {
				return false
			}
		}
		return true
	})

	me := map[platform.Domain]string{platform.DomainPropertyOperations: "/account"}
	for _, r := range approved {
		path := "/me"
		if v, ok := me[r.domain]; ok {
			path = v
		}
		if res := p.as(r.session, "GET", "/api/v1/"+string(r.domain)+path, nil); res.status != 401 {
			t.Errorf("%s: an earlier session still works: %d %s", r.domain, res.status, res.body)
		}
		old := p.lastCode(r.next)
		login := "/auth/login"
		if r.domain == platform.DomainPropertyManager {
			login = "/auth/otp/request"
		}
		sent := fields{}
		mustStatus(t, send(t, "POST", p.gateway+"/api/v1/"+string(r.domain)+login, "", "", fields{"email": r.next}, ""), 202).data(t, &sent)
		in := fields{}
		mustStatus(t, send(t, "POST", p.gateway+"/api/v1/"+string(r.domain)+"/auth/otp/verify", "", "", fields{"challenge_id": sent["challenge_id"], "code": p.freshCode(r.next, old)}, ""), 200).data(t, &in)
		if r.domain == platform.DomainPropertyOperations {
			// The lost second factor is gone; a new one comes first.
			if in["status"] != "SETUP_REQUIRED" {
				t.Errorf("%s: %v", r.domain, in["status"])
			}
		} else if in["account_id"] != r.account {
			t.Errorf("%s: recovery led to another account: %v", r.domain, in["account_id"])
		}
	}
	if res := p.as(refused.session, "GET", "/api/v1/marketplace/me", nil); res.status != 200 {
		t.Errorf("a refused recovery changed the account: %d %s", res.status, res.body)
	}
	if res := p.as(stopped.session, "GET", "/api/v1/marketplace/me", nil); res.status != 200 {
		t.Errorf("a stopped recovery changed the account: %d %s", res.status, res.body)
	}
}

func (p *crossEnv) recoveryReviewer(t *testing.T) func(*recovery, string) {
	t.Helper()
	staff, _, factor := p.staffMember("platform1")
	support, _, supportFactor := p.staffMember("support")
	service := func(d platform.Domain) string {
		s, _ := platform.ServiceForDomain(d)
		return string(s)
	}
	return func(r *recovery, decision string) {
		t.Helper()
		var verification string
		eventually(t, 60*time.Second, "the case of "+string(r.domain)+" awaits a person", func() bool {
			var page struct {
				Items []fields `json:"items"`
			}
			mustStatus(t, p.as(staff, "GET", "/api/v1/admin/records/"+service(r.domain)+"/account-recoveries?state=IN_REVIEW", nil), 200).data(t, &page)
			for _, row := range page.Items {
				if r.account == "" || row["account_id"] == r.account {
					verification, _ = row["verification_id"].(string)
				}
			}
			if verification == "" {
				return false
			}
			res := p.as(staff, "GET", "/api/v1/admin/records/"+string(platform.VerificationService)+"/verifications/"+verification, nil)
			return res.status == 200 && bytes.Contains(res.body, []byte("MANUAL_REVIEW"))
		})
		path := "/verifications/" + verification + "/decision"
		body := map[string]any{"decision": decision, "reason_code": "DOCUMENT_COMPARED", "notes": "Compared the document with the photo"}
		if res := adminRequest(t, p.gateway, support, "POST", path, body, supportFactor.code(t), "e2e-"+ids.New().String()); res.status != 403 {
			t.Fatalf("support staff decided a recovery: %d %s", res.status, res.body)
		}
		mustStatus(t, adminRequest(t, p.gateway, staff, "POST", path, body, factor.code(t), "e2e-"+ids.New().String()), 200)
	}
}
