package integration

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/projectpayments"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func TestProjectChargeAuthorizationCaps(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Microsecond)
	grant := domainkit.ProjectGrant{ID: ids.New(), Source: platform.DomainBusinessOperations, Property: ids.New(),
		Project: ids.New(), Contract: ids.New(), Approval: ids.New(), Contractor: ids.New(), Inspector: ids.New(),
		Version: 1, Scope: "Foundation repairs", Currency: "NGN", Budget: 15000, Expires: now.Add(time.Hour), State: "APPROVED"}
	grant.Digest = grant.ComputeDigest()
	line := domainkit.ProjectLine{ID: ids.New(), Kind: domainkit.ProjectMaterial, Type: ids.New(), Specification: "Cement bags", Quantity: "10", Unit: "BAG", Ceiling: 10000, InvoiceRequired: true}
	schedule := domainkit.ProjectSchedule{Grant: grant, Version: 1, Lines: []domainkit.ProjectLine{line}}
	schedule.Digest = schedule.ComputeDigest()
	invoice := ids.New()
	item := domainkit.ProjectPayable{Kind: domainkit.ProjectMaterial, Line: line.ID, Request: ids.New(), Reference: ids.New(), Invoice: &invoice,
		Workspace: ids.New(), Seller: ids.New(), Category: "vendor/building/cement", Amount: 10000, Currency: "NGN", EvidenceDigest: strings.Repeat("a", 64)}
	scope := domainkit.ProjectPayableRequest{Schedule: schedule, Sponsor: ids.New()}
	actor, wallet, policy := ids.New(), ids.New(), ids.New()
	prepare := func(phase, mode string, amount int64) domainkit.ProjectCharge {
		t.Helper()
		input := projectpayments.Proposal{ID: ids.New(), Reference: item.Reference, Wallet: wallet, Policy: policy, PolicyVersion: "source-test-v1", Phase: phase, Mode: mode, Amount: amount, Expires: now.Add(30 * time.Minute)}
		c, err := projectpayments.Prepare(input, scope, actor, []domainkit.ProjectPayable{item}, now)
		if err != nil {
			t.Fatal(err)
		}
		basis := c.ApprovalDigest()
		c.Approval = ids.New()
		c.Digest = c.ComputeDigest()
		if c.ApprovalDigest() != basis || c.Digest == basis || !c.Valid(now) {
			t.Fatal("payment approval did not bind the exact charge")
		}
		return c
	}
	reserve := func(c domainkit.ProjectCharge) (created bool, err error) {
		err = database.WithTx(ctx, f.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			created, err = projectpayments.Reserve(ctx, tx, c, schedule, now)
			return err
		})
		return created, err
	}
	first := prepare("DEPOSIT", domainkit.ProjectInApp, 4000)
	if created, err := reserve(first); !created || err != nil {
		t.Fatalf("initial reservation: %v %v", created, err)
	}
	if created, err := reserve(first); created || err != nil {
		t.Fatalf("immutable replay: %v %v", created, err)
	}
	second := prepare("INSTALLMENT", domainkit.ProjectInApp, 4000)
	third := prepare("INSTALLMENT", domainkit.ProjectExternal, 4000)
	results := make(chan error, 2)
	for _, c := range []domainkit.ProjectCharge{second, third} {
		go func() {
			_, err := reserve(c)
			results <- err
		}()
	}
	var successes, limits int
	for range 2 {
		err := <-results
		var ae *apperrors.Error
		switch {
		case err == nil:
			successes++
		case errors.As(err, &ae) && ae.Code == "PROJECT_PAYMENT_LIMIT":
			limits++
		default:
			t.Fatal(err)
		}
	}
	if successes != 1 || limits != 1 {
		t.Fatalf("cross-mode payment cap was not applied atomically: %d %d", successes, limits)
	}
	if _, err := projectpayments.Read(ctx, f.rt.Pool, first.Source, ids.New(), first.Grant, first.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("another sponsor read the charge: %v", err)
	}
	if _, err := projectpayments.Read(ctx, f.rt.Pool, platform.DomainIndividualOwner, first.Sponsor, first.Grant, first.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("another origin read the charge: %v", err)
	}
}
