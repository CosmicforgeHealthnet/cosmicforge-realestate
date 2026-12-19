package e2e

import (
	"regexp"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func (j *plumbingJourney) contractStatus(id string, provider bool) domainkit.ServiceContract {
	t := j.t
	t.Helper()
	actor, path := j.buyer, buyerPrefix+"/service-contracts/"
	if provider {
		actor, path = j.owner, providerPrefix+"/artisan/contracts/"
	}
	var contracts domainkit.ServiceContracts
	mustStatus(t, j.asUser(actor, "GET", path+id+"/occurrences", nil, ""), 200).data(t, &contracts)
	if len(contracts.Items) != 1 || contracts.Items[0].ID.String() != id || len(contracts.Items[0].Visits) != 3 {
		t.Fatal("unexpected contract occurrences", contracts)
	}
	return contracts.Items[0]
}

func (j *plumbingJourney) scheduleMaintenance(start time.Time, rule domainkit.RepeatRule) domainkit.ServiceContract {
	t := j.t
	t.Helper()
	const bookings = buyerPrefix + "/service-bookings"
	zone := start.Location().String()
	slots := providerPrefix + "/artisan/services/" + j.maintenance + "/slots"
	input := map[string]any{"version": 1, "starts_at": start, "region": "NG-LA", "time_zone": zone, "repeat": rule}
	series := j.request(j.owner, "POST", slots, input, 201)
	hold := map[string]any{"service_id": j.maintenance, "service_version": 1, "slot_id": series["id"], "property_type": "RESIDENTIAL"}
	held := j.request(j.buyer, "POST", bookings+"/hold", hold, 200)
	j.request(j.other, "POST", bookings+"/hold", hold, 409)
	id := held["id"].(string)
	consent := map[string]any{"version": 1, "digest": held["digest"]}
	key := ids.New().String()
	accept := func() {
		t.Helper()
		mustStatus(t, j.asUser(j.buyer, "POST", bookings+"/"+id+"/accept", consent, key), 200)
	}
	accept()
	j.request(j.other, "GET", buyerPrefix+"/service-contracts/"+id+"/occurrences", nil, 404)
	approved := j.contractStatus(id, false)
	if approved.Digest != held["digest"] || approved.State != "ACTIVE" || approved.Zone != zone || approved.Schedule.RepeatRule != rule || approved.Schedule.Total != 450000 || len(approved.Schedule.Dates) != 3 {
		t.Fatal("unapproved schedule", approved)
	}
	j.restartWorker(platform.ArtisanService)
	accept()
	replay := j.contractStatus(id, true)
	if replay.Zone != zone || replay.Digest != approved.Digest {
		t.Fatal("contract timezone or digest changed")
	}
	days := rule.Days
	if rule.Frequency == "WEEKLY" {
		days = 7
	}
	seen := map[ids.ID]bool{}
	for i, v := range approved.Visits {
		if seen[v.ID] || v.ID != replay.Visits[i].ID || v.Version != 2 || v.State != "CONFIRMED" || v.Visit != "SCHEDULED" || v.Digest == "" || v.Invoice != nil || !v.Start.Equal(approved.Schedule.Dates[i]) || !v.Start.Equal(start.AddDate(0, 0, i*days)) || !v.Start.Equal(replay.Visits[i].Start) {
			t.Fatal("duplicate, stale or changed visit after restart", v, replay.Visits[i])
		}
		seen[v.ID] = true
	}
	return approved
}

func (j *plumbingJourney) recurringMaintenance() {
	t := j.t
	j.activityEmail(true)
	j.request(j.owner, "POST", providerPrefix+"/privacy/preferences", map[string]any{"version": 1, "accessible_format": "STANDARD", "optional_consent": true}, 200)
	now := time.Now().UTC().Truncate(time.Second)
	lagos, err := time.LoadLocation("Africa/Lagos")
	if err != nil {
		t.Fatal(err)
	}
	rule := domainkit.RepeatRule{Count: 3, Frequency: "CUSTOM", Days: 3, Checklist: "Inspect seals and test shut-off valve", SLA: "Replacement within one day"}
	c := j.scheduleMaintenance(now.Add(2*time.Hour).In(lagos), rule)
	id := c.ID.String()
	path := buyerPrefix + "/service-contracts/" + id
	decision := domainkit.ContractAction{Version: 1, Digest: c.Digest, Reason: "Maintenance access suspended for inspection"}
	j.request(j.buyer, "POST", path+"/pause", decision, 200)
	j.request(j.buyer, "POST", path+"/resume", decision, 409)
	decision.Version = 2
	decision.Reason = "Inspection complete, access restored"
	j.request(j.buyer, "POST", path+"/resume", decision, 200)
	// The customer switches to weekly visits at 10:00 on their local
	// calendar. Cross a real DST transition in the verification window.
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	y, m, d := now.In(rome).Date()
	first := time.Date(y, m, d+10, 10, 0, 0, 0, rome)
	for first.AddDate(0, 0, 14).Sub(first) == 14*24*time.Hour {
		if first.After(now.AddDate(0, 10, 0)) {
			t.Fatal("no upcoming DST change")
		}
		first = first.AddDate(0, 0, 1)
	}
	rule.Frequency, rule.Days = "WEEKLY", 0
	next := j.scheduleMaintenance(first, rule)
	elapsed := next.Visits[2].Start.Sub(next.Visits[0].Start)
	if elapsed != 335*time.Hour && elapsed != 337*time.Hour {
		t.Fatal("weekly schedule drifted at DST", elapsed)
	}
	decision.Version, decision.Next, decision.NextDigest = 3, &next.ID, c.Digest
	decision.Reason = "Continue weekly maintenance at the agreed price"
	j.request(j.buyer, "POST", path+"/renew", decision, 409)
	decision.NextDigest = next.Digest
	j.request(j.buyer, "POST", path+"/renew", decision, 200)
	if n := j.contractStatus(id, true).Next; n == nil || *n != next.ID {
		t.Fatal("missing approved successor contract", n)
	}

	done, missed, future := c.Visits[0].ID.String(), c.Visits[1].ID.String(), c.Visits[2]
	j.fieldVisit(done, 2, false)
	j.collectVisit(done, 10, 150000, 0, 151500)
	invoice := issueProviderInvoice(t, j.crossEnv, j.owner, j.workspace, "SERVICE", done, 151500)
	bill := checkProviderInvoice(t, j.crossEnv, j.owner, invoice, "COLLECTED", 151500, 0, 0)
	period, ok := bill["schedule"].(map[string]any)
	if !ok || period["kind"] != "RECURRING" || period["contract_id"] != id || period["time_zone"] != "Africa/Lagos" || period["report_digest"] == nil {
		t.Fatal("missing recurring invoice acceptance evidence", period)
	}
	ledger := j.request(j.owner, "GET", providerPrefix+"/finance/contracts/"+id+"/invoices", nil, 200)
	periods := ledger["occurrences"].([]any)
	if ledger["contract_id"] != id || len(periods) != 3 {
		t.Fatal("missing recurring periods")
	}
	paid := 0
	for _, item := range periods {
		row := item.(map[string]any)
		if row["booking_id"] == done {
			if row["invoice_id"] != bill["id"] || row["amount_minor"] != 151500.0 || row["outstanding_minor"] != 0.0 {
				t.Fatal("unmatched invoice for accepted visit", row)
			}
			paid++
		} else if row["invoice_id"] != nil || row["billable"] == true {
			t.Fatal("unaccepted visit billed", row)
		}
	}
	if paid != 1 {
		t.Fatal("expected a single invoice for the accepted occurrence")
	}
	visit := func(which string) domainkit.RecurringVisit {
		t.Helper()
		for _, v := range j.contractStatus(id, false).Visits {
			if v.ID.String() == which {
				return v
			}
		}
		t.Fatal("occurrence lost", which)
		return domainkit.RecurringVisit{}
	}
	j.visitWindow(missed, true)
	j.restartWorker(platform.ArtisanService)
	eventually(t, 90*time.Second, "missed visit flagged once", func() bool {
		v := visit(missed)
		return v.Alert == "MISSED" && v.Missed == 1
	})
	j.verifyMissedNotice(missed)
	const bookings = buyerPrefix + "/service-bookings/"
	customer := bookings + missed + "/visit/"
	j.request(j.buyer, "POST", customer+"no-show", map[string]any{"version": 2, "detail": "No worker arrived for maintenance"}, 200)
	start := now.AddDate(0, 0, 1)
	j.request(j.owner, "POST", providerPrefix+"/artisan/bookings/"+missed+"/visit/propose-return", map[string]any{"version": 3, "starts_at": start, "detail": "Replacement visit at no extra charge"}, 200)
	offer := visit(missed)
	if offer.ReturnDigest == "" || offer.ReturnStart == nil || !offer.ReturnStart.Equal(start) {
		t.Fatal("replacement unavailable", offer)
	}
	replacement := domainkit.VisitInput{Version: 4, Digest: strings.Repeat("a", 64), Detail: "Return appointment accepted"}
	j.request(j.buyer, "POST", customer+"accept-return", replacement, 409)
	replacement.Digest = offer.ReturnDigest
	j.request(j.buyer, "POST", customer+"accept-return", replacement, 200)
	j.request(j.buyer, "POST", bookings+future.ID.String()+"/cancel", map[string]any{"version": future.Version, "digest": future.Digest}, 200)
	if j.contractStatus(id, true).State != "TERMINATED" || visit(future.ID.String()).State != "CANCELLED" {
		t.Fatal("remaining regular work not cancelled")
	}
	if v := visit(done); v.Visit != "COMPLETED" || v.Report == "" || v.Invoice == nil || !strings.HasSuffix(invoice, v.Invoice.ID.String()) || v.Invoice.Amount != 151500 || v.Invoice.Currency != "NGN" {
		t.Fatal("completed work or invoice lost", v)
	}
	if v := visit(missed); v.State != "CONFIRMED" || v.Visit != "SCHEDULED" || v.Missed != 1 || v.ReturnDigest != "" || !v.Start.Equal(start) || v.Invoice != nil {
		t.Fatal("replacement lost or incorrectly invoiced", v)
	}
	if n := j.contractStatus(next.ID.String(), false); n.Previous == nil || *n.Previous != c.ID || n.State != "ACTIVE" {
		t.Fatal("renewal overwritten", n)
	}
}

// The same missed visit survives a second worker start. Check the recipient's
// authenticated history and the actual channel receipt for this occurrence.
func (j *plumbingJourney) verifyMissedNotice(booking string) {
	t := j.t
	t.Helper()
	ctx := t.Context()
	db, err := pgx.Connect(ctx, j.dbs[platform.ArtisanService])
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	j.restartWorker(platform.ArtisanService)
	var event, id, recipient ids.ID
	eventually(t, 130*time.Second, "missed visit notification delivered", func() bool {
		err := db.QueryRow(ctx, `SELECT event_id,notification_id,recipient_id FROM provider_activity_notices n
 JOIN provider_workspace_memberships m ON m.workspace_id=n.workspace_id AND m.account_id=n.recipient_id
 WHERE n.occurrence_booking=$1 AND n.occurrence_kind='MISSED' AND n.workspace_id=$2 AND m.membership='OWNER'
 AND n.state='SENT' AND n.template_key='artisan.provider_recurring' AND n.category='ACTIVITY'`, booking, j.workspace).Scan(&event, &id, &recipient)
		if err == pgx.ErrNoRows {
			time.Sleep(500 * time.Millisecond)
			return false
		}
		if err != nil {
			t.Fatal(err)
		}
		return true
	})
	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM provider_activity_notices WHERE occurrence_booking=$1 AND occurrence_kind='MISSED'", booking).Scan(&count); err != nil || count != 1 {
		t.Fatal("wrong number of missed appointment recipients", count, err)
	}
	var receipts struct {
		Items []struct {
			ID       ids.ID `json:"id"`
			State    string `json:"state"`
			Template string `json:"template_key"`
			Decision string `json:"decision"`
		}
	}
	r := mustStatus(t, j.asUser(j.owner, "GET", providerPrefix+"/notification-status", nil, ""), 200)
	r.data(t, &receipts)
	found := false
	for _, item := range receipts.Items {
		if item.ID == event && item.State == "SENT" && item.Decision == "CHANNEL_RECEIPT" && item.Template == "artisan.provider_recurring" {
			found = true
		}
	}
	if !found || !j.capturedMatch(j.email, regexp.MustCompile("(?i)service schedule update|review the recurring service schedule")) || j.capturedMatch(j.email, regexp.MustCompile("Inspect seals|Replacement within one day")) {
		t.Fatal("missing or unsafe appointment notice")
	}
	mail, err := pgx.Connect(ctx, j.dbs[platform.NotificationService])
	if err != nil {
		t.Fatal(err)
	}
	defer mail.Close(ctx)
	var once bool
	err = mail.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(n.notification_id=$1 AND n.recipient_id=$2 AND n.template_key='artisan.provider_recurring'
 AND d.channel='EMAIL' AND d.status='SENT' AND a.outcome='ACCEPTED') FROM notification_requests n
 LEFT JOIN notification_deliveries d USING(notification_id) LEFT JOIN delivery_attempts a USING(delivery_id)
 WHERE n.caller_reference=$3 AND n.recipient_domain='artisan'`, id, recipient, "activity:"+event.String()+":"+recipient.String()).Scan(&once)
	if err != nil || !once {
		t.Fatal("missed appointment channel receipt missing or duplicated", err)
	}
}
