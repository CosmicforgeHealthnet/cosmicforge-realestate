package projectpayments

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func testRemedyCharge() domainkit.ProjectCharge {
	c := domainkit.ProjectCharge{ID: ids.New(), Source: platform.DomainBusinessOperations, Project: ids.New(), Property: ids.New(),
		Grant: ids.New(), Contract: ids.New(), Sponsor: ids.New(), Actor: ids.New(), Approval: ids.New(), PayerWallet: ids.New(), Policy: ids.New(),
		PolicyVersion: "project-test-v1", ScheduleDigest: strings.Repeat("c", 64), Phase: "MILESTONE", Mode: domainkit.ProjectInApp, Amount: 10500, Fee: 300, Tax: 500,
		Expires: time.Now().UTC().Truncate(time.Microsecond).Add(time.Hour), Payable: domainkit.ProjectPayable{
			Kind: domainkit.ProjectTrade, Line: ids.New(), Request: ids.New(), Reference: ids.New(), Workspace: ids.New(), Seller: ids.New(),
			Category: "artisan/building/carpentry", Amount: 10500, Currency: "NGN", EvidenceDigest: strings.Repeat("a", 64), ReceiptDigest: strings.Repeat("b", 64)}}
	c.Digest = c.ComputeDigest()
	return c
}

func remedyClient(t *testing.T, c domainkit.ProjectCharge, handler http.HandlerFunc) (context.Context, *httpx.Client) {
	t.Helper()
	source, _ := platform.ServiceForDomain(c.Source)
	key := testkit.SigningKey(t, "remedy-test")
	registry := serviceauth.NewRegistry()
	if err := registry.Add(source, key.KID, key.PublicKey()); err != nil {
		t.Fatal(err)
	}
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: source, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.PaymentService, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, e := verifier.Verify(r.Context(), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if e != nil || p.Service != source || p.Delegation.ActorID != c.Actor || p.Delegation.ActorDomain != c.Source ||
			c.Source == platform.DomainBusinessOperations && p.Delegation.OrganizationID != c.Sponsor {
			t.Error("project source authority missing")
			w.WriteHeader(403)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	pay, err := httpx.NewClient(httpx.ClientConfig{BaseURL: srv.URL, Audience: string(platform.PaymentService), Tokens: signer, MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	return requestcontext.WithActor(t.Context(), requestcontext.Actor{Domain: string(c.Source), ID: c.Actor}), pay
}

func TestProjectControlledRelease(t *testing.T) {
	for _, scenario := range []string{"release", "lost-response", "denied", "receipt-unchanged", "not-settled", "crossed-proof", "partial", "pending-refund", "expired-proof", "wrong-authority"} {
		t.Run(scenario, func(t *testing.T) {
			c := testRemedyCharge()
			id, intent, allocation := ids.New(), ids.New(), ids.New()
			now := time.Now().UTC()
			proof := ReleaseProof{ID: ids.New(), ReceiptDigest: c.Payable.ReceiptDigest, Condition: "ACCEPTED", ExpiresAt: now.Add(time.Hour)}
			if scenario == "crossed-proof" {
				proof.ReceiptDigest = c.Payable.EvidenceDigest
			}
			if scenario == "expired-proof" {
				proof.ExpiresAt = now
			}
			var evidence, releases atomic.Int32
			ctx, pay := remedyClient(t, c, func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /internal/v1/locked-quotes/" + c.ID.String() + "/receipt":
					line := AllocationLine{ID: id, Authority: c.ID, Component: "payee", Amount: 9700, Kind: "BENEFICIARY"}
					if scenario == "partial" {
						line.Released = 5
					}
					if scenario == "wrong-authority" {
						line.Authority = ids.New()
					}
					if releases.Load() > 0 && scenario != "receipt-unchanged" {
						line.Released = line.Amount
					}
					a := Allocation{ID: allocation, Intent: intent, Policy: c.Policy, Version: 1, Quote: c.ID, Lines: []AllocationLine{line}}
					out := map[string]any{"quote": paymentQuote(c), "intent_id": intent, "collection_state": "VERIFIED_SUCCESS", "settlement_state": "SETTLED", "funding_confirmed": true, "allocations": []Allocation{a}}
					if scenario == "not-settled" {
						out["settlement_state"] = "PENDING"
					}
					if scenario == "pending-refund" {
						out["refund_pending_minor"] = 1
					}
					httpx.WriteData(w, 200, out)
				case "POST /internal/v1/release-evidence":
					var m map[string]any
					if json.NewDecoder(r.Body).Decode(&m) != nil || m["line_id"] != id.String() || m["evidence_id"] != proof.ID.String() || m["evidence_version"] != c.Digest ||
						m["evidence_ref"] != proof.ReceiptDigest || m["policy_version"] != c.PolicyVersion || m["human_approval_ref"] != "" || r.Header.Get("Idempotency-Key") != "project-evidence-"+proof.ID.String() {
						t.Error("wrong proof")
					}
					evidence.Add(1)
					httpx.WriteData(w, 200, map[string]bool{"recorded": true})
				case "POST /internal/v1/allocation-releases":
					var m map[string]any
					if json.NewDecoder(r.Body).Decode(&m) != nil || m["line_id"] != id.String() || m["amount_minor"] != float64(9700) || m["policy_version"] != c.PolicyVersion || evidence.Load() != 1 || r.Header.Get("Idempotency-Key") != "project-release-"+c.ID.String() {
						t.Error("wrong release")
					}
					releases.Add(1)
					if scenario == "denied" {
						w.WriteHeader(403)
						return
					}
					if scenario == "lost-response" {
						w.WriteHeader(503)
						return
					}
					httpx.WriteData(w, 200, map[string]ids.ID{"journal_id": ids.New()})
				default:
					t.Error("unexpected payment operation")
					w.WriteHeader(404)
				}
			})
			if _, err := Release(t.Context(), pay, c, proof, now); err == nil {
				t.Fatal("unsigned payer")
			}
			out, err := Release(ctx, pay, c, proof, now)
			success := scenario == "release" || scenario == "lost-response"
			if success != (err == nil) {
				t.Fatalf("release: %v", err)
			}
			if success {
				if out.Allocation.Lines[0].Released != 9700 {
					t.Fatal("incorrect net")
				}
				if _, err := Release(ctx, pay, c, proof, now); err != nil {
					t.Fatal(err)
				}
			}
			want := int32(0)
			if success || scenario == "receipt-unchanged" || scenario == "denied" {
				want = 1
			}
			if evidence.Load() != want || releases.Load() != want {
				t.Fatalf("unexpected effects %d %d", evidence.Load(), releases.Load())
			}
		})
	}
}

func TestProjectOriginalInstrumentReadback(t *testing.T) {
	for _, scenario := range []string{"confirmed", "unknown", "wallet", "foreign-case", "wrong-party", "different-quote", "wrong-line", "not-closed", "over-cap", "unreconciled"} {
		t.Run(scenario, func(t *testing.T) {
			c := testRemedyCharge()
			c.Source, c.Actor, c.Phase, c.Tax, c.Fee = platform.DomainIndividualOwner, c.Sponsor, "DEPOSIT", 0, 0
			c.Digest = c.ComputeDigest()
			refund, caseID, intent, line := ids.New(), ids.New(), ids.New(), ids.New()
			ctx, pay := remedyClient(t, c, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Error("source cannot command a refund")
					w.WriteHeader(403)
					return
				}
				switch r.URL.Path {
				case "/internal/v1/locked-quotes/" + c.ID.String() + "/receipt":
					a := Allocation{ID: ids.New(), Quote: c.ID, Intent: intent, Policy: c.Policy, Version: 1, Lines: []AllocationLine{{ID: line, Authority: ids.New(), Component: "deposit", Kind: "DEPOSIT", Amount: c.Amount}}}
					out := map[string]any{"quote": paymentQuote(c), "intent_id": intent, "collection_state": "VERIFIED_SUCCESS", "funding_confirmed": true, "refunded_minor": 9000, "allocations": []Allocation{a}}
					if scenario == "unreconciled" || scenario == "unknown" {
						out["refunded_minor"] = 0
					}
					if scenario == "unknown" {
						out["refund_pending_minor"] = 9000
					}
					httpx.WriteData(w, 200, out)
				case "/internal/v1/refunds/" + refund.String():
					out := map[string]any{"refund_id": refund, "case_id": caseID, "intent_id": intent, "line_id": line, "payer_wallet_id": c.PayerWallet,
						"destination_strategy": "ORIGINAL_INSTRUMENT", "amount_minor": 9000, "currency": "NGN", "state": "CONFIRMED_REFUNDED", "original_reference": "provider-private"}
					switch scenario {
					case "wallet":
						out["destination_strategy"] = "WALLET_CREDIT"
					case "wrong-party":
						out["payer_wallet_id"] = ids.New()
					case "wrong-line":
						out["line_id"] = ids.New()
					case "unknown":
						out["state"] = "UNKNOWN_OUTCOME"
					}
					httpx.WriteData(w, 200, out)
				case "/internal/v1/financial-cases/" + caseID.String():
					out := map[string]any{"case_id": caseID, "line_id": line, "quote_id": c.ID, "policy_id": c.Policy, "intent_id": intent, "business_ref": c.BusinessRef(), "source_service": platform.IndividualOwnerService, "state": "CLOSED", "contested_minor": 10000, "currency": "NGN"}
					switch scenario {
					case "different-quote":
						out["quote_id"] = ids.New()
					case "not-closed":
						out["state"] = "OPEN"
					case "foreign-case":
						out["case_id"] = ids.New()
					case "over-cap":
						out["contested_minor"] = 8000
					}
					httpx.WriteData(w, 200, out)
				default:
					t.Error("unexpected endpoint")
					w.WriteHeader(404)
				}
			})
			out, err := Refund(ctx, pay, c, refund)
			if (scenario == "confirmed" || scenario == "unknown") != (err == nil) {
				t.Fatal(err)
			}
			if err == nil {
				raw, _ := json.Marshal(out)
				if out.Refund != refund || out.Case != caseID || out.Amount != 9000 || strings.Contains(string(raw), "provider-private") || scenario == "unknown" && out.State != "UNKNOWN_OUTCOME" {
					t.Fatal("refund readback failed")
				}
			}
		})
	}
}
