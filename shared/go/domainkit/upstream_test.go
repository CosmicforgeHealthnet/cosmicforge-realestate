package domainkit

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestStreamSubjectsIncludeServiceFamilies(t *testing.T) {
	got := StreamSubjects("cf", "property_manager", platform.DomainPropertyManager)
	want := []string{"cf.property_manager.>", "cf.manager.mandate.>", "cf.manager.activity.>"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
	if got := StreamSubjects("cf", "artisan", platform.DomainArtisan); !slices.Equal(got, []string{"cf.artisan.>"}) {
		t.Fatalf("artisan %v", got)
	}
	for _, fams := range ExtraSubjects {
		for _, f := range fams {
			if f == "manager" || f == "manager.assignment" {
				t.Fatalf("%s would overlap the owner stream's manager.assignment.>", f)
			}
		}
	}
}

func TestUpstreamHandlerChecksProducerAndType(t *testing.T) {
	called := 0
	h := UpstreamHandler(platform.IndividualOwnerService, []string{"listing.published.v1"}, func(context.Context, pgx.Tx, events.Envelope) error { called++; return nil })
	mk := func(p platform.Service, typ string) events.Envelope {
		e, err := events.New(context.Background(), p, typ, "listing", ids.New(), map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	if err := h(context.Background(), nil, mk(platform.MarketplaceService, "listing.published.v1")); !events.IsPermanent(err) {
		t.Fatalf("forged producer: %v", err)
	}
	if err := h(context.Background(), nil, mk(platform.IndividualOwnerService, "listing.published.v2")); !events.IsPermanent(err) {
		t.Fatalf("unknown type: %v", err)
	}
	if err := h(context.Background(), nil, mk(platform.IndividualOwnerService, "listing.published.v1")); err != nil || called != 1 {
		t.Fatalf("valid: %v %d", err, called)
	}
}
