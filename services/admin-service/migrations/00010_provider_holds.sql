-- +goose Up
CREATE TABLE admin_provider_holds(
 id uuid PRIMARY KEY,
 case_id uuid NOT NULL REFERENCES review_cases(id),
 subject_ref text NOT NULL CHECK(length(subject_ref)=64),
 policy_ref text NOT NULL,
 reason text NOT NULL,
 proposed_by uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL,
 decided_by uuid REFERENCES domain_accounts(id),
 decided_at timestamptz,
 state text NOT NULL DEFAULT 'PROPOSED' CHECK(state IN ('PROPOSED','ACTIVE','REJECTED','LIFTED')),
 note text,
 version bigint NOT NULL DEFAULT 1,
 CHECK(proposed_by<>decided_by)
);
CREATE INDEX admin_provider_hold_subject ON admin_provider_holds(subject_ref,expires_at) WHERE state IN ('PROPOSED','ACTIVE');
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM admin_provider_holds) THEN RAISE EXCEPTION 'retain provider legal holds'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE admin_provider_holds;
