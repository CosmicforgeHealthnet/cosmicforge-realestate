package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// signed calls an internal operation as a service for one named person.
func (f *fixture) signed(want int, as platform.Service, who serviceauth.Delegation, method, path string, body any) map[string]any {
	f.t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(f.t.Context(), method, f.server.URL+"/internal/v1/property-operations"+path, bytes.NewReader(raw))
	token, err := f.signers[as].TokenFor(string(platform.PropertyOperationsService), who)
	if err != nil {
		f.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", ids.New().String())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ = io.ReadAll(res.Body)
	if res.StatusCode != want {
		f.t.Fatalf("%s %s: %d %s, want %d", method, path, res.StatusCode, raw, want)
	}
	var out struct{ Data map[string]any }
	_ = json.Unmarshal(raw, &out)
	return out.Data
}

// A customer reports a false owner. A person holds the property, the holder
// appeals, another person decides; neither side learns about the other.
func TestPropertyReportHoldAndAppeal(t *testing.T) {
	f, _ := canonicalFixture(t)
	owner, home := ids.New(), ids.New()
	f.exec(`INSERT INTO po_owner.owner_accounts(account_id,email,status,display_name,status_changed_at,created_at,updated_at) VALUES($1,'holder@example.test','ACTIVE','Holder',now(),now(),now())`, owner)
	f.ownerProperty(home, owner)
	customer := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	first, second := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	report := map[string]any{"source_domain": "individual-owner", "property_id": home, "category": "FALSE_OWNERSHIP", "statement": "This is my late father's house and it is not for sale.", "evidence": []ids.ID{ids.New()}}
	f.signed(403, platform.PropertyManagerService, customer, "POST", "/desk/reports", report)
	f.signed(403, platform.MarketplaceService, serviceauth.Delegation{}, "POST", "/desk/reports", report)
	got := f.signed(201, platform.MarketplaceService, customer, "POST", "/desk/reports", report)
	if got["state"] != "UNDER_REVIEW" || got["statement"] != nil {
		t.Fatalf("report %v", got)
	}
	id := got["id"].(string)
	if again := f.signed(201, platform.MarketplaceService, customer, "POST", "/desk/reports", report); again["id"] != id {
		t.Fatal("the same report opened a second case")
	}
	held := func() int {
		return f.count(`SELECT count(*) FROM property_operations.passport_gate('individual-owner',$1,'SALE',true,now()) WHERE problems @> '["PROOF_BLOCKING:RISK_CASE"]'`, home)
	}
	if held() != 0 {
		t.Fatal("a report alone stopped the property")
	}
	f.signed(403, platform.MarketplaceService, customer, "GET", "/passports/cases", nil)
	queue := f.signed(200, platform.AdminService, first, "GET", "/passports/cases?state=OPEN", nil)
	if len(queue["items"].([]any)) != 1 {
		t.Fatalf("queue %v", queue)
	}
	hold := map[string]any{"version": 2, "decision": "HOLD", "reason": "A credible claim with a document", "notice": "Somebody disputes your right to offer this property."}
	c := f.signed(200, platform.AdminService, first, "POST", "/passports/cases/"+id+"/decision", hold)
	f.signed(409, platform.AdminService, first, "POST", "/passports/cases/"+id+"/decision", hold)
	if held() != 1 {
		t.Fatal("the hold does not stop the publication")
	}
	c = f.signed(200, platform.AdminService, first, "POST", "/passports/cases/"+id+"/decision", map[string]any{"version": c["version"], "decision": "CONFIRM", "reason": "The registry extract names another", "notice": "The documents name another owner."})
	if c["state"] != "CONFIRMED" {
		t.Fatalf("case %v", c)
	}
	mine := f.signed(200, platform.MarketplaceService, customer, "GET", "/desk/reports", nil)["items"].([]any)
	if len(mine) != 1 || mine[0].(map[string]any)["state"] != "ACTION_TAKEN" {
		t.Fatalf("reporter reads %v", mine)
	}
	if n := f.count(`SELECT count(*) FROM property_operations.risk_case_events WHERE case_id=$1`, id); n != 2 {
		t.Fatalf("history has %d entries", n)
	}
	holder := passport.Holder{Property: passport.Property{Source: platform.DomainIndividualOwner, ID: home}, Actor: owner}
	list, err := passport.HolderCases(t.Context(), f.rt.Pool, holder.Property)
	if err != nil || len(list) != 1 || !list[0].CanAppeal {
		t.Fatalf("holder reads %+v %v", list, err)
	}
	if raw, _ := json.Marshal(list); bytes.Contains(raw, []byte(customer.ActorID.String())) || bytes.Contains(raw, []byte("father")) {
		t.Fatalf("the holder learns about the reporter: %s", raw)
	}
	appeal := func() error {
		return database.WithTx(t.Context(), f.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			got, err := passport.AnswerCase(ctx, tx, holder, list[0].ID, passport.CaseAnswer{Version: list[0].Version, Answer: "The estate transferred the title to me in 2019.", Evidence: []ids.ID{ids.New()}}, time.Now())
			list[0].Version = got.Version
			return err
		})
	}
	if err := appeal(); err != nil {
		t.Fatal(err)
	}
	clear := map[string]any{"version": list[0].Version, "decision": "CLEAR", "reason": "The transfer is documented"}
	f.signed(409, platform.AdminService, first, "POST", "/passports/cases/"+id+"/decision", clear)
	f.signed(200, platform.AdminService, second, "POST", "/passports/cases/"+id+"/decision", clear)
	if held() != 0 {
		t.Fatal("a cleared property stays held")
	}
}

// The feed shows a customer the records of both kinds of holder, and
// nobody else's.
func TestCustomerRecordFeedJoinsOwnersAndCompanies(t *testing.T) {
	f, _ := canonicalFixture(t)
	customer := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	org, account, branch, hotel := ids.New(), ids.New(), ids.New(), ids.New()
	f.company(`INSERT INTO po_business.business_accounts(id,email,display_name,status) VALUES($1,'staff@example.test','Staff','ACTIVE')`, account)
	f.company(`INSERT INTO po_business.organisations(id,name,state,representative_account_id) VALUES($1,'Acme Homes','ACTIVE',$2)`, org, account)
	f.company(`INSERT INTO po_business.branches(id,organisation_id,name,timezone,currency) VALUES($1,$2,'Main','UTC','NGN')`, branch, org)
	f.companyProperty(hotel, org, account, branch, false)
	for i := range 3 {
		f.company(`INSERT INTO po_business.viewings(id,organisation_id,scope_kind,scope_id,property_id,kind,state,title,counterparty_reference,created_by_service,starts_at,updated_at) VALUES($1,$2,'PROPERTY',$3,$3,'IN_PERSON','REQUESTED','Look at the flat',$4,'marketplace-service',$5,$5)`, ids.New(), org, hotel, "marketplace-service:account:"+customer.ActorID.String(), time.Now().Add(time.Duration(i)*time.Hour))
	}
	page := f.signed(200, platform.MarketplaceService, customer, "GET", "/desk/records", nil)
	items := page["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("records %v", page)
	}
	top := items[0].(map[string]any)
	if top["kind"] != "viewing" || top["source_domain"] != "business-operations" || len(top["next_actions"].([]any)) == 0 {
		t.Fatalf("record %v", top)
	}
	rest := f.signed(200, platform.MarketplaceService, customer, "GET", "/desk/records?after="+top["id"].(string), nil)["items"].([]any)
	if len(rest) != 2 {
		t.Fatalf("second page %v", rest)
	}
	customer.ActorID = ids.New()
	if other := f.signed(200, platform.MarketplaceService, customer, "GET", "/desk/records", nil)["items"].([]any); len(other) != 0 {
		t.Fatalf("another person reads %v", other)
	}
}
