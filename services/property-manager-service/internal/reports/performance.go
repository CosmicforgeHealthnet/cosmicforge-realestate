package reports

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Metric is one performance metric (spec §14 definitions). Value is nil and
// Status UNKNOWN when there is no data or PM does not hold it; a score is
// never inflated by missing data.
type Metric struct {
	Key         string   `json:"key"`
	Definition  string   `json:"definition"`
	Status      string   `json:"status"`
	Value       *float64 `json:"value"`
	Unit        string   `json:"unit"`
	Numerator   *int64   `json:"numerator,omitempty"`
	Denominator *int64   `json:"denominator,omitempty"`
	SampleSize  int64    `json:"sample_size"`
	Source      string   `json:"source"`
	Note        string   `json:"note,omitempty"`
}

func ratio(key, def string, num, den int64, source string) Metric {
	m := Metric{Key: key, Definition: def, Unit: "ratio", Numerator: &num, Denominator: &den, SampleSize: den, Source: source, Status: "UNKNOWN"}
	if den > 0 {
		v := float64(num) / float64(den)
		m.Value, m.Status = &v, "MEASURED"
	} else {
		m.Note = "No eligible items in the period."
	}
	return m
}

func unknown(key, def, source, note string) Metric {
	return Metric{Key: key, Definition: def, Status: "UNKNOWN", Unit: "", Source: source, Note: note}
}

// performance computes the metrics for the actor's own work, or for a firm
// (members with finance.view).
func (m *Module) performance(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor := domainkit.ActorID(ctx)
	now := m.rt.Now()
	from, to := now.AddDate(0, 0, -30), now
	if s := r.URL.Query().Get("from"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("from must be RFC 3339."))
			return
		}
		from = t
	}
	if s := r.URL.Query().Get("to"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil || !t.After(from) || t.Sub(from) > 400*24*time.Hour {
			domainkit.Fail(w, r, apperrors.InvalidRequest("to must be RFC 3339, after from, within 400 days."))
			return
		}
		to = t
	}
	ownerType, ownerID := "ACCOUNT", actor
	if s := r.URL.Query().Get("firm_id"); s != "" {
		firm, err := ids.ParseV7(s)
		if err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("firm_id must be a canonical id."))
			return
		}
		mem, err := firms.LiveMember(ctx, m.rt.Pool, firm, actor, now)
		if errors.Is(err, firms.ErrNotMember) {
			domainkit.Fail(w, r, apperrors.NotFound("FIRM_NOT_FOUND", "Firm not found."))
			return
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if !mem.Has(firms.CapFinanceView) {
			domainkit.Fail(w, r, apperrors.PermissionDenied("Firm performance needs finance.view."))
			return
		}
		ownerType, ownerID = "FIRM", firm
	}
	metrics, err := m.metrics(ctx, ownerType, ownerID, from, to)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"subject": map[string]any{"type": ownerType, "id": ownerID}, "period": map[string]any{"from": from, "to": to},
		"computed_at": now, "freshness": "LIVE_FROM_PM_RECORDS", "metrics": metrics})
}

func (m *Module) metrics(ctx context.Context, ownerType string, ownerID ids.ID, from, to time.Time) ([]Metric, error) {
	q := m.rt.Pool
	var out []Metric
	// Inspection completion: accepted completed inspections ÷ due inspections.
	var done, due int64
	if err := q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state='COMPLETED'),count(*) FROM field_tasks WHERE manager_owner_type=$1 AND manager_owner_id=$2 AND kind='INSPECTION'
		AND state<>'CANCELLED' AND due_at BETWEEN $3 AND $4`, ownerType, ownerID, from, to).Scan(&done, &due); err != nil {
		return nil, err
	}
	out = append(out, ratio("inspection_completion", "Accepted completed inspections ÷ inspections due in the period", done, due, "PM field tasks"))
	// Report timeliness: submitted on time ÷ reports due.
	var onTime, dueReports int64
	if err := q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE submitted_at IS NOT NULL AND submitted_at<=due_at),count(*) FROM manager_reports WHERE manager_owner_type=$1 AND manager_owner_id=$2
		AND due_at BETWEEN $3 AND $4`, ownerType, ownerID, from, to).Scan(&onTime, &dueReports); err != nil {
		return nil, err
	}
	out = append(out, ratio("report_timeliness", "Reports submitted by their due time ÷ reports due in the period", onTime, dueReports, "PM reports"))
	// Response SLA: median time from appointment request to the manager's first decision.
	var median *float64
	var n int64
	if err := q.QueryRow(ctx, `SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM (h.created_at-a.created_at))/60),count(*) FROM appointment_requests a
		JOIN LATERAL (SELECT created_at FROM appointment_status_history WHERE appointment_id=a.id AND to_state IN ('PENDING_SIGNATURE','DECLINED','REQUOTE_REQUIRED') ORDER BY created_at LIMIT 1) h ON true
		WHERE a.manager_owner_type=$1 AND a.manager_owner_id=$2 AND a.created_at BETWEEN $3 AND $4`, ownerType, ownerID, from, to).Scan(&median, &n); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	sla := Metric{Key: "response_sla", Definition: "Median minutes from an appointment request to the manager's first decision", Unit: "minutes", SampleSize: n, Source: "PM appointments", Status: "UNKNOWN"}
	if n > 0 && median != nil {
		sla.Value, sla.Status = median, "MEASURED"
	} else {
		sla.Note = "No decided appointment requests in the period."
	}
	out = append(out, sla)
	// Viewing completion from source-committed viewing commands.
	var completed, scheduled int64
	if err := q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE c.action='VIEWING_COMPLETE'),count(*) FILTER (WHERE c.action='VIEWING_CREATE') FROM delegated_commands c
		WHERE c.state='COMMITTED' AND c.created_at BETWEEN $3 AND $4 AND ((c.firm_id IS NULL AND $1='ACCOUNT' AND c.manager_account_id=$2) OR (c.firm_id=$2 AND $1='FIRM'))`,
		ownerType, ownerID, from, to).Scan(&completed, &scheduled); err != nil {
		return nil, err
	}
	vc := ratio("viewing_completion", "Viewings completed ÷ viewing slots created, both as committed by the source", completed, scheduled, "source-committed delegated commands")
	vc.Note = "Counts only work done through PM; viewings handled directly in the source are not included."
	out = append(out, vc)
	// Capacity: confirmed and live held units ÷ published capacity.
	var used, capacity int64
	if err := q.QueryRow(ctx, `SELECT coalesce(sum((SELECT coalesce(sum(x.units),0) FROM capacity_reservations x WHERE x.rule_id=c.id AND (x.state='CONFIRMED' OR x.state='HELD' AND x.expires_at>now()))),0),
		coalesce(sum(c.max_units),0) FROM capacity_rules c WHERE c.owner_type=$1 AND c.owner_id=$2 AND c.active`, ownerType, ownerID).Scan(&used, &capacity); err != nil {
		return nil, err
	}
	cp := ratio("capacity", "Active and reserved units ÷ published capacity", used, capacity, "PM capacity rules")
	cp.Note = "Point in time (now), not the period."
	out = append(out, cp)
	// Satisfaction: published ratings from verified source relationships.
	var rated int64
	var avg *float64
	if err := q.QueryRow(ctx, `SELECT count(*),avg(r.score)::float8 FROM manager_ratings r WHERE r.state='PUBLISHED' AND r.created_at BETWEEN $3 AND $4
		AND (($1='ACCOUNT' AND r.manager_account_id=$2) OR ($1='FIRM' AND r.mandate_id IN (SELECT id FROM owner_mandates WHERE firm_id=$2 UNION ALL SELECT id FROM mandates WHERE firm_id=$2)))`,
		ownerType, ownerID, from, to).Scan(&rated, &avg); err != nil {
		return nil, err
	}
	sat := Metric{Key: "satisfaction", Definition: "Average score (1-5) of published ratings from verified source relationships in the period", Unit: "score", SampleSize: rated,
		Source: "verified source relationship ratings (Admin-hidden ratings excluded)", Status: "UNKNOWN"}
	if rated > 0 && avg != nil {
		sat.Value, sat.Status = avg, "MEASURED"
	} else {
		sat.Note = "No published ratings in the period."
	}
	out = append(out, sat)
	out = append(out,
		unknown("maintenance_resolution", "Time from source maintenance request to verified closure, by severity", "source maintenance records", "Not yet linked from the source; reported UNKNOWN rather than estimated."),
		unknown("budget_compliance", "Approved spend within the authorised cap (Payment/source confirmed amounts)", "Payment and source approvals", "Needs Payment-confirmed amounts (PM-11)."),
		unknown("listing_accuracy", "Confirmed valid source listings ÷ applicable reviewed listings (sampling disclosed)", "source listing reviews", "No listing review sample recorded."),
	)
	return out, nil
}
