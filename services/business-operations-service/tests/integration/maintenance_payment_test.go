package integration

import (
	"context"
	"testing"

	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/integrations/payment"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type maintenancePayments struct {
	*financePaymentFake
	wallet, intent ids.ID
	quote          payment.Quote
	mismatch       bool
}

func (p *maintenancePayments) EnsureOrganisationWallet(context.Context, ids.ID, string, string) (payment.OrganisationWallet, error) {
	return payment.OrganisationWallet{WalletID: p.wallet, Currency: "NGN", LegalEntity: "cosmicforge-ng", State: "ACTIVE"}, nil
}
func (p *maintenancePayments) Policy(ctx context.Context, id ids.ID) (payment.Policy, error) {
	return payment.Policy{ID: id, Key: "MAINTENANCE", Version: "v1", Active: true, Currency: "NGN", Jurisdiction: "NG", ContractType: "MAINTENANCE_JOB", Product: "PROPERTY_MAINTENANCE", Schedules: []string{"ONE_TIME"}}, nil
}
func (p *maintenancePayments) Lock(ctx context.Context, q payment.Quote, _ string) (payment.Quote, error) {
	p.quote = q
	return q, nil
}
func (p *maintenancePayments) Collect(ctx context.Context, in payment.IntentInput, _ string) (payment.Intent, error) {
	return payment.Intent{ID: p.intent, WalletID: p.wallet, Currency: in.Currency, AmountMinor: in.AmountMinor}, nil
}
func (p *maintenancePayments) Receipt(ctx context.Context, id ids.ID) (payment.Receipt, error) {
	q := p.quote
	if p.mismatch {
		q.BusinessRef = "another-assignment"
	}
	return payment.Receipt{Quote: q, IntentID: &p.intent, CollectionState: "VERIFIED_SUCCESS", SettlementState: "SETTLED", FundingConfirmed: true}, nil
}

func checkMaintenancePayment(t *testing.T, c *commercialHarness, art *partner, pa, wo businesshttp.OpsRecord, artisan, other ids.ID) {
	t.Helper()
	pay := &maintenancePayments{wallet: ids.New(), intent: ids.New()}
	c.domain.Payment = pay
	base := "/provider-assignments/" + pa.ID.String()
	path := base + "/payment?account_id=" + artisan.String()
	art.get(base+"/payment?account_id="+other.String(), 404)
	pending := commercialData[businesshttp.MaintenancePayment](t, art.get(path, 200))
	if pending.Funding || pending.Collection != "AWAITING_COLLECTION" {
		t.Fatalf("unfunded %+v", pending)
	}
	proposal := businesshttp.MaintenanceCollectionApproval{Version: wo.Version, Policy: ids.New(), Reason: "Verify approved quote"}
	approved := commercialData[businesshttp.MaintenanceBinding](t, c.must(c.owner, "POST", base+"/payment-approval", proposal, 201))
	c.must(c.owner, "POST", base+"/payment-approval", proposal, 409)
	c.must(c.owner, "POST", base+"/checkout", businesshttp.MaintenanceCheckout{Quote: ids.New(), Email: "payer@example.test"}, 409)
	c.must(c.owner, "POST", base+"/checkout", businesshttp.MaintenanceCheckout{Quote: approved.Quote, Email: "payer@example.test"}, 200)
	proof := commercialData[businesshttp.MaintenancePayment](t, art.get(path, 200))
	if !proof.Funding || proof.Assignment != pa.ID || proof.Work != wo.ID || proof.Settlement != "SETTLED" || pay.quote.AmountMinor != *wo.AmountMinor {
		t.Fatalf("payment %+v", proof)
	}
	pay.mismatch = true
	art.get(path, 409)
}
