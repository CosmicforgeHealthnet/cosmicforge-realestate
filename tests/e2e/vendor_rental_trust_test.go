package e2e

import (
	"bytes"
	"encoding/json"
	"sync"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Race two independent quotes for one inspected serial and operator booking.
// Only the customer who booked that operator may reserve either quote.
func (j *providerJourney) raceRentalReservation(first, second string, input map[string]any) map[string]any {
	t := j.t
	t.Helper()
	const rentals = buyerPrefix + "/rentals"
	tokens := []string{first, first}
	var quotes [2]map[string]any
	var paths [2]string
	var versions [2]map[string]any
	for i, token := range tokens {
		quotes[i] = j.request(token, "POST", rentals+"/quote", input, 200)
		paths[i] = rentals + "/" + quotes[i]["id"].(string) + "/reserve"
		versions[i] = map[string]any{"version": 1, "digest": quotes[i]["digest"]}
	}
	j.request(second, "POST", paths[0], versions[0], 404)
	var results [2]response
	var wg sync.WaitGroup
	release := make(chan struct{})
	for i, token := range tokens {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-release
			results[i] = send(t, "POST", j.gateway+paths[i], token, "", versions[i], ids.New().String())
		}()
	}
	close(release)
	wg.Wait()
	winner := 0
	if results[1].status == 200 {
		winner = 1
	}
	held := j.checked(results[winner], 200)
	mustStatus(t, results[1-winner], 409)
	if held["id"] != quotes[winner]["id"] || held["digest"] != quotes[winner]["digest"] || held["state"] != "HELD" {
		t.Fatal("mismatched equipment hold")
	}
	j.request(first, "POST", rentals+"/"+quotes[1-winner]["id"].(string)+"/cancel", versions[1-winner], 200)
	return held
}

func (j *providerJourney) reviewRentalDeposit(customer, rental, remedy, digest, inspection string, inspectionVersion int) (string, int) {
	t := j.t
	t.Helper()
	ref := "rental-deposit:" + remedy
	caseID := j.openCase("FINANCIAL_REMEDY", ref)
	review := j.checked(adminRequest(t, j.gateway, j.reviewer, "GET", "/cases/"+caseID, nil, "", ""), 200)["case"].(map[string]any)
	attrs := review["attributes"].(map[string]any)
	proof := attrs["inspection"].(map[string]any)
	if review["amount_minor"] != 3000.0 || review["currency"] != "NGN" || attrs["return_id"] != remedy || attrs["terms_digest"] != digest || attrs["rental_id"] != rental || attrs["quote_id"] != rental || proof["assessment_minor"] != 1000.0 || proof["evidence_id"] != inspection || proof["inspection_version"] != float64(inspectionVersion) || proof["disputed"] != false {
		t.Fatal("Admin review did not bind the revised inspection and requested balance")
	}
	j.decideCase(caseID, "APPROVED")
	var version int
	eventually(t, 145*time.Second, "Provider reads Payment approval", func() bool {
		rows := j.request(customer, "GET", buyerPrefix+"/rentals", nil, 200)["items"].([]any)
		for _, x := range rows {
			b := x.(map[string]any)
			if b["id"] == rental && b["remedy_id"] == remedy && b["remedy_state"] == "APPROVED" {
				if b["state"] != "REFUND_DUE" || b["digest"] != digest {
					t.Fatal("review changed the agreement or moved money")
				}
				version = int(b["version"].(float64))
				return true
			}
		}
		return false
	})
	return ref + ":" + attrs["digest"].(string), version
}

func (j *providerJourney) verifyRentalCover() string {
	t := j.t
	t.Helper()
	const policies = providerPrefix + "/insurance/policies"
	evidence := j.rentalMedia("equipment-cover.pdf", "")
	in := map[string]any{"workspace_id": j.workspace, "role": "VENDOR", "category_key": gardenCategory, "cover_kind": "EQUIPMENT", "issuer": "Insurance Test", "policy_number": "ABC-123", "limit_minor": 30000, "currency": "NGN", "exclusions": "Commercial use", "starts_at": time.Now().UTC().Add(-24 * time.Hour), "ends_at": time.Now().UTC().AddDate(0, 1, 0), "media_id": evidence}
	policy := j.request(j.owner, "POST", policies, in, 202)["id"].(string)
	eventually(t, 140*time.Second, "scoped equipment policy verified", func() bool {
		for _, x := range j.request(j.owner, "GET", policies, nil, 200)["items"].([]any) {
			row := x.(map[string]any)
			if row["id"] == policy && row["status"] == "VERIFIED" && row["valid_until"] != nil {
				return true
			}
		}
		return false
	})
	return policy
}

// J34 verifies an equipment incident, independent Admin review, enforcement
// and appeal. An external insurer remains disabled on this loopback rail.
func (j *providerJourney) rentalIncidentAndAppeal(customer, other, rental, product, policy string) {
	t := j.t
	t.Helper()
	photo := func(token, name string, seed byte) []ids.ID {
		raw := append([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, bytes.Repeat([]byte{seed}, 1024)...)
		return []ids.ID{j.upload(token, "IMAGE", name+".jpg", "image/jpeg", raw, nil)}
	}
	const incidents = buyerPrefix + "/incidents"
	const claims = buyerPrefix + "/insurance/claims"
	const alerts = buyerPrefix + "/risk/alerts"
	const reports = buyerPrefix + "/complaints"
	in := map[string]any{"source_kind": "RENTAL", "source_id": rental, "reason": "UNSAFE_WORK", "detail": "Guard broke and damaged a garden screen", "occurred_at": time.Now().UTC(), "evidence_media_ids": photo(other, "unrelated", 0x51)}
	j.request(other, "POST", incidents, in, 404)
	in["evidence_media_ids"] = photo(customer, "guard", 0x52)
	incident := j.request(customer, "POST", incidents, in, 202)["id"].(string)
	rows := j.request(customer, "GET", reports, nil, 200)["items"].([]any)
	raw, _ := json.Marshal(rows)
	if len(rows) != 1 || rows[0].(map[string]any)["id"] != incident || bytes.Contains(raw, []byte("ABC-123")) || !bytes.Contains(raw, []byte(policy)) {
		t.Fatal("wrong policy scope or private number disclosed")
	}
	claim := map[string]any{"incident_id": incident, "policy_id": policy, "requested_remedy": "REPAIR", "detail": "Replace the broken garden screen"}
	j.request(other, "POST", claims, claim, 404)
	id := j.request(customer, "POST", claims, claim, 202)["id"].(string)
	path := claims + "/" + id
	j.request(other, "GET", path, nil, 404)
	j.request(j.owner, "GET", providerPrefix+"/insurance/claims/"+id, nil, 404)
	j.request(customer, "POST", path+"/evidence", map[string]any{"version": 1, "detail": "Garden screen on return", "evidence_media_ids": photo(customer, "screen", 0x53)}, 202)
	j.request(customer, "POST", path+"/refer", map[string]any{"version": 1}, 409)
	const pending = "EXTERNAL_ACTIVATION_PENDING"
	if j.request(customer, "POST", path+"/refer", map[string]any{"version": 2}, 202)["state"] != pending {
		t.Fatal("unexpected external insurer activation")
	}
	j.request(customer, "POST", path+"/record-outcome", map[string]any{"version": 3, "state": "PAID"}, 400)
	read := func(token string) []any {
		rows, _ := j.request(token, "GET", alerts, nil, 200)["items"].([]any)
		return rows
	}
	listing := buyerPrefix + "/catalogue/products/" + product
	j.request("", "GET", listing, nil, 200)
	if len(read(customer)) > 0 {
		t.Fatal("unreviewed report caused enforcement")
	}
	caseID := j.openCase("HIGH_RISK", "feedback:"+incident)
	reviewPath := "/cases/" + caseID
	j.admin(false, reviewPath+"/claim", map[string]any{}, 200)
	j.admin(false, reviewPath+"/propose", map[string]any{"outcome": "RESTRICT", "rationale": "Reviewed the broken guard and safety report"}, 200)
	j.admin(false, reviewPath+"/decide", map[string]any{"rationale": "Attempted self approval"}, 403)
	mustStatus(t, adminRequest(t, j.gateway, j.supervisor, "POST", reviewPath+"/decide", map[string]any{"version": 1, "rationale": "Attempted stale approval"}, "", ids.New().String()), 409)
	j.admin(true, reviewPath+"/decide", map[string]any{"rationale": "Checked the evidence and exact affected category"}, 200)
	eventually(t, 140*time.Second, "category restriction reaches affected buyer", func() bool {
		for _, x := range read(customer) {
			row := x.(map[string]any)
			if row["source_id"] == rental && row["source_kind"] == "RENTAL" && row["status"] == "CATEGORY_RESTRICTED" {
				return true
			}
		}
		return false
	})
	if len(read(other)) != 0 {
		t.Fatal("unrelated buyer received risk notice")
	}
	j.request("", "GET", listing, nil, 404)
	complaint := map[string]any{"source_kind": "RENTAL", "source_id": rental, "reason": "FRAUD", "detail": "Check the authenticity of the serial marking"}
	fraud := j.request(customer, "POST", reports, complaint, 202)["id"].(string)
	j.request(customer, "POST", reports, complaint, 409)
	j.decideCase(j.openCase("HIGH_RISK", "feedback:"+fraud), "CLEARED")
	challenge := providerPrefix + "/reviews/" + incident + "/challenge"
	grounds := map[string]any{"detail": "Guard failure was unrelated to the original inspection"}
	j.request(j.owner, "POST", challenge, grounds, 202)
	j.request(j.owner, "POST", challenge, grounds, 409)
	j.decideCase(j.openCase("APPEAL", "appeal:"+caseID), "OVERTURNED")
	eventually(t, 140*time.Second, "appeal clears the affected buyer alert", func() bool { return len(read(customer)) == 0 })
	j.request("", "GET", listing, nil, 200)
	eventually(t, 120*time.Second, "both case outcomes retained", func() bool {
		items := j.request(customer, "GET", reports, nil, 200)["items"].([]any)
		cleared := 0
		for _, x := range items {
			r := x.(map[string]any)
			if (r["id"] == fraud || r["id"] == incident) && r["state"] == "CLEARED" {
				cleared++
			}
		}
		return cleared == 2
	})
	// Without an insurer, asking for the outcome only asks: nothing is decided.
	j.request(other, "POST", path+"/record-outcome", map[string]any{"version": 3}, 404)
	if v := j.request(customer, "POST", path+"/record-outcome", map[string]any{"version": 3}, 202); v["state"] != pending || v["version"] != 3.0 {
		t.Fatal("outcome without an insurer", v)
	}
	// The author of a report that staff closed may ask for another look, once.
	again := buyerPrefix + "/reviews/" + fraud + "/challenge"
	why := map[string]any{"detail": "The serial plate shows two different numbers"}
	j.request(other, "POST", again, why, 404)
	if v := j.request(customer, "POST", again, why, 202); v["kind"] != "APPEAL" || v["state"] != "PENDING" {
		t.Fatal("challenge of a closed report", v)
	}
	j.request(customer, "POST", again, why, 409)
	signal := map[string]any{"source_kind": "RENTAL", "source_id": rental, "signal": "COUNTERFEIT", "detail": "The maker's plate looks copied", "evidence_media_ids": photo(customer, "plate", 0x54)}
	j.request(other, "POST", buyerPrefix+"/risk/report", signal, 403) // neither the hire nor the picture is theirs
	if v := j.request(customer, "POST", buyerPrefix+"/risk/report", signal, 202); v["kind"] != "REPORT" || v["state"] != "PENDING" {
		t.Fatal("risk report", v)
	}
	if j.request(customer, "GET", path, nil, 200)["state"] != pending {
		t.Fatal("appeal changed an independent insurance claim")
	}
	t.Log("J34 verified cover, scoped claim, restriction and appeal")
}
