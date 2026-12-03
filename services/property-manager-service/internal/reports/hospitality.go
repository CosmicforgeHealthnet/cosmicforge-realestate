package reports

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/commands"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

// hospitalityKPIs are the source figures a hospitality report shows, per
// source: the owner's short-let portfolio definitions, or Business Annex H.
var hospitalityKPIs = map[string][]string{
	"OWNER": {"nights_booked", "available_nights", "occupancy_bps", "revenue", "adr", "bookings", "cancellations", "no_shows", "turnovers", "turnovers_completed",
		"turnaround_seconds", "maintenance_spend"},
	"BUSINESS": {"available_room_nights", "sold_room_nights", "occupancy_bps", "contractual_accommodation_revenue_minor", "adr_minor", "revpar_minor", "net_revpar_minor",
		"cancellation_rate_bps", "no_show_rate_bps", "booking_lead_time_days", "housekeeping_turnaround_seconds", "maintenance_cycle_seconds", "response_sla_seconds"},
}

// sourceKPIs reads the mandate source's hospitality KPIs for the window and
// labels each one (S13-03): SOURCE_VERIFIED with the source's definitions
// and read time, or UNAVAILABLE when the source has no value (no data, no
// denominator) or could not be reached. Nothing is estimated. Money is
// reported per currency as the source returns it; a report in one currency
// shows other currencies' values as UNAVAILABLE (CURRENCY_MISMATCH), never
// converted or added.
func (m *Module) sourceKPIs(ctx context.Context, md commands.Mandate, from, to time.Time, currency string) map[string]any {
	var raw map[string]any
	var err error
	day := func(t time.Time) string { return t.UTC().Format(time.DateOnly) }
	last := to.Add(-time.Nanosecond)
	if md.Source == "OWNER" {
		v := url.Values{"from": {day(from)}, "to": {day(to)}}
		err = m.rt.CallOwner(ctx, md.ManagerAccountID, http.MethodGet, "/manager-assignments/"+md.AssignmentID.String()+"/hospitality-kpis?"+v.Encode(), "", nil, &raw)
	} else if md.OrganisationID != nil {
		v := url.Values{"account_id": {md.ManagerAccountID.String()}, "date_from": {day(from)}, "date_to": {day(last)}}
		err = m.rt.CallBusiness(ctx, *md.OrganisationID, http.MethodGet, "/manager-kpis/"+md.AssignmentID.String()+"?"+v.Encode(), "", nil, &raw)
	} else {
		err = apperrors.Unavailable("The mandate has no source organisation.")
	}
	out := map[string]any{"source": md.Source}
	if err != nil {
		reason := "SOURCE_UNAVAILABLE"
		var ae *apperrors.Error
		if errors.As(err, &ae) && ae.Status >= 400 && ae.Status < 500 {
			reason = ae.Code
		}
		out["status"], out["reason"] = "UNAVAILABLE", reason
		return out
	}
	out["status"], out["read_at"] = "READ", raw["read_at"]
	out["definitions"] = raw["definitions"]
	if out["definitions"] == nil {
		out["definitions"] = raw["definitions_version"]
	}
	sourceCurrency, _ := raw["currency"].(string)
	metrics := map[string]any{}
	for _, k := range hospitalityKPIs[md.Source] {
		v, present := raw[k]
		label := map[string]any{"status": "SOURCE_VERIFIED", "value": v}
		switch x := v.(type) {
		case nil:
			label = map[string]any{"status": "UNAVAILABLE", "reason": "NO_SOURCE_VALUE"}
		case map[string]any: // money per currency
			if currency != "" {
				if amount, ok := x[currency]; ok {
					label["value"], label["currency"] = amount, currency
				} else {
					label = map[string]any{"status": "UNAVAILABLE", "reason": "CURRENCY_MISMATCH"}
				}
			}
		default:
			if currency != "" && sourceCurrency != "" && sourceCurrency != currency && isMoney(k) {
				label = map[string]any{"status": "UNAVAILABLE", "reason": "CURRENCY_MISMATCH"}
			} else if sourceCurrency != "" && isMoney(k) {
				label["currency"] = sourceCurrency
			}
		}
		if !present {
			label = map[string]any{"status": "UNAVAILABLE", "reason": "NOT_PROVIDED_BY_SOURCE"}
		}
		metrics[k] = label
	}
	out["metrics"] = metrics
	return out
}

func isMoney(k string) bool {
	switch k {
	case "contractual_accommodation_revenue_minor", "adr_minor", "revpar_minor", "net_revpar_minor":
		return true
	}
	return false
}
