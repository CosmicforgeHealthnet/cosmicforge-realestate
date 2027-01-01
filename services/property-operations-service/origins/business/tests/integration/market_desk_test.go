package integration

import (
	"context"
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/portfolio"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/originfixture"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/approvals"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// customer signs as Marketplace for one person.
type customer struct {
	*partner
	id ids.ID
}

func (a *annexD) customer(p *partner) *customer { return &customer{partner: p, id: ids.New()} }

func (u *customer) call(method, path, key string, body any) (int, []byte) {
	u.c.t.Helper()
	tok, err := u.signer.TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{OrganizationID: u.org, ActorDomain: platform.DomainMarketplace, ActorID: u.id})
	if err != nil {
		u.c.t.Fatal(err)
	}
	h := map[string]string{"Authorization": "Bearer " + tok, "Idempotency-Key": key}
	if method == "GET" {
		return u.c.rootGet("/internal/v1/business-supply"+path, h)
	}
	return u.c.rootCall("/internal/v1/business-supply"+path, body, h)
}

func (u *customer) want(status int, method, path string, body any) businesshttp.CustomerRecord {
	u.c.t.Helper()
	got, raw := u.call(method, path, ids.New().String(), body)
	if got != status {
		u.c.t.Fatalf("%s %s got %d want %d %s", method, path, got, status, raw)
	}
	if status >= 300 {
		return businesshttp.CustomerRecord{}
	}
	return commercialData[businesshttp.CustomerRecord](u.c.t, raw)
}

func (u *customer) act(status int, r businesshttp.CustomerRecord, in businesshttp.CustomerAction) businesshttp.CustomerRecord {
	u.c.t.Helper()
	r = u.want(200, "GET", "/customer-records/"+r.Domain+"/"+r.ID.String(), nil)
	in.Version = r.Version
	return u.want(status, "POST", "/customer-records/"+r.Domain+"/"+r.ID.String()+"/actions", in)
}

var deskName = map[string]any{"display_name": "Ada Buyer"}

// cleared passes the legal review of a place.
func (a *annexD) cleared(place ids.ID, use string) {
	a.t.Helper()
	path := "/properties/" + place.String() + "/passport/legal-reviews"
	r := commercialData[passport.Review](a.t, a.must(a.owner, "POST", path, passport.ReviewInput{IntendedUse: use, Evidence: evidence(), Note: "Title and mandate"}, 201))
	until := time.Now().Add(90 * 24 * time.Hour)
	in := passport.ReviewDecision{Version: r.Version, Decision: "CLEAR", ValidUntil: &until, Reason: "Documents are in order"}
	for _, code := range []string{"HOLDER_IDENTITY", "AUTHORITY_TO_OFFER", "TITLE_DOCUMENT", "DUPLICATES_AND_CONFLICTS"} {
		in.Checks = append(in.Checks, passport.ReviewCheck{Code: code, Outcome: "SATISFIED", Method: "DOCUMENT_REVIEW", Reference: "DOC-1"})
	}
	if err := database.WithTx(a.t.Context(), a.db.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		_, err := passport.DecideReview(ctx, tx, r.ID, ids.New(), in, time.Now())
		return err
	}); err != nil {
		a.t.Fatal(err)
	}
}

func offerFields(more map[string]any) map[string]any {
	out := map[string]any{"description": "A bright place on a quiet street, close to the market and the main road.", "property_type": "APARTMENT", "city": "Lagos", "state_region": "Lagos", "country_code": "NG", "media": []any{ids.New()}, "terms": map[string]any{"frequency": "ANNUAL", "deposit_minor": 500000}}
	for k, v := range more {
		out[k] = v
	}
	return out
}

func (a *annexD) offer(path, kind string, place, unit *ids.ID, fields map[string]any) businesshttp.OpsRecord {
	a.t.Helper()
	price := int64(5000000)
	if path != "/market-offers" {
		path = "/development-offers"
	}
	o := opsRec(a.commercialHarness, a.owner, "POST", path, businesshttp.OpsRecordCreate{ScopeID: place, SubjectID: unit, Kind: kind, Title: "Place on offer", AmountMinor: &price, Currency: "NGN", Attributes: offerFields(fields), Reason: "Offer it on Marketplace"}, 201)
	return opsMove(a.commercialHarness, a.owner, path, o, businesshttp.OpsRecordTransition{Action: "SUBMIT"}, 200)
}

// offerMedia answers for Media: the files belong to the company unless foreign.
type offerMedia struct {
	org     ids.ID
	foreign map[ids.ID]bool
	waiting map[ids.ID]bool
	shared  map[ids.ID]platform.Service
}

func (f *offerMedia) Get(_ context.Context, id ids.ID) (media.Metadata, error) {
	m := media.Metadata{ID: id, OwnerDomain: string(platform.DomainBusinessOperations), OwnerType: "ORGANIZATION", OwnerID: f.org, Status: "READY", Classification: "PRIVATE", Class: "IMAGE", MimeType: "image/jpeg"}
	if f.foreign[id] {
		m.OwnerID = ids.New()
	}
	if f.waiting[id] {
		m.Status = "SCANNING"
	}
	return m, nil
}

func (f *offerMedia) DownloadURL(context.Context, ids.ID, string) (media.Access, error) {
	return media.Access{}, nil
}

func (f *offerMedia) Share(_ context.Context, m media.Metadata, reader platform.Service) error {
	f.shared[m.ID] = reader
	return nil
}

func newDesk(t *testing.T) (*annexD, *partner) {
	a := newAnnexD(t)
	a.domain.Media = &offerMedia{org: a.owner.registered.OrganisationID, foreign: map[ids.ID]bool{}, waiting: map[ids.ID]bool{}, shared: map[ids.ID]platform.Service{}}
	originfixture.Canonical(t, a.db)
	if err := passport.SetRule(t.Context(), a.db.Pool, true, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	return a, a.partner(platform.MarketplaceService)
}

// An offer shows only files of the company, and Marketplace may read them
// before a customer sees the offer.
func TestOfferPicturesBelongToTheCompany(t *testing.T) {
	a, _ := newDesk(t)
	files := a.domain.Media.(*offerMedia)
	photo, stolen, fresh := ids.New(), ids.New(), ids.New()
	files.foreign[stolen], files.waiting[fresh] = true, true
	price, place, unit := int64(5000000), a.property.ID, a.unit.ID
	create := func(id ids.ID, want int) (o businesshttp.OpsRecord) {
		t.Helper()
		raw := a.must(a.owner, "POST", "/market-offers", businesshttp.OpsRecordCreate{ScopeID: &place, SubjectID: &unit, Kind: "RENT", Title: "Place on offer", AmountMinor: &price, Currency: "NGN", Attributes: offerFields(map[string]any{"media": []any{id}}), Reason: "Offer it on Marketplace"}, want)
		if want == 201 {
			o = commercialData[businesshttp.OpsRecord](t, raw)
		}
		return o
	}
	create(stolen, 422)
	o := create(fresh, 201)
	if len(files.shared) != 0 {
		t.Fatal("a draft was shared")
	}
	opsMove(a.commercialHarness, a.owner, "/market-offers", o, businesshttp.OpsRecordTransition{Action: "SUBMIT"}, 409)
	opsMove(a.commercialHarness, a.owner, "/market-offers", o, businesshttp.OpsRecordTransition{Action: "SUBMIT", Attributes: map[string]any{"media": []any{stolen}}}, 422)
	opsMove(a.commercialHarness, a.owner, "/market-offers", o, businesshttp.OpsRecordTransition{Action: "SUBMIT", Attributes: map[string]any{"media": []any{photo}}}, 200)
	if files.shared[photo] != platform.MarketplaceService || len(files.shared) != 1 {
		t.Fatalf("shared %v", files.shared)
	}
}

// A person rents a company's home: legal review before publication, a
// viewing, an application, an accepted offer, a signed agreement, a problem
// report and notice; nobody else reads any of it.
func TestMarketplaceCustomerRentsFromACompany(t *testing.T) {
	a, market := newDesk(t)
	c := a.commercialHarness
	place, unit := c.property.ID, c.unit.ID
	offer := a.offer("/market-offers", "RENT", &place, &unit, nil)
	opsMove(c, c.approver, "/market-offers", offer, businesshttp.OpsRecordTransition{Action: "PUBLISH"}, 409)
	a.cleared(place, "RENT")
	opsMove(c, c.owner, "/market-offers", offer, businesshttp.OpsRecordTransition{Action: "PUBLISH"}, 403)
	ada, other := a.customer(market), a.customer(market)
	answer := businesshttp.CustomerAnswer{OfferID: offer.ID, Kind: "APPLICATION", Option: "RESIDENTIAL_LONG_TERM", Statement: "We are a family of three.", Evidence: evidence(), Terms: map[string]any{"occupants": 3}, Person: deskName}
	ada.want(409, "POST", "/customer-records", answer)
	offer = opsMove(c, c.approver, "/market-offers", offer, businesshttp.OpsRecordTransition{Action: "PUBLISH"}, 200)

	soon := time.Now().Add(48 * time.Hour)
	visit := ada.want(201, "POST", "/customer-records", businesshttp.CustomerAnswer{OfferID: offer.ID, Kind: "VIEWING", Option: "IN_PERSON", StartsAt: &soon, Person: deskName})
	ada.act(200, visit, businesshttp.CustomerAction{Action: "CANCEL"})
	ada.act(409, visit, businesshttp.CustomerAction{Action: "CANCEL"})

	key := ids.New().String()
	status, raw := ada.call("POST", "/customer-records", key, answer)
	if status != 201 {
		t.Fatalf("apply %d %s", status, raw)
	}
	app := commercialData[businesshttp.CustomerRecord](t, raw)
	status, raw = ada.call("POST", "/customer-records", key, answer)
	if again := commercialData[businesshttp.CustomerRecord](t, raw); status != 201 || again.ID != app.ID {
		t.Fatalf("a repeated application opened another: %d %s", status, raw)
	}
	ada.want(409, "POST", "/customer-records", answer)
	other.want(404, "GET", "/customer-records/rental_application/"+app.ID.String(), nil)
	other.want(404, "POST", "/customer-records/rental_application/"+app.ID.String()+"/actions", businesshttp.CustomerAction{Version: 1, Action: "WITHDRAW"})
	ada.act(409, app, businesshttp.CustomerAction{Action: "REQUEST_REVIEW", Statement: "Please look again"})
	ada.act(200, app, businesshttp.CustomerAction{Action: "PROVIDE_EVIDENCE", Evidence: evidence()})

	path := "/rental-applications"
	staff := func(path string, id ids.ID) businesshttp.OpsRecord {
		return commercialData[businesshttp.OpsRecordDetail](t, c.must(c.owner, "GET", path+"/"+id.String(), nil, 200)).Record
	}
	rec := opsMove(c, c.owner, path, staff(path, app.ID), businesshttp.OpsRecordTransition{Action: "SCREEN", ExternalReference: "SCREENING-1"}, 200)
	ref := businesshttp.PartnerReference(platform.MarketplaceService, ada.id)
	if rec.CounterpartyReference != ref {
		t.Fatalf("applicant %q", rec.CounterpartyReference)
	}
	opsMove(c, c.approver, path, rec, businesshttp.OpsRecordTransition{Action: "APPROVE", EvidenceRefs: evidence()}, 200)
	begin, end := time.Now().Add(-time.Hour), time.Now().AddDate(1, 0, 1)
	rent := int64(5000000)
	tenancy := opsRec(c, c.owner, "POST", "/tenancies", businesshttp.OpsRecordCreate{ScopeID: &place, SubjectID: &unit, Kind: "FIXED_TERM", Title: "Home for Ada", CounterpartyReference: ref, AmountMinor: &rent, Currency: "NGN", StartsAt: &begin, EndsAt: &end, Attributes: map[string]any{"application_id": app.ID}, Reason: "Application approved"}, 201)
	ada.want(404, "GET", "/customer-records/tenancy/"+tenancy.ID.String(), nil)
	agreement := opsRec(c, c.owner, "POST", "/agreements", businesshttp.OpsRecordCreate{ScopeID: &place, SubjectID: &tenancy.ID, Kind: "RESIDENTIAL_TENANCY", Title: "Tenancy agreement", CounterpartyReference: ref, EvidenceRefs: evidence(), Reason: "Prepare the agreement"}, 201)
	ada.want(404, "GET", "/customer-records/agreement/"+agreement.ID.String(), nil)
	agreement = opsMove(c, c.owner, "/agreements", agreement, businesshttp.OpsRecordTransition{Action: "ISSUE", EvidenceRefs: evidence()}, 200)
	paper := ada.want(200, "GET", "/customer-records/agreement/"+agreement.ID.String(), nil)
	if len(paper.Documents) == 0 {
		t.Fatal("the customer cannot read what is to be signed")
	}
	ada.want(400, "POST", "/customer-records/agreement/"+agreement.ID.String()+"/actions", businesshttp.CustomerAction{Version: paper.Version, Action: "SIGN"})
	if signed := ada.act(200, paper, businesshttp.CustomerAction{Action: "SIGN", Statement: "Ada Buyer"}); signed.State != "SIGNED" {
		t.Fatalf("agreement %+v", signed)
	}
	tenancy = opsMove(c, c.owner, "/tenancies", tenancy, businesshttp.OpsRecordTransition{Action: "SEND_FOR_SIGNATURE"}, 200)
	approval := c.approval("COMMERCIAL_TENANCY", "residential:write", "", &rent, "NGN", map[string]any{"domain": "tenancy", "record_id": tenancy.ID, "action": "ACTIVATE", "version": tenancy.Version})
	opsMove(c, c.owner, "/tenancies", tenancy, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: approval, EvidenceRefs: evidence()}, 200)
	home := ada.want(200, "GET", "/customer-records/tenancy/"+tenancy.ID.String(), nil)
	if home.State != "ACTIVE" || len(home.History) == 0 {
		t.Fatalf("tenancy %+v", home)
	}
	ada.act(200, home, businesshttp.CustomerAction{Action: "REPORT_PROBLEM", Option: "SAFETY", Statement: "The kitchen socket gives sparks", Evidence: evidence()})
	var problem ids.ID
	if err := c.db.Pool.QueryRow(t.Context(), `SELECT id FROM maintenance_requests WHERE counterparty_reference=$1 AND kind='SAFETY'`, ref).Scan(&problem); err != nil {
		t.Fatal(err)
	}
	ada.want(200, "GET", "/customer-records/maintenance_request/"+problem.String(), nil)
	if left := ada.act(200, home, businesshttp.CustomerAction{Action: "GIVE_NOTICE", Statement: "I move at the end of the term."}); left.State != "NOTICE_GIVEN" {
		t.Fatalf("notice %+v", left)
	}
	if err := c.domain.ProcessMarketOffers(t.Context(), 50); err != nil {
		t.Fatal(err)
	}
}

// Two people want the last unit of a development: exactly one holds it.
func TestMarketplaceOffPlanRace(t *testing.T) {
	a, market := newDesk(t)
	c := a.commercialHarness
	dev := c.inventoryNode(c.owner, "/projects", map[string]any{"branch_id": c.property.BranchID, "code": "MARKET-DEV", "capacity_code": "MANAGEMENT", "name": "Garden estate"})
	dev = c.activateNode(dev)
	if _, err := c.db.Pool.Exec(t.Context(), `INSERT INTO inventory_edges(id,organisation_id,parent_id,child_id,relation,created_by) SELECT $1,$2,$3,$4,'CONTAINS',created_by FROM inventory_nodes WHERE id=$3`, ids.New(), c.property.OrganisationID, dev.ID, c.property.ID); err != nil {
		t.Fatal(err)
	}
	a.cleared(c.property.ID, "OFF_PLAN")
	offer := a.offer("/development-offers", "OFF_PLAN", &dev.ID, &c.unit.ID, map[string]any{"terms": map[string]any{"frequency": "ONE_TIME"}, "completion_on": "2028-01-31"})
	offer = opsMove(c, c.approver, "/development-offers", offer, businesshttp.OpsRecordTransition{Action: "PUBLISH"}, 200)
	people := make([]*customer, 5)
	for i := range people {
		people[i] = a.customer(market)
	}
	var wait sync.WaitGroup
	codes, raws := make([]int, len(people)), make([][]byte, len(people))
	for i, p := range people {
		wait.Go(func() {
			codes[i], raws[i] = p.call("POST", "/customer-records", ids.New().String(), businesshttp.CustomerAnswer{OfferID: offer.ID, Kind: "RESERVATION", Person: deskName})
		})
	}
	wait.Wait()
	winner := -1
	for i, code := range codes {
		if code == 201 && winner < 0 {
			winner = i
		} else if code != 409 {
			t.Fatalf("reservations %v %s", codes, raws[i])
		}
	}
	if winner < 0 {
		t.Fatalf("nobody holds the unit: %v %s", codes, raws[0])
	}
	held := commercialData[businesshttp.CustomerRecord](t, raws[winner])
	if held.State != "HELD" || held.AmountMinor == nil || *held.AmountMinor != 5000000 {
		t.Fatalf("held %+v", held)
	}
	people[winner].act(200, held, businesshttp.CustomerAction{Action: "RELEASE"})
	people[(winner+1)%5].want(201, "POST", "/customer-records", businesshttp.CustomerAnswer{OfferID: offer.ID, Kind: "RESERVATION", Person: deskName})
}

// Two people bid for one house in one sale. The company's verification ends between the look and the booking.
func TestMarketplaceReservationRaceAndEndedProof(t *testing.T) {
	a, market := newDesk(t)
	c := a.commercialHarness
	place := c.property.ID
	a.cleared(place, "SALE")
	offer := a.offer("/market-offers", "SALE", &place, nil, map[string]any{"terms": map[string]any{"frequency": "ONE_TIME"}})
	offer = opsMove(c, c.approver, "/market-offers", offer, businesshttp.OpsRecordTransition{Action: "PUBLISH"}, 200)
	price := int64(4500000)
	bid := businesshttp.CustomerAnswer{OfferID: offer.ID, Kind: "OFFER", Option: "CASH", AmountMinor: &price, Currency: "NGN", Person: deskName}
	var wait sync.WaitGroup
	people := []*customer{a.customer(market), a.customer(market)}
	codes := make([]int, 2)
	for i, p := range people {
		wait.Go(func() { codes[i], _ = p.call("POST", "/customer-records", ids.New().String(), bid) })
	}
	wait.Wait()
	if codes[0] != 201 || codes[1] != 201 {
		t.Fatalf("both may bid: %v", codes)
	}
	var sale ids.ID
	var n int
	if err := c.db.Pool.QueryRow(t.Context(), `SELECT id,count(*) OVER() FROM sale_transactions`).Scan(&sale, &n); err != nil || n != 1 {
		t.Fatalf("one sale expected: %d %v", n, err)
	}
	list := commercialData[businesshttp.OpsRecordList](t, c.must(c.owner, "GET", "/sales/"+sale.String()+"/offers", nil, 200))
	if len(list.Items) != 2 {
		t.Fatalf("offers %d", len(list.Items))
	}
	var first businesshttp.OpsRecord
	_ = json.Unmarshal(list.Items[0], &first)
	opsMove(c, c.approver, "/sales/"+sale.String()+"/offers", first, businesshttp.OpsRecordTransition{Action: "ACCEPT"}, 200)

	// The authority expires; the offer is still shown until the next check.
	if _, err := c.db.Pool.Exec(t.Context(), `UPDATE inventory_verification_links SET expires_at=now()-interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	a.customer(market).want(409, "POST", "/customer-records", bid)
	if err := c.domain.ProcessMarketOffers(t.Context(), 50); err != nil {
		t.Fatal(err)
	}
	if o := commercialData[businesshttp.OpsRecordDetail](t, c.must(c.owner, "GET", "/market-offers/"+offer.ID.String(), nil, 200)).Record; o.State != "PAUSED" {
		t.Fatalf("offer is %s", o.State)
	}
	var paused int
	if err := c.db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM outbox_events WHERE event_type='market.offer.updated.v1' AND aggregate_id=$1 AND payload->>'state'='PAUSED'`, offer.ID).Scan(&paused); err != nil || paused != 1 {
		t.Fatalf("pause events %d %v", paused, err)
	}
}

func TestDelegatedScreeningSeparatesReviewAndApproval(t *testing.T) {
	desk, market := newDesk(t)
	c := desk.commercialHarness
	place, unit := c.property.ID, c.unit.ID
	offer := desk.offer("/market-offers", "RENT", &place, &unit, nil)
	desk.cleared(place, "RENT")
	offer = opsMove(c, c.approver, "/market-offers", offer, businesshttp.OpsRecordTransition{Action: "PUBLISH"}, 200)
	applicant := desk.customer(market)
	app := applicant.want(201, "POST", "/customer-records", businesshttp.CustomerAnswer{OfferID: offer.ID, Kind: "APPLICATION", Option: "RESIDENTIAL_LONG_TERM", Statement: "We are a family of three.", Evidence: evidence(), Terms: map[string]any{"occupants": 3}, Person: deskName})
	manager := ids.New()
	until := time.Now().UTC().Add(72 * time.Hour)
	a := opsRec(c, c.owner, "POST", "/manager-assignments", businesshttp.OpsRecordCreate{ScopeID: &place, Kind: "PROPERTY_MANAGER", Title: "Review applications", CounterpartyReference: businesshttp.PartnerReference(platform.PropertyManagerService, manager), EndsAt: &until, Attributes: map[string]any{"capabilities": []string{"residential:write"}, "mandate_reference": "pm-review"}, Reason: "Appoint the manager"}, 201)
	consent := c.approval(approvals.ActionExternalManagerAccess, "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": a.ID, "action": "ACTIVATE", "version": a.Version})
	a = opsMove(c, c.owner, "/manager-assignments", a, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: consent, EvidenceRefs: []ids.ID{ids.New()}}, 200)
	token, err := c.supplySigner(platform.PropertyManagerService).TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{OrganizationID: c.owner.registered.OrganisationID})
	if err != nil {
		t.Fatal(err)
	}
	send := func(actor ids.ID, action string, payload map[string]any, status int) {
		t.Helper()
		const prefix = "/internal/v1/business-supply/"
		hdr := map[string]string{"Authorization": "Bearer " + token}
		body := map[string]any{"account_id": manager, "performed_by": actor, "assignment_id": a.ID, "property_id": place, "action": action, "payload": payload, "digest": commandDigest(action, a.ID, payload)}
		if action == "APPLICATION_DECIDE" || action == "TENANCY_NOTICE" {
			id := ids.New()
			body["approval_request_id"] = id
			body["summary"] = "Review the proposed action and evidence"
			if got, raw := c.rootCall(prefix+"manager-approval-requests", body, hdr); got != 201 {
				t.Fatalf("request %d %s", got, raw)
			}
			c.must(c.owner, "POST", "/manager-approval-requests/"+id.String()+"/decision", businesshttp.ManagerApprovalDecision{Decision: "APPROVE", Version: 1}, 200)
			delete(body, "summary")
		}
		body["command_id"] = ids.New()
		body["capability"] = "residential:write"
		body["step_up"] = true
		if got, raw := c.rootCall(prefix+"delegated-commands", body, hdr); got != status {
			t.Fatalf("expected %d, received %d %s", status, got, raw)
		}
	}
	send(manager, "APPLICATION_REVIEW", map[string]any{"application_id": app.ID, "version": 2}, 409)
	send(manager, "APPLICATION_REVIEW", map[string]any{"application_id": app.ID, "version": 1}, 201)
	recommend := map[string]any{"application_id": app.ID, "version": 2, "criterion": "Occupancy", "outcome": "MEETS"}
	send(manager, "APPLICATION_RECOMMEND", recommend, 201)
	decision := map[string]any{"application_id": app.ID, "version": 3, "decision": "APPROVE"}
	send(manager, "APPLICATION_DECIDE", decision, 403)
	current := func() businesshttp.OpsRecord {
		return commercialData[businesshttp.OpsRecordDetail](t, c.must(c.owner, "GET", "/rental-applications/"+app.ID.String(), nil, 200)).Record
	}
	if current().State != "SCREENING" {
		t.Fatal("same reviewer approved the application")
	}
	opsMove(c, c.approver, "/rental-applications", current(), businesshttp.OpsRecordTransition{Action: "APPROVE", EvidenceRefs: evidence()}, 200)
	recommend["version"] = current().Version
	send(manager, "APPLICATION_RECOMMEND", recommend, 409)
	begin, end := time.Now().Add(-time.Hour), time.Now().AddDate(1, 0, 1)
	rent := int64(5000000)
	reference := businesshttp.PartnerReference(platform.MarketplaceService, applicant.id)
	lease := opsRec(c, c.owner, "POST", "/tenancies", businesshttp.OpsRecordCreate{ScopeID: &place, SubjectID: &unit, Kind: "FIXED_TERM", Title: "Rental unit", CounterpartyReference: reference, AmountMinor: &rent, Currency: "NGN", StartsAt: &begin, EndsAt: &end, Attributes: map[string]any{"application_id": app.ID}, Reason: "Approved residential application"}, 201)
	agreement := opsRec(c, c.owner, "POST", "/agreements", businesshttp.OpsRecordCreate{ScopeID: &place, SubjectID: &lease.ID, Kind: "RESIDENTIAL_TENANCY", Title: "Tenancy agreement", CounterpartyReference: reference, EvidenceRefs: evidence(), Reason: "Prepare the agreement"}, 201)
	agreement = opsMove(c, c.owner, "/agreements", agreement, businesshttp.OpsRecordTransition{Action: "ISSUE", EvidenceRefs: evidence()}, 200)
	paper := applicant.want(200, "GET", "/customer-records/agreement/"+agreement.ID.String(), nil)
	if len(paper.Documents) == 0 || applicant.act(200, paper, businesshttp.CustomerAction{Action: "SIGN", Statement: "Ada Buyer"}).State != "SIGNED" {
		t.Fatal("applicant could not sign the lease")
	}
	lease = opsMove(c, c.owner, "/tenancies", lease, businesshttp.OpsRecordTransition{Action: "SEND_FOR_SIGNATURE"}, 200)
	authority := c.approval("COMMERCIAL_TENANCY", "residential:write", "", &rent, "NGN", map[string]any{"domain": "tenancy", "record_id": lease.ID, "action": "ACTIVATE", "version": lease.Version})
	lease = opsMove(c, c.owner, "/tenancies", lease, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: authority, EvidenceRefs: evidence()}, 200)
	notice := map[string]any{"tenancy_id": lease.ID, "version": lease.Version, "notice_type": "TERMINATION", "summary": "Notice of termination", "reason": "Signed termination notice"}
	send(manager, "TENANCY_NOTICE", notice, 400)
	notice["evidence_refs"] = evidence()
	send(manager, "TENANCY_NOTICE", notice, 201)
	endLease := map[string]any{"tenancy_id": lease.ID, "version": lease.Version, "reason": "Documented return of keys", "evidence_refs": evidence()}
	send(manager, "TENANCY_MOVE_OUT", endLease, 409)
	endLease["version"] = lease.Version + 1
	send(manager, "TENANCY_MOVE_OUT", endLease, 201)
	if commercialData[businesshttp.OpsRecordDetail](t, c.must(c.owner, "GET", "/tenancies/"+lease.ID.String(), nil, 200)).Record.State != "ENDED" {
		t.Fatal("business tenancy did not end")
	}
}

// A company offers land. Its checked authority stays with the land when it is
// activated, and only land that looks for a partner hears of a joint venture.
func TestCompanyOffersLandAndHearsOfAPartner(t *testing.T) {
	a, market := newDesk(t)
	c := a.commercialHarness
	provider := a.domain.Verification.(*businessVerificationFake)
	until := time.Now().Add(90 * 24 * time.Hour)
	dev := c.inventoryNode(c.owner, "/projects", map[string]any{"branch_id": c.property.BranchID, "code": "LAND-DEV", "capacity_code": "MANAGEMENT", "name": "Lakeside"})
	c.must(c.owner, "POST", "/inventory-nodes/"+dev.ID.String()+"/lifecycle", map[string]any{"version": dev.Version, "tree_version": dev.TreeVersion, "state": "ACTIVE", "reason": "Open the estate"}, 200)
	land := func(code string, partner bool) businesshttp.OpsRecord {
		t.Helper()
		plot := c.inventoryNode(c.owner, "/parcels", map[string]any{"parent_id": dev.ID, "code": code, "capacity_code": "MANAGEMENT", "name": code})
		v, err := provider.Create(t.Context(), verification.TypePropertyAuthority, verification.Subject{Type: verification.SubjectProperty, Domain: string(platform.DomainBusinessOperations), ID: plot.ID}, code, code)
		if err != nil {
			t.Fatal(err)
		}
		provider.set(v.VerificationID, "VERIFIED", &until)
		c.must(c.owner, "POST", "/inventory-nodes/"+plot.ID.String()+"/verification", map[string]any{"version": plot.Version, "verification_id": v.VerificationID}, 200)
		plot = commercialData[portfolio.Node](t, c.must(c.owner, "GET", "/parcels/"+plot.ID.String(), nil, 200))
		c.must(c.owner, "POST", "/inventory-nodes/"+plot.ID.String()+"/lifecycle", map[string]any{"version": plot.Version, "tree_version": plot.TreeVersion, "state": "ACTIVE", "reason": "Activate the verified land"}, 200)
		offer := a.offer("/market-offers", "LAND_SALE", &plot.ID, nil, map[string]any{"property_type": "LAND", "land_area_sqm": 900, "accepts_joint_venture": partner, "terms": map[string]any{"frequency": "ONE_TIME"}})
		opsMove(c, c.approver, "/market-offers", offer, businesshttp.OpsRecordTransition{Action: "PUBLISH"}, 409)
		a.cleared(plot.ID, "SALE")
		return opsMove(c, c.approver, "/market-offers", offer, businesshttp.OpsRecordTransition{Action: "PUBLISH"}, 200)
	}
	open, closed := land("PLOT-1", true), land("PLOT-2", false)
	ada, other := a.customer(market), a.customer(market)
	idea := businesshttp.CustomerAnswer{OfferID: closed.ID, Kind: "JOINT_VENTURE", Statement: "We would build twelve flats there.", Terms: map[string]any{"brings": []string{"MONEY"}}, Person: deskName}
	ada.want(409, "POST", "/customer-records", idea)
	idea.OfferID = open.ID
	idea.Statement = "Call me"
	ada.want(400, "POST", "/customer-records", idea)
	idea.Statement = "We would build twelve flats there."
	r := ada.want(201, "POST", "/customer-records", idea)
	if r.Domain != "land_transaction" || r.Title != "Joint venture: Place on offer" || r.AmountMinor != nil {
		t.Fatalf("interest %+v", r)
	}
	ada.want(409, "POST", "/customer-records", idea)
	other.want(404, "GET", "/customer-records/land_transaction/"+r.ID.String(), nil)
	ada.act(200, r, businesshttp.CustomerAction{Action: "WITHDRAW"})
}
