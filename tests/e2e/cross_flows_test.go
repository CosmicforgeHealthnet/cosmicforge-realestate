package e2e

import (
	"bytes"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// certifyProviderActivation records the Marketplace provider certification
// in Business. Certification evidence is an external activation fact (a
// production certification task). The consolidated graph subtest separately
// injects short-lived denials to model Business scope loss.
func (p *crossEnv) certifyProviderActivation() {
	p.t.Helper()
	db, err := sql.Open("pgx", p.businessDB)
	if err != nil {
		p.t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`UPDATE channel_providers SET status='CERTIFIED',certification_reference='e2e-activation-evidence',rate_limit_per_minute=600000 WHERE code='COSMICFORGE_MARKETPLACE'`,
		`UPDATE channel_capabilities SET status='CERTIFIED',evidence_reference='e2e-activation-evidence' WHERE provider_id=(SELECT id FROM channel_providers WHERE code='COSMICFORGE_MARKETPLACE') AND capability IN ('ARI','CONTENT','PROPERTY_MAPPING','PRODUCT_MAPPING','RATE_MAPPING','READBACK','PAUSE','WITHDRAW','WEBHOOK','POLLING','RESERVATION_INGEST','RESERVATION_CHANGE')`,
	} {
		if _, err = db.Exec(q); err != nil {
			p.t.Fatal(err)
		}
	}
}

// paymentPolicy authors the HOTEL collection policy through the real Admin
// product workflow (gateway -> admin-service -> Payment): a finance-policy
// author drafts and submits, a different approver approves with a fresh
// TOTP step-up bound to the exact version, activation calls Payment
// PutPolicy with approval_ref = the Admin approval id, and the result is
// confirmed by Payment readback. Admin identities are test bootstrap only.
func (p *crossEnv) paymentPolicy() ids.ID {
	p.t.Helper()
	a := p.policyAdmins()
	body := hotelPolicyDraft("e2e-hotel-v1", time.Now().UTC().Add(-time.Hour))
	id, version := a.draftAndSubmit(p, body)
	approval := a.approve(p, a.approver, a.approverMFA, id, version)
	r := mustStatus(p.t, a.call(p, a.author, "POST", "/financial-policies/"+id.String()+"/activate", map[string]any{}, ""), 200)
	var v policyVersion
	r.data(p.t, &v)
	if v.State != "ACTIVE" {
		p.t.Fatalf("policy activation %s", r.body)
	}
	pp := p.paymentReadback(id)
	if !pp.Active || pp.ApprovalRef != approval || pp.Key != "HOTEL" {
		p.t.Fatalf("payment readback %+v", pp)
	}
	return id
}

// distribute connects the Marketplace channel and publishes the listing.
func (b *bizEnv) distribute() (listingTitle string) {
	t, p := b.t, b.p
	if b.paymentPolicy.IsZero() {
		b.paymentPolicy = p.paymentPolicy()
	}
	policy := map[string]any{"property_id": b.property, "expected_version": 0, "definition": map[string]any{"require_approval": false, "require_risk_clear": false, "allowed_payment_policy_ids": []ids.ID{b.paymentPolicy}, "allowed_sources": []string{"DIRECT", "MARKETPLACE", "OTA"},
		"allowed_guarantees": []string{"PAY_AT_PROPERTY"}, "max_guarantee_minor": 1000000, "hold_seconds": 900, "allow_source_cancellation": true, "cancellation_hours": 24, "cancellation_penalty_bps": 5000,
		"no_show_grace_hours": 2, "no_show_retain_nights": 1, "check_in_local": "14:00", "check_out_local": "11:00", "policy_reference": "e2e-hotel-acceptance:v1"},
		"effective_at": time.Now().UTC().Add(-time.Minute), "reason": "Reviewed reservation acceptance policy"}
	policy["approval_id"] = b.approval("COMMERCIAL_RESERVATION_POLICY_CHANGE", "reservations:approve", "", nil, "", map[string]any{"command": withoutApproval(policy)}, "PROPERTY", b.property)
	b.must(b.owner, "POST", "/reservation-policies", policy, 201)

	p.certifyProviderActivation()
	const marketplace = "COSMICFORGE_MARKETPLACE"
	conn := dataOf[struct {
		ID      ids.ID `json:"id"`
		Version int64  `json:"version"`
	}](t, b.must(b.owner, "POST", "/channels/connections", map[string]any{"property_id": b.property, "provider_code": marketplace, "provider_account_id": "cf-first-party:" + b.owner.org.String(), "reason": "Connect the first-party Marketplace"}, 201))
	authorize := map[string]any{"version": conn.Version, "credential_reference": "vault:marketplace/first-party", "reason": "Independently approved provider authority"}
	authorize["approval_id"] = b.approval("COMMERCIAL_CHANNEL_CHANGE", "channels:approve", marketplace, nil, "", map[string]any{"connection_id": conn.ID, "command": withoutApproval(authorize)}, "PROPERTY", b.property)
	conn = dataOf[struct {
		ID      ids.ID `json:"id"`
		Version int64  `json:"version"`
	}](t, b.must(b.owner, "POST", "/channels/"+conn.ID.String()+"/authorize", authorize, 200))
	prop := b.node(b.property)
	var rate struct {
		Plan struct {
			Version int64 `json:"version"`
		}
	}
	b.must(b.owner, "GET", "/rate-plans/"+b.rate.String(), nil, 200).data(t, &rate.Plan)
	entries := []map[string]any{{"kind": "PROPERTY", "external_id": "mkt-property:" + b.property.String(), "canonical_id": b.property, "canonical_version": prop.Version},
		{"kind": "PRODUCT", "external_id": "mkt-product", "canonical_id": b.product, "canonical_version": b.productVersion},
		{"kind": "RATE_PLAN", "external_id": "mkt-rate", "canonical_id": b.rate, "canonical_version": rate.Plan.Version}}
	preview := dataOf[struct {
		ID     ids.ID `json:"preview_id"`
		Digest string `json:"digest"`
	}](t, b.must(b.owner, "POST", "/channels/"+conn.ID.String()+"/mappings/preview", map[string]any{"version": conn.Version, "entries": entries, "reason": "Inspect canonical and provider bindings"}, 201))
	confirm := map[string]any{"preview_id": preview.ID, "digest": preview.Digest, "version": conn.Version, "reason": "Confirm reviewed provider mappings"}
	confirm["approval_id"] = b.approval("COMMERCIAL_CHANNEL_MAPPING_CHANGE", "channels:approve", marketplace, nil, "", map[string]any{"connection_id": conn.ID, "command": withoutApproval(confirm)}, "PROPERTY", b.property)
	b.must(b.owner, "POST", "/channels/"+conn.ID.String()+"/mappings", confirm, 200)
	b.connection = conn.ID

	// Public photo (Media), versioned content, submission and approved publication.
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, bytes.Repeat([]byte{0x42}, 2048)...)
	photo := p.upload(b.owner.access, "IMAGE", "suite.jpg", "image/jpeg", jpeg, map[string]any{"access_classification": "PUBLIC", "title": "Sea-view suite"})
	prop = b.node(b.property)
	link := dataOf[struct {
		ID ids.ID `json:"media_link_id"`
	}](t, b.must(b.owner, "POST", "/inventory-nodes/"+b.property.String()+"/media", map[string]any{"media_id": photo, "purpose": "PHOTO", "version": prop.Version, "reason": "Approved public property photo"}, 200))
	prop = b.node(b.property)
	title := "Lekki Suites sea-view " + ids.New().String()[30:]
	content := map[string]any{"title": title, "description": "A verified sea-view suite in Lekki with fast wifi and a balcony.", "language": "en-NG", "amenities": []string{"WIFI", "BALCONY"},
		"house_rules": []string{"No smoking"}, "check_in_local": "15:00", "check_out_local": "11:00", "media_link_ids": []ids.ID{link.ID},
		"place": map[string]any{"property_type": "HOTEL", "room_type": "Sea-view suite", "city": "Lagos", "state_region": "Lagos", "country_code": "NG", "area_label": "Lekki"}}
	var draft struct {
		Listing struct {
			ID      ids.ID `json:"id"`
			Version int64  `json:"version"`
		} `json:"listing"`
		Version struct {
			ID ids.ID `json:"id"`
		} `json:"current_version"`
	}
	b.draft = map[string]any{"property_id": b.property, "product_id": b.product, "property_version": prop.Version, "content": content, "reason": "Create versioned canonical content"}
	b.must(b.owner, "POST", "/listings", b.draft, 201).data(t, &draft)
	b.listing = draft.Listing.ID
	review := dataOf[struct {
		ID      ids.ID `json:"id"`
		Version int64  `json:"version"`
	}](t, b.must(b.owner, "POST", "/listings/"+draft.Listing.ID.String()+"/submit", map[string]any{"version": draft.Listing.Version, "reason": "Submit complete content for review"}, 200))
	publish := map[string]any{"version": review.Version, "listing_version_id": draft.Version.ID, "property_version": prop.Version, "product_version": b.productVersion, "pool_version": b.poolVersion,
		"rate_plan_version": rate.Plan.Version, "connection_id": conn.ID, "date_from": b.dateFrom, "date_to": b.dateTo, "reason": "Publish verified supply to the Marketplace"}
	amount := int64(5000000) // server-derived exposure: 2 nights at the approved nightly rate
	publish["approval_id"] = b.approval("VERIFIED_PROPERTY_PUBLICATION", "publication:approve", marketplace, &amount, "NGN", map[string]any{"listing_id": review.ID, "command": withoutApproval(publish)}, "PROPERTY", b.property)
	b.must(b.owner, "POST", "/listings/"+review.ID.String()+"/publish", publish, 202)
	b.publish = publish
	return title
}

// domainUser registers an account of a domain service through the gateway and
// returns its access token and id.
func (p *crossEnv) domainUser(domain platform.Domain, email string) (string, ids.ID) {
	p.t.Helper()
	return p.domainAccount(domain, email)
}

// as calls a domain API through the gateway with a user token.
func (p *crossEnv) as(token, method, path string, body any) response {
	p.t.Helper()
	return send(p.t, method, p.gateway+path, token, "", body, "e2e-"+ids.New().String())
}

type checkoutView struct {
	ID                    ids.ID  `json:"id"`
	State                 string  `json:"state"`
	AmountMinor           int64   `json:"amount_minor"`
	BusinessReservationID *ids.ID `json:"business_reservation_id"`
	BusinessState         *string `json:"business_state"`
	FinancialState        *string `json:"financial_state"`
	IntentID              *ids.ID `json:"intent_id"`
	CheckoutURL           *string `json:"checkout_url"`
}

// TestCrossServiceCertificationFlows runs the certification flows across the
// real processes, in order, on one platform.
func TestCrossServiceCertificationFlows(t *testing.T) {
	p := startCrossPlatform(t)
	b := onboardBusiness(t, p)
	if consolidatePropertyOperations() {
		var graph graphHotel
		b.supplyBusinessWithPortfolio(&graph)
		t.Run("POJ12_canonical_inventory_graph", func(t *testing.T) { graph.check(t, b) })
		t.Run("POJ16_scoped_approval_and_delegation", func(t *testing.T) { verifyBusinessScopedApprovals(t, p) })
	} else {
		b.supplyBusiness()
	}
	var title string
	t.Run("1 listing publication reaches Marketplace discovery", func(t *testing.T) {
		b.t = t
		title = b.distribute()
		q := strings.Fields(title)[2]
		eventually(t, 60*time.Second, "published listing discoverable on Marketplace", func() bool {
			r := send(t, "GET", p.gateway+"/api/v1/marketplace/listings?q="+q, "", "", nil, "")
			return r.status == 200 && strings.Contains(string(r.body), title)
		})
	})
	var customer string
	var checkout checkoutView
	t.Run("2 customer availability hold reservation payment and confirmation", func(t *testing.T) {
		p.t, b.t = t, t
		customer, checkout = bookPaidStay(t, p, b, "ada@customer.cross")
	})
	t.Run("2b guest finds the stay by place and nights and is answered by the hotel", func(t *testing.T) {
		p.t, b.t = t, t
		if checkout.BusinessReservationID == nil || checkout.State != "CONFIRMED" {
			t.Skip("depends on flow 2")
		}
		verifyHotelStay(t, p, b, customer, checkout, title)
	})
	t.Run("3 completed stay verified review and Business reputation", func(t *testing.T) {
		p.t, b.t = t, t
		if checkout.BusinessReservationID == nil || checkout.State != "CONFIRMED" {
			t.Skip("depends on flow 2")
		}
		rid := checkout.BusinessReservationID.String()
		type resDetail struct {
			Reservation struct {
				Version int64 `json:"version"`
			} `json:"reservation"`
			Rooms []struct {
				ID ids.ID `json:"id"`
			} `json:"rooms"`
		}
		reservation := func() resDetail { return dataOf[resDetail](t, b.must(b.owner, "GET", "/reservations/"+rid, nil, 200)) }
		// Before arrival the stay cannot be reviewed.
		if r := p.as(customer, "POST", "/api/v1/marketplace/checkouts/"+checkout.ID.String()+"/review", map[string]any{"rating": 5}); r.status != 409 {
			t.Fatalf("review before stay %d %s", r.status, r.body)
		}
		// Front desk: canonical guest, approved link to the Marketplace
		// customer's authenticated assertion, registration on the booking.
		var g struct {
			Guest struct {
				ID      ids.ID `json:"id"`
				Version int64  `json:"version"`
			} `json:"guest"`
		}
		b.must(b.owner, "POST", "/guests", map[string]any{"property_id": b.property, "profile": map[string]any{"display_name": "Ada Customer", "language": "en"}, "source_kind": "DIRECT",
			"registration_reference": "front-desk-registration:" + ids.New().String(), "reason": "Record the arriving guest's registration"}, 201).data(t, &g)
		var customerAccount struct {
			ID ids.ID `json:"id"`
		}
		mustStatus(t, p.as(customer, "GET", "/api/v1/marketplace/me", nil), 200).data(t, &customerAccount)
		sourceRef := "marketplace-customer:" + customerAccount.ID.String()
		projection := dataOf[struct {
			ID ids.ID `json:"id"`
		}](t, b.must(b.owner, "GET", "/guest-source-projections?property_id="+b.property.String()+"&source_kind=MARKETPLACE&source_reference="+sourceRef, nil, 200))
		link := map[string]any{"guest_version": g.Guest.Version, "source_kind": "MARKETPLACE", "source_reference": sourceRef, "projection_id": projection.ID, "evidence_reference": "front-desk-id-check:" + ids.New().String(), "reason": "Link the arriving guest to the Marketplace booking identity"}
		link["approval_id"] = b.approval("COMMERCIAL_GUEST_IDENTITY_LINK", "guest_privacy:write", "", nil, "", map[string]any{"guest_id": g.Guest.ID, "property_id": b.property, "command": withoutApproval(link)}, "PROPERTY", b.property)
		b.must(b.owner, "POST", "/guests/"+g.Guest.ID.String()+"/identity-links", link, 201)
		v := reservation()
		b.must(b.owner, "POST", "/reservations/"+rid+"/guest-registrations", map[string]any{"version": v.Reservation.Version, "source_kind": "MARKETPLACE", "source_reference": sourceRef, "guest_id": g.Guest.ID,
			"registration_reference": "front-desk-registration-card-0042", "reason": "Register the arriving Marketplace guest"}, 200)
		// Room readiness, assignment, (early) check-in and departure.
		var status struct {
			Version int64 `json:"version"`
		}
		for i, state := range []string{"VACANT_DIRTY", "VACANT_CLEAN", "INSPECTED"} {
			b.must(b.owner, "PUT", "/room-status/"+b.unit.String(), map[string]any{"property_id": b.property, "room_id": b.unit, "expected_version": i, "state": state, "evidence_reference": "housekeeping-inspection-0042", "reason": "Record the physical room readiness observation"}, 200).data(t, &status)
		}
		v = reservation()
		var a struct {
			ID      ids.ID `json:"id"`
			Version int64  `json:"version"`
		}
		b.must(b.owner, "POST", "/room-assignments", map[string]any{"reservation_id": rid, "reservation_version": v.Reservation.Version, "reservation_room_id": v.Rooms[0].ID, "room_id": b.unit, "room_status_version": status.Version, "slot": 1, "reason": "Assign the inspected room"}, 201).data(t, &a)
		v = reservation()
		checkIn := map[string]any{"assignment_id": a.ID, "assignment_version": a.Version, "reservation_version": v.Reservation.Version, "room_status_version": status.Version, "guest_id": g.Guest.ID, "registration_reference": "front-desk-registration-card-0042", "reason": "Check in the registered guest"}
		checkIn["approval_id"] = b.approval("COMMERCIAL_PMS_EARLY_CHECK_IN", "pms:approve", "", nil, "", map[string]any{"command": withoutApproval(checkIn)}, "PROPERTY", b.property)
		var stay struct {
			StayID             ids.ID `json:"stay_id"`
			ReservationVersion int64  `json:"reservation_version"`
		}
		b.must(b.owner, "POST", "/reservations/"+rid+"/check-in", checkIn, 201).data(t, &stay)
		var detail struct {
			Stay struct {
				Version int64 `json:"version"`
			} `json:"stay"`
			Folio struct {
				Version  int64  `json:"version"`
				Currency string `json:"currency"`
			} `json:"folio"`
			BalanceMinor int64 `json:"balance_minor"`
		}
		b.must(b.owner, "GET", "/stays/"+stay.StayID.String(), nil, 200).data(t, &detail)
		// The guest in the room sees the same bill as the front desk.
		var seen struct {
			Hotel struct {
				Stays []struct {
					ID    ids.ID `json:"id"`
					Folio struct {
						Version int64  `json:"version"`
						Balance *int64 `json:"balance_minor"`
					} `json:"folio"`
				} `json:"stays"`
			} `json:"hotel"`
		}
		mustStatus(t, p.as(customer, "GET", "/api/v1/marketplace/stays/"+checkout.ID.String(), nil), 200).data(t, &seen)
		if len(seen.Hotel.Stays) != 1 || seen.Hotel.Stays[0].ID != stay.StayID || seen.Hotel.Stays[0].Folio.Version != detail.Folio.Version || seen.Hotel.Stays[0].Folio.Balance == nil || *seen.Hotel.Stays[0].Folio.Balance != detail.BalanceMinor {
			t.Fatalf("guest sees %+v, front desk %+v", seen.Hotel, detail)
		}
		v = reservation()
		out := map[string]any{"stay_id": stay.StayID, "version": detail.Stay.Version, "reservation_version": v.Reservation.Version, "folio_version": detail.Folio.Version, "reason": "Guest departed"}
		if detail.BalanceMinor != 0 {
			exposure := detail.BalanceMinor
			if exposure < 0 {
				exposure = -exposure
			}
			out["approval_id"] = b.approval("COMMERCIAL_PMS_DEPARTURE_DEBT", "pms:approve", "", &exposure, detail.Folio.Currency, map[string]any{"stay_id": stay.StayID, "command": withoutApproval(out)}, "PROPERTY", b.property)
		}
		b.must(b.owner, "POST", "/reservations/"+rid+"/check-out", out, 200)
		// Marketplace reconciles the completed stay and accepts a verified review.
		eventually(t, 60*time.Second, "completed stay reconciled", func() bool {
			r := p.as(customer, "GET", "/api/v1/marketplace/checkouts/"+checkout.ID.String(), nil)
			r.data(t, &checkout)
			return checkout.State == "COMPLETED"
		})
		mustStatus(t, p.as(customer, "POST", "/api/v1/marketplace/checkouts/"+checkout.ID.String()+"/review", map[string]any{"rating": 5, "body": "Spotless suite, quiet balcony and fast check-in."}), 201)
		reviews := b.must(b.owner, "GET", "/reviews?property_id="+b.property.String()+"&source=MARKETPLACE_VERIFIED_STAY", nil, 200)
		if !strings.Contains(string(reviews.body), "MARKETPLACE_VERIFIED_STAY") || !strings.Contains(string(reviews.body), rid) {
			t.Fatalf("Business reputation %s", reviews.body)
		}
	})
	var artisan string
	var artisanID ids.ID
	t.Run("4 maintenance artisan work verified and resolved by Business", func(t *testing.T) {
		p.t, b.t = t, t
		artisan, artisanID = p.domainUser(platform.DomainArtisan, "tunde@artisan.cross")
		evidence := []ids.ID{p.upload(b.owner.access, "DOCUMENT", "report.pdf", "application/pdf", pdf("maintenance report"), map[string]any{"document_type": "MAINTENANCE_REPORT"})}
		wo := b.opsCreate(b.owner, "/work-orders", map[string]any{"scope_id": b.property, "subject_id": b.unit, "kind": "REPAIR", "title": "Fix bathroom leak", "reason": "Guest report"})
		approval := b.approval("COMMERCIAL_WORK_ORDER", "maintenance:approve", "", nil, "", map[string]any{"domain": "work_order", "record_id": wo.ID, "action": "APPROVE", "version": wo.Version}, "PROPERTY", b.property)
		wo = dataOf[opsRecord](t, b.must(b.owner, "POST", "/work-orders/"+wo.ID.String()+"/approve", map[string]any{"version": wo.Version, "approval_id": approval, "reason": "Approve repair"}, 200))
		wo = b.opsMove(b.owner, "/work-orders", wo, map[string]any{"action": "ASSIGN", "external_reference": "artisan-job-1"})
		pa := b.opsCreate(b.owner, "/work-orders/"+wo.ID.String()+"/provider-assignments", map[string]any{"kind": "ARTISAN", "title": "Bathroom leak repair",
			"counterparty_reference": "artisan-service:account:" + artisanID.String(), "attributes": map[string]any{"scope_of_work": "Replace the shower valve"}, "reason": "Assign artisan"})
		// The Artisan Service projects the Business assignment from JetStream.
		var work struct {
			ID ids.ID `json:"id"`
		}
		eventually(t, 60*time.Second, "artisan work request projected from Business", func() bool {
			r := p.as(artisan, "GET", "/api/v1/artisan/work-requests", nil)
			var list struct {
				Items []struct {
					ID ids.ID `json:"id"`
				} `json:"items"`
			}
			r.data(t, &list)
			if len(list.Items) == 1 {
				work.ID = list.Items[0].ID
			}
			return !work.ID.IsZero()
		})
		path := "/api/v1/artisan/work-requests/" + work.ID.String()
		mustStatus(t, p.as(artisan, "POST", path+"/accept", map[string]any{}), 200)
		mustStatus(t, p.as(artisan, "POST", path+"/arrive", map[string]any{}), 400) // BEFORE evidence first
		jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, bytes.Repeat([]byte{0x24}, 1024)...)
		before := p.upload(artisan, "IMAGE", "before.jpg", "image/jpeg", jpeg, nil)
		mustStatus(t, p.as(artisan, "POST", path+"/evidence", map[string]any{"stage": "BEFORE", "media_reference": before}), 201)
		mustStatus(t, p.as(artisan, "POST", path+"/arrive", map[string]any{}), 200)
		after := p.upload(artisan, "IMAGE", "after.jpg", "image/jpeg", append(jpeg, 1), nil)
		mustStatus(t, p.as(artisan, "POST", path+"/evidence", map[string]any{"stage": "AFTER", "media_reference": after}), 201)
		mustStatus(t, p.as(artisan, "POST", path+"/complete", map[string]any{"warranty_days": 90}), 200)
		// Business holds the authoritative assignment outcome and verifies the work.
		if got := b.opsGet("/work-orders/" + wo.ID.String() + "/provider-assignments/" + pa.ID.String()); got.State != "COMPLETED" {
			t.Fatalf("business assignment %+v", got)
		}
		wo = b.opsMove(b.owner, "/work-orders", wo, map[string]any{"action": "START"})
		wo = b.opsMove(b.owner, "/work-orders", wo, map[string]any{"action": "COMPLETE", "evidence_refs": evidence})
		wo = b.opsMove(b.approver, "/work-orders", wo, map[string]any{"action": "VERIFY", "evidence_refs": evidence})
		if wo.State != "VERIFIED" {
			t.Fatalf("work order %+v", wo)
		}
		if r := p.as(artisan, "GET", "/api/v1/artisan/warranties", nil); !strings.Contains(string(r.body), `"ACTIVE"`) {
			t.Fatalf("warranty %s", r.body)
		}
	})

	t.Run("5 manager mandate permission delegated action and revocation", func(t *testing.T) {
		p.t, b.t = t, t
		manager, managerID := p.domainUser(platform.DomainPropertyManager, "kemi@manager.cross")
		evidence := []ids.ID{p.upload(b.owner.access, "DOCUMENT", "mandate.pdf", "application/pdf", pdf("management agreement"), map[string]any{"document_type": "MANAGEMENT_AGREEMENT"})}
		ends := time.Now().UTC().Add(30 * 24 * time.Hour)
		as := b.opsCreate(b.owner, "/manager-assignments", map[string]any{"scope_id": b.property, "kind": "PROPERTY_MANAGER", "title": "Lekki Suites management",
			"counterparty_reference": "property-manager-service:account:" + managerID.String(), "ends_at": ends, "attributes": map[string]any{"capabilities": []string{"maintenance:write"}, "mandate_reference": "mandate-lekki-1"}})
		approval := b.approval("EXTERNAL_MANAGER_ACCESS", "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": as.ID, "action": "ACTIVATE", "version": as.Version}, "PROPERTY", b.property)
		as = b.opsMove(b.owner, "/manager-assignments", as, map[string]any{"action": "ACTIVATE", "approval_id": approval, "evidence_refs": evidence})
		var mandate struct {
			ID ids.ID `json:"id"`
		}
		eventually(t, 60*time.Second, "mandate projected by the Property Manager Service", func() bool {
			var list struct {
				Items []struct {
					ID ids.ID `json:"id"`
				} `json:"items"`
			}
			p.as(manager, "GET", "/api/v1/property-manager/mandates", nil).data(t, &list)
			if len(list.Items) == 1 {
				mandate.ID = list.Items[0].ID
			}
			return !mandate.ID.IsZero()
		})
		path := "/api/v1/property-manager/mandates/" + mandate.ID.String()
		mustStatus(t, p.as(manager, "POST", path+"/accept", map[string]any{}), 200)
		var auth struct {
			Allowed bool `json:"allowed"`
		}
		mustStatus(t, p.as(manager, "GET", path+"/authorization?capability=maintenance:write", nil), 200).data(t, &auth)
		if !auth.Allowed {
			t.Fatal("live Business authorization refused an active mandate")
		}
		mustStatus(t, p.as(manager, "GET", path+"/authorization?capability=finance:write", nil), 200).data(t, &auth)
		if auth.Allowed {
			t.Fatal("capability outside the mandate allowed")
		}
		// J09 on the Business mandate: field work with evidence checked at
		// Media, a safety issue raised through the Business command receiver,
		// and an idempotent offline replay.
		pm := func(method, rel string, body any) response {
			return p.as(manager, method, "/api/v1/property-manager"+rel, body)
		}
		photo := p.upload(manager, "IMAGE", "balcony.jpg", "image/jpeg", append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte("balcony crack "), 300)...), nil)
		var task struct {
			ID      ids.ID `json:"id"`
			Version int64  `json:"version"`
		}
		mustStatus(t, pm("POST", "/field-tasks", map[string]any{"mandate_source": "BUSINESS", "mandate_id": mandate.ID, "kind": "GENERAL", "title": "Balcony safety check", "assignee_id": managerID}), 201).data(t, &task)
		mustStatus(t, pm("POST", "/field-tasks/"+task.ID.String()+"/start", map[string]any{"version": task.Version}), 200)
		captured := time.Now().UTC().Add(-time.Minute)
		if r := pm("POST", "/field-tasks/"+task.ID.String()+"/evidence", map[string]any{"media_id": evidence[0], "kind": "DOCUMENT", "captured_at": captured}); r.status != 422 {
			t.Fatalf("the business's own document cited as the manager's evidence: %d %s", r.status, r.body)
		}
		mustStatus(t, pm("POST", "/field-tasks/"+task.ID.String()+"/evidence", map[string]any{"media_id": photo, "kind": "PHOTO", "captured_at": captured}), 201)
		var cmd struct {
			State string `json:"state"`
		}
		mustStatus(t, pm("POST", "/delegated-commands", map[string]any{"mandate_source": "BUSINESS", "mandate_id": mandate.ID, "action": "MAINTENANCE_CREATE",
			"payload": map[string]any{"title": "Cracked balcony rail", "kind": "SAFETY", "reason": "Found during the safety check"}}), 201).data(t, &cmd)
		if cmd.State != "COMMITTED" {
			t.Fatalf("safety issue at the Business source: %s", cmd.State)
		}
		second := p.upload(manager, "IMAGE", "rail.jpg", "image/jpeg", append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte("temporary rail "), 300)...), nil)
		ops := map[string]any{"device_id": "kemi-phone", "operations": []map[string]any{{"client_op_id": "kemi-photo-0001", "op": "TASK_EVIDENCE", "task_id": task.ID,
			"recorded_at": captured, "payload": map[string]any{"media_id": second, "kind": "PHOTO", "captured_at": captured}}}}
		for i := 0; i < 2; i++ {
			if r := mustStatus(t, pm("POST", "/offline-sync", ops), 200); !strings.Contains(string(r.body), `"APPLIED"`) {
				t.Fatalf("offline replay %d: %s", i, r.body)
			}
		}
		if r := mustStatus(t, pm("GET", "/field-tasks/"+task.ID.String(), nil), 200); strings.Count(string(r.body), `"media_id"`) != 2 {
			t.Fatalf("each evidence stored once: %s", r.body)
		}
		req := mustStatus(t, p.as(manager, "POST", path+"/maintenance-requests", map[string]any{"kind": "CORRECTIVE", "title": "Broken balcony door", "reason": "Reported by the on-site manager"}), 201)
		if !strings.Contains(string(req.body), "business_request_id") && !strings.Contains(string(req.body), "OPEN") {
			t.Fatalf("delegated action %s", req.body)
		}
		// Business revokes; the next delegated action is refused by Business
		// and the projection follows the Business event.
		cur := b.opsGet("/manager-assignments/" + as.ID.String())
		b.must(b.owner, "POST", "/manager-assignments/"+as.ID.String()+"/revoke", map[string]any{"version": cur.Version, "reason": "Mandate ended by the owner"}, 200)
		if r := p.as(manager, "POST", path+"/maintenance-requests", map[string]any{"kind": "CORRECTIVE", "title": "Another request", "reason": "After revocation"}); r.status != 403 && r.status != 409 {
			t.Fatalf("revoked mandate acted %d %s", r.status, r.body)
		}
		eventually(t, 60*time.Second, "revocation projected", func() bool {
			r := p.as(manager, "GET", path, nil)
			return strings.Contains(string(r.body), `"REVOKED"`)
		})
		mustStatus(t, p.as(manager, "GET", path+"/authorization?capability=maintenance:write", nil), 200).data(t, &auth)
		if auth.Allowed {
			t.Fatal("revoked mandate still authorized")
		}
	})

	t.Run("6 professional appointment certification evidence and Business milestone approval", func(t *testing.T) {
		p.t, b.t = t, t
		pro, proID := p.domainUser(platform.DomainProfessionalServices, "ngozi@qs.cross")
		const base = "/api/v1/professional-services"
		mustStatus(t, p.as(pro, "PUT", base+"/profile", map[string]any{"profession": "QUANTITY_SURVEYOR", "license_number": "QS-NG-4471"}), 200)
		// Credential decided by the Verification Service from Media evidence.
		licence := p.upload(pro, "VERIFICATION_DOCUMENT", "qs-licence.pdf", "application/pdf", pdf("quantity surveyor licence"), map[string]any{"document_type": "PROFESSIONAL_LICENSE"})
		mustStatus(t, p.as(pro, "POST", base+"/profile/verification", map[string]any{"media_id": licence}), 202)
		eventually(t, 60*time.Second, "professional credential VERIFIED by Verification", func() bool {
			r := p.as(pro, "POST", base+"/profile/verification/refresh", nil)
			return strings.Contains(string(r.body), `"VERIFIED"`)
		})
		ref := "professional-services-service:account:" + proID.String()
		appt := b.opsCreate(b.owner, "/professional-appointments", map[string]any{"scope_id": b.property, "kind": "SURVEYOR", "title": "Structural survey", "counterparty_reference": ref, "attributes": map[string]any{"purpose": "Pre-expansion survey"}})
		branch := dataOf[struct {
			ID ids.ID `json:"id"`
		}](t, b.must(b.owner, "POST", "/branches", map[string]any{"name": "Development branch", "timezone": "Africa/Lagos", "currency": "NGN"}, 201))
		dev := dataOf[bizNode](t, b.must(b.owner, "POST", "/projects", map[string]any{"branch_id": branch.ID, "code": "LEKKI-ANNEX", "name": "Lekki Suites annex"}, 201))
		projectBase := "/projects/" + dev.ID.String()
		evidence := []ids.ID{p.upload(b.owner.access, "DOCUMENT", "progress.pdf", "application/pdf", pdf("site progress"), map[string]any{"document_type": "PROGRESS_REPORT"})}
		due := time.Now().UTC().Add(30 * 24 * time.Hour)
		ms := b.opsCreate(b.owner, projectBase+"/milestones", map[string]any{"kind": "STRUCTURE", "title": "Structure complete", "ends_at": due})
		ms = b.opsMove(b.owner, projectBase+"/milestones", ms, map[string]any{"action": "START"})
		ms = b.opsMove(b.owner, projectBase+"/milestones", ms, map[string]any{"action": "REQUEST_CERTIFICATION", "evidence_refs": evidence})
		b.opsCreate(b.owner, projectBase+"/progress-certifications", map[string]any{"kind": "INTERIM", "title": "Structure certificate", "counterparty_reference": ref, "attributes": map[string]any{"milestone_id": ms.ID.String(), "percent_complete": 100}})
		// The Professional Services Service projects both Business records.
		var apptID, certID string
		eventually(t, 60*time.Second, "appointment and certification projected", func() bool {
			var a, c struct {
				Items []struct {
					ID string `json:"id"`
				} `json:"items"`
			}
			p.as(pro, "GET", base+"/appointments", nil).data(t, &a)
			p.as(pro, "GET", base+"/certifications", nil).data(t, &c)
			if len(a.Items) == 1 && len(c.Items) == 1 {
				apptID, certID = a.Items[0].ID, c.Items[0].ID
			}
			return apptID != "" && certID != ""
		})
		proEvidence := []ids.ID{p.upload(pro, "DOCUMENT", "survey.pdf", "application/pdf", pdf("survey findings"), map[string]any{"document_type": "SURVEY_REPORT"})}
		for _, step := range []string{"accept", "start"} {
			mustStatus(t, p.as(pro, "POST", base+"/appointments/"+apptID+"/"+step, map[string]any{}), 200)
		}
		mustStatus(t, p.as(pro, "POST", base+"/appointments/"+apptID+"/findings", map[string]any{"kind": "DEFECT", "title": "Hairline crack on east wall", "evidence_refs": proEvidence}), 201)
		mustStatus(t, p.as(pro, "POST", base+"/appointments/"+apptID+"/report", map[string]any{"report_reference": proEvidence[0]}), 200)
		if got := b.opsGet("/professional-appointments/" + appt.ID.String()); got.State != "REPORT_SUBMITTED" {
			t.Fatalf("business appointment %+v", got)
		}
		mustStatus(t, p.as(pro, "POST", base+"/certifications/"+certID+"/review", map[string]any{}), 200)
		// Business evidence and an open Professional review cannot certify progress.
		milestone := projectBase + "/milestones/" + ms.ID.String()
		denied := b.must(b.approver, "POST", milestone+"/transitions", map[string]any{
			"action": "CERTIFY", "version": ms.Version, "evidence_refs": evidence, "reason": "Governed operational transition",
		}, 409)
		var refusal struct{ Error struct{ Code string } }
		if json.Unmarshal(denied.body, &refusal) != nil || refusal.Error.Code != "PROGRESS_NOT_CERTIFIED" {
			t.Fatalf("premature milestone certification: %s", denied.body)
		}
		if got := b.opsGet(milestone); got != ms || got.State != "CERTIFICATION_PENDING" {
			t.Fatalf("premature certification changed milestone: before %+v after %+v", ms, got)
		}
		mustStatus(t, p.as(pro, "POST", base+"/certifications/"+certID+"/certify", map[string]any{"certificate_reference": "QS-CERT-2026-118", "evidence_refs": proEvidence}), 200)
		// Business approves the milestone on the certified evidence.
		ms = b.opsMove(b.approver, projectBase+"/milestones", ms, map[string]any{"action": "CERTIFY", "evidence_refs": evidence})
		if ms.State != "CERTIFIED" {
			t.Fatalf("milestone %+v", ms)
		}
	})

	var reviewer, supervisor, caseID string
	var sup *bizUser
	t.Run("7 Business dispute Admin maker-checker decision and authoritative outcome", func(t *testing.T) {
		p.t, b.t = t, t
		evidence := []ids.ID{p.upload(b.owner.access, "DOCUMENT", "deposit.pdf", "application/pdf", pdf("deposit deduction evidence"), map[string]any{"document_type": "DISPUTE_EVIDENCE"})}
		d := b.opsCreate(b.owner, "/disputes", map[string]any{"scope_id": b.property, "kind": "DEPOSIT", "title": "Deposit deduction dispute", "counterparty_reference": "artisan-service:account:" + artisanID.String(), "attributes": map[string]any{"claim_summary": "Artisan contests a cleaning deduction"}})
		d = b.opsMove(b.owner, "/disputes", d, map[string]any{"action": "COLLECT_EVIDENCE"})
		d = b.opsMove(b.owner, "/disputes", d, map[string]any{"action": "SUBMIT", "external_reference": "platform-review", "evidence_refs": evidence})
		reviewer, _ = p.domainUser(platform.DomainAdmin, "reviewer@admin.cross")
		supervisor, _ = p.domainUser(platform.DomainAdmin, "supervisor@admin.cross")
		const base = "/api/v1/admin"
		var enrol struct {
			Secret string `json:"secret"`
		}
		mustStatus(t, p.as(supervisor, "POST", base+"/mfa/enrol", nil), 201).data(t, &enrol)
		secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(enrol.Secret)
		if err != nil {
			t.Fatal(err)
		}
		sup = &bizUser{totpSecret: secret}
		mustStatus(t, p.as(supervisor, "POST", base+"/mfa/confirm", map[string]any{"code": sup.code(t)}), 200)
		// The Admin worker opens a case from the Business dispute event.
		eventually(t, 60*time.Second, "Admin dispute case from Business event", func() bool {
			var list struct {
				Items []struct {
					ID              string `json:"id"`
					SourceReference string `json:"source_reference"`
				} `json:"items"`
			}
			p.as(reviewer, "GET", base+"/cases?kind=DISPUTE", nil).data(t, &list)
			for _, c := range list.Items {
				if c.SourceReference == d.ID.String() {
					caseID = c.ID
				}
			}
			return caseID != ""
		})
		mustStatus(t, p.as(reviewer, "POST", base+"/cases/"+caseID+"/claim", map[string]any{}), 200)
		mustStatus(t, p.as(reviewer, "POST", base+"/cases/"+caseID+"/propose", map[string]any{"outcome": "PARTIALLY_UPHELD", "rationale": "Cleaning evidence supports half of the deduction"}), 200)
		mustStatus(t, p.as(reviewer, "POST", base+"/cases/"+caseID+"/decide", map[string]any{"rationale": "Reviewer cannot decide"}), 403)
		decide := func(code string) response {
			body, _ := json.Marshal(map[string]any{"rationale": "Half of the deduction is justified by the evidence"})
			req, _ := http.NewRequest("POST", p.gateway+base+"/cases/"+caseID+"/decide", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+supervisor)
			req.Header.Set("Idempotency-Key", "decide-"+ids.New().String())
			if code != "" {
				req.Header.Set("X-MFA-Code", code)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			raw, _ := io.ReadAll(res.Body)
			return response{status: res.StatusCode, body: raw}
		}
		mustStatus(t, decide(""), 403)
		if r := mustStatus(t, decide(sup.code(t)), 200); !strings.Contains(string(r.body), `"DECIDED"`) {
			t.Fatalf("decision %s", r.body)
		}
		// The decision is the authoritative outcome on the Business dispute.
		d = b.opsGet("/disputes/" + d.ID.String())
		if d.State != "DECIDED" {
			t.Fatalf("business dispute %+v", d)
		}
		d = b.opsMove(b.owner, "/disputes", d, map[string]any{"action": "RESOLVE", "evidence_refs": evidence})
		if d.State != "RESOLVED" {
			t.Fatalf("resolution %+v", d)
		}
	})

	t.Run("8 duplicates broker outage worker recovery and revoked permission", func(t *testing.T) {
		p.t, b.t = t, t
		if artisan == "" || caseID == "" {
			t.Skip("depends on flows 4 and 7")
		}
		assign := func(title string) (opsRecord, opsRecord) {
			wo := b.opsCreate(b.owner, "/work-orders", map[string]any{"scope_id": b.property, "subject_id": b.unit, "kind": "REPAIR", "title": title, "reason": "Guest report"})
			approval := b.approval("COMMERCIAL_WORK_ORDER", "maintenance:approve", "", nil, "", map[string]any{"domain": "work_order", "record_id": wo.ID, "action": "APPROVE", "version": wo.Version}, "PROPERTY", b.property)
			wo = dataOf[opsRecord](t, b.must(b.owner, "POST", "/work-orders/"+wo.ID.String()+"/approve", map[string]any{"version": wo.Version, "approval_id": approval, "reason": "Approve repair"}, 200))
			wo = b.opsMove(b.owner, "/work-orders", wo, map[string]any{"action": "ASSIGN", "external_reference": "artisan-" + ids.New().String()[30:]})
			return wo, b.opsCreate(b.owner, "/work-orders/"+wo.ID.String()+"/provider-assignments", map[string]any{"kind": "ARTISAN", "title": title,
				"counterparty_reference": "artisan-service:account:" + artisanID.String(), "attributes": map[string]any{"scope_of_work": title}, "reason": "Assign artisan"})
		}
		workCount := func() int {
			var list struct {
				Items []struct {
					ID ids.ID `json:"id"`
				} `json:"items"`
			}
			p.as(artisan, "GET", "/api/v1/artisan/work-requests", nil).data(t, &list)
			return len(list.Items)
		}
		before := workCount()
		// Broker outage and a crashed consumer: Business keeps accepting
		// commands (transactional outbox); delivery resumes after recovery.
		p.nats.Shutdown()
		p.killWorker(platform.ArtisanService)
		wo, pa := assign("Repair during broker outage")
		if workCount() != before {
			t.Fatal("projection appeared without a broker")
		}
		p.nats.Restart()
		p.restartWorker(platform.ArtisanService)
		var workID string
		eventually(t, 90*time.Second, "assignment delivered after broker and worker recovery", func() bool {
			var list struct {
				Items []struct {
					ID                   string `json:"id"`
					BusinessAssignmentID string `json:"business_assignment_id"`
				} `json:"items"`
			}
			p.as(artisan, "GET", "/api/v1/artisan/work-requests", nil).data(t, &list)
			for _, it := range list.Items {
				if it.BusinessAssignmentID == pa.ID.String() {
					workID = it.ID
				}
			}
			return workID != ""
		})
		// A duplicate command (same Idempotency-Key) replays one effect.
		key := "accept-" + ids.New().String()
		first := send(t, "POST", p.gateway+"/api/v1/artisan/work-requests/"+workID+"/accept", artisan, "", map[string]any{}, key)
		second := send(t, "POST", p.gateway+"/api/v1/artisan/work-requests/"+workID+"/accept", artisan, "", map[string]any{}, key)
		if first.status != 200 || second.status != 200 || string(dataRaw(first)) != string(dataRaw(second)) {
			t.Fatalf("duplicate replay %d %d %s %s", first.status, second.status, first.body, second.body)
		}
		if got := b.opsGet("/work-orders/" + wo.ID.String() + "/provider-assignments/" + pa.ID.String()); got.State != "ACCEPTED" || got.Version != pa.Version+1 {
			t.Fatalf("one accepted transition expected %+v (created at v%d)", got, pa.Version)
		}
		// Revoked permission: an Admin restriction suspends the account in
		// the owning service. Lifting it permits fresh authentication.
		mustStatus(t, p.as(reviewer, "POST", "/api/v1/admin/restrictions", map[string]any{"case_id": caseID, "subject_service": "artisan-service", "subject_account_id": ids.New(), "reason": "Unrelated restriction target"}), 403)
		r := mustStatus(t, p.as(reviewer, "POST", "/api/v1/admin/restrictions", map[string]any{"case_id": caseID, "subject_service": "artisan-service", "subject_account_id": artisanID, "reason": "Restriction pending dispute outcome"}), 201)
		var restriction struct {
			ID string `json:"id"`
		}
		r.data(t, &restriction)
		step := func(path string) response {
			body, _ := json.Marshal(map[string]any{"reason": "Supervisor decision on restriction"})
			req, _ := http.NewRequest("POST", p.gateway+path, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+supervisor)
			req.Header.Set("Idempotency-Key", "restriction-"+ids.New().String())
			req.Header.Set("X-MFA-Code", sup.code(t))
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			raw, _ := io.ReadAll(res.Body)
			return response{status: res.StatusCode, body: raw}
		}
		mustStatus(t, step("/api/v1/admin/restrictions/"+restriction.ID+"/approve"), 200)
		if r := p.as(artisan, "GET", "/api/v1/artisan/work-requests", nil); r.status != 403 {
			t.Fatalf("restricted account still served %d", r.status)
		}
		if consolidatePropertyOperations() {
			verifyScopedRestrictionAppeal(t, p, b.owner.org, artisanID, caseID, restriction.ID, reviewer, supervisor, sup)
		} else {
			mustStatus(t, step("/api/v1/admin/restrictions/"+restriction.ID+"/lift"), 200)
		}
		expired := mustStatus(t, p.as(artisan, "GET", "/api/v1/artisan/work-requests", nil), 401)
		if !strings.Contains(string(expired.body), "SESSION_REVOKED") {
			t.Fatal("suspended session was not explicitly revoked")
		}
		freshToken, freshID := p.codeSignIn("/api/v1/artisan", "tunde@artisan.cross")
		if freshID != artisanID || freshToken == artisan {
			t.Fatal("unexpected reinstatement identity")
		}
		mustStatus(t, p.as(freshToken, "GET", "/api/v1/artisan/work-requests", nil), 200)
		mustStatus(t, p.as(artisan, "GET", "/api/v1/vendor-artisan/work-requests", nil), 401)
	})
	if consolidatePropertyOperations() {
		t.Run("POJ13_governed_RMS", func(t *testing.T) { exerciseHotelRMS(t, p, b.paymentPolicy) })
		t.Run("POJ25_company_title_and_KYB_expiry", func(t *testing.T) { verifyCompanyExpiry(t, b) })
	}
}

func mustStatus(t *testing.T, r response, status int) response {
	t.Helper()
	if r.status != status {
		t.Fatalf("got %d want %d: %s", r.status, status, r.body)
	}
	return r
}

// bookPaidStay has a Marketplace customer quote, hold and pay for the
// distributed stay; Business confirms after its own Payment readback.
func bookPaidStay(t *testing.T, p *crossEnv, b *bizEnv, email string) (customer string, checkout checkoutView) {
	t.Helper()
	customer, _ = p.domainUser(platform.DomainMarketplace, email)
	detail := p.as("", "GET", "/api/v1/marketplace/listings/"+b.connection.String(), nil)
	if detail.status != 200 || !strings.Contains(string(detail.body), b.dateFrom) {
		t.Fatalf("listing availability %d %s", detail.status, detail.body)
	}
	if r := p.as(customer, "GET", "/api/v1/marketplace/listings?date_from="+b.dateFrom+"&date_to="+b.dateTo, nil); !strings.Contains(string(r.body), b.connection.String()) {
		t.Fatalf("available stay not listed %s", r.body)
	}
	// A look at the listing counts once, and its public papers are open.
	listing, seen := "/api/v1/marketplace/listings/"+b.connection.String(), map[string]any{"view_id": ids.New()}
	for range 2 {
		mustStatus(t, p.as("", "POST", listing+"/views", seen), 202)
	}
	mustStatus(t, p.as("", "POST", listing+"/views", map[string]any{"view_id": "again"}), 400)
	mustStatus(t, p.as("", "GET", listing+"/passport", nil), 200)
	mustStatus(t, p.as("", "GET", "/api/v1/marketplace/listings/"+ids.New().String()+"/passport", nil), 404)
	// The first booking is given up before it is paid; its room is free again.
	book := func() response {
		return p.as(customer, "POST", "/api/v1/marketplace/quotes", map[string]any{"listing_id": b.connection, "date_from": b.dateFrom, "date_to": b.dateTo, "adults": 2})
	}
	var dropped checkoutView
	mustStatus(t, book(), 201).data(t, &dropped)
	drop := "/api/v1/marketplace/checkouts/" + dropped.ID.String()
	mustStatus(t, p.as(customer, "POST", drop+"/hold", map[string]any{}), 200)
	other, _ := p.domainUser(platform.DomainMarketplace, "other-"+email)
	mustStatus(t, p.as(other, "POST", drop+"/cancel", map[string]any{}), 404)
	mustStatus(t, p.as(customer, "POST", drop+"/cancel", map[string]any{}), 200).data(t, &dropped)
	if dropped.State != "CANCELLED" {
		t.Fatalf("cancelled booking %s", dropped.State)
	}
	mustStatus(t, p.as(customer, "POST", drop+"/cancel", map[string]any{}), 409)
	const checkouts = "/api/v1/marketplace/checkouts"
	if mine, theirs := p.as(customer, "GET", checkouts, nil), p.as(other, "GET", checkouts, nil); !strings.Contains(string(mine.body), dropped.ID.String()) || strings.Contains(string(theirs.body), dropped.ID.String()) {
		t.Fatalf("stays of the customer %s and of somebody else %s", mine.body, theirs.body)
	}
	q := book()
	if q.status != 201 {
		t.Fatalf("canonical quote %d %s", q.status, q.body)
	}
	q.data(t, &checkout)
	if checkout.State != "QUOTED" || checkout.AmountMinor != 5000000 {
		t.Fatalf("quote %s", q.body)
	}
	h := p.as(customer, "POST", "/api/v1/marketplace/checkouts/"+checkout.ID.String()+"/hold", map[string]any{})
	if h.status != 200 {
		t.Fatalf("hold %d %s", h.status, h.body)
	}
	h.data(t, &checkout)
	if checkout.State != "HELD" || checkout.BusinessReservationID == nil || *checkout.BusinessState != "HOLD" {
		t.Fatalf("hold %s", h.body)
	}
	pay := p.as(customer, "POST", "/api/v1/marketplace/checkouts/"+checkout.ID.String()+"/pay", map[string]any{"consent": true})
	if pay.status != 202 {
		t.Fatalf("pay %d %s", pay.status, pay.body)
	}
	// Business collects through the Payment Service; the customer opens
	// the intent's hosted checkout from the Payment API (own wallet).
	eventually(t, 120*time.Second, "Business-created Payment intent", func() bool {
		r := p.as(customer, "GET", "/api/v1/marketplace/checkouts/"+checkout.ID.String(), nil)
		r.data(t, &checkout)
		return checkout.IntentID != nil
	})
	if checkout.State != "PAYMENT_PENDING" {
		t.Fatalf("confirmed before payment %+v", checkout)
	}
	var intent struct {
		State       string  `json:"state"`
		CheckoutURL *string `json:"checkout_url"`
		AmountMinor int64   `json:"amount_minor"`
	}
	if r := p.as(customer, "GET", "/api/v1/payments/payment-intents/"+checkout.IntentID.String(), nil); r.status != 200 {
		t.Fatalf("customer reads own intent %d %s", r.status, r.body)
	} else {
		r.data(t, &intent)
	}
	if intent.CheckoutURL == nil || intent.AmountMinor != 5000000 || intent.State != "INITIALIZED" {
		t.Fatalf("hosted checkout %+v", intent)
	}
	// The customer pays at the provider; its signed webhook reaches the
	// Payment Service through the gateway.
	if !p.paystack.pay("cf-"+checkout.IntentID.String(), "success") {
		t.Fatalf("provider has no charge for intent %s", checkout.IntentID)
	}
	if r := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", "cf-"+checkout.IntentID.String()); r.status != 200 {
		t.Fatalf("provider webhook %d %s", r.status, r.body)
	}
	// Confirmation is Business's decision after its own Payment readback.
	eventually(t, 150*time.Second, "Business confirms after verified collection", func() bool {
		r := p.as(customer, "GET", "/api/v1/marketplace/checkouts/"+checkout.ID.String(), nil)
		r.data(t, &checkout)
		return checkout.State == "CONFIRMED"
	})
	if *checkout.BusinessState != "CONFIRMED" || *checkout.FinancialState != "VERIFIED" {
		t.Fatalf("confirmation %+v", checkout)
	}
	return customer, checkout
}

// verifyHotelStay is scenario H for a company's rooms: Marketplace finds the
// published stay where it is, its booked nights are gone for others, and what
// the guest asks reaches the front desk, whose answer comes back.
func verifyHotelStay(t *testing.T, p *crossEnv, b *bizEnv, customer string, checkout checkoutView, title string) {
	t.Helper()
	type request struct {
		ID      ids.ID `json:"id"`
		State   string `json:"state"`
		Answer  string `json:"answer"`
		Version int64  `json:"version"`
	}
	type stayView struct {
		State    string `json:"state"`
		DateFrom string `json:"date_from"`
		Current  bool   `json:"current"`
		Hotel    *struct {
			MayAsk   []string  `json:"may_ask"`
			Requests []request `json:"requests"`
		} `json:"hotel"`
	}
	const market = "/api/v1/marketplace"
	found := mustStatus(t, p.as("", "GET", market+"/properties/search?journey=HOTELS_AND_RESORTS&city=Lagos&limit=60", nil), 200)
	if !strings.Contains(string(found.body), title) {
		t.Fatalf("the hotel is not found in its city: %s", found.body)
	}
	path := market + "/stays/" + checkout.ID.String()
	if r := mustStatus(t, p.as(customer, "GET", market+"/stays?view=UPCOMING", nil), 200); !strings.Contains(string(r.body), checkout.ID.String()) {
		t.Fatalf("the booking is not in the list: %s", r.body)
	}
	read := func() stayView { return dataOf[stayView](t, mustStatus(t, p.as(customer, "GET", path, nil), 200)) }
	if v := read(); !v.Current || v.Hotel == nil || v.State != "CONFIRMED" || v.DateFrom != b.dateFrom || len(v.Hotel.MayAsk) == 0 {
		t.Fatalf("stay %+v", v)
	}
	stranger, _ := p.domainUser(platform.DomainMarketplace, "stranger@customer.cross")
	ask := map[string]any{"kind": "EARLY_CHECK_IN", "statement": "We land at eight in the morning"}
	mustStatus(t, p.as(stranger, "GET", path, nil), 404)
	mustStatus(t, p.as(stranger, "POST", path+"/requests", ask), 404)
	asked := dataOf[request](t, mustStatus(t, p.as(customer, "POST", path+"/requests", ask), 201))

	list := b.must(b.owner, "GET", "/stay-desk/requests?property_id="+b.property.String(), nil, 200)
	if !strings.Contains(string(list.body), asked.ID.String()) {
		t.Fatalf("the front desk does not see the request: %s", list.body)
	}
	b.must(b.owner, "POST", "/stay-desk/requests/"+asked.ID.String()+"/answer", map[string]any{"version": asked.Version, "state": "DONE", "answer": "Your suite is ready from nine"}, 200)
	if v := read(); len(v.Hotel.Requests) != 1 || v.Hotel.Requests[0].State != "DONE" || v.Hotel.Requests[0].Answer != "Your suite is ready from nine" {
		t.Fatalf("answer %+v", v.Hotel)
	}
	eventually(t, 60*time.Second, "the guest is told of the answer", func() bool {
		r := p.as(customer, "GET", market+"/alerts", nil)
		return r.status == 200 && strings.Contains(string(r.body), asked.ID.String())
	})
	// The hotel cannot say that the dates changed while the booking did not.
	longer := dataOf[request](t, mustStatus(t, p.as(customer, "POST", path+"/requests", map[string]any{"kind": "CHANGE_DATES", "statement": "One day later please", "details": map[string]any{"date_from": b.dateTo, "date_to": nextDay(t, b.dateTo)}}), 201))
	b.must(b.owner, "POST", "/stay-desk/requests/"+longer.ID.String()+"/answer", map[string]any{"version": longer.Version, "state": "DONE", "answer": "Moved"}, 409)
	if consolidatePropertyOperations() {
		// Check the representative using only the scoped token at the public desk.
		b.stepUp(b.owner)
		const base = reviewPOPrefix
		post := func(access, route string, body any) response {
			t.Helper()
			return mustStatus(t, p.as(access, "POST", base+route, body), 200)
		}
		type auth struct {
			Access string `json:"access_token"`
		}
		user := b.owner.current(p)
		workspace := dataOf[bizNode](t, post(user, "/workspaces/import-origin", fields{"origin": "BUSINESS"}))
		ws := "/workspaces/" + workspace.ID.String()
		scoped := dataOf[auth](t, post(user, ws+"/switch", nil)).Access
		property := dataOf[bizNode](t, post(scoped, ws+"/properties/import-origin", fields{"origin": "BUSINESS", "source_property_id": b.property})).ID.String()
		if property == b.property.String() {
			t.Fatal("expected a canonical property")
		}
		for _, kind := range []string{"rooms", "room-types", "units", "facilities"} {
			result := mustStatus(t, p.as(scoped, "GET", base+"/business/properties/"+property+"/"+kind+"?limit=50&offset=0", nil), 200)
			if result.header.Get("X-Canonical-Property-ID") != property {
				t.Fatalf("missing property binding for %s", kind)
			}
		}
		const desk = base + "/business/stay-desk/requests"
		queue := desk + "?property_id=" + property + "&offset=0&limit=20"
		mustStatus(t, p.as(scoped, "GET", desk+"?property_id="+b.property.String(), nil), 404)
		waiting := mustStatus(t, p.as(scoped, "GET", queue, nil), 200)
		if waiting.header.Get("X-Canonical-Property-ID") != property || !strings.Contains(string(waiting.body), longer.ID.String()) || strings.Contains(string(waiting.body), asked.ID.String()) {
			t.Fatal("unbound desk queue or answered request in waiting list")
		}
		answer := desk + "/" + longer.ID.String() + "/answer"
		blocked := mustStatus(t, p.as(scoped, "POST", answer, fields{"state": "DONE", "answer": "Moved", "version": longer.Version}), 409)
		if !strings.Contains(string(blocked.body), "OUTCOME_NOT_RECORDED") {
			t.Fatal("expected a booking outcome conflict")
		}
		ack := mustStatus(t, p.as(scoped, "POST", answer, fields{"state": "ACKNOWLEDGED", "answer": "Checking dates", "version": longer.Version}), 200)
		updated := dataOf[request](t, ack)
		if ack.header.Get("X-Canonical-Property-ID") != property || updated.ID != longer.ID || updated.State != "ACKNOWLEDGED" || updated.Version != longer.Version+1 {
			t.Fatal("invalid acknowledgement")
		}
		mustStatus(t, p.as(scoped, "POST", answer, fields{"state": "DECLINED", "answer": "Outdated answer", "version": longer.Version}), 409)
		all := mustStatus(t, p.as(scoped, "GET", queue+"&view=ALL", nil), 200)
		if !strings.Contains(string(all.body), asked.ID.String()) {
			t.Fatal("missing answered request")
		}
		longer = updated
	}
	mustStatus(t, p.as(customer, "POST", path+"/requests/"+longer.ID.String()+"/withdraw", map[string]any{"version": longer.Version}), 200)
}

func nextDay(t *testing.T, day string) string {
	t.Helper()
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal(err)
	}
	return d.AddDate(0, 0, 1).Format(time.DateOnly)
}
