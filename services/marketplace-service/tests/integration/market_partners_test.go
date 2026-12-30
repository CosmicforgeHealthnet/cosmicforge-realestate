package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/market"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// partnerDouble is a labelled double of a finance or insurance partner. No
// real partner is connected and no money moves.
type partnerDouble struct {
	view market.PartnerView
	asks []market.PartnerAsk
	acts []market.PartnerAct
	down bool
}

func (p *partnerDouble) answer() (market.PartnerView, error) {
	if p.down {
		return market.PartnerView{}, apperrors.Unavailable("The partner does not answer.")
	}
	return p.view, nil
}

func (p *partnerDouble) Ask(_ context.Context, _ string, in market.PartnerAsk) (market.PartnerView, error) {
	p.asks = append(p.asks, in)
	return p.answer()
}
func (p *partnerDouble) Read(context.Context, string) (market.PartnerView, error) { return p.answer() }
func (p *partnerDouble) Act(_ context.Context, _, _ string, in market.PartnerAct) (market.PartnerView, error) {
	p.acts = append(p.acts, in)
	return p.answer()
}

func (m *marketKit) partner(area, gateway, kind string, terms map[string]any) string {
	m.t.Helper()
	staff := ids.New()
	day := func(n int) string { return time.Now().AddDate(0, 0, n).Format(time.DateOnly) }
	record := func(path string, body map[string]any, want int) map[string]any {
		m.t.Helper()
		r := m.Admin(staff, "POST", path, ids.New().String(), body)
		if r.Status != want {
			m.t.Fatalf("%s: %d %s", path, r.Status, r.Raw)
		}
		return r.Data()
	}
	in := map[string]any{"name": "Test " + gateway, "country": "NG", "area": area, "licence_body": "Regulator", "licence_number": gateway, "licence_checked_on": day(-1), "licence_until": day(300), "gateway": gateway}
	late := map[string]any{}
	for k, v := range in {
		late[k] = v
	}
	late["licence_until"] = day(-2)
	record("/marketplace/partners", late, 400)
	partner := record("/marketplace/partners", in, 201)["id"]
	product := map[string]any{"partner_id": partner, "kind": kind, "title": "Product of " + gateway, "currency": "NGN", "terms": map[string]any{"min_months": 1, "max_months": 24, "eligibility": []string{"Adults"}}, "valid_until": day(200)}
	// Terms that leave something out are never published.
	record("/marketplace/partner-products", product, 400)
	product["terms"] = terms
	return record("/marketplace/partner-products", product, 201)["id"].(string)
}

// The lender decides, the seller learns only whether the condition is met,
// and a consent can be ended at any time.
func TestCustomerAsksForFinance(t *testing.T) {
	m := newMarket(t)
	ada, ben := m.named("ada.finance@example.test"), m.named("ben.finance@example.test")
	d := newDesk(m)
	sale := ids.New()
	d.add(ada, map[string]any{"id": sale, "kind": "sale_transaction", "state": "OFFERING"})
	record := obj(m.get(ada, "/transactions", 200).Items()[0])["id"].(string)
	loan := map[string]any{"min_amount_minor": 1000, "max_amount_minor": 100_000_000_00, "min_months": 6, "max_months": 24, "annual_rate_bps": 2400, "fee_minor": 5000, "fee_bps": 100, "required_deposit_bps": 2000, "early_settlement": "No charge", "missed_payment": "The lender calls you first", "eligibility": []string{"Adults"}}
	product := m.partner("FINANCE", "testlend", "MORTGAGE", loan)

	// The total always stands next to the monthly amount, and the parts add up.
	x := obj(m.do(ids.Nil, "POST", "/partner-products/illustrations", map[string]any{"product_ids": []string{product}, "amount_minor": 1_000_000, "months": 12}, 200).Items()[0])
	n := func(k string) int64 { return int64(x[k].(float64)) }
	if x["fits"] != true || n("required_deposit_minor") != 200_000 || n("borrowed_minor") != 800_000 || n("fees_minor") != 13_000 || n("monthly_minor") != 75_648 ||
		n("monthly_minor")*11+n("last_instalment_minor") != n("borrowed_minor")+n("interest_minor") || n("total_cost_minor") != 1_000_000+n("interest_minor")+n("fees_minor") {
		t.Fatalf("illustration %v", x)
	}
	ask := map[string]any{"product_id": product, "record_id": record, "amount_minor": 1_000_000, "months": 12, "scopes": []string{"IDENTITY", "TRANSACTION"}, "consent_version": market.PartnerConsent, "tell_holder": true}
	with := func(k string, v any) map[string]any {
		out := map[string]any{}
		for a, b := range ask {
			out[a] = b
		}
		out[k] = v
		return out
	}
	// Without a connection nothing is accepted, and nothing pretends to be.
	if r := m.do(ada, "POST", "/partner-requests", ask, 503); !strings.Contains(string(r.Raw), "PARTNER_NOT_CONNECTED") {
		t.Fatal(string(r.Raw))
	}
	lender := &partnerDouble{view: market.PartnerView{Reference: "L-1", State: "SUBMITTED"}}
	m.service.Partners["testlend"] = lender
	m.do(ada, "POST", "/partner-requests", with("consent_version", "old"), 400)
	m.do(ada, "POST", "/partner-requests", with("monthly_income_minor", 500), 403)
	m.do(ada, "POST", "/partner-requests", with("scopes", []string{"IDENTITY"}), 403)
	m.do(ada, "POST", "/partner-requests", with("months", 60), 409)
	m.do(ben, "POST", "/partner-requests", ask, 404)
	if len(lender.asks) != 0 {
		t.Fatalf("a refused request reached the partner: %+v", lender.asks)
	}
	r := m.do(ada, "POST", "/partner-requests", ask, 201).Data()
	id := r["id"].(string)
	if a := lender.asks[0]; a.Name == "" || a.Email != "" || a.Phone != "" || a.Income != 0 {
		t.Fatalf("more was shared than agreed: %+v", a)
	}
	m.do(ada, "POST", "/partner-requests", ask, 409)
	m.get(ben, "/partner-requests/"+id, 404)

	d.onWrite = func(domaintest.Call) (int, any) { return 200, map[string]any{} }
	told := func() string {
		t.Helper()
		if err := m.service.SweepPartners(t.Context()); err != nil {
			t.Fatal(err)
		}
		for i := len(d.writes) - 1; i >= 0; i-- {
			if c := d.writes[i]; c.Path == desk+"/financing-status" {
				if len(c.Body) != 5 || c.Body["record_id"] != sale.String() {
					t.Fatalf("the seller is told too much: %v", c.Body)
				}
				return c.Body["status"].(string)
			}
		}
		return ""
	}
	if s := told(); s != "PENDING" {
		t.Fatalf("status %q", s)
	}
	// The partner changes its mind; the last answer it gave is what counts.
	later := func(v market.PartnerView) map[string]any {
		t.Helper()
		lender.view = v
		if _, err := m.RT.Pool.Exec(t.Context(), `UPDATE market_partner_requests SET checked_at=now()-interval '1 hour'`); err != nil {
			t.Fatal(err)
		}
		return m.get(ada, "/partner-requests/"+id, 200).Data()
	}
	if v := later(market.PartnerView{Reference: "L-1", State: "OFFERED"}); v["state"] != "SUBMITTED" {
		t.Fatalf("an offer without its cost was shown: %v", v)
	}
	offered := later(market.PartnerView{Reference: "L-1", State: "OFFERED", Offer: &market.PartnerOffer{Amount: 800_000, Months: 12, Monthly: 75_648, Total: 1_120_000}})
	if offered["state"] != "OFFERED" || told() != "PENDING" {
		t.Fatalf("offer %v", offered)
	}
	if v := later(market.PartnerView{Reference: "L-1", State: "DECLINED", Message: "Income too low"}); v["state"] != "DECLINED" || told() != "NOT_MET" {
		t.Fatalf("declined %v", v)
	}
	lender.down = true
	v := m.get(ada, "/partner-requests/"+id, 200).Data()
	v = m.do(ada, "POST", "/partner-requests/"+id+"/actions", map[string]any{"version": v["version"], "action": "END_CONSENT"}, 200).Data()
	if v["consent_ended_at"] == nil || told() != "NO_LONGER_SHARED" {
		t.Fatalf("the consent did not end: %v", v)
	}
}

// An incident of the insured time is referred to the insurer, also when the
// evidence comes after the policy ended. Its decision is shown as it is.
func TestInsurerDecidesALateClaim(t *testing.T) {
	m := newMarket(t)
	ada := m.named("ada.cover@example.test")
	product := m.partner("INSURANCE", "testcover", "TENANT_CONTENTS", map[string]any{"min_months": 1, "max_months": 12, "cover_minor": 5_000_000, "monthly_premium_minor": 2_000, "excess_minor": 10_000, "covers": []string{"Fire"}, "exclusions": []string{"Wear"}, "beneficiary": "The tenant", "how_to_claim": "Tell us within 30 days", "eligibility": []string{"Tenants"}})
	insurer := &partnerDouble{view: market.PartnerView{Reference: "P-1", State: "EXPIRED"}}
	m.service.Partners["testcover"] = insurer
	r := m.do(ada, "POST", "/partner-requests", map[string]any{"product_id": product, "amount_minor": 1_000_000, "months": 12, "scopes": []string{"IDENTITY"}, "consent_version": market.PartnerConsent}, 201).Data()
	path := "/partner-requests/" + r["id"].(string) + "/actions"
	day := time.Now().AddDate(0, 0, -40).Format(time.DateOnly)
	m.do(ada, "POST", path, map[string]any{"version": 1, "action": "CLAIM", "text": "A fire in the kitchen"}, 400)
	m.do(ada, "POST", path, map[string]any{"version": 1, "action": "CLAIM", "text": "A fire in the kitchen", "incident_on": day, "documents": []ids.ID{ids.New()}}, 403)
	insurer.view.Claims = []market.PartnerClaim{{Reference: "C-1", Incident: day, State: "REFERRED"}}
	v := m.do(ada, "POST", path, map[string]any{"version": 1, "action": "CLAIM", "text": "A fire in the kitchen", "incident_on": day}, 200).Data()
	if c := obj(obj(v["partner_says"])["claims"].([]any)[0]); c["state"] != "REFERRED" || insurer.acts[0].Incident != day {
		t.Fatalf("claim %v", v)
	}
	insurer.view.Claims[0].State, insurer.view.Claims[0].Decision, insurer.view.Claims[0].Payout = "PAID", "Covered: the fire was in the insured time", 700_000
	if _, err := m.RT.Pool.Exec(t.Context(), `UPDATE market_partner_requests SET checked_at=now()-interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	if err := m.service.SweepPartners(t.Context()); err != nil {
		t.Fatal(err)
	}
	c := obj(obj(m.get(ada, "/partner-requests/"+r["id"].(string), 200).Data()["partner_says"])["claims"].([]any)[0])
	if c["payout_minor"].(float64) != 700_000 || c["decision"] != "Covered: the fire was in the insured time" {
		t.Fatalf("decision %v", c)
	}
}

func (m *marketKit) Admin(staff ids.ID, method, path, key string, body any) domaintest.Response {
	return m.ServiceAs(platform.AdminService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: staff}, method, path, key, body)
}
