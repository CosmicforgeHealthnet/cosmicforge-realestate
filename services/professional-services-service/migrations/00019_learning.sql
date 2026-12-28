-- +goose Up
-- Education, CPD, mentorship and verified experience. A certificate records
-- that somebody took part in training. It is never a licence: nothing here is
-- read when the platform decides who may do or sign restricted work.
CREATE TABLE cpd_rules (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, code text NOT NULL, revision int NOT NULL, body text NOT NULL, profession text NOT NULL, region text NOT NULL, required_tenths int NOT NULL CHECK (required_tenths BETWEEN 1 AND 10000), period_months int NOT NULL CHECK (period_months BETWEEN 1 AND 120),
    reference text NOT NULL, effective_on date NOT NULL, published_by uuid NOT NULL, state text NOT NULL CHECK (state IN ('ACTIVE','RETIRED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (code,revision));
CREATE UNIQUE INDEX cpd_rules_active ON cpd_rules (code) WHERE state='ACTIVE';
CREATE TRIGGER cpd_rules_guard BEFORE UPDATE OR DELETE ON cpd_rules FOR EACH ROW EXECUTE FUNCTION domain_state_guard('ACTIVE>RETIRED');

CREATE TABLE courses (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), kind text NOT NULL CHECK (kind IN ('COURSE','WORKSHOP','EVENT')), title text NOT NULL, summary text NOT NULL, trainer_id uuid NOT NULL REFERENCES domain_accounts(id), service text NOT NULL DEFAULT '', region text NOT NULL, language text NOT NULL,
    mode text NOT NULL CHECK (mode IN ('ONLINE','IN_PERSON','HYBRID')), place text NOT NULL DEFAULT '', accessibility text NOT NULL, timezone text NOT NULL, materials uuid[] NOT NULL DEFAULT '{}', capacity int NOT NULL CHECK (capacity BETWEEN 1 AND 10000), seats_taken int NOT NULL DEFAULT 0 CHECK (seats_taken BETWEEN 0 AND capacity),
    price_minor bigint NOT NULL DEFAULT 0 CHECK (price_minor>=0), currency text NOT NULL, refund_days int NOT NULL DEFAULT 0 CHECK (refund_days BETWEEN 0 AND 90), min_attendance int NOT NULL CHECK (min_attendance BETWEEN 1 AND 100), pass_score int CHECK (pass_score BETWEEN 1 AND 100),
    cpd_rule_id uuid REFERENCES cpd_rules(id), credit_tenths int NOT NULL DEFAULT 0 CHECK (credit_tenths BETWEEN 0 AND 10000), accreditation_media uuid, accreditation text NOT NULL DEFAULT 'NONE' CHECK (accreditation IN ('NONE','PENDING','APPROVED','REJECTED')), accreditation_by text NOT NULL DEFAULT '', accreditation_reason text NOT NULL DEFAULT '',
    starts_at timestamptz, ends_at timestamptz, digest text NOT NULL DEFAULT '', published_by uuid REFERENCES domain_accounts(id), published_at timestamptz, reason text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('DRAFT','PUBLISHED','CLOSED','CANCELLED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK (state='DRAFT' OR state='CANCELLED' OR (digest<>'' AND published_at IS NOT NULL AND starts_at IS NOT NULL)));
CREATE INDEX courses_open ON courses (starts_at,id) WHERE state='PUBLISHED';
CREATE INDEX courses_workspace ON courses (workspace_id,id DESC);
CREATE TRIGGER courses_guard BEFORE UPDATE OR DELETE ON courses FOR EACH ROW EXECUTE FUNCTION domain_state_guard('DRAFT>PUBLISHED,DRAFT>CANCELLED,PUBLISHED>CLOSED,PUBLISHED>CANCELLED');
-- +goose StatementBegin
CREATE FUNCTION course_terms_fixed() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
    IF OLD.state<>'DRAFT' AND (NEW.title,NEW.kind,NEW.trainer_id,NEW.price_minor,NEW.currency,NEW.refund_days,NEW.min_attendance,NEW.pass_score,NEW.cpd_rule_id,NEW.credit_tenths,NEW.starts_at,NEW.ends_at,NEW.digest,NEW.capacity) IS DISTINCT FROM (OLD.title,OLD.kind,OLD.trainer_id,OLD.price_minor,OLD.currency,OLD.refund_days,OLD.min_attendance,OLD.pass_score,OLD.cpd_rule_id,OLD.credit_tenths,OLD.starts_at,OLD.ends_at,OLD.digest,OLD.capacity) THEN
        RAISE EXCEPTION 'published course terms are immutable' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER courses_fixed BEFORE UPDATE ON courses FOR EACH ROW EXECUTE FUNCTION course_terms_fixed();
CREATE TABLE course_sessions (
    id uuid PRIMARY KEY, course_id uuid NOT NULL REFERENCES courses(id), title text NOT NULL, starts_at timestamptz NOT NULL, ends_at timestamptz NOT NULL, CHECK (ends_at>starts_at));
CREATE INDEX course_sessions_course ON course_sessions (course_id,starts_at);

CREATE TABLE enrolments (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), course_id uuid NOT NULL REFERENCES courses(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), learner_name text NOT NULL, terms_digest text NOT NULL, needs text NOT NULL DEFAULT '', mandate_id uuid REFERENCES mandates(id), charge_id uuid REFERENCES charges(id), hold_until timestamptz,
    seated boolean NOT NULL DEFAULT false, refund_due boolean NOT NULL DEFAULT false, ended_reason text NOT NULL DEFAULT '', state text NOT NULL CHECK (state IN ('WAITLISTED','PAYMENT_DUE','ENROLLED','COMPLETED','NOT_COMPLETED','CANCELLED','EXPIRED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (seated=(state IN ('PAYMENT_DUE','ENROLLED','COMPLETED','NOT_COMPLETED'))));
CREATE UNIQUE INDEX enrolments_live ON enrolments (course_id,account_id) WHERE state IN ('WAITLISTED','PAYMENT_DUE','ENROLLED','COMPLETED','NOT_COMPLETED');
CREATE INDEX enrolments_account ON enrolments (account_id,id DESC);
CREATE INDEX enrolments_course ON enrolments (course_id,id);
CREATE TRIGGER enrolments_guard BEFORE UPDATE OR DELETE ON enrolments FOR EACH ROW EXECUTE FUNCTION domain_state_guard('WAITLISTED>PAYMENT_DUE,WAITLISTED>ENROLLED,WAITLISTED>CANCELLED,PAYMENT_DUE>ENROLLED,PAYMENT_DUE>EXPIRED,PAYMENT_DUE>CANCELLED,ENROLLED>COMPLETED,ENROLLED>NOT_COMPLETED,NOT_COMPLETED>COMPLETED,ENROLLED>CANCELLED');
-- The seat count follows the enrolments in the same transaction; the check on
-- courses makes an overbooked course impossible whatever the code does.
-- +goose StatementBegin
CREATE FUNCTION enrolment_seat() RETURNS trigger LANGUAGE plpgsql AS $$ DECLARE n int; BEGIN
    n := NEW.seated::int - CASE WHEN TG_OP='UPDATE' THEN OLD.seated::int ELSE 0 END;
    IF n<>0 THEN UPDATE courses SET seats_taken=seats_taken+n,version=version+1,updated_at=now() WHERE id=NEW.course_id; END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER enrolments_seat AFTER INSERT OR UPDATE ON enrolments FOR EACH ROW EXECUTE FUNCTION enrolment_seat();
CREATE TABLE learning_records (
    id uuid PRIMARY KEY, enrolment_id uuid NOT NULL REFERENCES enrolments(id), session_id uuid REFERENCES course_sessions(id), kind text NOT NULL CHECK (kind IN ('ATTENDANCE','ASSESSMENT','EVIDENCE')), present boolean, score int CHECK (score BETWEEN 0 AND 100), media_id uuid, media_sha256 text NOT NULL DEFAULT '', note text NOT NULL DEFAULT '', recorded_by uuid NOT NULL REFERENCES domain_accounts(id), created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (kind='ATTENDANCE' AND session_id IS NOT NULL AND present IS NOT NULL OR kind='ASSESSMENT' AND score IS NOT NULL OR kind='EVIDENCE' AND media_id IS NOT NULL));
CREATE INDEX learning_records_enrolment ON learning_records (enrolment_id,id);
CREATE TRIGGER learning_records_fixed BEFORE UPDATE OR DELETE ON learning_records FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();

CREATE TABLE certificates (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), enrolment_id uuid NOT NULL REFERENCES enrolments(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), code text NOT NULL UNIQUE, kind text NOT NULL CHECK (kind IN ('ATTENDANCE','COMPLETION')), title text NOT NULL, credit_tenths int NOT NULL DEFAULT 0, previous_id uuid UNIQUE REFERENCES certificates(id),
    statement text NOT NULL, algorithm text NOT NULL, key_id text NOT NULL REFERENCES signing_keys(id), signature text NOT NULL, issued_by uuid NOT NULL REFERENCES domain_accounts(id), badge boolean NOT NULL DEFAULT false, reason text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('VALID','SUPERSEDED','REVOKED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK (NOT badge OR state='VALID'));
CREATE UNIQUE INDEX certificates_valid ON certificates (enrolment_id) WHERE state='VALID';
CREATE INDEX certificates_account ON certificates (account_id,id DESC);
CREATE TRIGGER certificates_guard BEFORE UPDATE OR DELETE ON certificates FOR EACH ROW EXECUTE FUNCTION domain_state_guard('VALID>SUPERSEDED,VALID>REVOKED');

CREATE TABLE cpd_plans (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, account_id uuid NOT NULL REFERENCES domain_accounts(id), rule_id uuid NOT NULL REFERENCES cpd_rules(id), starts_on date NOT NULL, ends_on date NOT NULL, reminded_at timestamptz, state text NOT NULL CHECK (state IN ('ACTIVE','ENDED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK (ends_on>starts_on));
CREATE UNIQUE INDEX cpd_plans_active ON cpd_plans (account_id,rule_id) WHERE state='ACTIVE';
CREATE TRIGGER cpd_plans_guard BEFORE UPDATE OR DELETE ON cpd_plans FOR EACH ROW EXECUTE FUNCTION domain_state_guard('ACTIVE>ENDED');
CREATE TABLE cpd_entries (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, account_id uuid NOT NULL REFERENCES domain_accounts(id), rule_id uuid NOT NULL REFERENCES cpd_rules(id), certificate_id uuid UNIQUE REFERENCES certificates(id), title text NOT NULL, provider text NOT NULL, credit_tenths int NOT NULL CHECK (credit_tenths BETWEEN 1 AND 10000), done_on date NOT NULL, media_id uuid, media_sha256 text NOT NULL DEFAULT '', decided_by text NOT NULL DEFAULT '', reason text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('CLAIMED','VERIFIED','REJECTED','REVOKED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK (certificate_id IS NOT NULL OR media_id IS NOT NULL));
CREATE UNIQUE INDEX cpd_entries_proof ON cpd_entries (account_id,rule_id,media_sha256) WHERE media_id IS NOT NULL AND state IN ('CLAIMED','VERIFIED');
CREATE INDEX cpd_entries_account ON cpd_entries (account_id,rule_id,done_on);
CREATE TRIGGER cpd_entries_guard BEFORE UPDATE OR DELETE ON cpd_entries FOR EACH ROW EXECUTE FUNCTION domain_state_guard('CLAIMED>VERIFIED,CLAIMED>REJECTED,VERIFIED>REVOKED');

CREATE TABLE mentorships (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, mentor_id uuid NOT NULL REFERENCES domain_accounts(id), learner_id uuid NOT NULL REFERENCES domain_accounts(id), discipline text NOT NULL, goals text NOT NULL, ends_on date NOT NULL, reason text NOT NULL DEFAULT '', state text NOT NULL CHECK (state IN ('PROPOSED','ACTIVE','DECLINED','ENDED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK (mentor_id<>learner_id));
CREATE UNIQUE INDEX mentorships_live ON mentorships (mentor_id,learner_id,discipline) WHERE state IN ('PROPOSED','ACTIVE');
CREATE INDEX mentorships_learner ON mentorships (learner_id,id DESC);
CREATE TRIGGER mentorships_guard BEFORE UPDATE OR DELETE ON mentorships FOR EACH ROW EXECUTE FUNCTION domain_state_guard('PROPOSED>ACTIVE,PROPOSED>DECLINED,ACTIVE>ENDED');
CREATE TABLE mentorship_notes (id uuid PRIMARY KEY, mentorship_id uuid NOT NULL REFERENCES mentorships(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), met_on date NOT NULL, note text NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX mentorship_notes_list ON mentorship_notes (mentorship_id,id DESC);
CREATE TRIGGER mentorship_notes_fixed BEFORE UPDATE OR DELETE ON mentorship_notes FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();

CREATE TABLE portfolio_items (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), mandate_id uuid NOT NULL REFERENCES mandates(id), service text NOT NULL, role text NOT NULL, region text NOT NULL, completed_on date NOT NULL, title text NOT NULL, summary text NOT NULL, published boolean NOT NULL DEFAULT false, answered_by text NOT NULL DEFAULT '', answered_at timestamptz, reason text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('REQUESTED','PERMITTED','REFUSED','WITHDRAWN')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK (NOT published OR state='PERMITTED'));
CREATE UNIQUE INDEX portfolio_items_live ON portfolio_items (account_id,mandate_id) WHERE state IN ('REQUESTED','PERMITTED');
CREATE INDEX portfolio_items_mandate ON portfolio_items (mandate_id,id);
CREATE TRIGGER portfolio_items_guard BEFORE UPDATE OR DELETE ON portfolio_items FOR EACH ROW EXECUTE FUNCTION domain_state_guard('REQUESTED>PERMITTED,REQUESTED>REFUSED,REQUESTED>WITHDRAWN,PERMITTED>WITHDRAWN');

-- +goose Down
-- +goose StatementBegin
DO $guard$ BEGIN
    IF EXISTS (SELECT FROM enrolments) OR EXISTS (SELECT FROM certificates) OR EXISTS (SELECT FROM cpd_entries) OR EXISTS (SELECT FROM portfolio_items) OR EXISTS (SELECT FROM mentorships) THEN RAISE EXCEPTION 'learning records exist; use verified recovery'; END IF;
END $guard$;
-- +goose StatementEnd
DROP TABLE portfolio_items,mentorship_notes,mentorships,cpd_entries,cpd_plans,certificates,learning_records,enrolments,course_sessions,courses,cpd_rules;
DROP FUNCTION enrolment_seat;
DROP FUNCTION course_terms_fixed;
