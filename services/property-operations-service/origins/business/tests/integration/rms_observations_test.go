package integration

import (
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/inventory"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/reservations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/revenue"
	"testing"
	"time"
)

func rmsOwnedHistoryFixture(t *testing.T) (*commercialHarness, businesshttp.RMSForecastRun) {
	c := newCommercialHTTP(t)
	reservationPolicyFixture(c, false)
	loc, e := time.LoadLocation(c.property.Timezone)
	if e != nil {
		t.Fatal(e)
	}
	today, e := time.Parse(time.DateOnly, time.Now().In(loc).Format(time.DateOnly))
	if e != nil {
		t.Fatal(e)
	}
	asOfDate := today.AddDate(0, 0, 30)
	history := inventory.DateRange{DateFrom: asOfDate.AddDate(0, 0, -56).Format(time.DateOnly), DateTo: asOfDate.AddDate(0, 0, 1).Format(time.DateOnly)}
	days, e := history.Days(c.property.Timezone)
	if e != nil {
		t.Fatal(e)
	}
	versions := map[string]int64{}
	for _, day := range days {
		versions[day] = 0
		if day >= c.dates.DateFrom && day < c.dates.DateTo {
			versions[day] = 1
		}
	}
	capacity := 1
	c.must(c.owner, "PUT", "/inventory", businesshttp.CommercialCalendarCommand{PoolID: c.pool.ID, DateFrom: history.DateFrom, DateTo: history.DateTo, Capacity: &capacity, ExpectedVersions: versions, Reason: "Configure explicit physical calendar facts for a disposable model scenario"}, 200)
	for _, offset := range []int{2, 9, 16, 23} {
		arrival := today.AddDate(0, 0, offset)
		q := commercialData[revenue.QuoteSnapshot](t, c.must(c.owner, "POST", "/rate-quotes", businesshttp.CommercialQuoteCommand{ProductID: c.product.ID, DateFrom: arrival.Format(time.DateOnly), DateTo: arrival.AddDate(0, 0, 1).Format(time.DateOnly), Adults: 2, Quantity: 1}, 201))
		in := reservations.Create{PropertyID: c.property.ID, Source: "DIRECT", State: "HOLD", PaymentResponsibility: "PAY_AT_PROPERTY", Rooms: []reservations.RoomCommand{{ProductID: q.ProductID, PoolVersion: q.PoolVersion, ProductVersion: q.ProductVersion, QuoteID: q.QuoteID, DateFrom: q.DateFrom, DateTo: q.DateTo, Quantity: 1}}, Reason: "Record a real canonical test booking rather than seed invented forecast counts"}
		op := in
		in.GuaranteeApprovalID = c.approval("COMMERCIAL_RESERVATION_GUARANTEE", "reservations:approve", "", &q.AmountMinor, q.Currency, map[string]any{"command": op})
		v := commercialData[reservations.Detail](t, c.must(c.owner, "POST", "/reservations", in, 201))
		c.must(c.owner, "POST", "/reservations/"+v.Reservation.ID.String()+"/confirm", reservations.Command{Version: v.Reservation.Version, Reason: "Commit actual test booking and inventory provenance"}, 200)
	}
	// Explicit disposable clock/provider projection fixture. It is not a real
	// historical dataset or live verification certification.
	clock, e := time.ParseInLocation("2006-01-02 15:04", asOfDate.Format(time.DateOnly)+" 12:00", loc)
	if e != nil {
		t.Fatal(e)
	}
	c.service.Now = func() time.Time { return clock }
	for _, statement := range []string{`UPDATE verification_links SET expires_at=$2 WHERE organisation_id=$1`, `UPDATE organisation_capacities SET expires_at=$2 WHERE organisation_id=$1`, `UPDATE inventory_verification_links SET expires_at=$2,version=version+1 WHERE organisation_id=$1`} {
		if _, e = c.db.Pool.Exec(t.Context(), statement, c.owner.registered.OrganisationID, clock.Add(time.Hour)); e != nil {
			t.Fatal(e)
		}
	}
	snapshot := commercialData[businesshttp.RMSDemandSnapshot](t, c.must(c.owner, "POST", "/revenue/demand-snapshots", businesshttp.RMSDemandCommand{PropertyID: c.property.ID, PoolID: c.pool.ID, DateFrom: asOfDate.Format(time.DateOnly), DateTo: history.DateTo, HistoryDays: 56}, 201))
	forecast := commercialData[businesshttp.RMSForecastRun](t, c.must(c.owner, "POST", "/revenue/forecasts", rmsForecastCommand(snapshot), 201))
	return c, forecast
}

func rmsForecastCommand(id businesshttp.RMSDemandSnapshot) businesshttp.RMSForecastCommand {
	return businesshttp.RMSForecastCommand{SnapshotID: id.ID, Configuration: revenue.ForecastConfiguration{HistoryDays: 56, MinimumComparableDays: 3, MinimumHistoryCoverageBPS: 8000}}
}
