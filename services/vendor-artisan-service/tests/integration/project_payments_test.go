package integration

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestOwnerProjectPayable(t *testing.T) {
	exerciseSponsoredSupply(t, platform.DomainIndividualOwner, true)
}

type projectFinance struct {
	t      *testing.T
	charge atomic.Pointer[domainkit.ProjectCharge]
	issued atomic.Int32
}

func (s *projectFinance) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c := s.charge.Load()
	if c == nil || r.Header.Get("Authorization") == "" {
		s.t.Error("unapproved project finance call")
		w.WriteHeader(403)
		return
	}
	var b map[string]any
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		s.t.Error(err)
		return
	}
	component, role, subject := "GOODS", "VENDOR", c.Payable.Seller
	if c.Payable.Kind == domainkit.ProjectTrade {
		component, role, subject = "MILESTONE", "SERVICE_COMPANY", c.Payable.Workspace
	}
	switch r.URL.Path {
	case "/internal/v1/wallets/ensure":
		if b["role"] != role || b["account_id"] != subject.String() {
			s.t.Error("wrong earnings identity", b)
		}
		b["wallet_id"], b["identity_id"], b["state"] = ids.New(), ids.New(), "ACTIVE"
	case "/internal/v1/financial-attestations":
		b["attestation_id"], b["expires_at"], b["state"] = ids.New(), time.Now().UTC().Add(24*time.Hour), "ATTESTED"
	case "/internal/v1/beneficiary-authorities":
		if b["business_ref"] != c.BusinessRef() || b["role"] != role || b["legal_party_ref"] != "artisan:"+subject.String() ||
			b["mandate_ref"] != c.Digest || b["authority_id"] != c.ID.String() || b["max_minor"] != float64(c.Amount-c.Tax-c.Fee) ||
			len(b["components"].([]any)) != 1 || b["components"].([]any)[0] != component {
			s.t.Error("wrong project earnings terms", b)
		}
		s.issued.Add(1)
	default:
		s.t.Errorf("unexpected project money movement %s", r.URL.Path)
		w.WriteHeader(403)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": b})
}

func projectReadItems(t *testing.T, k *domaintest.Kit, p domainkit.ProjectSchedule, sponsor ids.ID, receipt *domainkit.ProjectReceipt, want int) []domainkit.ProjectPayable {
	t.Helper()
	caller, scope := platform.BusinessOperationsService, serviceauth.Delegation{OrganizationID: sponsor}
	if p.Grant.Source == platform.DomainIndividualOwner {
		caller, scope = platform.IndividualOwnerService, serviceauth.Delegation{ActorDomain: p.Grant.Source, ActorID: sponsor}
	}
	r := k.ServiceAs(caller, scope, "POST", "/vendor-artisan/project-supply/contracts/"+p.Grant.Contract.String()+"/payables", "", domainkit.ProjectPayableRequest{Schedule: p, Sponsor: sponsor, Receipt: receipt})
	if r.Status != want {
		t.Fatalf("project read wanted %d: %d %s", want, r.Status, r.Raw)
	}
	if want != 200 {
		return nil
	}
	var env struct {
		Data struct{ Items []domainkit.ProjectPayable }
	}
	if err := json.Unmarshal(r.Raw, &env); err != nil {
		t.Fatal(err)
	}
	for _, item := range env.Data.Items {
		if !item.Valid() {
			t.Fatal(item)
		}
	}
	return env.Data.Items
}
func projectPendingItem(t *testing.T, k *domaintest.Kit, p domainkit.ProjectSchedule, reference, digest string) domainkit.ProjectPayable {
	t.Helper()
	sponsor := ids.New()
	items := projectReadItems(t, k, p, sponsor, nil, 200)
	if len(items) != 1 || items[0].Reference.String() != reference || items[0].EvidenceDigest != digest || items[0].ReceiptDigest != "" {
		t.Fatalf("premature receipt or wrong evidence: %+v", items)
	}
	in := domainkit.ProjectPayableRequest{Schedule: p, Sponsor: sponsor}
	for _, tc := range []struct {
		service    platform.Service
		delegation serviceauth.Delegation
		status     int
	}{
		{platform.BusinessOperationsService, serviceauth.Delegation{OrganizationID: ids.New()}, 404},
		{platform.IndividualOwnerService, serviceauth.Delegation{ActorDomain: platform.DomainIndividualOwner, ActorID: ids.New()}, 404},
		{platform.ProfessionalServicesService, serviceauth.Delegation{}, 403},
	} {
		r := k.ServiceAs(tc.service, tc.delegation, "POST", "/vendor-artisan/project-supply/contracts/"+p.Grant.Contract.String()+"/payables", "", in)
		if r.Status != tc.status {
			t.Fatalf("caller %s got %d: %s", tc.service, r.Status, r.Raw)
		}
	}
	return items[0]
}

func projectAcceptedPayee(t *testing.T, k *domaintest.Kit, finance *projectFinance, p domainkit.ProjectSchedule, final map[string]any, owner ids.ID, pending domainkit.ProjectPayable, count int) {
	reference, proof := pending.Reference.String(), pending.EvidenceDigest
	t.Helper()
	var outcome domainkit.ProjectOutcome
	raw, err := json.Marshal(final)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &outcome); err != nil {
		t.Fatal(err)
	}
	g := p.Grant
	h := domainkit.ProjectHandover{ID: ids.New(), Version: 2, State: "APPROVED", Contractor: g.Contractor, Inspector: &g.Inspector, Finding: "Independently reviewed", Summary: "Work handed over", Outcome: outcome}
	h.Digest = h.ComputeDigest()
	sponsor, approval, now := ids.New(), ids.New(), time.Now().UTC().Truncate(time.Microsecond)
	receipt := domainkit.ProjectReceipt{Handover: h, Acceptance: &approval, AcceptedAt: &now}
	items := projectReadItems(t, k, p, sponsor, &receipt, 200)
	if len(items) != count {
		t.Fatalf("expected %d independent payables, got %+v", count, items)
	}
	var selected domainkit.ProjectPayable
	var gross int64
	for _, item := range items {
		if item.ReceiptDigest == "" {
			t.Fatal("incomplete project receipt")
		}
		gross += item.Amount
		if item.Reference.String() == reference {
			selected = item
		}
	}
	if selected.Seller != owner || gross != outcome.Total || selected.EvidenceDigest != proof {
		t.Fatal("payable lost seller, gross or proof", items)
	}
	// Even a self-consistent substitute outcome cannot stand in for the
	// immutable receipt derived from Provider's orders or accepted visit.
	receipt.Handover.Outcome.Lines[0].Evidence = strings.Repeat("a", 64)
	receipt.Handover.Outcome.Digest = receipt.Handover.Outcome.ComputeDigest()
	receipt.Handover.Digest = receipt.Handover.ComputeDigest()
	projectReadItems(t, k, p, sponsor, &receipt, 409)

	session := ids.New()
	if _, err = k.RT.Pool.Exec(t.Context(), "INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner); err != nil {
		t.Fatal(err)
	}
	charge := domainkit.ProjectCharge{ID: ids.New(), Source: g.Source, Project: g.Project, Property: g.Property, Grant: g.ID, Contract: g.Contract, Sponsor: sponsor, Actor: ids.New(), Approval: ids.New(), PayerWallet: ids.New(), Policy: ids.New(), PolicyVersion: "project-1", Payable: selected, ScheduleDigest: p.Digest, HandoverDigest: h.Digest, Phase: "FINAL", Mode: domainkit.ProjectInApp, Amount: selected.Amount / 2, Tax: 10, Fee: 20, Expires: now.Add(8 * time.Minute)}
	authority, prefix, org, query := k.Business, domainkit.BusinessPrefix, sponsor, ""
	if g.Source == platform.DomainIndividualOwner {
		charge.Actor = sponsor
		authority, prefix, org, query = k.Owner, domainkit.OwnerPrefix, ids.Nil, "&sponsor_id="+sponsor.String()
	}
	charge.Digest = charge.ComputeDigest()
	if !charge.Valid(now) {
		t.Fatal("invalid fixture charge", charge)
	}
	var source atomic.Pointer[domainkit.ProjectCharge]
	prior := authority.Reply
	defer func() { authority.Reply = prior }()
	authority.Reply = func(c domaintest.Call) (int, any) {
		snapshot := source.Load()
		if snapshot == nil || c.Caller != platform.ArtisanService || c.Method != "GET" || c.Path != prefix+"/project-authorizations/"+g.ID.String()+"/charges/"+snapshot.ID.String() || !c.Actor.IsZero() || c.Org != org || c.Query != "digest="+snapshot.Digest+query {
			t.Error("wrong project charge readback", c)
			return 404, nil
		}
		return 200, *snapshot
	}
	send := func(c domainkit.ProjectCharge, key string, want int) {
		t.Helper()
		source.Store(&c)
		r := k.ActorSession(owner, session, "POST", "/project-supply/"+reference+"/earnings", key, map[string]any{"source_domain": c.Source, "sponsor_id": sponsor, "grant_id": g.ID, "charge_id": c.ID, "digest": c.Digest})
		if r.Status != want {
			t.Fatalf("wanted %d from earnings got %d: %s", want, r.Status, r.Raw)
		}
		if want == 200 && (r.Data()["authority_id"] != c.ID.String() || r.Data()["digest"] != c.Digest || r.Data()["earnings_ready"] != true) {
			t.Fatal(r.Data())
		}
	}
	for _, change := range []func(*domainkit.ProjectCharge){
		func(c *domainkit.ProjectCharge) { c.Sponsor = ids.New() },
		func(c *domainkit.ProjectCharge) { c.Payable.Workspace = ids.New() },
		func(c *domainkit.ProjectCharge) { c.Payable.ReceiptDigest = strings.Repeat("e", 64) },
		func(c *domainkit.ProjectCharge) { c.Payable.Amount++ },
		func(c *domainkit.ProjectCharge) { c.Mode = domainkit.ProjectExternal; c.Fee = 0 },
		func(c *domainkit.ProjectCharge) { c.Phase = "DEPOSIT" },
	} {
		bad := charge
		change(&bad)
		bad.Digest = bad.ComputeDigest()
		send(bad, ids.New().String(), 409)
	}
	// A later receipt can only fill in the missing fact. Repricing the
	// original invoice, replacing its digest or changing the payee is forbidden.
	delayed := charge
	delayed.ID, delayed.Approval = ids.New(), ids.New()
	delayed.Payable, delayed.Phase, delayed.HandoverDigest = pending, "INSTALLMENT", ""
	delayed.Digest = delayed.ComputeDigest()
	wrong := delayed
	wrong.Payable.EvidenceDigest = strings.Repeat("c", 64)
	wrong.Digest = wrong.ComputeDigest()
	send(wrong, ids.New().String(), 409)
	finance.charge.Store(&delayed)
	send(delayed, ids.New().String(), 200)
	finance.charge.Store(&charge)
	defer finance.charge.Store(nil)
	key := ids.New().String()
	send(charge, key, 200)
	send(charge, key, 200)
	send(charge, ids.New().String(), 409)
	var n int
	if err = k.RT.Pool.QueryRow(t.Context(), "SELECT count(*) FROM project_earnings_authorities WHERE charge_id=$1 AND workspace_id=$2 AND net_minor=$3 AND reference_id=$4 AND charge_digest=$5", charge.ID, selected.Workspace, charge.Amount-charge.Tax-charge.Fee, selected.Reference, charge.Digest).Scan(&n); err != nil || n != 1 || finance.issued.Load() != 2 {
		t.Fatalf("registration count %d issued %d: %v", n, finance.issued.Load(), err)
	}
}
