package businesshttp

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/crm"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// Annex D.25 assisted legacy migration. Provider-neutral JSON/CSV import of
// guest/customer history, historical stays, active/future reservations,
// folio/financial-history REFERENCES and obligation/contract references.
//
// Lifecycle: preview (dry run, no writes) -> create (validated, PREVIEW_READY)
// -> commit (RUNNING) -> leased worker batches with a durable checkpoint ->
// COMPLETED/COMPLETED_WITH_ERRORS (+ migration.completed.v1), with pause,
// resume, cancel and a compensating rollback.
//
// Boundaries: data is minimised (payment-card data and government ID numbers
// are rejected and never stored); active reservations are created only
// through the canonical reservation path with inventory fencing and are never
// marked paid; historical stays never touch inventory; financial history is
// stored only as informational references, never as ledger postings,
// collections, refunds or settlement outcomes (Payment Service owns those).

const (
	MigrationGuestHistory       = "GUEST_HISTORY"
	MigrationReservationHistory = "RESERVATION_HISTORY"
	MigrationActiveReservations = "ACTIVE_RESERVATIONS"
	MigrationFolioReferences    = "FOLIO_HISTORY_REFERENCES"
	MigrationObligationRefs     = "OBLIGATION_REFERENCES"
)

var (
	migrationFamilies = []string{MigrationGuestHistory, MigrationReservationHistory, MigrationActiveReservations, MigrationFolioReferences, MigrationObligationRefs}
	migrationFields   = map[string][]string{
		MigrationGuestHistory:       {"source_id", "display_name", "language", "lawful_basis_reference", "consent_purposes", "consent_evidence_reference", "consent_captured_at"},
		MigrationReservationHistory: {"source_id", "guest_source_id", "product_id", "date_from", "date_to", "status", "adults", "children", "reference_amount_minor", "currency", "channel_reference"},
		MigrationActiveReservations: {"source_id", "guest_source_id", "product_id", "date_from", "date_to", "adults", "children", "quantity", "payment_responsibility", "legacy_amount_minor", "legacy_currency"},
		MigrationFolioReferences:    {"source_id", "reservation_source_id", "kind", "external_reference", "amount_minor", "currency", "occurred_on", "description"},
		MigrationObligationRefs:     {"source_id", "kind", "counterparty_reference", "external_reference", "amount_minor", "currency", "starts_on", "ends_on", "description"},
	}
	migrationCapability = map[string]string{MigrationGuestHistory: "guests:write", MigrationReservationHistory: "reservations:write", MigrationActiveReservations: "reservations:write", MigrationFolioReferences: "folios:write", MigrationObligationRefs: "finance:write"}
	migrationSourceSys  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{1,63}$`)
	migrationCode       = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,79}$`)
	// Normalised field names that indicate payment-card data or government
	// identity numbers. Such fields are rejected and their values discarded.
	prohibitedCard      = []string{"cardnumber", "creditcard", "debitcard", "cardholder", "cardexpiry", "expirydate", "cvv", "cvc", "securitycode", "primaryaccountnumber"}
	prohibitedID        = []string{"passport", "nationalid", "governmentid", "socialsecurity", "driverslicen", "driverlicen", "idnumber", "idcard", "identitynumber", "identitydocument"}
	prohibitedCardExact = []string{"pan", "card", "iban", "bankaccount", "accountnumber"}
	prohibitedIDExact   = []string{"nin", "bvn", "ssn", "taxid", "tin", "vin"}
)

type MigrationInput struct {
	PropertyID   ids.ID           `json:"property_id"`
	Family       string           `json:"family"`
	SourceSystem string           `json:"source_system"`
	Format       string           `json:"format"`
	Records      []map[string]any `json:"records,omitempty"`
	CSV          string           `json:"csv,omitempty"`
}
type MigrationControl struct {
	Version      int64  `json:"version"`
	AllowPartial bool   `json:"allow_partial,omitempty"`
	ApprovalID   ids.ID `json:"approval_id,omitempty"`
	Reason       string `json:"reason"`
}
type MigrationIssue struct {
	Code  string `json:"code"`
	Field string `json:"field,omitempty"`
}
type MigrationRowReport struct {
	RowNumber        int              `json:"row_number"`
	SourceID         string           `json:"source_id"`
	Status           string           `json:"status"`
	Errors           []MigrationIssue `json:"errors"`
	ExistingTargetID *ids.ID          `json:"existing_target_id,omitempty"`
}
type MigrationPreview struct {
	DryRun        bool                 `json:"dry_run"`
	PropertyID    ids.ID               `json:"property_id"`
	Family        string               `json:"family"`
	SourceSystem  string               `json:"source_system"`
	RecordCount   int                  `json:"record_count"`
	Valid         int                  `json:"valid"`
	Invalid       int                  `json:"invalid"`
	Duplicates    int                  `json:"duplicates"`
	RecordsDigest string               `json:"records_digest"`
	RollbackPlan  string               `json:"rollback_plan"`
	Rows          []MigrationRowReport `json:"rows"`
}

type migrationJob struct {
	id, org, property, actor, member, session ids.ID
	family, system, status                    string
	checkpoint, count                         int
	version                                   int64
	allowPartial                              bool
	approval                                  *ids.ID
	digest                                    string
}

type migrationRow struct {
	number   int
	sourceID string
	payload  map[string]any
	status   string
	issues   []MigrationIssue
	existing *ids.ID
}

func (h *Handler) registerMigrations(r chi.Router) {
	r.Post("/migrations/preview", h.migrationPreview)
	r.Post("/migrations", h.migrationCreate)
	r.Get("/migrations", h.migrationList)
	r.Get("/migrations/{id}", h.migrationGet)
	r.Get("/migrations/{id}/records", h.migrationRecords)
	r.Get("/migrations/{id}/errors", h.migrationErrors)
	r.Get("/migrations/{id}/reconciliation", h.migrationReconciliationGet)
	r.Post("/migrations/{id}/commit", h.migrationCommit)
	r.Post("/migrations/{id}/pause", h.migrationPause)
	r.Post("/migrations/{id}/resume", h.migrationResume)
	r.Post("/migrations/{id}/cancel", h.migrationCancel)
	r.Post("/migrations/{id}/rollback", h.migrationRollback)
}

func migrationRollbackPlan(family string) string {
	switch family {
	case MigrationGuestHistory:
		return "Guests created by this job are archived and their legacy identity link revoked, only while unchanged and unreferenced by any reservation or history record. CRM history is retained."
	case MigrationActiveReservations:
		return "Reservations created by this job are cancelled through the canonical cancellation path (stock released, reason recorded) only while unchanged since import and outside the cancellation-penalty window; otherwise the row is ROLLBACK_BLOCKED for an operational decision."
	}
	return "Read-only history records created by this job are removed only while no other record references them; referenced rows are ROLLBACK_BLOCKED."
}

// normalisedKey lower-cases and strips separators for prohibited-data checks.
func normalisedKey(k string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(k) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
func prohibitedField(k string) string {
	n := normalisedKey(k)
	if slices.Contains(prohibitedCardExact, n) {
		return "PROHIBITED_PAYMENT_CARD_DATA"
	}
	if slices.Contains(prohibitedIDExact, n) {
		return "PROHIBITED_GOVERNMENT_ID"
	}
	for _, p := range prohibitedCard {
		if strings.Contains(n, p) {
			return "PROHIBITED_PAYMENT_CARD_DATA"
		}
	}
	for _, p := range prohibitedID {
		if strings.Contains(n, p) {
			return "PROHIBITED_GOVERNMENT_ID"
		}
	}
	return ""
}

// cardLike reports a 13-19 digit Luhn-valid number (separators allowed).
func cardLike(v string) bool {
	digits := make([]int, 0, 19)
	for _, r := range v {
		switch {
		case r >= '0' && r <= '9':
			digits = append(digits, int(r-'0'))
		case r == ' ' || r == '-':
		default:
			if len(digits) >= 13 && len(digits) <= 19 && luhn(digits) {
				return true
			}
			digits = digits[:0]
		}
	}
	return len(digits) >= 13 && len(digits) <= 19 && luhn(digits)
}
func luhn(d []int) bool {
	sum := 0
	for i := range d {
		v := d[len(d)-1-i]
		if i%2 == 1 {
			v *= 2
			if v > 9 {
				v -= 9
			}
		}
		sum += v
	}
	return sum%10 == 0
}

func migrationString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10), true
		}
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(x), true
	case nil:
		return "", true
	}
	return "", false
}

// parseMigrationRows bounds the upload and turns CSV into the same keyed rows
// as JSON. No URL/file fetching or arbitrary decoders.
func parseMigrationRows(in MigrationInput) ([]map[string]any, error) {
	if in.PropertyID.ValidateV7() != nil || !slices.Contains(migrationFamilies, in.Family) || !migrationSourceSys.MatchString(in.SourceSystem) {
		return nil, apperrors.InvalidRequest("A property, supported import family and source system identifier are required.")
	}
	rows := in.Records
	switch in.Format {
	case "JSON":
		if in.CSV != "" {
			return nil, apperrors.InvalidRequest("Choose one bounded import format.")
		}
	case "CSV":
		if len(in.Records) > 0 || len(in.CSV) > 1<<20 {
			return nil, apperrors.InvalidRequest("CSV exceeds the bounded input contract.")
		}
		reader := csv.NewReader(strings.NewReader(in.CSV))
		header, err := reader.Read()
		if err != nil {
			return nil, apperrors.InvalidRequest("Invalid CSV header.")
		}
		seen := map[string]bool{}
		for _, key := range header {
			if code := prohibitedField(key); code != "" {
				return nil, apperrors.Invalid(code, "Payment-card data and government identity numbers are never imported; remove the column.")
			}
			if !slices.Contains(migrationFields[in.Family], key) || seen[key] {
				return nil, apperrors.Invalid("UNKNOWN_COLUMN", "Unknown or repeated CSV column: only the minimal documented fields are imported.")
			}
			seen[key] = true
		}
		if !seen["source_id"] {
			return nil, apperrors.InvalidRequest("A source_id column is required.")
		}
		for {
			record, err := reader.Read()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil || len(rows) >= 1000 {
				return nil, apperrors.InvalidRequest("Invalid CSV record or excessive row count.")
			}
			row := map[string]any{}
			for i, key := range header {
				if record[i] == "" {
					continue
				}
				if key == "consent_purposes" {
					list := []any{}
					for _, p := range strings.Split(record[i], "|") {
						list = append(list, p)
					}
					row[key] = list
					continue
				}
				row[key] = record[i]
			}
			rows = append(rows, row)
		}
	default:
		return nil, apperrors.InvalidRequest("Use JSON or CSV, without file URLs or arbitrary decoders.")
	}
	if len(rows) < 1 || len(rows) > 1000 {
		return nil, apperrors.InvalidRequest("Migrations require one to one thousand records.")
	}
	seen := map[string]bool{}
	for _, row := range rows {
		id, ok := migrationString(row["source_id"])
		id = strings.TrimSpace(id)
		if !ok || id == "" || len(id) > 200 || strings.ContainsRune(id, 0) || seen[id] {
			return nil, apperrors.Invalid("SOURCE_ID_INVALID", "Every row needs a unique, stable, bounded source_id.")
		}
		seen[id] = true
	}
	return rows, nil
}

func migrationDigest(in MigrationInput, rows []migrationRow) string {
	payloads := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		payloads = append(payloads, r.payload)
	}
	raw, _ := json.Marshal(map[string]any{"family": in.Family, "source_system": in.SourceSystem, "property_id": in.PropertyID, "rows": payloads})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// rowReader validates presence, type and bounds of one field.
type rowReader struct {
	raw     map[string]any
	payload map[string]any
	issues  []MigrationIssue
}

func (r *rowReader) fail(code, field string) {
	r.issues = append(r.issues, MigrationIssue{Code: code, Field: field})
}
func (r *rowReader) text(field string, min, max int, required bool) string {
	v, present := r.raw[field]
	s, ok := migrationString(v)
	s = strings.TrimSpace(s)
	if !present || s == "" {
		if required {
			r.fail("FIELD_REQUIRED", field)
		}
		return ""
	}
	if !ok || len(s) < min || len(s) > max || strings.ContainsRune(s, 0) {
		r.fail("FIELD_INVALID", field)
		return ""
	}
	if cardLike(s) {
		r.fail("PROHIBITED_PAYMENT_CARD_DATA", field)
		return ""
	}
	r.payload[field] = s
	return s
}
func (r *rowReader) integer(field string, min, max int64, required bool, def int64) (int64, bool) {
	v, present := r.raw[field]
	if !present || v == nil || v == "" {
		if required {
			r.fail("FIELD_REQUIRED", field)
			return 0, false
		}
		if def >= 0 {
			r.payload[field] = def
		}
		return def, def >= 0
	}
	var n int64
	switch x := v.(type) {
	case float64:
		if x != math.Trunc(x) || math.Abs(x) > 1e15 {
			r.fail("FIELD_INVALID", field)
			return 0, false
		}
		n = int64(x)
	case string:
		p, e := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		if e != nil {
			r.fail("FIELD_INVALID", field)
			return 0, false
		}
		n = p
	default:
		r.fail("FIELD_INVALID", field)
		return 0, false
	}
	if n < min || n > max {
		r.fail("FIELD_OUT_OF_RANGE", field)
		return 0, false
	}
	r.payload[field] = n
	return n, true
}
func (r *rowReader) date(field string, required bool) string {
	s := r.text(field, 10, 10, required)
	if s == "" {
		return ""
	}
	if v, e := time.Parse(time.DateOnly, s); e != nil || v.Format(time.DateOnly) != s {
		delete(r.payload, field)
		r.fail("FIELD_INVALID", field)
		return ""
	}
	return s
}
func (r *rowReader) enum(field string, allowed []string, required bool, def string) string {
	s := r.text(field, 1, 40, required && def == "")
	if s == "" {
		if def != "" {
			r.payload[field] = def
		}
		return def
	}
	if !slices.Contains(allowed, s) {
		delete(r.payload, field)
		r.fail("FIELD_INVALID", field)
		return ""
	}
	return s
}
func (r *rowReader) currency(field string, required bool) string {
	s := r.text(field, 3, 3, required)
	if s == "" {
		return ""
	}
	if _, e := money.ParseCurrency(s); e != nil {
		delete(r.payload, field)
		r.fail("CURRENCY_INVALID", field)
		return ""
	}
	return s
}
func (r *rowReader) uuid(field string, required bool) ids.ID {
	s := r.text(field, 36, 36, required)
	if s == "" {
		return ids.Nil
	}
	id, e := ids.ParseV7(s)
	if e != nil {
		delete(r.payload, field)
		r.fail("FIELD_INVALID", field)
		return ids.Nil
	}
	return id
}
func (r *rowReader) amountPair(amountField, currencyField string, required bool) {
	_, hasAmount := r.raw[amountField]
	_, hasCurrency := r.raw[currencyField]
	if !required && !hasAmount && !hasCurrency {
		return
	}
	if hasAmount != hasCurrency {
		r.fail("AMOUNT_CURRENCY_PAIR_REQUIRED", amountField)
		return
	}
	r.integer(amountField, 0, 1_000_000_000_000_000, true, -1)
	r.currency(currencyField, true)
}

func payloadString(m map[string]any, k string) string { s, _ := migrationString(m[k]); return s }
func payloadInt(m map[string]any, k string) int64 {
	switch x := m[k].(type) {
	case float64:
		return int64(x)
	case int64:
		return x
	case int:
		return int64(x)
	}
	return 0
}

func (h *Handler) propertyToday(ctx context.Context, q database.Querier, org, property ids.ID) (string, error) {
	var zone string
	if e := q.QueryRow(ctx, `SELECT timezone FROM inventory_nodes WHERE organisation_id=$1 AND id=$2`, org, property).Scan(&zone); e != nil {
		return "", opsNotFound(e)
	}
	loc, e := time.LoadLocation(zone)
	if e != nil {
		return "", e
	}
	return h.Auth.Service.Now().In(loc).Format(time.DateOnly), nil
}

// migrationSourceTarget resolves an earlier imported record of the same
// legacy system (live, not rolled back).
func migrationSourceTarget(ctx context.Context, q database.Querier, org ids.ID, family, system, source string) (string, ids.ID, bool, error) {
	var kind string
	var id ids.ID
	e := q.QueryRow(ctx, `SELECT target_type,target_id FROM migration_source_keys WHERE organisation_id=$1 AND family=$2 AND source_system=$3 AND source_id=$4 AND rolled_back_at IS NULL`, org, family, system, source).Scan(&kind, &id)
	if errors.Is(e, pgx.ErrNoRows) {
		return "", ids.Nil, false, nil
	}
	return kind, id, e == nil, e
}

// validateMigrationRow never writes. It returns the minimised payload that
// may be stored; prohibited values are never part of it.
func (h *Handler) validateMigrationRow(ctx context.Context, tx pgx.Tx, t tenant, in MigrationInput, number int, raw map[string]any, today string) migrationRow {
	r := &rowReader{raw: raw, payload: map[string]any{}}
	source, _ := migrationString(raw["source_id"])
	source = strings.TrimSpace(source)
	r.payload["source_id"] = source
	out := migrationRow{number: number, sourceID: source}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if code := prohibitedField(k); code != "" {
			r.fail(code, "")
			continue
		}
		if !slices.Contains(migrationFields[in.Family], k) {
			r.fail("UNKNOWN_FIELD", k)
		}
	}
	finish := func() migrationRow {
		out.payload, out.issues = r.payload, r.issues
		if len(r.issues) > 0 {
			out.status = "INVALID"
		} else if out.status == "" {
			out.status = "VALID"
		}
		return out
	}
	if len(r.issues) > 0 {
		return finish()
	}
	// Idempotent re-import: an already imported live source record is a
	// DUPLICATE pointing at its existing target, never a second record.
	var target ids.ID
	var rolledBack *time.Time
	e := tx.QueryRow(ctx, `SELECT target_id,rolled_back_at FROM migration_source_keys WHERE organisation_id=$1 AND family=$2 AND source_system=$3 AND source_id=$4`, t.Organisation, in.Family, in.SourceSystem, source).Scan(&target, &rolledBack)
	if e == nil && rolledBack == nil {
		out.status, out.existing = "DUPLICATE", &target
		return finish()
	}
	if e == nil && in.Family == MigrationGuestHistory {
		r.fail("SOURCE_PREVIOUSLY_ROLLED_BACK", "source_id")
		return finish()
	}
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		r.fail("VALIDATION_UNAVAILABLE", "")
		return finish()
	}
	guestRef := func() {
		if g := r.text("guest_source_id", 1, 200, false); g != "" {
			if _, _, ok, err := migrationSourceTarget(ctx, tx, t.Organisation, MigrationGuestHistory, in.SourceSystem, g); err != nil || !ok {
				r.fail("GUEST_SOURCE_NOT_IMPORTED", "guest_source_id")
			}
		}
	}
	productRef := func(required bool) ids.ID {
		id := r.uuid("product_id", required)
		if !id.IsZero() {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sellable_products WHERE organisation_id=$1 AND property_id=$2 AND id=$3)`, t.Organisation, in.PropertyID, id).Scan(&ok); err != nil || !ok {
				r.fail("PRODUCT_NOT_IN_PROPERTY", "product_id")
				return ids.Nil
			}
		}
		return id
	}
	switch in.Family {
	case MigrationGuestHistory:
		name := r.text("display_name", 1, 200, true)
		lang := r.text("language", 2, 35, true)
		if name != "" && lang != "" && (crm.Profile{DisplayName: name, Language: lang}).Validate() != nil {
			r.fail("FIELD_INVALID", "language")
		}
		if r.text("lawful_basis_reference", 5, 300, false) == "" && !slices.ContainsFunc(r.issues, func(i MigrationIssue) bool { return i.Field == "lawful_basis_reference" }) {
			r.fail("LAWFUL_BASIS_REQUIRED", "lawful_basis_reference")
		}
		purposes := []string{}
		if v, ok := raw["consent_purposes"]; ok && v != nil {
			list, isList := v.([]any)
			if !isList || len(list) > 5 {
				r.fail("FIELD_INVALID", "consent_purposes")
			}
			for _, item := range list {
				p, _ := item.(string)
				if !crm.ConsentPurpose(p) || slices.Contains(purposes, p) {
					r.fail("CONSENT_PURPOSE_INVALID", "consent_purposes")
					break
				}
				purposes = append(purposes, p)
			}
		}
		if len(purposes) > 0 {
			r.payload["consent_purposes"] = purposes
			r.text("consent_evidence_reference", 5, 300, true)
			at := r.text("consent_captured_at", 20, 40, true)
			if at != "" {
				if v, err := time.Parse(time.RFC3339, at); err != nil || v.After(h.Auth.Service.Now()) {
					r.fail("FIELD_INVALID", "consent_captured_at")
				}
			}
		}
	case MigrationReservationHistory:
		guestRef()
		productRef(false)
		from, to := r.date("date_from", true), r.date("date_to", true)
		if from != "" && to != "" && to <= from {
			r.fail("DATE_RANGE_INVALID", "date_to")
		} else if to != "" && to > today {
			r.fail("STAY_NOT_HISTORICAL", "date_to")
		}
		r.enum("status", []string{"COMPLETED", "CANCELLED", "NO_SHOW"}, false, "COMPLETED")
		r.integer("adults", 0, 1000, false, 1)
		r.integer("children", 0, 1000, false, 0)
		r.amountPair("reference_amount_minor", "currency", false)
		r.text("channel_reference", 1, 200, false)
	case MigrationActiveReservations:
		guestRef()
		product := productRef(true)
		from, to := r.date("date_from", true), r.date("date_to", true)
		if from != "" && to != "" && to <= from {
			r.fail("DATE_RANGE_INVALID", "date_to")
		} else if from != "" && from < today {
			r.fail("ACTIVE_STAY_ALREADY_STARTED", "date_from")
		}
		adults, okA := r.integer("adults", 1, 1000, false, 1)
		children, okC := r.integer("children", 0, 1000, false, 0)
		quantity, okQ := r.integer("quantity", 1, 1000, false, 1)
		r.enum("payment_responsibility", []string{"PAY_AT_PROPERTY", "CORPORATE_CREDIT", "CHANNEL_COLLECT"}, true, "")
		if v, ok := raw["payment_responsibility"].(string); ok && v == "PLATFORM_COLLECT" {
			r.issues[len(r.issues)-1].Code = "PAYMENT_RESPONSIBILITY_UNSUPPORTED"
		}
		r.amountPair("legacy_amount_minor", "legacy_currency", false)
		if len(r.issues) == 0 && !product.IsZero() && okA && okC && okQ {
			// The same canonical quote and stock check the execution uses;
			// a declared legacy currency must equal the rate plan currency.
			if _, err := h.calculateQuote(ctx, tx, t, CommercialQuoteCommand{ProductID: product, DateFrom: from, DateTo: to, Adults: int(adults), Children: int(children), Quantity: int(quantity), Currency: payloadString(r.payload, "legacy_currency")}, true); err != nil {
				r.fail(migrationErrorCode(err), "")
			}
		}
	case MigrationFolioReferences:
		if ref := r.text("reservation_source_id", 1, 200, false); ref != "" {
			_, _, okH, e1 := migrationSourceTarget(ctx, tx, t.Organisation, MigrationReservationHistory, in.SourceSystem, ref)
			_, _, okA, e2 := migrationSourceTarget(ctx, tx, t.Organisation, MigrationActiveReservations, in.SourceSystem, ref)
			if e1 != nil || e2 != nil || !okH && !okA {
				r.fail("RESERVATION_SOURCE_NOT_IMPORTED", "reservation_source_id")
			}
		}
		r.enum("kind", []string{"CHARGE", "PAYMENT", "REFUND", "ADJUSTMENT", "TAX", "DEPOSIT"}, true, "")
		r.text("external_reference", 1, 200, true)
		r.amountPair("amount_minor", "currency", true)
		if d := r.date("occurred_on", true); d != "" && d > today {
			r.fail("REFERENCE_NOT_HISTORICAL", "occurred_on")
		}
		r.text("description", 1, 200, false)
	case MigrationObligationRefs:
		r.enum("kind", []string{"CONTRACT", "CORPORATE_AGREEMENT", "DEPOSIT_HELD", "SUPPLIER_PAYABLE", "GUEST_RECEIVABLE", "OTHER"}, true, "")
		r.text("counterparty_reference", 1, 200, true)
		r.text("external_reference", 1, 200, true)
		r.amountPair("amount_minor", "currency", false)
		from, to := r.date("starts_on", false), r.date("ends_on", false)
		if from != "" && to != "" && to <= from {
			r.fail("DATE_RANGE_INVALID", "ends_on")
		}
		r.text("description", 1, 200, false)
	}
	return finish()
}

func migrationErrorCode(err error) string {
	var app *apperrors.Error
	if errors.As(err, &app) && migrationCode.MatchString(app.Code) {
		return app.Code
	}
	switch database.SQLState(err) {
	case "23505":
		return "DUPLICATE_IDENTITY"
	case "23503":
		return "INVALID_REFERENCE"
	case "23514":
		return "CONSTRAINT_VIOLATION"
	}
	return "PROCESSING_FAILURE"
}

func (h *Handler) validateMigration(ctx context.Context, tx pgx.Tx, t tenant, in MigrationInput, raws []map[string]any) ([]migrationRow, error) {
	today, e := h.propertyToday(ctx, tx, t.Organisation, in.PropertyID)
	if e != nil {
		return nil, e
	}
	rows := make([]migrationRow, 0, len(raws))
	for i, raw := range raws {
		// Each row is validated in a savepoint so a failed probe can never
		// poison the surrounding read transaction.
		sp, e := tx.Begin(ctx)
		if e != nil {
			return nil, e
		}
		row := h.validateMigrationRow(ctx, sp, t, in, i+1, raw, today)
		if e = sp.Rollback(ctx); e != nil {
			return nil, e
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func migrationReport(in MigrationInput, rows []migrationRow) MigrationPreview {
	p := MigrationPreview{DryRun: true, PropertyID: in.PropertyID, Family: in.Family, SourceSystem: in.SourceSystem, RecordCount: len(rows), RecordsDigest: migrationDigest(in, rows), RollbackPlan: migrationRollbackPlan(in.Family), Rows: []MigrationRowReport{}}
	for _, r := range rows {
		switch r.status {
		case "VALID":
			p.Valid++
		case "INVALID":
			p.Invalid++
		case "DUPLICATE":
			p.Duplicates++
		}
		issues := r.issues
		if issues == nil {
			issues = []MigrationIssue{}
		}
		p.Rows = append(p.Rows, MigrationRowReport{RowNumber: r.number, SourceID: r.sourceID, Status: r.status, Errors: issues, ExistingTargetID: r.existing})
	}
	return p
}

var errMigrationDryRun = errors.New("migration dry run")

// migrationPreview is a dry run: validation runs in a transaction that is
// always rolled back, nothing is persisted (not even an idempotency record).
func (h *Handler) migrationPreview(w http.ResponseWriter, r *http.Request) {
	var in MigrationInput
	if err := httpx.DecodeJSON(w, r, &in, 1<<20); err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	raws, err := parseMigrationRows(in)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	var report MigrationPreview
	err = database.WithTx(r.Context(), h.Auth.Service.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		t, _, e := h.authorize(ctx, tx, "imports:write", "PROPERTY", in.PropertyID, false)
		if e != nil {
			return e
		}
		if _, _, e = h.authorize(ctx, tx, migrationCapability[in.Family], "PROPERTY", in.PropertyID, false); e != nil {
			return e
		}
		rows, e := h.validateMigration(ctx, tx, t, in, raws)
		if e != nil {
			return e
		}
		report = migrationReport(in, rows)
		return errMigrationDryRun
	})
	if errors.Is(err, errMigrationDryRun) {
		err = nil
	}
	reply(w, r, 200, report, err)
}

func (h *Handler) migrationCreate(w http.ResponseWriter, r *http.Request) {
	var in MigrationInput
	if err := httpx.DecodeJSON(w, r, &in, 1<<20); err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	raws, err := parseMigrationRows(in)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	// The idempotency fingerprint covers the parsed rows; the raw upload is
	// never retained.
	payload := map[string]any{"property_id": in.PropertyID, "family": in.Family, "source_system": in.SourceSystem, "format": in.Format, "records": redactedMigrationRows(raws)}
	h.execute(w, r, "migration:create", payload, "imports:write", "PROPERTY", in.PropertyID, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		t, _, e := h.authorize(ctx, tx, "imports:write", "PROPERTY", in.PropertyID, true)
		if e != nil {
			return 0, nil, e
		}
		if _, _, e = h.authorize(ctx, tx, migrationCapability[in.Family], "PROPERTY", in.PropertyID, true); e != nil {
			return 0, nil, e
		}
		principal, ok := businessauth.PrincipalFrom(ctx)
		if !ok {
			return 0, nil, apperrors.AuthenticationRequired()
		}
		rows, e := h.validateMigration(ctx, tx, t, in, raws)
		if e != nil {
			return 0, nil, e
		}
		report := migrationReport(in, rows)
		id := ids.New()
		if _, e = tx.Exec(ctx, `INSERT INTO migration_jobs(id,organisation_id,property_id,family,source_system,format,record_count,records_digest,actor_id,membership_id,session_id,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$9)`, id, t.Organisation, in.PropertyID, in.Family, in.SourceSystem, in.Format, len(rows), report.RecordsDigest, t.Account, t.Member, principal.SessionID); e != nil {
			return 0, nil, e
		}
		for _, row := range rows {
			var targetType any
			if row.existing != nil {
				targetType = migrationTargetType(in.Family)
			}
			if _, e = tx.Exec(ctx, `INSERT INTO migration_records(organisation_id,job_id,row_number,source_id,payload,status,target_type,target_id,error_code) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, t.Organisation, id, row.number, row.sourceID, marshalCommercial(row.payload), row.status, targetType, row.existing, firstIssue(row.issues)); e != nil {
				return 0, nil, e
			}
			for _, issue := range row.issues {
				if _, e = tx.Exec(ctx, `INSERT INTO migration_errors(id,organisation_id,job_id,row_number,phase,code,field) VALUES($1,$2,$3,$4,'VALIDATION',$5,$6)`, ids.New(), t.Organisation, id, row.number, issue.Code, issue.Field); e != nil {
					return 0, nil, e
				}
			}
		}
		if e = h.commercialCommit(ctx, tx, t, in.PropertyID, id, "migration_job", "MIGRATION_PREVIEW_READY", "", 1, map[string]any{"family": in.Family, "source_system": in.SourceSystem, "record_count": len(rows), "valid": report.Valid, "invalid": report.Invalid, "duplicates": report.Duplicates, "records_digest": report.RecordsDigest}); e != nil {
			return 0, nil, e
		}
		report.DryRun = false
		summary, e := migrationSummary(ctx, tx, t.Organisation, id)
		return 202, map[string]any{"job": summary, "validation": report}, e
	})
}

// redactedMigrationRows removes prohibited fields and card-like values so
// that not even the idempotency fingerprint is derived from them.
func redactedMigrationRows(rows []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		clean := map[string]any{}
		for k, v := range row {
			if prohibitedField(k) != "" {
				clean[k] = "[REDACTED]"
				continue
			}
			if s, ok := v.(string); ok && cardLike(s) {
				clean[k] = "[REDACTED]"
				continue
			}
			clean[k] = v
		}
		out = append(out, clean)
	}
	return out
}

func firstIssue(issues []MigrationIssue) string {
	if len(issues) == 0 {
		return ""
	}
	return issues[0].Code
}
func migrationTargetType(family string) string {
	switch family {
	case MigrationGuestHistory:
		return "guest_profile"
	case MigrationActiveReservations:
		return "reservation"
	}
	return "migration_history_record"
}

func loadMigration(ctx context.Context, q database.Querier, org, id ids.ID, lock bool) (migrationJob, error) {
	var j migrationJob
	query := `SELECT id,organisation_id,property_id,actor_id,membership_id,session_id,family,source_system,status,checkpoint,record_count,version,allow_partial,approval_id,records_digest FROM migration_jobs WHERE organisation_id=$1 AND id=$2`
	if lock {
		query += " FOR UPDATE"
	}
	err := q.QueryRow(ctx, query, org, id).Scan(&j.id, &j.org, &j.property, &j.actor, &j.member, &j.session, &j.family, &j.system, &j.status, &j.checkpoint, &j.count, &j.version, &j.allowPartial, &j.approval, &j.digest)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("MIGRATION_NOT_FOUND", "Migration job not found.")
	}
	return j, err
}

func migrationSummary(ctx context.Context, q database.Querier, org, id ids.ID) (json.RawMessage, error) {
	return oneJSON(ctx, q, `SELECT jsonb_build_object('migration_id',j.id,'property_id',j.property_id,'family',j.family,'source_system',j.source_system,'format',j.format,'status',j.status,'record_count',j.record_count,'checkpoint',j.checkpoint,'allow_partial',j.allow_partial,'records_digest',j.records_digest,'approval_id',j.approval_id,'version',j.version,'last_error',j.last_error,'created_at',j.created_at,'updated_at',j.updated_at,'completed_at',j.completed_at,'rollback_plan',$3::text,'outcomes',(SELECT coalesce(jsonb_object_agg(s.status,s.cnt),'{}') FROM (SELECT status,count(*) cnt FROM migration_records WHERE job_id=j.id GROUP BY status)s)) FROM migration_jobs j WHERE j.organisation_id=$1 AND j.id=$2`, org, id, "")
}

func (h *Handler) migrationTarget(r *http.Request, capability string, mfa bool) (tenant, migrationJob, error) {
	t, err := h.load(r.Context(), h.Auth.Service.Pool)
	if err != nil {
		return t, migrationJob{}, err
	}
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		return t, migrationJob{}, apperrors.InvalidRequest("Invalid migration ID.")
	}
	j, err := loadMigration(r.Context(), h.Auth.Service.Pool, t.Organisation, id, false)
	if err != nil {
		return t, j, err
	}
	t, _, err = h.authorize(r.Context(), h.Auth.Service.Pool, capability, "PROPERTY", j.property, mfa)
	return t, j, err
}

func (h *Handler) migrationGet(w http.ResponseWriter, r *http.Request) {
	t, j, err := h.migrationTarget(r, "imports:read", false)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	out, err := migrationSummary(r.Context(), h.Auth.Service.Pool, t.Organisation, j.id)
	reply(w, r, 200, out, err)
}

func (h *Handler) migrationList(w http.ResponseWriter, r *http.Request) {
	t, err := h.load(r.Context(), h.Auth.Service.Pool)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	limit, offset, err := pagination(r)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	rows, err := h.Auth.Service.Pool.Query(r.Context(), `SELECT id,property_id FROM migration_jobs WHERE organisation_id=$1 ORDER BY created_at DESC,id DESC LIMIT $2 OFFSET $3`, t.Organisation, limit, offset)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	type ref struct{ id, property ids.ID }
	refs := []ref{}
	for rows.Next() {
		var v ref
		if err = rows.Scan(&v.id, &v.property); err != nil {
			break
		}
		refs = append(refs, v)
	}
	e := rows.Err()
	rows.Close()
	if err == nil {
		err = e
	}
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	items := []json.RawMessage{}
	for _, v := range refs {
		if _, _, e = h.authorize(r.Context(), h.Auth.Service.Pool, "imports:read", "PROPERTY", v.property, false); e != nil {
			continue
		}
		summary, e := migrationSummary(r.Context(), h.Auth.Service.Pool, t.Organisation, v.id)
		if e != nil {
			reply(w, r, 0, nil, e)
			return
		}
		items = append(items, summary)
	}
	reply(w, r, 200, map[string]any{"items": items, "limit": limit, "offset": offset}, nil)
}

func (h *Handler) migrationRecords(w http.ResponseWriter, r *http.Request) {
	h.migrationRows(w, r, `SELECT jsonb_build_object('row_number',row_number,'source_id',source_id,'status',status,'target_type',target_type,'target_id',target_id,'target_version',target_version,'error_code',error_code,'detail',detail,'payload',payload) FROM migration_records WHERE organisation_id=$1 AND job_id=$2 ORDER BY row_number LIMIT $3 OFFSET $4`)
}
func (h *Handler) migrationErrors(w http.ResponseWriter, r *http.Request) {
	h.migrationRows(w, r, `SELECT jsonb_build_object('id',id,'row_number',row_number,'phase',phase,'code',code,'field',field,'created_at',created_at) FROM migration_errors WHERE organisation_id=$1 AND job_id=$2 ORDER BY row_number,created_at,id LIMIT $3 OFFSET $4`)
}
func (h *Handler) migrationRows(w http.ResponseWriter, r *http.Request, query string) {
	t, j, err := h.migrationTarget(r, "imports:read", false)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	limit, offset, err := pagination(r)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	items, err := commercialJSONRows(r.Context(), h.Auth.Service.Pool, query, t.Organisation, j.id, limit, offset)
	reply(w, r, 200, map[string]any{"items": items, "limit": limit, "offset": offset}, err)
}

// migrationReconciliation reports counts in/accepted/rejected/duplicates and
// the informational reference totals. It asserts no financial outcome: the
// import never creates ledger postings, collections or settlements.
func migrationReconciliation(ctx context.Context, q database.Querier, org ids.ID, j migrationJob) (map[string]any, error) {
	counts := map[string]int{"VALID": 0, "INVALID": 0, "DUPLICATE": 0, "ACCEPTED": 0, "REJECTED": 0, "ROLLED_BACK": 0, "ROLLBACK_BLOCKED": 0}
	rows, err := q.Query(ctx, `SELECT status,count(*) FROM migration_records WHERE organisation_id=$1 AND job_id=$2 GROUP BY status`, org, j.id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s string
		var n int
		if err = rows.Scan(&s, &n); err != nil {
			rows.Close()
			return nil, err
		}
		counts[s] = n
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	references, err := commercialJSONRows(ctx, q, `SELECT jsonb_build_object('kind',kind,'currency',currency,'records',count(*),'reference_amount_minor',sum(reference_amount_minor)) FROM migration_history_records WHERE organisation_id=$1 AND job_id=$2 AND currency IS NOT NULL GROUP BY kind,currency ORDER BY kind,currency`, org, j.id)
	if err != nil {
		return nil, err
	}
	variances, err := commercialJSONRows(ctx, q, `SELECT jsonb_build_object('row_number',row_number,'source_id',source_id,'reservation_id',target_id,'legacy_amount_minor',detail->'legacy_amount_minor','canonical_amount_minor',detail->'canonical_amount_minor','canonical_currency',detail->'canonical_currency') FROM migration_records WHERE organisation_id=$1 AND job_id=$2 AND status='ACCEPTED' AND detail ? 'legacy_amount_minor' AND detail->'legacy_amount_minor'<>detail->'canonical_amount_minor' ORDER BY row_number`, org, j.id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"migration_id": j.id, "family": j.family, "source_system": j.system, "status": j.status, "checkpoint": j.checkpoint,
		"received": j.count, "pending": counts["VALID"], "invalid": counts["INVALID"], "accepted": counts["ACCEPTED"], "rejected": counts["REJECTED"], "duplicates": counts["DUPLICATE"],
		"rolled_back": counts["ROLLED_BACK"], "rollback_blocked": counts["ROLLBACK_BLOCKED"],
		"balanced":                           counts["VALID"]+counts["INVALID"]+counts["ACCEPTED"]+counts["REJECTED"]+counts["DUPLICATE"]+counts["ROLLED_BACK"]+counts["ROLLBACK_BLOCKED"] == j.count,
		"informational_reference_totals":     references,
		"legacy_price_variances":             variances,
		"financial_authority":                "INFORMATIONAL_ONLY",
		"ledger_postings_created":            0,
		"collections_or_settlements_created": 0,
		"ledger_authority":                   "payment-service"}, nil
}

func (h *Handler) migrationReconciliationGet(w http.ResponseWriter, r *http.Request) {
	t, j, err := h.migrationTarget(r, "imports:read", false)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	out, err := migrationReconciliation(r.Context(), h.Auth.Service.Pool, t.Organisation, j)
	reply(w, r, 200, out, err)
}

func (h *Handler) migrationCommit(w http.ResponseWriter, r *http.Request) {
	h.migrationControl(w, r, "commit")
}
func (h *Handler) migrationPause(w http.ResponseWriter, r *http.Request) {
	h.migrationControl(w, r, "pause")
}
func (h *Handler) migrationResume(w http.ResponseWriter, r *http.Request) {
	h.migrationControl(w, r, "resume")
}
func (h *Handler) migrationCancel(w http.ResponseWriter, r *http.Request) {
	h.migrationControl(w, r, "cancel")
}

func (h *Handler) migrationControl(w http.ResponseWriter, r *http.Request, action string) {
	var in MigrationControl
	if !decode(w, r, &in) {
		return
	}
	_, j, err := h.migrationTarget(r, "imports:write", true)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	if in.Version < 1 || !validStaffReason(in.Reason) {
		reply(w, r, 0, nil, apperrors.InvalidRequest("Current job version and reason required."))
		return
	}
	h.execute(w, r, "migration:"+action+":"+j.id.String(), in, "imports:write", "PROPERTY", j.property, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		t, target, err := h.authorize(ctx, tx, "imports:write", "PROPERTY", j.property, true)
		if err != nil {
			return 0, nil, err
		}
		if _, _, err = h.authorize(ctx, tx, migrationCapability[j.family], "PROPERTY", j.property, true); err != nil {
			return 0, nil, err
		}
		current, err := loadMigration(ctx, tx, t.Organisation, j.id, true)
		if err != nil {
			return 0, nil, err
		}
		if current.version != in.Version {
			return 0, nil, apperrors.Conflict("VERSION_CONFLICT", "Migration job version changed.")
		}
		next, partial := "", current.allowPartial || in.AllowPartial
		approval := current.approval
		switch action {
		case "commit":
			if current.status != "PREVIEW_READY" {
				break
			}
			var invalid int
			if err = tx.QueryRow(ctx, `SELECT count(*) FROM migration_records WHERE job_id=$1 AND status='INVALID'`, j.id).Scan(&invalid); err != nil {
				return 0, nil, err
			}
			if invalid > 0 && !in.AllowPartial {
				return 0, nil, apperrors.Conflict("MIGRATION_VALIDATION_ERRORS", "Explicit partial execution is required to skip invalid rows.")
			}
			// Live bookings are commitments: an independent approval bound to
			// this job's exact validated content authorises the guarantee and
			// creation of every imported reservation (never a payment).
			if current.family == MigrationActiveReservations {
				resolved, e := resolve(ctx, tx, t.Organisation, "PROPERTY", j.property)
				if e != nil {
					return 0, nil, e
				}
				if e = h.requireCommercialApproval(ctx, tx, t, "COMMERCIAL_MIGRATION_COMMIT", resolved.Scope, in.ApprovalID, map[string]any{"migration_job_id": j.id, "family": current.family, "records_digest": current.digest}, "", nil, ""); e != nil {
					return 0, nil, e
				}
				approval = &in.ApprovalID
			}
			_ = target
			next, partial = "RUNNING", in.AllowPartial
		case "pause":
			if current.status == "RUNNING" {
				next = "PAUSED"
			}
		case "resume":
			if current.status == "PAUSED" {
				next = "RUNNING"
			}
		case "cancel":
			if current.status == "PREVIEW_READY" || current.status == "RUNNING" || current.status == "PAUSED" {
				next = "CANCELLED"
			}
		}
		if next == "" {
			return 0, nil, apperrors.Conflict("MIGRATION_STATE_CONFLICT", "The migration cannot perform this lifecycle operation.")
		}
		principal, _ := businessauth.PrincipalFrom(ctx)
		if _, err = tx.Exec(ctx, `UPDATE migration_jobs SET status=$3,allow_partial=$4,approval_id=$5,actor_id=$6,membership_id=$7,session_id=$8,lease_owner=NULL,lease_expires_at=NULL,last_error='',version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, t.Organisation, j.id, next, partial, approval, t.Account, t.Member, principal.SessionID); err != nil {
			return 0, nil, err
		}
		if err = h.commercialCommit(ctx, tx, t, j.property, j.id, "migration_job", "MIGRATION_"+strings.ToUpper(action), "", current.version+1, map[string]any{"status": next, "reason": in.Reason, "allow_partial": partial}); err != nil {
			return 0, nil, err
		}
		summary, err := migrationSummary(ctx, tx, t.Organisation, j.id)
		return 200, summary, err
	})
}

// ProcessMigrationJobs is called by the worker loop. Each call claims one
// RUNNING job (organisation lock + SKIP LOCKED), re-checks the initiator's
// live session, membership and capabilities, executes at most batch rows
// after the durable checkpoint in per-row savepoints, and commits the new
// checkpoint atomically with the rows. An interrupted call commits nothing,
// so the next call resumes from the last committed checkpoint.
func (h *Handler) ProcessMigrationJobs(ctx context.Context, batch int) error {
	if batch < 1 || batch > 100 {
		batch = 25
	}
	var org, id ids.ID
	err := h.Auth.Service.Pool.QueryRow(ctx, `SELECT organisation_id,id FROM migration_jobs WHERE status='RUNNING' AND (lease_expires_at IS NULL OR lease_expires_at<now()) ORDER BY updated_at,id LIMIT 1`).Scan(&org, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return database.WithTx(ctx, h.Auth.Service.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT id FROM organisations WHERE id=$1 FOR UPDATE`, org); err != nil {
			return err
		}
		var claim ids.ID
		if err := tx.QueryRow(ctx, `SELECT id FROM migration_jobs WHERE organisation_id=$1 AND id=$2 AND status='RUNNING' AND (lease_expires_at IS NULL OR lease_expires_at<now()) FOR UPDATE SKIP LOCKED`, org, id).Scan(&claim); errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		j, err := loadMigration(ctx, tx, org, id, false)
		if err != nil {
			return err
		}
		jobCtx := businessauth.StoredJobContext(ctx, j.actor, j.org, j.session, j.id)
		var live bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM business_sessions s JOIN business_accounts a ON a.id=s.account_id JOIN staff_memberships m ON m.account_id=a.id AND m.organisation_id=s.organisation_id WHERE s.id=$1 AND s.account_id=$2 AND s.organisation_id=$3 AND s.revoked_at IS NULL AND s.expires_at>now() AND a.status='ACTIVE' AND m.id=$4 AND m.status='ACTIVE')`, j.session, j.actor, j.org, j.member).Scan(&live); err != nil {
			return err
		}
		var t tenant
		if live {
			if t, _, err = h.authorize(jobCtx, tx, "imports:write", "PROPERTY", j.property, false); err == nil {
				_, _, err = h.authorize(jobCtx, tx, migrationCapability[j.family], "PROPERTY", j.property, false)
			}
		}
		if !live || err != nil {
			_, e := tx.Exec(ctx, `UPDATE migration_jobs SET status='PAUSED',last_error='INITIATOR_AUTHORITY_UNAVAILABLE',lease_owner=NULL,lease_expires_at=NULL,version=version+1,updated_at=now() WHERE id=$1`, id)
			return e
		}
		rows, err := tx.Query(ctx, `SELECT row_number,source_id,payload,status FROM migration_records WHERE job_id=$1 AND row_number>$2 ORDER BY row_number LIMIT $3`, id, j.checkpoint, batch)
		if err != nil {
			return err
		}
		records := []migrationRow{}
		for rows.Next() {
			var rec migrationRow
			var raw []byte
			if err = rows.Scan(&rec.number, &rec.sourceID, &raw, &rec.status); err != nil {
				rows.Close()
				return err
			}
			if err = json.Unmarshal(raw, &rec.payload); err != nil {
				rows.Close()
				return err
			}
			records = append(records, rec)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
		checkpoint, pausedOnError := j.checkpoint, false
		for _, rec := range records {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			checkpoint = rec.number
			if rec.status != "VALID" {
				continue
			}
			sp, e := tx.Begin(jobCtx)
			if e != nil {
				return e
			}
			status, targetType, target, version, detail, e := h.executeMigrationRow(jobCtx, sp, t, j, rec)
			if e != nil {
				if rb := sp.Rollback(jobCtx); rb != nil {
					return rb
				}
				code := migrationErrorCode(e)
				if code == "DUPLICATE_SOURCE_RECORD" {
					// Lost a race with another import of the same source record.
					if _, err = tx.Exec(ctx, `UPDATE migration_records SET status='DUPLICATE',updated_at=now() WHERE job_id=$1 AND row_number=$2`, id, rec.number); err != nil {
						return err
					}
					continue
				}
				if _, err = tx.Exec(ctx, `UPDATE migration_records SET status='REJECTED',error_code=$3,updated_at=now() WHERE job_id=$1 AND row_number=$2`, id, rec.number, code); err != nil {
					return err
				}
				if _, err = tx.Exec(ctx, `INSERT INTO migration_errors(id,organisation_id,job_id,row_number,phase,code) VALUES($1,$2,$3,$4,'EXECUTION',$5)`, ids.New(), org, id, rec.number, code); err != nil {
					return err
				}
				if !j.allowPartial {
					pausedOnError = true
					break
				}
				continue
			}
			if _, e = sp.Exec(jobCtx, `UPDATE migration_records SET status=$3,target_type=$4,target_id=$5,target_version=$6,detail=$7,updated_at=now() WHERE job_id=$1 AND row_number=$2`, id, rec.number, status, targetType, target, version, marshalCommercial(detail)); e != nil {
				_ = sp.Rollback(jobCtx)
				return e
			}
			if e = sp.Commit(jobCtx); e != nil {
				return e
			}
		}
		next := j.status
		var completed any
		if pausedOnError {
			next = "PAUSED"
		} else if checkpoint >= j.count {
			next = "COMPLETED"
			var bad int
			if err = tx.QueryRow(ctx, `SELECT count(*) FROM migration_records WHERE job_id=$1 AND status IN ('INVALID','REJECTED')`, id).Scan(&bad); err != nil {
				return err
			}
			if bad > 0 {
				next = "COMPLETED_WITH_ERRORS"
			}
			completed = h.Auth.Service.Now().UTC()
		}
		if _, err = tx.Exec(ctx, `UPDATE migration_jobs SET status=$2,checkpoint=$3,last_error=CASE WHEN $4 THEN 'ROW_FAILURE_REQUIRES_PARTIAL_REVIEW' ELSE '' END,completed_at=coalesce($5,completed_at),attempts=attempts+1,lease_owner=NULL,lease_expires_at=NULL,version=version+1,updated_at=now() WHERE id=$1`, id, next, checkpoint, pausedOnError, completed); err != nil {
			return err
		}
		if next == "COMPLETED" || next == "COMPLETED_WITH_ERRORS" {
			j.status, j.checkpoint = next, checkpoint
			rec, err := migrationReconciliation(jobCtx, tx, org, j)
			if err != nil {
				return err
			}
			return h.commercialCommit(jobCtx, tx, t, j.property, id, "migration_job", "MIGRATION_"+next, "migration.completed.v1", j.version+1, rec)
		}
		return nil
	})
}

// claimMigrationSource records (source system, source id) -> target. A
// concurrent or earlier live import of the same source wins; the caller's
// savepoint then rolls back its record and the row becomes DUPLICATE.
func claimMigrationSource(ctx context.Context, tx pgx.Tx, j migrationJob, rec migrationRow, targetType string, target ids.ID) (bool, error) {
	tag, e := tx.Exec(ctx, `INSERT INTO migration_source_keys(organisation_id,family,source_system,source_id,property_id,job_id,row_number,target_type,target_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
	 ON CONFLICT (organisation_id,family,source_system,source_id) DO UPDATE SET property_id=EXCLUDED.property_id,job_id=EXCLUDED.job_id,row_number=EXCLUDED.row_number,target_type=EXCLUDED.target_type,target_id=EXCLUDED.target_id,rolled_back_at=NULL,updated_at=now()
	 WHERE migration_source_keys.rolled_back_at IS NOT NULL AND migration_source_keys.family<>'GUEST_HISTORY'`, j.org, j.family, j.system, rec.sourceID, j.property, j.id, rec.number, targetType, target)
	if e != nil {
		return false, e
	}
	return tag.RowsAffected() == 1, nil
}

var errMigrationDuplicate = apperrors.Conflict("DUPLICATE_SOURCE_RECORD", "This legacy source record was already imported.")

func (h *Handler) executeMigrationRow(ctx context.Context, tx pgx.Tx, t tenant, j migrationJob, rec migrationRow) (string, string, ids.ID, int64, map[string]any, error) {
	p := rec.payload
	detail := map[string]any{}
	// Re-check source identity at execution: another job may have imported
	// the same legacy record since validation.
	if _, existing, ok, e := migrationSourceTarget(ctx, tx, t.Organisation, j.family, j.system, rec.sourceID); e != nil {
		return "", "", ids.Nil, 0, nil, e
	} else if ok {
		return "DUPLICATE", migrationTargetType(j.family), existing, 0, map[string]any{"duplicate_of": existing}, nil
	}
	guestID := func() (*ids.ID, error) {
		ref := payloadString(p, "guest_source_id")
		if ref == "" {
			return nil, nil
		}
		_, id, ok, e := migrationSourceTarget(ctx, tx, t.Organisation, MigrationGuestHistory, j.system, ref)
		if e != nil {
			return nil, e
		}
		if !ok {
			return nil, apperrors.Conflict("GUEST_SOURCE_NOT_IMPORTED", "The referenced legacy guest is not (or no longer) imported.")
		}
		return &id, nil
	}
	var target ids.ID
	var version int64 = 1
	switch j.family {
	case MigrationGuestHistory:
		if h.Auth.Service.Sealer == nil {
			return "", "", ids.Nil, 0, nil, apperrors.Unavailable("Protected guest storage is unavailable.")
		}
		target = ids.New()
		profile := crm.Profile{DisplayName: payloadString(p, "display_name"), Language: payloadString(p, "language")}
		cipher := h.Auth.Service.Sealer.Seal(marshalCommercial(profile), crm.ProfileAAD(t.Organisation, target))
		registration := "migration:" + j.system + ":" + rec.sourceID
		if len(registration) > 300 {
			registration = registration[:300]
		}
		if _, e := tx.Exec(ctx, `INSERT INTO guest_profiles(id,organisation_id,property_id,registration_reference,encrypted_profile,profile_key_id,created_by) VALUES($1,$2,$3,$4,$5,$6,$7)`, target, t.Organisation, j.property, registration, cipher, h.Auth.Service.Sealer.KeyID(), t.Account); e != nil {
			return "", "", ids.Nil, 0, nil, e
		}
		if _, e := tx.Exec(ctx, `INSERT INTO guest_property_scopes(id,organisation_id,guest_id,property_id,state,created_by) VALUES($1,$2,$3,$4,'ACTIVE',$5)`, ids.New(), t.Organisation, target, j.property, t.Account); e != nil {
			return "", "", ids.Nil, 0, nil, e
		}
		// The legacy identity link lets imported reservations bind to this
		// guest through the canonical CRM identity check.
		if _, e := tx.Exec(ctx, `INSERT INTO guest_identity_links(id,organisation_id,guest_id,property_id,source_kind,source_authority,source_reference_hash,proof_kind,evidence_reference,state,created_by) VALUES($1,$2,$3,$4,'LEGACY','business-operations-service',$5,'LOCAL_REGISTRATION',$6,'ACTIVE',$7)`, ids.New(), t.Organisation, target, j.property, h.crmSourceHash(t.Organisation, "LEGACY", j.system+":"+rec.sourceID), payloadString(p, "lawful_basis_reference"), t.Account); e != nil {
			return "", "", ids.Nil, 0, nil, e
		}
		if list, ok := p["consent_purposes"].([]any); ok {
			captured, _ := time.Parse(time.RFC3339, payloadString(p, "consent_captured_at"))
			for _, item := range list {
				purpose, _ := item.(string)
				if _, e := tx.Exec(ctx, `INSERT INTO consents(id,organisation_id,property_id,guest_id,purpose,version,state,source,evidence_reference,captured_at,created_by) VALUES($1,$2,$3,$4,$5,1,'GRANTED','STAFF_RECORDED',$6,$7,$8)`, ids.New(), t.Organisation, j.property, target, purpose, payloadString(p, "consent_evidence_reference"), captured, t.Account); e != nil {
					return "", "", ids.Nil, 0, nil, e
				}
			}
		}
		if e := h.crmGuestCommit(ctx, tx, t, j.property, target, target, "guest_profile", 1, "GUEST_MIGRATED", map[string]any{"state": "ACTIVE", "source_kind": "LEGACY", "migration_job_id": j.id, "row_number": rec.number}); e != nil {
			return "", "", ids.Nil, 0, nil, e
		}
	case MigrationActiveReservations:
		product, e := ids.ParseV7(payloadString(p, "product_id"))
		if e != nil {
			return "", "", ids.Nil, 0, nil, apperrors.InvalidRequest("Invalid product.")
		}
		guest, e := guestID()
		if e != nil {
			return "", "", ids.Nil, 0, nil, e
		}
		in := CommercialQuoteCommand{ProductID: product, DateFrom: payloadString(p, "date_from"), DateTo: payloadString(p, "date_to"), Adults: int(payloadInt(p, "adults")), Children: int(payloadInt(p, "children")), Quantity: int(payloadInt(p, "quantity")), Currency: payloadString(p, "legacy_currency")}
		quote, e := h.calculateQuote(ctx, tx, t, in, true)
		if e != nil {
			return "", "", ids.Nil, 0, nil, e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO price_quotes(id,organisation_id,property_id,product_id,rate_version_id,date_from,date_to,amount_minor,currency,expires_at,snapshot,created_by) VALUES($1,$2,$3,$4,$5,$6::date,$7::date,$8,$9,$10,$11,$12)`, quote.QuoteID, t.Organisation, quote.PropertyID, quote.ProductID, quote.Nights[0].RateVersionID, quote.DateFrom, quote.DateTo, quote.AmountMinor, quote.Currency, quote.ExpiresAt, marshalCommercial(quote), t.Account); e != nil {
			return "", "", ids.Nil, 0, nil, e
		}
		guestRef := "migration:" + j.system + ":" + rec.sourceID
		command := guestCommandFor(guest, j.system, payloadString(p, "guest_source_id"), guestRef)
		jobID := j.id
		create := reservationsCreateForMigration(j, quote, command, payloadString(p, "payment_responsibility"), rec.sourceID, &jobID)
		detailOut, e := h.createReservationTx(ctx, tx, t, create, false)
		if e != nil {
			return "", "", ids.Nil, 0, nil, e
		}
		target, version = detailOut.Reservation.ID, detailOut.Reservation.Version
		detail["canonical_amount_minor"], detail["canonical_currency"] = detailOut.Reservation.AmountMinor, detailOut.Reservation.Currency
		detail["financial_state"], detail["payment_responsibility"] = detailOut.Reservation.FinancialState, detailOut.Reservation.PaymentResponsibility
		if _, ok := p["legacy_amount_minor"]; ok {
			detail["legacy_amount_minor"] = payloadInt(p, "legacy_amount_minor")
		}
	default:
		target = ids.New()
		var guest *ids.ID
		var linkedRecord, linkedReservation any
		var dateFrom, dateTo, occurred any
		kind, amountKey, currencyKey := payloadString(p, "kind"), "amount_minor", "currency"
		attributes := map[string]any{}
		switch j.family {
		case MigrationReservationHistory:
			g, e := guestID()
			if e != nil {
				return "", "", ids.Nil, 0, nil, e
			}
			guest = g
			kind, amountKey = payloadString(p, "status"), "reference_amount_minor"
			dateFrom, dateTo = payloadString(p, "date_from"), payloadString(p, "date_to")
			attributes["adults"], attributes["children"] = payloadInt(p, "adults"), payloadInt(p, "children")
			for _, k := range []string{"product_id", "channel_reference"} {
				if v := payloadString(p, k); v != "" {
					attributes[k] = v
				}
			}
		case MigrationFolioReferences:
			if ref := payloadString(p, "reservation_source_id"); ref != "" {
				if _, id, ok, e := migrationSourceTarget(ctx, tx, t.Organisation, MigrationReservationHistory, j.system, ref); e != nil {
					return "", "", ids.Nil, 0, nil, e
				} else if ok {
					linkedRecord = id
				} else if _, id, ok, e := migrationSourceTarget(ctx, tx, t.Organisation, MigrationActiveReservations, j.system, ref); e != nil {
					return "", "", ids.Nil, 0, nil, e
				} else if ok {
					linkedReservation = id
				} else {
					return "", "", ids.Nil, 0, nil, apperrors.Conflict("RESERVATION_SOURCE_NOT_IMPORTED", "The referenced legacy reservation is not (or no longer) imported.")
				}
			}
			occurred = payloadString(p, "occurred_on")
			if v := payloadString(p, "description"); v != "" {
				attributes["description"] = v
			}
		case MigrationObligationRefs:
			if v := payloadString(p, "starts_on"); v != "" {
				dateFrom = v
			}
			if v := payloadString(p, "ends_on"); v != "" {
				dateTo = v
			}
			if v := payloadString(p, "description"); v != "" {
				attributes["description"] = v
			}
		}
		var amount, currency any
		if c := payloadString(p, currencyKey); c != "" {
			amount, currency = payloadInt(p, amountKey), c
		}
		if _, e := tx.Exec(ctx, `INSERT INTO migration_history_records(id,organisation_id,property_id,job_id,row_number,family,source_system,source_id,kind,guest_id,linked_record_id,linked_reservation_id,date_from,date_to,occurred_on,reference_amount_minor,currency,external_reference,counterparty_reference,attributes,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::date,$14::date,$15::date,$16,$17,$18,$19,$20,$21)`,
			target, t.Organisation, j.property, j.id, rec.number, j.family, j.system, rec.sourceID, kind, guest, linkedRecord, linkedReservation, dateFrom, dateTo, occurred, amount, currency, payloadString(p, "external_reference"), payloadString(p, "counterparty_reference"), marshalCommercial(attributes), t.Account); e != nil {
			return "", "", ids.Nil, 0, nil, e
		}
	}
	claimed, e := claimMigrationSource(ctx, tx, j, rec, migrationTargetType(j.family), target)
	if e != nil {
		return "", "", ids.Nil, 0, nil, e
	}
	if !claimed {
		return "", "", ids.Nil, 0, nil, errMigrationDuplicate
	}
	return "ACCEPTED", migrationTargetType(j.family), target, version, detail, nil
}
