package integration

import (
	"encoding/json"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/revenue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"testing"
	"time"
)

type rmsAutomationFixture struct {
	*commercialHarness
	forecast businesshttp.RMSForecastRun
	day      string
}

func newRMSAutomationFixture(t *testing.T) *rmsAutomationFixture {
	c, f := rmsOwnedHistoryFixture(t)
	x := &rmsAutomationFixture{commercialHarness: c, forecast: f, day: f.DateFrom}
	clock := c.service.Now()
	for _, statement := range []string{`UPDATE verification_links SET expires_at=$2 WHERE organisation_id=$1`, `UPDATE organisation_capacities SET expires_at=$2 WHERE organisation_id=$1`, `UPDATE inventory_verification_links SET expires_at=$2,version=version+1 WHERE organisation_id=$1`} {
		if _, e := c.db.Pool.Exec(t.Context(), statement, c.owner.registered.OrganisationID, clock.Add(10*24*time.Hour)); e != nil {
			t.Fatal(e)
		}
	}
	x.refreshMFA()
	return x
}

func (x *rmsAutomationFixture) refreshMFA() {
	now := x.service.Now().UTC()
	if _, e := x.db.Pool.Exec(x.t.Context(), `UPDATE business_sessions SET mfa_at=$2,expires_at=$3 WHERE organisation_id=$1`, x.owner.registered.OrganisationID, now, now.Add(time.Hour)); e != nil {
		x.t.Fatal(e)
	}
}

func (x *rmsAutomationFixture) policy(mode string, mutate func(*revenue.PricingPolicy)) businesshttp.RMSPolicy {
	x.t.Helper()
	var current int64
	if e := x.db.Pool.QueryRow(x.t.Context(), `SELECT coalesce(max(version),0) FROM rms_policies WHERE rate_plan_id=$1`, x.rate.ID).Scan(&current); e != nil {
		x.t.Fatal(e)
	}
	now := x.service.Now().UTC()
	d := revenue.PricingPolicy{Mode: mode, Currency: "NGN", FloorMinor: 9000, CeilingMinor: 11000, MaxDailyChangeBPS: 500, MaxCumulativeChangeBPS: 1000, CumulativeDays: 7, ApprovalThresholdBPS: 300, TargetOccupancyBPS: 7500, FeedbackGainBPS: 1000, MinimumHistoryCoverageBPS: 8000, MaxSourceAgeSeconds: 3600, RecommendationTTLSeconds: 7200, EffectiveAt: now.Add(-time.Minute), ExpiresAt: now.Add(7 * 24 * time.Hour)}
	if mutate != nil {
		mutate(&d)
	}
	in := businesshttp.RMSPolicyCommand{PropertyID: x.property.ID, PoolID: x.pool.ID, RatePlanID: x.rate.ID, ExpectedVersion: current, State: "ACTIVE", Definition: d, Reason: "Independent bounded RMS mandate for automation"}
	op := in
	in.ApprovalID = x.approval("COMMERCIAL_RMS_POLICY", "rms:approve", "", nil, "", map[string]any{"command": op})
	return commercialData[businesshttp.RMSPolicy](x.t, x.must(x.owner, "POST", "/revenue/policies", in, 201))
}

func rmsTestLimits() revenue.AutomationLimits {
	return revenue.AutomationLimits{FloorMinor: 9000, CeilingMinor: 11000, MaxDailyChangeBPS: 300, MaxCumulativeChangeBPS: 600, CumulativeDays: 7, ApprovalThresholdBPS: 300, BlackoutDates: []string{}, ComplianceRestrictions: []string{}, RequiredCapacityCode: "MANAGEMENT", MaxSourceAgeSeconds: 1800, EligibleModels: []revenue.ModelRef{{Key: revenue.BaselineForecastModel, Version: 1}}, MinimumCoverageBPS: 8000, MinimumComparableDays: 3, MaxExposureMinor: 100000, HorizonOffsetDays: 0, HorizonDays: 1, HistoryDays: 56, RunIntervalSeconds: 3600, ApplyDelaySeconds: 0, OutcomeDelaySeconds: 0, DriftThresholdBPS: 2000, DriftMinMeasurements: 1, AutoPauseOnDrift: true}
}

func (x *rmsAutomationFixture) activationCommand(p businesshttp.RMSPolicy, mode string, limits revenue.AutomationLimits) businesshttp.RMSAutomationActivateCommand {
	now := x.service.Now().UTC()
	in := businesshttp.RMSAutomationActivateCommand{PolicyID: p.ID, Mode: mode, Limits: limits, EffectiveAt: now, ExpiresAt: now.Add(5 * 24 * time.Hour), Reason: "Activate bounded RMS automation under independent review"}
	op := in
	exposure := limits.MaxExposureMinor
	in.ApprovalID = x.approval("COMMERCIAL_RMS_AUTOMATION_ACTIVATION", "rms:approve", "", &exposure, "NGN", map[string]any{"command": op})
	return in
}

func (x *rmsAutomationFixture) activate(p businesshttp.RMSPolicy, mode string, limits revenue.AutomationLimits) businesshttp.RMSAutomationActivation {
	x.t.Helper()
	return commercialData[businesshttp.RMSAutomationActivation](x.t, x.must(x.owner, "POST", "/revenue/automation-activations", x.activationCommand(p, mode, limits), 201))
}

func (x *rmsAutomationFixture) process() {
	x.t.Helper()
	if e := x.domain.ProcessRMSAutomation(x.t.Context(), 50); e != nil {
		x.t.Fatal(e)
	}
}

func (x *rmsAutomationFixture) runs(activation ids.ID) []businesshttp.RMSAutomationRun {
	x.t.Helper()
	rows, e := x.db.Pool.Query(x.t.Context(), `SELECT to_jsonb(r) FROM rms_automation_runs r WHERE activation_id=$1 ORDER BY created_at,id`, activation)
	if e != nil {
		x.t.Fatal(e)
	}
	defer rows.Close()
	out := []businesshttp.RMSAutomationRun{}
	for rows.Next() {
		var raw []byte
		var v businesshttp.RMSAutomationRun
		if e = rows.Scan(&raw); e != nil {
			x.t.Fatal(e)
		}
		if e = json.Unmarshal(raw, &v); e != nil {
			x.t.Fatal(e)
		}
		out = append(out, v)
	}
	return out
}

func (x *rmsAutomationFixture) count(query string, args ...any) int {
	x.t.Helper()
	var n int
	if e := x.db.Pool.QueryRow(x.t.Context(), query, args...).Scan(&n); e != nil {
		x.t.Fatal(e)
	}
	return n
}
