package integration

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	canonical "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/verification"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const lifecyclePath = "/organisation/lifecycle"

func TestBusinessUncitedSelfSuspension(t *testing.T) {
	c, _ := newS15(t)
	var v int64
	if err := c.db.Pool.QueryRow(t.Context(), "SELECT version FROM organisations WHERE id=$1", c.owner.registered.OrganisationID).Scan(&v); err != nil {
		t.Fatal(err)
	}
	c.must(c.owner, "POST", lifecyclePath, map[string]any{"version": v, "state": "SUSPENDED", "reason": "Pause commercial operations"}, 200)
}

func TestBusinessVoluntaryCompanyReview(t *testing.T) {
	c, _ := newS15(t)
	ctx := t.Context()
	// Apply the canonical migrations alongside the independent Business schema.
	conn, err := url.Parse(c.db.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := conn.Query()
	q.Set("search_path", "public")
	conn.RawQuery = q.Encode()
	db, err := migrate.Open(conn.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = migrate.Up(ctx, db, canonical.FS); err != nil {
		t.Fatal(err)
	}
	org, rep := c.owner.registered.OrganisationID, c.owner.registered.AccountID
	var version int64
	var member, kyb ids.ID
	if err = c.db.Pool.QueryRow(ctx, `SELECT o.version,m.id,v.case_id FROM organisations o JOIN staff_memberships m ON m.organisation_id=o.id
 JOIN verification_links v ON v.organisation_id=o.id AND v.purpose='KYB'
 WHERE o.id=$1 AND m.account_id=$2`, org, rep).Scan(&version, &member, &kyb); err != nil {
		t.Fatal(err)
	}
	workspace, party, account, review := ids.New(), ids.New(), ids.New(), ids.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := c.db.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO property_operations.accounts(id,state) VALUES($1,'ACTIVE')", account)
	exec("INSERT INTO property_operations.account_origins(origin,source_account_id,account_id,state,evidence_ref) VALUES('BUSINESS',$1,$2,'LINKED',$3)", rep, account, ids.New())
	exec("INSERT INTO property_operations.legal_parties(id,kind,state,verification_ref) VALUES($1,'BUSINESS','VERIFIED',$2)", party, kyb)
	exec("INSERT INTO property_operations.workspaces(id,kind,party_id,name,state,legacy_organisation_id) VALUES($1,'BUSINESS',$2,'Test company','ACTIVE',$3)", workspace, party, org)
	exec(`INSERT INTO property_operations.memberships(workspace_id,account_id,role,state,source_origin,source_account_id,source_organisation_id,source_membership_id)
 VALUES($1,$2,'REPRESENTATIVE','ACTIVE','BUSINESS',$3,$4,$5)`, workspace, account, rep, org, member)
	provider := &businessVerificationFake{cases: map[ids.ID]verification.Case{kyb: {VerificationID: kyb, Type: verification.TypeBusiness,
		Subject: verification.Subject{Type: verification.SubjectBusiness, Domain: string(platform.DomainBusinessOperations), ID: org}, Status: "VERIFIED"}}}
	c.domain.Verification = provider
	intake := lifecyclePath + "/reviews"
	profile := commercialData[struct {
		Version int64 `json:"version"`
	}](t, c.must(c.owner, "GET", "/organisation", nil, 200))
	if profile.Version != version {
		t.Fatal("organisation version unavailable")
	}
	basis := map[string]any{"review_id": review}
	in := map[string]any{"version": version, "state": "SUSPENDED", "reason": "Voluntary protective suspension", "company_review": basis}
	approval := c.companyApproval("ORGANISATION_STATE_CHANGE", "approvals:decide", nil, "", in)
	// Clients only need their review UUID. Both preview and approval bind
	// the current company mapping, even if the caller omits the private IDs.
	preview := func(operation map[string]any, want int) string {
		t.Helper()
		raw := c.must(c.owner, "POST", "/approval-policies/evaluate", map[string]any{"action": "ORGANISATION_STATE_CHANGE", "scope_kind": "COMPANY", "scope_id": org, "operation": operation, "reason": "Confirm intended suspension"}, want)
		if want != 200 {
			return ""
		}
		return commercialData[struct {
			Digest string `json:"operation_digest"`
		}](t, raw).Digest
	}
	var stored string
	if err = c.db.Pool.QueryRow(ctx, `SELECT operation_digest FROM approval_requests WHERE id=$1 AND operation_context->'company_review'->>'workspace_id'=$2 AND operation_context->'company_review'->>'party_id'=$3`, approval, workspace.String(), party.String()).Scan(&stored); err != nil || stored == "" || stored != preview(in, 200) {
		t.Fatal("inconsistent derived approval basis", err)
	}
	explicit := maps.Clone(in)
	explicit["company_review"] = map[string]any{"review_id": review, "workspace_id": workspace, "party_id": party}
	if preview(explicit, 200) != stored {
		t.Fatal("explicit company changed the approved intent")
	}
	changed := maps.Clone(in)
	changed["company_review"] = map[string]any{"review_id": review, "workspace_id": workspace, "party_id": ids.New()}
	preview(changed, 409)
	changed["company_review"] = map[string]any{"review_id": review, "workspace_id": workspace}
	preview(changed, 409)
	in["approval_id"] = approval
	explicit["approval_id"] = approval
	c.must(c.owner, "POST", intake, in, 503)
	signer := c.supplySigner(platform.BusinessOperationsService)
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.AdminService, Registry: c.registry})
	if err != nil {
		t.Fatal(err)
	}
	ref := "company-workspace:" + review.String()
	ver := strconv.FormatInt(version, 10)
	sum := sha256.Sum256([]byte(strings.Join([]string{"company-workspace-v1", ref, org.String(), workspace.String(), party.String(), rep.String(), member.String(), kyb.String(), approval.String(), ver, "PROTECTIVE_REVIEW_REQUEST"}, "\n")))
	digest := hex.EncodeToString(sum[:])
	attrs := map[string]string{"organisation_id": org.String(), "workspace_id": workspace.String(), "party_id": party.String(), "representative_account_id": rep.String(), "membership_id": member.String(), "kyb_case_id": kyb.String(), "evidence_id": approval.String(), "source_version": ver, "reason_code": "PROTECTIVE_REVIEW_REQUEST", "digest": digest}
	caseID, proposer, supervisor := ids.New(), ids.New(), ids.New()
	var calls atomic.Int32
	var mode atomic.Value
	mode.Store("open")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		p, err := verifier.Verify(r.Context(), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err != nil || p.Service != platform.BusinessOperationsService || p.Delegation.ActorDomain != platform.DomainBusinessOperations || p.Delegation.ActorID != rep || p.Delegation.OrganizationID != org {
			t.Error("missing original Business representative delegation")
			http.Error(w, "denied", http.StatusForbidden)
			return
		}
		if r.Method == "POST" && r.URL.Path == "/internal/v1/cases" {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 4 || body["kind"] != "COMPANY_WORKSPACE" || body["title"] != "Company workspace review" || body["source_reference"] != ref || r.Header.Get("Idempotency-Key") != ref {
				t.Error("wrong source request")
			}
			raw, _ := json.Marshal(body["attributes"])
			var fields map[string]string
			if json.Unmarshal(raw, &fields) != nil || !maps.Equal(fields, attrs) {
				t.Error("wrong company evidence")
			}
			httpx.WriteData(w, 201, map[string]any{"id": caseID})
			return
		}
		if r.Method != "GET" || r.URL.Path != "/internal/v1/cases/by-source" || r.URL.RawQuery != "kind=COMPANY_WORKSPACE&reference="+url.QueryEscape(ref) {
			t.Error("unexpected Admin request")
			http.Error(w, "denied", http.StatusForbidden)
			return
		}
		row := map[string]any{"id": caseID, "source_service": platform.BusinessOperationsService, "source_reference": ref, "organisation_id": org,
			"kind": "COMPANY_WORKSPACE", "review_only": true, "attributes": maps.Clone(attrs), "state": "DECIDED", "outcome": "SUPPORTED",
			"proposed_outcome": "SUPPORTED", "proposed_by": proposer, "decided_by": supervisor, "decided_at": time.Now().UTC().Add(-time.Second), "version": 4}
		switch mode.Load() {
		case "open":
			row["state"], row["version"], row["outcome"], row["decided_at"] = "OPEN", 1, nil, nil
		case "declined":
			row["outcome"], row["proposed_outcome"] = "DECLINED", "DECLINED"
		case "crossed":
			row["attributes"].(map[string]string)["party_id"] = ids.New().String()
		case "checker":
			row["decided_by"] = proposer
		case "wrong-case":
			row["id"] = ids.New()
		case "stale":
			row["version"] = 5
		case "enforcing":
			row["review_only"] = false
		}
		httpx.WriteData(w, 200, row)
	}))
	defer srv.Close()
	c.domain.CompanyReviews, err = httpx.NewClient(httpx.ClientConfig{BaseURL: srv.URL, Audience: string(platform.AdminService), Tokens: signer})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"approval_id", "version", "reason"} {
		changed := maps.Clone(in)
		switch field {
		case "approval_id":
			changed[field] = ids.New()
		case "version":
			changed[field] = version + 1
		case "reason":
			changed[field] = "Another request"
		}
		c.must(c.owner, "POST", intake, changed, 409)
	}
	c.must(c.owner, "POST", lifecyclePath, in, 409)
	exec("UPDATE property_operations.memberships SET state='REVOKED' WHERE workspace_id=$1", workspace)
	c.must(c.owner, "POST", intake, in, 409)
	exec("UPDATE property_operations.memberships SET state='ACTIVE' WHERE workspace_id=$1", workspace)
	replacement := ids.New()
	exec("INSERT INTO property_operations.legal_parties(id,kind,state,verification_ref) VALUES($1,'BUSINESS','VERIFIED',$2)", replacement, kyb)
	exec("UPDATE property_operations.workspaces SET party_id=$1 WHERE id=$2", replacement, workspace)
	c.must(c.owner, "POST", intake, in, 409)
	exec("UPDATE property_operations.workspaces SET party_id=$1 WHERE id=$2", party, workspace)
	provider.set(kyb, "REJECTED", nil)
	c.must(c.owner, "POST", intake, in, 409)
	provider.set(kyb, "VERIFIED", nil)
	if calls.Load() != 0 {
		t.Fatal("unapproved company data reached Admin")
	}
	request := func(state string) map[string]any {
		t.Helper()
		raw := c.must(c.owner, "POST", intake, in, 200)
		data := commercialData[map[string]any](t, raw)
		if data["state"] != state || data["review_only"] != true || strings.Contains(string(raw), kyb.String()) || strings.Contains(string(raw), supervisor.String()) {
			t.Fatal("incorrect or unsafe review readback")
		}
		return data["company_review"].(map[string]any)
	}
	c.must(c.owner, "POST", intake, explicit, 200)
	request("OPEN")
	mode.Store("supported")
	citation := request("DECIDED")
	if citation["party_id"] != nil || citation["workspace_id"] != nil {
		t.Fatal("derived mapping leaked")
	}
	if citation["case_id"] != caseID.String() || citation["evidence_digest"] != digest || citation["case_version"] != float64(4) {
		t.Fatal("review basis changed")
	}
	applied := maps.Clone(in)
	applied["company_review"] = citation
	for _, m := range []string{"declined", "open", "checker", "crossed", "stale", "wrong-case", "enforcing"} {
		mode.Store(m)
		c.must(c.owner, "POST", lifecyclePath, applied, 409)
	}
	var unchanged bool
	if err = c.db.Pool.QueryRow(ctx, `SELECT o.state='ACTIVE' AND r.consumed_at IS NULL FROM organisations o JOIN approval_requests r ON r.organisation_id=o.id WHERE o.id=$1 AND r.id=$2`, org, approval).Scan(&unchanged); err != nil || !unchanged {
		t.Fatal("review spent authority", err)
	}
	mode.Store("supported")
	headers := map[string]string{"Idempotency-Key": "suspend-" + review.String()}
	before := calls.Load()
	for range 2 {
		status, raw := c.call(c.owner, "POST", lifecyclePath, applied, headers)
		if status != 200 || commercialData[map[string]any](t, raw)["state"] != "SUSPENDED" {
			t.Fatalf("suspension got %d %s", status, raw)
		}
	}
	if calls.Load() != before+1 {
		t.Fatal("additional external actions after a committed suspension")
	}
	var count int
	if err = c.db.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_events a JOIN approval_requests r ON r.organisation_id=a.organisation_id
 JOIN organisations o ON o.id=a.organisation_id WHERE a.action='VOLUNTARY_SUSPENSION_REVIEW_CITED' AND a.actor_id=$1
 AND a.change_context->'company_review'->>'case_id'=$2 AND a.change_context->'company_review'->>'evidence_digest'=$3
 AND a.change_context->>'review_only'='true' AND r.id=$4 AND r.consumed_at IS NOT NULL AND o.id=$5 AND o.state='SUSPENDED' AND o.version=$6`,
		rep, caseID.String(), digest, approval, org, version+1).Scan(&count); err != nil || count != 1 {
		t.Fatal("missing or duplicate audited suspension", err, count)
	}
}
