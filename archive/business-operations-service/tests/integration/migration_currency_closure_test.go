package integration

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/integrations/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/inventory"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/reservations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/revenue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
)

// Annex D.25 assisted migration and D.37 display-currency closure, exercised
// through the public HTTP API and the real worker against disposable
// PostgreSQL. No provider is contacted; imported financial history is
// informational and never becomes a ledger or collection record.

type migrationJobView struct {
	ID            ids.ID         `json:"migration_id"`
	Status        string         `json:"status"`
	Checkpoint    int            `json:"checkpoint"`
	Version       int64          `json:"version"`
	RecordsDigest string         `json:"records_digest"`
	Outcomes      map[string]int `json:"outcomes"`
	LastError     string         `json:"last_error"`
}
type migrationCreated struct {
	Job        migrationJobView              `json:"job"`
	Validation businesshttp.MigrationPreview `json:"validation"`
}
type migrationRecon struct {
	Received, Accepted, Rejected, Duplicates, Invalid, Pending, RolledBack int
	Balanced                                                               bool
	References                                                             []map[string]any `json:"informational_reference_totals"`
	Variances                                                              []map[string]any `json:"legacy_price_variances"`
	Blocked                                                                int              `json:"rollback_blocked"`
	Ledger                                                                 int              `json:"ledger_postings_created"`
	Authority                                                              string           `json:"financial_authority"`
}

func (r *migrationRecon) UnmarshalJSON(b []byte) error {
	type plain struct {
		Received   int              `json:"received"`
		Accepted   int              `json:"accepted"`
		Rejected   int              `json:"rejected"`
		Duplicates int              `json:"duplicates"`
		Invalid    int              `json:"invalid"`
		Pending    int              `json:"pending"`
		RolledBack int              `json:"rolled_back"`
		Blocked    int              `json:"rollback_blocked"`
		Balanced   bool             `json:"balanced"`
		References []map[string]any `json:"informational_reference_totals"`
		Variances  []map[string]any `json:"legacy_price_variances"`
		Ledger     int              `json:"ledger_postings_created"`
		Authority  string           `json:"financial_authority"`
	}
	var p plain
	if e := json.Unmarshal(b, &p); e != nil {
		return e
	}
	*r = migrationRecon{Received: p.Received, Accepted: p.Accepted, Rejected: p.Rejected, Duplicates: p.Duplicates, Invalid: p.Invalid, Pending: p.Pending, RolledBack: p.RolledBack, Blocked: p.Blocked, Balanced: p.Balanced, References: p.References, Variances: p.Variances, Ledger: p.Ledger, Authority: p.Authority}
	return nil
}

func migrationCount(c *commercialHarness, query string, args ...any) int {
	c.t.Helper()
	var n int
	if e := c.db.Pool.QueryRow(c.t.Context(), query, args...).Scan(&n); e != nil {
		c.t.Fatalf("%s: %v", query, e)
	}
	return n
}

func migrationCreate(c *commercialHarness, family, system string, records []map[string]any) migrationCreated {
	c.t.Helper()
	return commercialData[migrationCreated](c.t, c.must(c.owner, "POST", "/migrations", businesshttp.MigrationInput{PropertyID: c.property.ID, Family: family, SourceSystem: system, Format: "JSON", Records: records}, 202))
}

func migrationControl(c *commercialHarness, id ids.ID, action string, in businesshttp.MigrationControl, status int) migrationJobView {
	c.t.Helper()
	if in.Reason == "" {
		in.Reason = "Reviewed assisted migration step"
	}
	raw := c.must(c.owner, "POST", "/migrations/"+id.String()+"/"+action, in, status)
	if status != 200 {
		return migrationJobView{}
	}
	return commercialData[migrationJobView](c.t, raw)
}

func migrationJob(c *commercialHarness, id ids.ID) migrationJobView {
	c.t.Helper()
	return commercialData[migrationJobView](c.t, c.must(c.owner, "GET", "/migrations/"+id.String(), nil, 200))
}

func migrationRun(c *commercialHarness, batch int) {
	c.t.Helper()
	if e := c.domain.ProcessMigrationJobs(c.t.Context(), batch); e != nil {
		c.t.Fatal(e)
	}
}

func migrationReconciliation(c *commercialHarness, id ids.ID) migrationRecon {
	c.t.Helper()
	return commercialData[migrationRecon](c.t, c.must(c.owner, "GET", "/migrations/"+id.String()+"/reconciliation", nil, 200))
}

func guestRows(prefix string, n int) []map[string]any {
	rows := []map[string]any{}
	for i := 0; i < n; i++ {
		rows = append(rows, map[string]any{"source_id": prefix + string(rune('A'+i)), "display_name": "Legacy guest " + string(rune('A'+i)), "language": "en", "lawful_basis_reference": "contract:legacy-pms-terms-v3", "consent_purposes": []any{"OPERATIONAL_CONTACT"}, "consent_evidence_reference": "legacy-consent-log:2024", "consent_captured_at": "2024-05-01T10:00:00Z"})
	}
	return rows
}

func TestMigrationGuestHistoryDryRunMinimisationResumeDedupeIsolationAndRollback(t *testing.T) {
	c := newCommercialHTTP(t)
	org := c.owner.registered.OrganisationID
	guestsBefore := migrationCount(c, `SELECT count(*) FROM guest_profiles WHERE organisation_id=$1`, org)
	records := guestRows("G-", 5)
	card := "4111 1111 1111 1111"
	records = append(records,
		map[string]any{"source_id": "G-CARD", "display_name": "Card holder", "language": "en", "lawful_basis_reference": "contract:legacy", "card_number": card},
		map[string]any{"source_id": "G-PAN", "display_name": "Name " + card, "language": "en", "lawful_basis_reference": "contract:legacy"},
		map[string]any{"source_id": "G-ID", "display_name": "Id holder", "language": "en", "lawful_basis_reference": "contract:legacy", "national_id": "12345678901"},
		map[string]any{"source_id": "G-NOBASIS", "display_name": "No basis", "language": "en"},
	)
	// Dry run: a validation report and rollback plan, nothing persisted.
	preview := commercialData[businesshttp.MigrationPreview](t, c.must(c.owner, "POST", "/migrations/preview", businesshttp.MigrationInput{PropertyID: c.property.ID, Family: businesshttp.MigrationGuestHistory, SourceSystem: "legacy-pms", Format: "JSON", Records: records}, 200))
	if !preview.DryRun || preview.Valid != 5 || preview.Invalid != 4 || preview.Duplicates != 0 || preview.RollbackPlan == "" {
		t.Fatalf("preview %+v", preview)
	}
	codes := map[string]string{}
	for _, row := range preview.Rows {
		if len(row.Errors) > 0 {
			codes[row.SourceID] = row.Errors[0].Code
		}
	}
	if codes["G-CARD"] != "PROHIBITED_PAYMENT_CARD_DATA" || codes["G-PAN"] != "PROHIBITED_PAYMENT_CARD_DATA" || codes["G-ID"] != "PROHIBITED_GOVERNMENT_ID" || codes["G-NOBASIS"] != "LAWFUL_BASIS_REQUIRED" {
		t.Fatalf("validation codes %v", codes)
	}
	if migrationCount(c, `SELECT count(*) FROM migration_jobs WHERE organisation_id=$1`, org) != 0 || migrationCount(c, `SELECT count(*) FROM guest_profiles WHERE organisation_id=$1`, org) != guestsBefore {
		t.Fatal("dry run wrote state")
	}
	// A CSV carrying a government ID column is refused outright.
	status, raw := c.call(c.owner, "POST", "/migrations/preview", businesshttp.MigrationInput{PropertyID: c.property.ID, Family: businesshttp.MigrationGuestHistory, SourceSystem: "legacy-pms", Format: "CSV", CSV: "source_id,display_name,language,passport_number\nX1,Guest,en,A1234567\n"}, nil)
	if status != 400 || !strings.Contains(string(raw), "PROHIBITED_GOVERNMENT_ID") {
		t.Fatalf("csv prohibited column %d %s", status, raw)
	}
	status, _ = c.call(c.owner, "POST", "/migrations/preview", businesshttp.MigrationInput{PropertyID: c.property.ID, Family: businesshttp.MigrationGuestHistory, SourceSystem: "legacy-pms", Format: "JSON", Records: []map[string]any{{"source_id": "D"}, {"source_id": "D"}}}, nil)
	if status != 400 {
		t.Fatalf("duplicate source ids in one upload accepted: %d", status)
	}
	created := migrationCreate(c, businesshttp.MigrationGuestHistory, "legacy-pms", records)
	job := created.Job
	if job.Status != "PREVIEW_READY" || created.Validation.Invalid != 4 {
		t.Fatalf("created %+v", created)
	}
	if n := migrationCount(c, `SELECT count(*) FROM migration_errors WHERE job_id=$1 AND phase='VALIDATION'`, job.ID); n != 4 {
		t.Fatalf("validation errors %d", n)
	}
	// Prohibited values are never stored anywhere in the migration records.
	if n := migrationCount(c, `SELECT count(*) FROM migration_records WHERE job_id=$1 AND (payload::text LIKE '%4111%' OR payload::text LIKE '%12345678901%' OR payload ? 'card_number' OR payload ? 'national_id')`, job.ID); n != 0 {
		t.Fatalf("prohibited data persisted in %d rows", n)
	}
	migrationControl(c, job.ID, "commit", businesshttp.MigrationControl{Version: job.Version}, 409)
	job = migrationControl(c, job.ID, "commit", businesshttp.MigrationControl{Version: job.Version, AllowPartial: true}, 200)
	if job.Status != "RUNNING" {
		t.Fatalf("commit %+v", job)
	}
	// Batch 1 commits rows 1-2 and the checkpoint atomically.
	migrationRun(c, 2)
	job = migrationJob(c, job.ID)
	if job.Checkpoint != 2 || job.Outcomes["ACCEPTED"] != 2 || job.Status != "RUNNING" {
		t.Fatalf("after first batch %+v", job)
	}
	// An interrupted run (cancelled worker) commits nothing.
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	_ = c.domain.ProcessMigrationJobs(cancelled, 2)
	if j := migrationJob(c, job.ID); j.Checkpoint != 2 || j.Outcomes["ACCEPTED"] != 2 {
		t.Fatalf("interrupted run changed state %+v", j)
	}
	job = migrationControl(c, job.ID, "pause", businesshttp.MigrationControl{Version: job.Version}, 200)
	migrationRun(c, 10)
	if j := migrationJob(c, job.ID); j.Status != "PAUSED" || j.Checkpoint != 2 {
		t.Fatalf("paused job advanced %+v", j)
	}
	job = migrationControl(c, job.ID, "resume", businesshttp.MigrationControl{Version: job.Version}, 200)
	migrationRun(c, 2)
	migrationRun(c, 50)
	job = migrationJob(c, job.ID)
	if job.Status != "COMPLETED_WITH_ERRORS" || job.Checkpoint != 9 || job.Outcomes["ACCEPTED"] != 5 || job.Outcomes["INVALID"] != 4 {
		t.Fatalf("resumed job %+v", job)
	}
	if n := migrationCount(c, `SELECT count(*) FROM guest_profiles WHERE organisation_id=$1`, org); n != guestsBefore+5 {
		t.Fatalf("guests created %d (resume duplicated or lost rows)", n-guestsBefore)
	}
	if n := migrationCount(c, `SELECT count(*) FROM consents WHERE organisation_id=$1 AND purpose='OPERATIONAL_CONTACT'`, org); n != 5 {
		t.Fatalf("consents %d", n)
	}
	if n := migrationCount(c, `SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND event_type='migration.completed.v1'`, job.ID.String()); n != 1 {
		t.Fatalf("migration.completed.v1 events %d", n)
	}
	rec := migrationReconciliation(c, job.ID)
	if rec.Received != 9 || rec.Accepted != 5 || rec.Invalid != 4 || !rec.Balanced || rec.Ledger != 0 {
		t.Fatalf("reconciliation %+v", rec)
	}
	// Re-import is idempotent: every row is a duplicate of its first import.
	again := migrationCreate(c, businesshttp.MigrationGuestHistory, "legacy-pms", guestRows("G-", 5))
	if again.Validation.Duplicates != 5 || again.Validation.Valid != 0 {
		t.Fatalf("re-import validation %+v", again.Validation)
	}
	migrationControl(c, again.Job.ID, "commit", businesshttp.MigrationControl{Version: again.Job.Version}, 200)
	migrationRun(c, 50)
	if j := migrationJob(c, again.Job.ID); j.Status != "COMPLETED" || j.Outcomes["DUPLICATE"] != 5 {
		t.Fatalf("re-import job %+v", j)
	}
	if n := migrationCount(c, `SELECT count(*) FROM guest_profiles WHERE organisation_id=$1`, org); n != guestsBefore+5 {
		t.Fatal("re-import created duplicate guests")
	}
	// The same source id from a different legacy system is a distinct record.
	other := migrationCreate(c, businesshttp.MigrationGuestHistory, "other-pms", guestRows("G-", 1))
	if other.Validation.Valid != 1 {
		t.Fatalf("other system %+v", other.Validation)
	}
	// Tenant isolation: another organisation cannot see or control the job.
	outsider := c.user()
	c.must(outsider, "GET", "/migrations/"+job.ID.String(), nil, 404)
	c.must(outsider, "GET", "/migrations/"+job.ID.String()+"/records", nil, 404)
	c.must(outsider, "POST", "/migrations/"+job.ID.String()+"/rollback", businesshttp.MigrationControl{Version: job.Version, Reason: "Cross tenant attempt"}, 404)
	if list := commercialData[struct {
		Items []json.RawMessage `json:"items"`
	}](t, c.must(outsider, "GET", "/migrations", nil, 200)); len(list.Items) != 0 {
		t.Fatal("outsider listed another organisation's migrations")
	}
	// Compensating rollback archives the unreferenced imported guests.
	job = migrationJob(c, job.ID)
	rec = commercialData[migrationRecon](t, c.must(c.owner, "POST", "/migrations/"+job.ID.String()+"/rollback", businesshttp.MigrationControl{Version: job.Version, Reason: "Wrong legacy export selected"}, 200))
	if rec.RolledBack != 5 || rec.Blocked != 0 {
		t.Fatalf("rollback %+v", rec)
	}
	if n := migrationCount(c, `SELECT count(*) FROM guest_profiles WHERE organisation_id=$1 AND state='ARCHIVED'`, org); n != 5 {
		t.Fatalf("archived guests %d", n)
	}
	if n := migrationCount(c, `SELECT count(*) FROM audit_events WHERE organisation_id=$1 AND action='MIGRATION_ROLLED_BACK'`, org); n != 1 {
		t.Fatalf("rollback audit %d", n)
	}
	if _, e := c.db.Pool.Exec(t.Context(), `UPDATE migration_errors SET code='X' WHERE job_id=$1`, job.ID); e == nil {
		t.Fatal("migration errors mutable")
	}
}

func TestMigrationHistoryAndFinancialReferencesAreInformationalAndRollbackRespectsReferences(t *testing.T) {
	c := newCommercialHTTP(t)
	org := c.owner.registered.OrganisationID
	g := migrationCreate(c, businesshttp.MigrationGuestHistory, "legacy-pms", guestRows("H-", 1))
	migrationControl(c, g.Job.ID, "commit", businesshttp.MigrationControl{Version: g.Job.Version}, 200)
	migrationRun(c, 50)
	financial := func() [5]int {
		return [5]int{
			migrationCount(c, `SELECT count(*) FROM financial_obligations WHERE organisation_id=$1`, org),
			migrationCount(c, `SELECT count(*) FROM reservations WHERE organisation_id=$1`, org),
			migrationCount(c, `SELECT count(*) FROM reservation_financial_requests WHERE organisation_id=$1`, org),
			migrationCount(c, `SELECT count(*) FROM inventory_holds WHERE organisation_id=$1`, org),
			migrationCount(c, `SELECT count(*) FROM folios WHERE organisation_id=$1`, org),
		}
	}
	before := financial()
	past := time.Now().UTC().AddDate(0, -2, 0)
	stays := migrationCreate(c, businesshttp.MigrationReservationHistory, "legacy-pms", []map[string]any{
		{"source_id": "R-1", "guest_source_id": "H-A", "date_from": past.Format(time.DateOnly), "date_to": past.AddDate(0, 0, 3).Format(time.DateOnly), "status": "COMPLETED", "adults": 2, "reference_amount_minor": 4500000, "currency": "NGN", "channel_reference": "legacy-direct"},
		{"source_id": "R-FUTURE", "date_from": time.Now().UTC().AddDate(0, 0, 10).Format(time.DateOnly), "date_to": time.Now().UTC().AddDate(0, 0, 12).Format(time.DateOnly)},
		{"source_id": "R-NOGUEST", "guest_source_id": "missing", "date_from": past.Format(time.DateOnly), "date_to": past.AddDate(0, 0, 1).Format(time.DateOnly)},
		{"source_id": "R-AMOUNT", "date_from": past.Format(time.DateOnly), "date_to": past.AddDate(0, 0, 1).Format(time.DateOnly), "reference_amount_minor": 100},
	})
	codes := map[string]string{}
	for _, row := range stays.Validation.Rows {
		if len(row.Errors) > 0 {
			codes[row.SourceID] = row.Errors[0].Code
		}
	}
	if codes["R-FUTURE"] != "STAY_NOT_HISTORICAL" || codes["R-NOGUEST"] != "GUEST_SOURCE_NOT_IMPORTED" || codes["R-AMOUNT"] != "AMOUNT_CURRENCY_PAIR_REQUIRED" || stays.Validation.Valid != 1 {
		t.Fatalf("history validation %v %+v", codes, stays.Validation)
	}
	migrationControl(c, stays.Job.ID, "commit", businesshttp.MigrationControl{Version: stays.Job.Version, AllowPartial: true}, 200)
	migrationRun(c, 50)
	folio := migrationCreate(c, businesshttp.MigrationFolioReferences, "legacy-pms", []map[string]any{
		{"source_id": "F-1", "reservation_source_id": "R-1", "kind": "CHARGE", "external_reference": "legacy-folio-77/line-1", "amount_minor": 4500000, "currency": "NGN", "occurred_on": past.Format(time.DateOnly), "description": "Room charges"},
		{"source_id": "F-2", "reservation_source_id": "R-1", "kind": "PAYMENT", "external_reference": "legacy-folio-77/receipt-9", "amount_minor": 4500000, "currency": "NGN", "occurred_on": past.Format(time.DateOnly)},
		{"source_id": "F-BAD", "reservation_source_id": "R-404", "kind": "PAYMENT", "external_reference": "x", "amount_minor": 1, "currency": "NGN", "occurred_on": past.Format(time.DateOnly)},
	})
	migrationControl(c, folio.Job.ID, "commit", businesshttp.MigrationControl{Version: folio.Job.Version, AllowPartial: true}, 200)
	migrationRun(c, 50)
	obligations := migrationCreate(c, businesshttp.MigrationObligationRefs, "legacy-pms", []map[string]any{
		{"source_id": "O-1", "kind": "CORPORATE_AGREEMENT", "counterparty_reference": "acme-travel", "external_reference": "legacy-contract-2025-11", "amount_minor": 120000000, "currency": "NGN", "starts_on": "2025-01-01", "ends_on": "2026-12-31"},
	})
	migrationControl(c, obligations.Job.ID, "commit", businesshttp.MigrationControl{Version: obligations.Job.Version}, 200)
	migrationRun(c, 50)
	// No financial outcome or inventory effect is fabricated from history.
	if after := financial(); after != before {
		t.Fatalf("history import created financial/inventory state %v -> %v", before, after)
	}
	if n := migrationCount(c, `SELECT count(*) FROM migration_history_records WHERE organisation_id=$1 AND financial_authority='INFORMATIONAL_ONLY'`, org); n != 4 {
		t.Fatalf("history records %d", n)
	}
	if n := migrationCount(c, `SELECT count(*) FROM migration_history_records h JOIN guest_profiles g ON g.id=h.guest_id WHERE h.organisation_id=$1 AND h.source_id='R-1'`, org); n != 1 {
		t.Fatal("historical stay not linked to imported guest")
	}
	rec := migrationReconciliation(c, folio.Job.ID)
	if rec.Accepted != 2 || rec.Rejected+rec.Invalid != 1 || rec.Authority != "INFORMATIONAL_ONLY" || rec.Ledger != 0 || len(rec.References) != 2 {
		t.Fatalf("folio reconciliation %+v", rec)
	}
	if _, e := c.db.Pool.Exec(t.Context(), `UPDATE migration_history_records SET reference_amount_minor=1 WHERE organisation_id=$1`, org); e == nil {
		t.Fatal("imported history mutable")
	}
	if _, e := c.db.Pool.Exec(t.Context(), `DELETE FROM migration_history_records WHERE organisation_id=$1`, org); e == nil {
		t.Fatal("imported history deletable outside an audited rollback")
	}
	// Fiscal reporting lists legacy references as informational, and an
	// unfinished financial-history migration blocks the period close.
	period := commercialData[struct {
		ID      ids.ID `json:"id"`
		Version int64  `json:"version"`
	}](t, c.must(c.owner, "POST", "/fiscal-periods", businesshttp.FiscalPeriodCreate{Code: "FY-HIST", StartsOn: past.AddDate(0, 0, -5).Format(time.DateOnly), EndsOn: past.AddDate(0, 0, 5).Format(time.DateOnly), Reason: "Historic fiscal period"}, 201))
	report := commercialData[map[string]any](t, c.must(c.owner, "GET", "/fiscal-periods/"+period.ID.String()+"/currency-report", nil, 200))
	if legacy, _ := report["legacy_financial_history_references"].([]any); len(legacy) != 3 || report["ledger_authority"] != "payment-service" {
		t.Fatalf("fiscal report %v", report)
	}
	pending := migrationCreate(c, businesshttp.MigrationFolioReferences, "legacy-pms", []map[string]any{{"source_id": "F-3", "kind": "CHARGE", "external_reference": "legacy-folio-78", "amount_minor": 10, "currency": "NGN", "occurred_on": past.Format(time.DateOnly)}})
	j := migrationControl(c, pending.Job.ID, "commit", businesshttp.MigrationControl{Version: pending.Job.Version}, 200)
	j = migrationControl(c, pending.Job.ID, "pause", businesshttp.MigrationControl{Version: j.Version}, 200)
	raw := c.must(c.owner, "POST", "/fiscal-periods/"+period.ID.String()+"/close", businesshttp.OpsVersionCommand{Version: period.Version, Reason: "Close historic period"}, 409)
	if !strings.Contains(string(raw), "MIGRATION_RECONCILIATION_PENDING") {
		t.Fatalf("close not blocked %s", raw)
	}
	migrationControl(c, pending.Job.ID, "cancel", businesshttp.MigrationControl{Version: j.Version}, 200)
	c.must(c.owner, "POST", "/fiscal-periods/"+period.ID.String()+"/close", businesshttp.OpsVersionCommand{Version: period.Version, Reason: "Close historic period"}, 200)
	// Rollback removes history only while unreferenced.
	sj := migrationJob(c, stays.Job.ID)
	rec = commercialData[migrationRecon](t, c.must(c.owner, "POST", "/migrations/"+sj.ID.String()+"/rollback", businesshttp.MigrationControl{Version: sj.Version, Reason: "Re-export stays"}, 200))
	if rec.Blocked != 1 || rec.RolledBack != 0 {
		t.Fatalf("referenced history rollback %+v", rec)
	}
	if n := migrationCount(c, `SELECT count(*) FROM migration_errors WHERE job_id=$1 AND phase='ROLLBACK' AND code='HISTORY_RECORD_REFERENCED'`, sj.ID); n != 1 {
		t.Fatalf("rollback block not recorded %d", n)
	}
	fj := migrationJob(c, folio.Job.ID)
	rec = commercialData[migrationRecon](t, c.must(c.owner, "POST", "/migrations/"+fj.ID.String()+"/rollback", businesshttp.MigrationControl{Version: fj.Version, Reason: "Re-export folios"}, 200))
	if rec.RolledBack != 2 || migrationCount(c, `SELECT count(*) FROM migration_history_records WHERE job_id=$1`, fj.ID) != 0 {
		t.Fatalf("folio rollback %+v", rec)
	}
	// After rollback the same folio source records may be imported again.
	re := migrationCreate(c, businesshttp.MigrationFolioReferences, "legacy-pms", []map[string]any{{"source_id": "F-1", "kind": "CHARGE", "external_reference": "legacy-folio-77/line-1", "amount_minor": 4500000, "currency": "NGN", "occurred_on": past.Format(time.DateOnly)}})
	if re.Validation.Valid != 1 {
		t.Fatalf("re-import after rollback %+v", re.Validation)
	}
}

func migrationReservationPolicy(c *commercialHarness, penaltyBPS int64) {
	c.t.Helper()
	in := businesshttp.ReservationPolicyCommand{PropertyID: c.property.ID, Definition: reservations.Policy{AllowedSources: []string{"DIRECT", "LEGACY"}, AllowedGuarantees: []string{"PAY_AT_PROPERTY", "CORPORATE_CREDIT"}, MaxGuaranteeMinor: 10000000, HoldSeconds: 600, CancellationHours: 24, CancellationPenaltyBPS: penaltyBPS, NoShowGraceHours: 2, NoShowRetainNights: 1, CheckInLocal: "14:00", CheckOutLocal: "11:00", PolicyReference: "legacy-migration-policy:v1"}, EffectiveAt: time.Now().UTC().Add(-time.Minute), Reason: "Policy accepting reviewed legacy bookings"}
	op := in
	op.ApprovalID = ids.Nil
	in.ApprovalID = c.approval("COMMERCIAL_RESERVATION_POLICY_CHANGE", "reservations:approve", "", nil, "", map[string]any{"command": op})
	c.must(c.owner, "POST", "/reservation-policies", in, 201)
}

func TestMigrationActiveReservationsUseCanonicalPathFencingApprovalAndRollback(t *testing.T) {
	c := newCommercialHTTP(t)
	org := c.owner.registered.OrganisationID
	migrationReservationPolicy(c, 5000)
	g := migrationCreate(c, businesshttp.MigrationGuestHistory, "legacy-pms", guestRows("A-", 1))
	migrationControl(c, g.Job.ID, "commit", businesshttp.MigrationControl{Version: g.Job.Version}, 200)
	migrationRun(c, 50)
	today := time.Now().UTC().AddDate(0, 0, -3).Format(time.DateOnly)
	row := func(id string, extra map[string]any) map[string]any {
		r := map[string]any{"source_id": id, "product_id": c.product.ID.String(), "date_from": c.dates.DateFrom, "date_to": c.dates.DateTo, "adults": 2, "quantity": 1, "payment_responsibility": "PAY_AT_PROPERTY"}
		for k, v := range extra {
			r[k] = v
		}
		return r
	}
	created := migrationCreate(c, businesshttp.MigrationActiveReservations, "legacy-pms", []map[string]any{
		row("B-1", map[string]any{"guest_source_id": "A-A", "legacy_amount_minor": 19000, "legacy_currency": "NGN"}),
		row("B-2", nil), // same stock: capacity 1, must be rejected at execution
		row("B-PAID", map[string]any{"payment_responsibility": "PLATFORM_COLLECT"}),
		row("B-USD", map[string]any{"legacy_amount_minor": 120, "legacy_currency": "USD"}),
		row("B-PAST", map[string]any{"date_from": today}),
	})
	codes := map[string]string{}
	for _, r := range created.Validation.Rows {
		if len(r.Errors) > 0 {
			codes[r.SourceID] = r.Errors[0].Code
		}
	}
	if created.Validation.Valid != 2 || codes["B-PAID"] != "PAYMENT_RESPONSIBILITY_UNSUPPORTED" || codes["B-USD"] != "CURRENCY_MISMATCH" || codes["B-PAST"] != "ACTIVE_STAY_ALREADY_STARTED" {
		t.Fatalf("active validation %v %+v", codes, created.Validation)
	}
	job := created.Job
	// Live bookings need an independent approval bound to the exact content.
	migrationControl(c, job.ID, "commit", businesshttp.MigrationControl{Version: job.Version, AllowPartial: true}, 403)
	wrong := c.approval("COMMERCIAL_MIGRATION_COMMIT", "reservations:approve", "", nil, "", map[string]any{"migration_job_id": job.ID, "family": businesshttp.MigrationActiveReservations, "records_digest": strings.Repeat("0", 64)})
	migrationControl(c, job.ID, "commit", businesshttp.MigrationControl{Version: job.Version, AllowPartial: true, ApprovalID: wrong}, 403)
	approval := c.approval("COMMERCIAL_MIGRATION_COMMIT", "reservations:approve", "", nil, "", map[string]any{"migration_job_id": job.ID, "family": businesshttp.MigrationActiveReservations, "records_digest": job.RecordsDigest})
	job = migrationControl(c, job.ID, "commit", businesshttp.MigrationControl{Version: job.Version, AllowPartial: true, ApprovalID: approval}, 200)
	migrationRun(c, 50)
	job = migrationJob(c, job.ID)
	if job.Status != "COMPLETED_WITH_ERRORS" || job.Outcomes["ACCEPTED"] != 1 || job.Outcomes["REJECTED"] != 1 {
		t.Fatalf("active job %+v", job)
	}
	var code string
	if e := c.db.Pool.QueryRow(t.Context(), `SELECT error_code FROM migration_records WHERE job_id=$1 AND source_id='B-2'`, job.ID).Scan(&code); e != nil || code == "" {
		t.Fatalf("conflict row code %q %v", code, e)
	}
	days, e := inventory.Calendar(t.Context(), c.db.Pool, org, c.pool.ID, c.dates, c.property.Timezone, "", time.Now(), false)
	if e != nil {
		t.Fatal(e)
	}
	for _, d := range days {
		if d.Committed != 1 || d.Held != 0 || d.Available != 0 {
			t.Fatalf("stock after import (oversell or lost commitment) %+v", d)
		}
	}
	var reservationID ids.ID
	var source, state, financialState, responsibility string
	if e = c.db.Pool.QueryRow(t.Context(), `SELECT target_id FROM migration_records WHERE job_id=$1 AND source_id='B-1'`, job.ID).Scan(&reservationID); e != nil {
		t.Fatal(e)
	}
	if e = c.db.Pool.QueryRow(t.Context(), `SELECT source,state,financial_state,payment_responsibility FROM reservations WHERE id=$1`, reservationID).Scan(&source, &state, &financialState, &responsibility); e != nil {
		t.Fatal(e)
	}
	if source != "LEGACY" || state != "CONFIRMED" || financialState != "APPROVED_GUARANTEE" || responsibility != "PAY_AT_PROPERTY" {
		t.Fatalf("imported reservation %s %s %s %s", source, state, financialState, responsibility)
	}
	if n := migrationCount(c, `SELECT count(*) FROM reservation_guests rg JOIN guest_profiles g ON g.id=rg.guest_id WHERE rg.reservation_id=$1`, reservationID); n != 1 {
		t.Fatal("imported reservation not bound to imported guest")
	}
	if n := migrationCount(c, `SELECT count(*) FROM reservation_financial_requests WHERE organisation_id=$1`, org) + migrationCount(c, `SELECT count(*) FROM financial_obligations WHERE organisation_id=$1`, org); n != 0 {
		t.Fatal("import fabricated a collection or financial obligation")
	}
	rec := migrationReconciliation(c, job.ID)
	if len(rec.Variances) != 1 || rec.Variances[0]["legacy_amount_minor"].(float64) != 19000 || rec.Variances[0]["canonical_amount_minor"].(float64) != 20000 {
		t.Fatalf("price variance %+v", rec.Variances)
	}
	// Guests bound to an imported reservation cannot be rolled back.
	gj := migrationJob(c, g.Job.ID)
	grec := commercialData[migrationRecon](t, c.must(c.owner, "POST", "/migrations/"+gj.ID.String()+"/rollback", businesshttp.MigrationControl{Version: gj.Version, Reason: "Attempt guest rollback"}, 200))
	if grec.Blocked != 1 {
		t.Fatalf("referenced guest rollback %+v", grec)
	}
	// The reservation rollback goes through canonical cancellation.
	rec = commercialData[migrationRecon](t, c.must(c.owner, "POST", "/migrations/"+job.ID.String()+"/rollback", businesshttp.MigrationControl{Version: job.Version, Reason: "Legacy export contained test bookings"}, 200))
	if rec.RolledBack != 1 {
		t.Fatalf("reservation rollback %+v", rec)
	}
	if e = c.db.Pool.QueryRow(t.Context(), `SELECT state FROM reservations WHERE id=$1`, reservationID).Scan(&state); e != nil || state != "CANCELLED" {
		t.Fatalf("rolled back reservation %s %v", state, e)
	}
	days, _ = inventory.Calendar(t.Context(), c.db.Pool, org, c.pool.ID, c.dates, c.property.Timezone, "", time.Now(), false)
	for _, d := range days {
		if d.Committed != 0 || d.Available != 1 {
			t.Fatalf("stock after rollback %+v", d)
		}
	}
	if n := migrationCount(c, `SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND event_type='reservation.cancelled.v1'`, reservationID.String()); n != 1 {
		t.Fatalf("cancellation event %d", n)
	}
}

func TestDisplayCurrencyPolicyFXSnapshotStalenessMismatchAndFiscalReport(t *testing.T) {
	c := newCommercialHTTP(t)
	c.grant(c.approver, "tax:write")
	c.grant(c.approver, "tax:read")
	quote := func(cmd businesshttp.CommercialQuoteCommand, status int) []byte {
		c.t.Helper()
		cmd.ProductID, cmd.DateFrom, cmd.DateTo, cmd.Adults, cmd.Quantity = c.product.ID, c.dates.DateFrom, c.dates.DateTo, 2, 1
		return c.must(c.owner, "POST", "/rate-quotes", cmd, status)
	}
	expectCode := func(raw []byte, code string) {
		c.t.Helper()
		if !strings.Contains(string(raw), code) {
			c.t.Fatalf("want %s got %s", code, raw)
		}
	}
	expectCode(quote(businesshttp.CommercialQuoteCommand{DisplayCurrency: "USD"}, 422), "DISPLAY_CURRENCY_NOT_PERMITTED")
	expectCode(quote(businesshttp.CommercialQuoteCommand{Currency: "USD"}, 422), "CURRENCY_MISMATCH")
	quote(businesshttp.CommercialQuoteCommand{Currency: "NGN"}, 201)
	// Currency policy changes require the existing independent approval.
	policy := businesshttp.CommercialCurrencyCommand{PropertyID: c.property.ID, Currency: "NGN", PrecisionDigits: 2, Rounding: "HALF_AWAY_FROM_ZERO", SourceReference: "finance-policy:fx-display-v1", Reason: "Permit USD and KWD display", DisplayCurrencies: []string{"USD", "KWD", "JPY"}}
	c.must(c.owner, "PUT", "/currency-policy", policy, 403)
	forged := policy
	forged.DisplayCurrencies = []string{"USD"}
	forged.ApprovalID = c.approval("COMMERCIAL_CURRENCY_POLICY_CHANGE", "pricing:approve", "", nil, "", map[string]any{"property_id": c.property.ID, "command": forged})
	tampered := policy
	tampered.ApprovalID = forged.ApprovalID
	c.must(c.owner, "PUT", "/currency-policy", tampered, 403)
	bad := policy
	bad.DisplayCurrencies = []string{"NGN"}
	c.must(c.owner, "PUT", "/currency-policy", bad, 400)
	policy.ApprovalID = c.approval("COMMERCIAL_CURRENCY_POLICY_CHANGE", "pricing:approve", "", nil, "", map[string]any{"property_id": c.property.ID, "command": policy})
	saved := commercialData[businesshttp.CommercialCurrencyPolicy](t, c.must(c.owner, "PUT", "/currency-policy", policy, 200))
	if saved.DisplayFallback != "REJECT" || saved.DisplayRounding != "HALF_EVEN" || len(saved.DisplayCurrencies) != 3 {
		t.Fatalf("policy %+v", saved)
	}
	// Annex D.37: the committed policy version is announced as
	// fiscal.policy.updated.v1 on the Business namespace, atomically.
	var fiscalSubject, fiscalOperation string
	if e := c.db.Pool.QueryRow(t.Context(), `SELECT subject,payload->>'operation' FROM outbox_events WHERE event_type='fiscal.policy.updated.v1' AND aggregate_id=$1 ORDER BY occurred_at DESC LIMIT 1`, saved.ID).Scan(&fiscalSubject, &fiscalOperation); e != nil {
		t.Fatalf("fiscal.policy.updated.v1 not committed: %v", e)
	}
	if fiscalSubject != "realestate.business.fiscal.policy.updated.v1" || fiscalOperation != "CURRENCY_POLICY_SET" {
		t.Fatalf("fiscal policy event %s %s", fiscalSubject, fiscalOperation)
	}
	expectCode(quote(businesshttp.CommercialQuoteCommand{DisplayCurrency: "USD"}, 422), "FX_RATE_UNAVAILABLE")
	expectCode(quote(businesshttp.CommercialQuoteCommand{DisplayCurrency: "EUR"}, 422), "DISPLAY_CURRENCY_NOT_PERMITTED")
	asOf := time.Now().UTC().Add(-time.Hour)
	ends := asOf.Add(48 * time.Hour)
	rate := func(pair, value, source string) businesshttp.OpsRecord {
		c.t.Helper()
		r := opsRec(c, c.owner, "POST", "/fx-rates", businesshttp.OpsRecordCreate{Kind: "DISPLAY", Title: "NGN/" + pair + " display", StartsAt: &asOf, EndsAt: &ends, Attributes: map[string]any{"base_currency": "NGN", "quote_currency": pair, "rate": value, "source_reference": source}, Reason: "Sourced display rate"}, 201)
		return opsMove(c, c.approver, "/fx-rates", r, businesshttp.OpsRecordTransition{Action: "ACTIVATE"}, 200)
	}
	// A recorded but unactivated rate is never used.
	opsRec(c, c.owner, "POST", "/fx-rates", businesshttp.OpsRecordCreate{Kind: "DISPLAY", Title: "NGN/USD unactivated", StartsAt: &asOf, EndsAt: &ends, Attributes: map[string]any{"base_currency": "NGN", "quote_currency": "USD", "rate": "1", "source_reference": "draft:rate"}, Reason: "Draft"}, 201)
	expectCode(quote(businesshttp.CommercialQuoteCommand{DisplayCurrency: "USD"}, 422), "FX_RATE_UNAVAILABLE")
	usd := rate("USD", "0.000645", "cbn:2026-11-26")
	rate("KWD", "0.0002", "cbn:2026-11-26")
	rate("JPY", "0.0975", "cbn:2026-11-26")
	q := commercialData[revenue.QuoteSnapshot](t, quote(businesshttp.CommercialQuoteCommand{DisplayCurrency: "USD"}, 201))
	d := q.DisplayConversion
	if d == nil || q.Currency != "NGN" || q.AmountMinor != 20000 || d.TransactionAmountMinor != q.AmountMinor || d.TransactionCurrency != "NGN" || d.DisplayCurrency != "USD" || d.RateID != usd.ID || d.Rate != "0.000645" || d.SourceReference != "cbn:2026-11-26" || d.Rounding != "HALF_EVEN" || d.Basis != revenue.DisplayBasis || d.DisplayPrecision != 2 {
		t.Fatalf("display conversion %+v %+v", q, d)
	}
	// 20000 kobo = 200 NGN -> 0.129 USD = 12.9 cents -> 13 (half-even).
	want, _ := revenue.ConvertMinor(q.AmountMinor, "NGN", "USD", "0.000645", revenue.RoundHalfEven)
	if d.AmountMinor != want || want != 13 || len(d.Components) != len(q.Components) {
		t.Fatalf("display amount %d want %d", d.AmountMinor, want)
	}
	if q.ExpiresAt.After(d.ExpiresAt) {
		t.Fatal("quote outlives its display rate")
	}
	kwd := commercialData[revenue.QuoteSnapshot](t, quote(businesshttp.CommercialQuoteCommand{DisplayCurrency: "KWD"}, 201))
	jpy := commercialData[revenue.QuoteSnapshot](t, quote(businesshttp.CommercialQuoteCommand{DisplayCurrency: "JPY"}, 201))
	if kwd.DisplayConversion.AmountMinor != 40 || kwd.DisplayConversion.DisplayPrecision != 3 || jpy.DisplayConversion.AmountMinor != 20 || jpy.DisplayConversion.DisplayPrecision != 0 {
		t.Fatalf("3dp/0dp display %+v %+v", kwd.DisplayConversion, jpy.DisplayConversion)
	}
	// Accept a reservation on the display quote; its snapshot is immutable.
	reservationPolicyFixture(c, false)
	in := reservations.Create{PropertyID: c.property.ID, Source: "DIRECT", SourceReference: "direct-booker:fx", State: "HOLD", PaymentResponsibility: "PAY_AT_PROPERTY", Reason: "Accept the display-converted quote", Rooms: []reservations.RoomCommand{{ProductID: c.product.ID, ProductVersion: c.product.Version, PoolVersion: c.pool.Version, QuoteID: q.QuoteID, DateFrom: q.DateFrom, DateTo: q.DateTo, Quantity: 1}}, Guests: []reservations.GuestCommand{{SourceKind: "DIRECT", SourceReference: "business-guest:fx", IsPrimary: true}}}
	op := in
	in.GuaranteeApprovalID = c.approval("COMMERCIAL_RESERVATION_GUARANTEE", "reservations:approve", "", &q.AmountMinor, q.Currency, map[string]any{"command": op})
	detail := commercialData[reservations.Detail](t, c.must(c.owner, "POST", "/reservations", in, 201))
	if detail.Reservation.AmountMinor != 20000 || detail.Reservation.Currency != "NGN" || detail.Rooms[0].Snapshot.DisplayConversion == nil {
		t.Fatalf("settlement amount/currency changed or display snapshot missing %+v", detail.Reservation)
	}
	rate("USD", "0.0007", "cbn:2026-11-26T12")
	if opsState(c, "fx_rate_refs", usd.ID) != "SUPERSEDED" {
		t.Fatal("previous display rate not superseded")
	}
	// Release the stock (the accepted snapshot is retained) to quote again.
	c.must(c.owner, "POST", "/reservations/"+detail.Reservation.ID.String()+"/cancel", reservations.Command{Version: detail.Reservation.Version, Reason: "Guest cancelled before arrival"}, 200)
	fresh := commercialData[revenue.QuoteSnapshot](t, quote(businesshttp.CommercialQuoteCommand{DisplayCurrency: "USD"}, 201))
	if fresh.DisplayConversion.AmountMinor != 14 || fresh.AmountMinor != 20000 {
		t.Fatalf("new rate quote %+v", fresh.DisplayConversion)
	}
	accepted := commercialData[reservations.Detail](t, c.must(c.owner, "GET", "/reservations/"+detail.Reservation.ID.String(), nil, 200))
	if s := accepted.Rooms[0].Snapshot.DisplayConversion; s == nil || s.AmountMinor != 13 || s.RateID != usd.ID || s.Rate != "0.000645" {
		t.Fatalf("accepted snapshot changed %+v", s)
	}
	var snapAmount int64
	var snapRate string
	if e := c.db.Pool.QueryRow(t.Context(), `SELECT display_amount_minor,rate FROM reservation_display_conversions WHERE reservation_id=$1`, detail.Reservation.ID).Scan(&snapAmount, &snapRate); e != nil || snapAmount != 13 || snapRate != "0.000645" {
		t.Fatalf("display conversion row %d %s %v", snapAmount, snapRate, e)
	}
	if _, e := c.db.Pool.Exec(t.Context(), `UPDATE reservation_display_conversions SET display_amount_minor=1 WHERE reservation_id=$1`, detail.Reservation.ID); e == nil {
		t.Fatal("display snapshot mutable")
	}
	// Stale rate: rejected under REJECT; transaction-currency fallback only
	// after an approved policy change. A rate is never invented.
	var latest ids.ID
	if e := c.db.Pool.QueryRow(t.Context(), `SELECT id FROM fx_rate_refs WHERE organisation_id=$1 AND kind='DISPLAY' AND state='ACTIVE' AND attributes->>'quote_currency'='USD'`, c.owner.registered.OrganisationID).Scan(&latest); e != nil {
		t.Fatal(e)
	}
	opsExpire(c, "fx_rate_refs", latest, "ends_at")
	expectCode(quote(businesshttp.CommercialQuoteCommand{DisplayCurrency: "USD"}, 422), "FX_RATE_UNAVAILABLE")
	fallback := policy
	fallback.ApprovalID = ids.Nil
	fallback.Version = saved.Version
	fallback.DisplayFallback = "TRANSACTION_CURRENCY"
	fallback.Reason = "Fall back to transaction currency"
	fallback.ApprovalID = c.approval("COMMERCIAL_CURRENCY_POLICY_CHANGE", "pricing:approve", "", nil, "", map[string]any{"property_id": c.property.ID, "command": fallback})
	c.must(c.owner, "PUT", "/currency-policy", fallback, 200)
	fb := commercialData[revenue.QuoteSnapshot](t, quote(businesshttp.CommercialQuoteCommand{DisplayCurrency: "USD"}, 201))
	if fb.DisplayConversion != nil || fb.DisplayFallback != revenue.DisplayFallbackTransactionCurrency || fb.AmountMinor != 20000 || fb.Currency != "NGN" {
		t.Fatalf("fallback quote %+v", fb)
	}
	// Fiscal report: transaction-currency totals plus snapshotted display.
	today := time.Now().UTC()
	period := commercialData[struct {
		ID ids.ID `json:"id"`
	}](t, c.must(c.owner, "POST", "/fiscal-periods", businesshttp.FiscalPeriodCreate{Code: "FY-NOW", StartsOn: today.AddDate(0, 0, -1).Format(time.DateOnly), EndsOn: today.AddDate(0, 0, 1).Format(time.DateOnly), Reason: "Current fiscal period"}, 201))
	report := commercialData[map[string]any](t, c.must(c.owner, "GET", "/fiscal-periods/"+period.ID.String()+"/currency-report", nil, 200))
	acceptedRows, _ := report["accepted_by_transaction_currency"].([]any)
	displayRows, _ := report["display_conversions"].([]any)
	if len(acceptedRows) != 1 || len(displayRows) != 1 {
		t.Fatalf("fiscal currency report %v", report)
	}
	a, dr := acceptedRows[0].(map[string]any), displayRows[0].(map[string]any)
	if a["transaction_currency"] != "NGN" || a["amount_minor"].(float64) != 20000 || dr["display_currency"] != "USD" || dr["display_amount_minor"].(float64) != 13 || dr["transaction_amount_minor"].(float64) != 20000 {
		t.Fatalf("fiscal report rows %v %v", a, dr)
	}
}

// Tax is computed in the transaction currency first; display converts the
// resulting exact totals, so display can never diverge from settlement tax.
func TestDisplayConversionAppliesAfterTransactionCurrencyTax(t *testing.T) {
	policy := revenue.TaxPolicy{DisplayMode: "EXCLUSIVE", FiscalReference: "fixture-vat", PolicyVersion: 1, Taxes: []revenue.TaxComponent{{Code: "VAT", BasisPoints: 750}}, Fees: []revenue.FeeComponent{}}
	base, _ := money.New(20001, "NGN")
	total, components, err := policy.Apply(base, 1)
	if err != nil {
		t.Fatal(err)
	}
	tax := int64(0)
	for _, c := range components {
		tax += c.AmountMinor
	}
	if total.AmountMinor != base.AmountMinor+tax || total.Currency.String() != "NGN" {
		t.Fatalf("transaction tax %d + %d != %d", base.AmountMinor, tax, total.AmountMinor)
	}
	display, err := revenue.ConvertMinor(total.AmountMinor, "NGN", "USD", "0.000645", revenue.RoundHalfEven)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := revenue.ConvertMinor(total.AmountMinor, "NGN", "USD", "0.000645", revenue.RoundHalfEven)
	if display != again || display != 14 { // 215.01 NGN * 0.000645 = 0.13868 USD
		t.Fatalf("display after tax %d", display)
	}
}

type fixedRepresentativeAuthority struct{ expires time.Time }

func (f fixedRepresentativeAuthority) Representative(_ context.Context, org, account, verificationCase ids.ID) (verification.RepresentativeAssertion, error) {
	return verification.RepresentativeAssertion{OrganisationID: org, AccountID: account, CaseID: verificationCase, Verified: true, ExpiresAt: f.expires}, nil
}

func TestBusinessChangesApplyRepresentativeRecordContinuityAndClosureFinancialHolds(t *testing.T) {
	a := newAnnexD(t)
	c := a.commercialHarness
	org := c.owner.registered.OrganisationID
	successor := c.approver.registered.AccountID
	caseID := ids.New()
	c.must(c.owner, "POST", "/business-changes", businesshttp.OpsRecordCreate{Kind: "REPRESENTATIVE_CHANGE", Title: "New representative", Attributes: map[string]any{"new_representative_reference": "board-resolution-12"}, Reason: "Missing account"}, 400)
	ch := opsRec(c, c.owner, "POST", "/business-changes", businesshttp.OpsRecordCreate{Kind: "REPRESENTATIVE_CHANGE", Title: "New representative", Attributes: map[string]any{"new_representative_reference": "board-resolution-12", "new_representative_account_id": successor.String(), "verification_case_id": caseID.String()}, Reason: "Board resolution"}, 201)
	ch = opsMove(c, c.owner, "/business-changes", ch, businesshttp.OpsRecordTransition{Action: "SUBMIT", EvidenceRefs: evidence()}, 200)
	ch = opsMove(c, c.owner, "/business-changes", ch, businesshttp.OpsRecordTransition{Action: "RECORD_VERIFICATION", ExternalReference: "verification:rep-case-1"}, 200)
	ap := c.approvalAt("COMMERCIAL_ORGANISATION_CHANGE", "organisation:verify", "", nil, "", map[string]any{"domain": "organisation_change_case", "record_id": ch.ID, "action": "APPROVE", "version": ch.Version}, "COMPANY", org)
	ch = opsMove(c, c.owner, "/business-changes", ch, businesshttp.OpsRecordTransition{Action: "APPROVE", ApprovalID: ap}, 200)
	// Without a Verification representative authority the change is not
	// applied (no claim of an external legal operation).
	opsMove(c, c.owner, "/business-changes", ch, businesshttp.OpsRecordTransition{Action: "APPLY"}, 503)
	c.domain.RepresentativeAuthority = fixedRepresentativeAuthority{expires: time.Now().Add(time.Hour)}
	ch = opsMove(c, c.owner, "/business-changes", ch, businesshttp.OpsRecordTransition{Action: "APPLY"}, 200)
	var representative ids.ID
	if e := c.db.Pool.QueryRow(t.Context(), `SELECT representative_account_id FROM organisations WHERE id=$1`, org).Scan(&representative); e != nil || representative != successor {
		t.Fatalf("representative not applied %v %v", representative, e)
	}
	var previous, applied string
	if e := c.db.Pool.QueryRow(t.Context(), `SELECT previous_value,new_value FROM organisation_identity_history WHERE organisation_id=$1 AND change_case_id=$2`, org, ch.ID).Scan(&previous, &applied); e != nil || previous != c.owner.registered.AccountID.String() || applied != successor.String() {
		t.Fatalf("identity history %q %q %v", previous, applied, e)
	}
	// Merger: verified continuity record with the open-commitment snapshot.
	m := opsRec(c, c.owner, "POST", "/business-changes", businesshttp.OpsRecordCreate{Kind: "MERGER", Title: "Merger with Lagos Stays", Attributes: map[string]any{"counterparty_organisation_reference": "rc:1234567", "continuity_role": "SURVIVING_ENTITY"}, Reason: "Merger"}, 201)
	m = opsMove(c, c.owner, "/business-changes", m, businesshttp.OpsRecordTransition{Action: "SUBMIT", EvidenceRefs: evidence()}, 200)
	m = opsMove(c, c.owner, "/business-changes", m, businesshttp.OpsRecordTransition{Action: "RECORD_VERIFICATION", ExternalReference: "verification:merger-1"}, 200)
	mp := c.approvalAt("COMMERCIAL_ORGANISATION_CHANGE", "organisation:verify", "", nil, "", map[string]any{"domain": "organisation_change_case", "record_id": m.ID, "action": "APPROVE", "version": m.Version}, "COMPANY", org)
	m = opsMove(c, c.owner, "/business-changes", m, businesshttp.OpsRecordTransition{Action: "APPROVE", ApprovalID: mp}, 200)
	opsMove(c, c.owner, "/business-changes", m, businesshttp.OpsRecordTransition{Action: "APPLY"}, 200)
	var continuity map[string]any
	var rawContinuity []byte
	if e := c.db.Pool.QueryRow(t.Context(), `SELECT continuity FROM organisation_identity_history WHERE organisation_id=$1 AND change_case_id=$2 AND counterparty_organisation_reference='rc:1234567'`, org, m.ID).Scan(&rawContinuity); e != nil {
		t.Fatal(e)
	}
	_ = json.Unmarshal(rawContinuity, &continuity)
	if continuity["continuity_role"] != "SURVIVING_ENTITY" || continuity["records_retained_under_organisation_id"] != org.String() {
		t.Fatalf("continuity %v", continuity)
	}
	if _, e := c.db.Pool.Exec(t.Context(), `UPDATE organisation_identity_history SET new_value='x' WHERE organisation_id=$1`, org); e == nil {
		t.Fatal("identity continuity history mutable")
	}
	// Closure is blocked by an open financial exception (financial hold).
	if _, e := c.db.Pool.Exec(t.Context(), `INSERT INTO financial_exception_cases(id,organisation_id,kind,source_type,source_id,created_by) VALUES($1,$2,'PAYMENT_UNKNOWN','FINANCIAL_OBLIGATION',$3,$4)`, ids.New(), org, ids.New(), c.owner.registered.AccountID); e != nil {
		t.Fatal(e)
	}
	cl := opsRec(c, c.owner, "POST", "/closure-cases", businesshttp.OpsRecordCreate{Kind: "VOLUNTARY_CLOSURE", Title: "Wind down", Reason: "Owners retiring"}, 201)
	cl = opsMove(c, c.owner, "/closure-cases", cl, businesshttp.OpsRecordTransition{Action: "START_REVIEW"}, 200)
	clApproval := c.approvalAt("COMMERCIAL_BUSINESS_CLOSURE", "organisation:verify", "", nil, "", map[string]any{"domain": "closure_case", "record_id": cl.ID, "action": "APPROVE", "version": cl.Version}, "COMPANY", org)
	raw := c.must(c.owner, "POST", "/closure-cases/"+cl.ID.String()+"/transitions", businesshttp.OpsRecordTransition{Version: cl.Version, Action: "APPROVE", ApprovalID: clApproval, Reason: "Approve closure"}, 409)
	if !strings.Contains(string(raw), "CLOSURE_BLOCKED_FINANCIAL_HOLD") {
		t.Fatalf("closure not blocked by financial hold %s", raw)
	}
}
