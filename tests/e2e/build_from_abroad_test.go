package e2e

import (
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// surveys measures the boundary of the plot in the field.
func (e *expert) surveys(mandate string) string {
	e.p.t.Helper()
	k := idIn(e.ok("POST", "/mandates/"+mandate+"/cases/survey", fields{"title": "Boundary", "service": "LAND_SURVEY", "data": fields{"parcel_ref": "LA/12/345", "crs": "EPSG:32631", "document_area": "610", "area_unit": "SQM", "tolerance_bps": 50}}))
	var ring []fields
	for _, xy := range [][2]string{{"540000", "720000"}, {"540020", "720000"}, {"540020", "720030.5"}, {"540000", "720030.5"}, {"540000", "720000"}} {
		ring = append(ring, fields{"x": xy[0], "y": xy[1]})
	}
	e.record(k, "geometry", fields{"parcel_ref": "LA/12/345", "instrument": "RTK_GNSS", "accuracy_mm": 15, "measured_on": onDay(0), "source": "FIELD", "points": ring}, e.attach(mandate, "SURVEY", "Field book"))
	return k
}

// values compares three registered sales.
func (e *expert) values(mandate string) string {
	e.p.t.Helper()
	k := idIn(e.ok("POST", "/mandates/"+mandate+"/cases/valuation", fields{"title": "Purchase price", "service": "VALUATION", "data": fields{"purpose": "PURCHASE", "basis": "MARKET_VALUE", "valuation_date": onDay(0), "currency": "NGN", "property_type": "Building plot", "area_sqm": "610", "occupancy": "VACANT", "interest": "Freehold",
		"inspected": true, "round_to_minor": 100000, "valid_days": 90, "independent": true, "disclosure": "None known.", "method_version": "2026.1"}}))
	proof := e.attach(mandate, "AGREEMENT", "Registered deeds nearby")
	for _, price := range []int64{1450000000, 1500000000, 1480000000} {
		e.record(k, "comparables", fields{"description": "Plot nearby", "kind": "SALE", "deal_on": onDay(-30), "price_minor": price, "currency": "NGN", "area_sqm": "100", "source": "Registered deed", "permission_to_use": true, "verified": true, "weight": 1}, proof)
	}
	e.record(k, "methods", fields{"method": "COMPARISON", "weight": 1, "rationale": "Plots of this size sell here every month.", "inputs_have_evidence": true}, proof)
	return k
}

// permits records the decision of the planning authority.
func (e *expert) permits(mandate string) string {
	e.p.t.Helper()
	k := idIn(e.ok("POST", "/mandates/"+mandate+"/cases/planning", fields{"title": "Building permit", "service": "PLANNING_PERMITS", "data": fields{"jurisdiction": "NG-LA", "authority": "State planning authority", "application": "BUILDING_PERMIT", "applicant": "The owner", "land_use": "Residential"}}))
	receipt := e.attach(mandate, "PLANNING", "Stamped decision")
	e.record(k, "submissions", fields{"kind": "APPLICATION", "official_reference": "APP-1", "on_date": onDay(0), "official_fee_minor": 5000, "currency": "NGN", "detail": "Submitted at the counter"}, receipt)
	e.record(k, "permits", fields{"status": "GRANTED", "scope": "One house", "official_reference": "BP-77", "issued_on": onDay(0), "expires_on": onDay(300)}, receipt)
	return k
}

// budgets prices the work; the client approves the exact bill.
func (e *expert) budgets(client *member, mandate string) {
	e.p.t.Helper()
	k := idIn(e.ok("POST", "/mandates/"+mandate+"/cases/cost", fields{"title": "House", "service": "QUANTITY_SURVEYING", "data": fields{"stage": "CONTRACT", "currency": "NGN", "ceiling_minor": 8000000, "contingency_bps": 500, "tax_bps": 750, "rate_source": "Supplier quotes", "rates_on": onDay(-1)}}))
	e.record(k, "lines", fields{"section": "A", "type": "MATERIAL", "description": "Cement for the slab", "quantity": "2", "unit": "bag", "rate_minor": 858500})
	e.record(k, "lines", fields{"section": "A", "type": "LABOUR", "description": "Everything else", "quantity": "1", "unit": "no", "rate_minor": 4000000})
	ask := e.ok("POST", "/cases/"+k+"/cost/submit", nil)
	e.refused(404, "", "POST", "/approvals/"+idIn(ask)+"/decide", fields{"digest": ask["digest"], "approve": true})
	client.decide(mandate, "BOQ")
}

// tenders lets two contractors compete for the work and returns the request
// that the award opened for the winner at the price they bid.
func (u *member) tenders(property any, winner, loser *expert, amount int64) string {
	t, p := u.p.t, u.p
	t.Helper()
	terms := fields{"title": "Build one house", "services": []string{"CONSTRUCTION_MANAGEMENT"}, "jurisdiction": "NG-LA", "scope": "Build the house as drawn and permitted.", "deliverables": []string{"Finished house"}, "confidentiality": "Keep the documents private.",
		"visibility": "PUBLIC", "party_role": "OWNER", "authority_reference": "My own property", "currency": "NGN", "budget_minor": amount * 2, "minimum_score": 50, "issuer_name": "Chidi Client", "closes_at": time.Now().UTC().Add(2 * time.Hour), "property_ref": property,
		"criteria": []fields{{"code": "METHOD", "label": "Method", "weight_bps": 6000}, {"code": "PRICE", "label": "Price", "weight_bps": 4000, "price": true}}}
	id := idIn(u.ok("POST", "/tenders", terms))
	path := "/tenders/" + id
	u.ok("POST", path+"/publish", nil)
	bid := func(e *expert, price int64) string {
		b := e.ok("POST", path+"/register", fields{"service": "CONSTRUCTION_MANAGEMENT", "accept_confidentiality": true})
		at := "/bids/" + idIn(b)
		b = e.ok("POST", at+"/content", fields{"version": b["version"], "lead_id": e.id, "service": "CONSTRUCTION_MANAGEMENT", "arrangement": "JOINT", "amount_minor": price, "expense_minor": 0, "proposal": fields{"approach": "We set out first and build after that.", "program_days": 40}})
		e.stepUp()
		e.ok("POST", at+"/submit", fields{"version": b["version"]})
		return at
	}
	best, other := bid(winner, amount), bid(loser, amount+1000000)
	u.refused(409, "BIDS_SEALED", "GET", path+"/bids", nil)
	u.refused(409, "STILL_OPEN", "POST", path+"/open", nil)
	// The deadline is two hours away. Only the clock is moved.
	db, err := pgx.Connect(t.Context(), p.dbs[platform.ProfessionalServicesService])
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(t.Context())
	if tag, err := db.Exec(t.Context(), `UPDATE tenders SET closes_at=now(),version=version+1 WHERE id=$1`, id); err != nil || tag.RowsAffected() != 1 {
		t.Fatal("deadline", err)
	}
	u.ok("POST", path+"/open", nil)
	digests := map[string]any{}
	for _, x := range list(u.ok("GET", path+"/bids", nil)) {
		digests["/bids/"+idIn(x.(fields))] = x.(fields)["digest"]
	}
	for _, at := range []string{best, other} {
		u.ok("POST", at+"/score", fields{"digest": digests[at], "statement": "I have no interest in any bidder.", "scores": []fields{{"code": "METHOD", "points": 80, "rationale": "Clear steps"}}})
	}
	won := fields{"bid_id": best[len("/bids/"):], "digest": digests[best], "reason": "Best overall value"}
	u.refused(403, "STEP_UP_REQUIRED", "POST", path+"/award", won)
	u.stepUp()
	if s := u.ok("POST", path+"/award", won)["state"]; s != "AWARDED" {
		t.Fatalf("tender %v", s)
	}
	var request string
	for _, x := range list(winner.ok("GET", "/requests", nil)) {
		if v := x.(fields); v["origin_type"] == "TENDER_AWARD" {
			request = idIn(v)
		}
	}
	if request == "" || len(list(loser.ok("GET", "/requests", nil))) != 0 {
		t.Fatal("the award opened no contract, or one for the loser")
	}
	return request
}

// sells takes the seller's own sale to completion; the title then passes in
// the separate ownership case of that sale.
func (p *crossEnv) sells(m managedListing, to string) {
	t := p.t
	t.Helper()
	buyer := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	const price = 9000000000
	offer := p.checked(p.actor(platform.MarketplaceService, buyer, "POST", "/sale-offers", fields{"listing_id": m.listingID, "buyer_display_name": "Buyer abroad", "amount_minor": price, "currency": "NGN", "financing": "CASH", "proof_of_funds_ref": "Statement seen by counsel"}), 201)
	var sales []fields
	mustStatus(t, p.as(m.tok, "GET", "/api/v1/owner/transactions/sales?property_id="+m.propertyID.String(), nil), 200).data(t, &sales)
	if len(sales) != 1 {
		t.Fatalf("%d sales", len(sales))
	}
	sale := "/transactions/sales/" + idIn(sales[0])
	advance := func(to string) { t.Helper(); p.ownerCommand(m.tok, sale+"/advance", fields{"to": to}) }
	p.ownerCommand(m.tok, sale+"/offers/"+idIn(offer)+"/decision", fields{"decision": "ACCEPT", "settlement": "OFF_PLATFORM"})
	for _, s := range []string{"DUE_DILIGENCE", "CONTRACTING", "CONDITIONS_PENDING"} {
		advance(s)
	}
	proof := p.platformEnv.upload(t, m.tok, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("closing papers"))
	for _, code := range []string{"SURVEY_CHARTING", "PURCHASE_AGREEMENT", "BALANCE_PAYMENT", "STATE_CONSENT", "POSSESSION_HANDOVER"} {
		if code != "POSSESSION_HANDOVER" { // keys change hands at the closing
			if r := p.as(m.tok, "POST", "/api/v1/owner"+sale+"/advance", fields{"to": "CLOSING"}); r.status != 422 {
				t.Fatalf("closing before %s: %d", code, r.status)
			}
		}
		p.ownerCommand(m.tok, sale+"/milestones", fields{"code": code, "action": "EVIDENCE", "evidence_media_ids": []ids.ID{proof}})
		if code == "BALANCE_PAYMENT" { // the buyer authorizes the balance
			p.checked(p.actor(platform.MarketplaceService, buyer, "POST", sale+"/customer-action", fields{"action": "CONFIRM_MILESTONE", "milestone_code": code}), 200)
		}
	}
	advance("CLOSING")
	advance("COMPLETED")
	p.titlePasses(m, to, func(email any) response {
		return p.as(m.tok, "POST", "/api/v1/owner"+sale+"/ownership-transfer", fields{"to_email": email, "reason": "Completed sale"})
	})
}

// repairs is maintenance after the handover: the manager reports a defect
// and works within the owner's limit, an artisan quotes and does the work,
// and the owner reads the finished job with its warranty.
func (p *crossEnv) repairs(m managedListing, artisan string) {
	t := p.t
	t.Helper()
	const works = "/api/v1/vendor-artisan/owner-work-requests"
	commit := func(action string, payload fields) fields {
		t.Helper()
		rc := p.pmCommand(t, m, action, payload, "")
		if rc["state"] != "COMMITTED" {
			t.Fatalf("%s: %v", action, rc)
		}
		out, _ := rc["result"].(fields)
		return out
	}
	id := idIn(commit("MAINTENANCE_CREATE", fields{"title": "Crack in the slab", "description": "A crack beside the door", "category": "MASONRY", "priority": "HIGH"}))
	path := "/api/v1/owner/maintenance/" + id
	read := func() fields { t.Helper(); return p.checked(p.as(m.tok, "GET", path, nil), 200) }
	p.checked(p.ifMatch(m.tok, "PATCH", path, versionOf(read()), fields{"priority": "HIGH", "responsibility": "OWNER", "budget_minor": 3000000}), 200)
	commit("MAINTENANCE_QUOTE_REQUEST", fields{"request_id": id, "sourcing": "PLATFORM"})
	var work string
	eventually(t, 60*time.Second, "the repair reaches the artisan", func() bool {
		for _, x := range list(p.checked(p.as(artisan, "GET", works, nil), 200)) {
			if v := x.(fields); v["owner_request_id"] == id && v["accepting_quotes"] == true {
				work = works + "/" + idIn(v)
			}
		}
		return work != ""
	})
	p.checked(p.as(artisan, "POST", work+"/quotes", fields{"scope": "Fill and seal the crack", "amount_minor": 1500000, "currency": "NGN", "warranty_days": 90, "valid_until": time.Now().UTC().Add(72 * time.Hour)}), 201)
	var quote string
	eventually(t, 60*time.Second, "the quote reaches the owner", func() bool {
		if q, _ := read()["quotes"].([]any); len(q) == 1 {
			quote = idIn(q[0].(fields))
		}
		return quote != ""
	})
	commit("MAINTENANCE_APPROVE", fields{"request_id": id, "decision": "APPROVE", "quote_id": quote, "payment_collection": "OFF_PLATFORM"})
	eventually(t, 60*time.Second, "the job reaches the artisan", func() bool {
		return p.checked(p.as(artisan, "GET", work, nil), 200)["work_request"].(fields)["assigned_to_me"] == true
	})
	event := func(kind string, media ...ids.ID) {
		t.Helper()
		p.checked(p.as(artisan, "POST", work+"/job-events", fields{"event_type": kind, "note": "Repair", "evidence_media_ids": media}), 201)
	}
	event("ATTENDED")
	event("COMPLETION_SUBMITTED", p.platformEnv.upload(t, artisan, "IMAGE", "image/jpeg", "", append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, []byte("sealed crack "+id)...)))
	eventually(t, 60*time.Second, "the finished repair reaches the owner", func() bool { return read()["status"] == "COMPLETION_REVIEW" })
	commit("MAINTENANCE_COMPLETE", fields{"request_id": id, "decision": "ACCEPT", "note": "Checked on site"})
	done := read()
	if w, _ := done["warranty"].(fields); done["status"] != "COMPLETED" || w["status"] != "ACTIVE" {
		t.Fatalf("repair %v with warranty %v", done["status"], done["warranty"])
	}
}
