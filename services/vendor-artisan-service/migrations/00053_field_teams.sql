-- +goose Up
CREATE TABLE artisan_worker_checks (
 id uuid PRIMARY KEY,
 membership_id uuid NOT NULL REFERENCES provider_staff(id),
 category_key text NOT NULL,
 worker_name text NOT NULL CHECK(length(worker_name) BETWEEN 2 AND 120),
 identity_media uuid NOT NULL,
 trade_media uuid NOT NULL CHECK(trade_media<>identity_media),
 identity_case uuid NOT NULL,
 trade_case uuid NOT NULL CHECK(identity_case<>trade_case),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(membership_id,category_key,identity_media,trade_media)
);
CREATE TRIGGER worker_checks_fixed BEFORE UPDATE OR DELETE ON artisan_worker_checks
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE artisan_worker_shifts (
 id uuid PRIMARY KEY,
 qualification_id uuid NOT NULL REFERENCES artisan_worker_checks(id),
 region text NOT NULL,
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL CHECK(ends_at>starts_at),
 eligible_until timestamptz NOT NULL CHECK(eligible_until>=ends_at),
 withdrawn_at timestamptz
);
CREATE INDEX artisan_shift_check ON artisan_worker_shifts(qualification_id,starts_at) WHERE withdrawn_at IS NULL;
CREATE TABLE artisan_quoted_shifts (
 quote_id uuid NOT NULL REFERENCES artisan_job_quotes(id),
 position integer NOT NULL CHECK(position BETWEEN 1 AND 20),
 shift_id uuid NOT NULL REFERENCES artisan_worker_shifts(id),
 PRIMARY KEY(quote_id,position),
 UNIQUE(quote_id,shift_id)
);
CREATE TRIGGER quoted_shifts_fixed BEFORE UPDATE OR DELETE ON artisan_quoted_shifts
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE artisan_crew_assignments (
 id uuid PRIMARY KEY,
 booking_id uuid NOT NULL REFERENCES artisan_service_bookings(id),
 slot_id uuid NOT NULL REFERENCES artisan_service_slots(id),
 shift_id uuid NOT NULL REFERENCES artisan_worker_shifts(id),
 lead_worker boolean NOT NULL,
 assigned_by uuid NOT NULL REFERENCES domain_accounts(id),
 assigned_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 released_at timestamptz,
 release_reason text,
 arrived_at timestamptz,
 departed_at timestamptz,
 CHECK((released_at IS NULL)=(release_reason IS NULL)),
 CHECK(departed_at IS NULL OR departed_at>=arrived_at)
);
CREATE UNIQUE INDEX artisan_crew_lead ON artisan_crew_assignments(booking_id) WHERE lead_worker AND released_at IS NULL;
CREATE UNIQUE INDEX artisan_crew_staff ON artisan_crew_assignments(shift_id,booking_id) WHERE released_at IS NULL;
CREATE INDEX artisan_crew_booking ON artisan_crew_assignments(booking_id,slot_id) WHERE released_at IS NULL;
ALTER TABLE vendor_product_uploads ADD COLUMN field_actor uuid REFERENCES domain_accounts(id),
 ADD CHECK(field_actor IS NULL OR booking_id IS NOT NULL);
ALTER TABLE artisan_arrival_reports DROP CONSTRAINT artisan_arrival_reports_pkey, ADD PRIMARY KEY(booking_id,slot_id,worker_id);
CREATE TABLE artisan_timesheets (
 id uuid PRIMARY KEY,
 assignment_id uuid NOT NULL REFERENCES artisan_crew_assignments(id),
 submitted_by uuid NOT NULL REFERENCES domain_accounts(id),
 submitted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 work_note text NOT NULL,
 break_seconds integer NOT NULL CHECK(break_seconds>=0),
 worked_seconds integer NOT NULL CHECK(worked_seconds>=0),
 amount_minor bigint NOT NULL CHECK(amount_minor BETWEEN 0 AND 9000000000000000),
 currency text NOT NULL CHECK(currency='NGN'),
 state text NOT NULL DEFAULT 'SUBMITTED' CHECK(state IN ('SUBMITTED','APPROVED','RETURNED')),
 reviewer uuid REFERENCES domain_accounts(id) CHECK(reviewer<>submitted_by),
 reviewed_at timestamptz,
 decision_note text,
 CHECK((state='SUBMITTED')=(reviewer IS NULL)),
 CHECK((reviewer IS NULL)=(reviewed_at IS NULL)),
 CHECK((reviewer IS NULL)=(decision_note IS NULL))
);
CREATE UNIQUE INDEX artisan_one_timesheet ON artisan_timesheets(assignment_id) WHERE state<>'RETURNED';
CREATE TABLE artisan_labour_obligations (
 timesheet_id uuid PRIMARY KEY REFERENCES artisan_timesheets(id),
 assignment_id uuid UNIQUE NOT NULL REFERENCES artisan_crew_assignments(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER fixed_labour_obligation BEFORE UPDATE OR DELETE ON artisan_labour_obligations
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_worker_checks) THEN RAISE EXCEPTION 'retain worker credentials and attendance'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE artisan_labour_obligations,artisan_timesheets;
ALTER TABLE artisan_arrival_reports DROP CONSTRAINT artisan_arrival_reports_pkey, ADD PRIMARY KEY(booking_id,slot_id);
ALTER TABLE vendor_product_uploads DROP COLUMN field_actor;
DROP TABLE artisan_quoted_shifts,artisan_crew_assignments,artisan_worker_shifts,artisan_worker_checks;
