-- +goose Up
-- Preserve old IDs, evidence, decisions and listing references. Only the
-- current attempt may be submitted for a new eligibility review.
ALTER TABLE provider_workspace_verification_cases ADD COLUMN superseded_by uuid UNIQUE
 REFERENCES provider_workspace_verification_cases(id) DEFERRABLE INITIALLY DEFERRED CHECK(superseded_by<>id);
ALTER TABLE provider_category_verification_cases ADD COLUMN superseded_by uuid UNIQUE
 REFERENCES provider_category_verification_cases(id) DEFERRABLE INITIALLY DEFERRED CHECK(superseded_by<>id);
ALTER TABLE provider_category_verification_cases ADD CONSTRAINT provider_category_attempt_identity
 UNIQUE(workspace_id,provider_role,category_key,id);
ALTER TABLE provider_category_grants ADD CONSTRAINT provider_grant_attempt_scope
 FOREIGN KEY(workspace_id,role,category_key,category_case_id)
 REFERENCES provider_category_verification_cases(workspace_id,provider_role,category_key,id);
-- The older automatic constraint names can be truncated by PostgreSQL.
-- +goose StatementBegin
DO $$
DECLARE target record;
BEGIN
 FOR target IN SELECT conrelid::regclass rel,conname FROM pg_constraint WHERE
 (conrelid='provider_category_grants'::regclass AND contype='f' AND confrelid='provider_category_verification_cases'::regclass AND cardinality(conkey)=3)
 OR (conrelid='provider_workspace_verification_cases'::regclass AND contype='u' AND pg_get_constraintdef(oid)='UNIQUE (workspace_id, requirement_key)')
 OR (conrelid='provider_category_verification_cases'::regclass AND contype='u' AND pg_get_constraintdef(oid)='UNIQUE (workspace_id, provider_role, category_key)')
 ORDER BY CASE WHEN contype='f' THEN 0 ELSE 1 END
 LOOP
  EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I',target.rel,target.conname);
 END LOOP;
END $$;
-- +goose StatementEnd
CREATE UNIQUE INDEX provider_legal_current_attempt ON provider_workspace_verification_cases(workspace_id,requirement_key) WHERE superseded_by IS NULL;
CREATE UNIQUE INDEX provider_category_current_attempt ON provider_category_verification_cases(workspace_id,provider_role,category_key) WHERE superseded_by IS NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_workspace_verification_cases WHERE superseded_by IS NOT NULL)
 OR EXISTS(SELECT FROM provider_category_verification_cases WHERE superseded_by IS NOT NULL) THEN
  RAISE EXCEPTION 'retain superseded evidence and decisions';
 END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE provider_workspace_verification_cases ADD UNIQUE(workspace_id,requirement_key);
ALTER TABLE provider_category_verification_cases ADD UNIQUE(workspace_id,provider_role,category_key);
ALTER TABLE provider_category_grants ADD FOREIGN KEY(workspace_id,role,category_key)
 REFERENCES provider_category_verification_cases(workspace_id,provider_role,category_key);
ALTER TABLE provider_category_grants DROP CONSTRAINT provider_grant_attempt_scope;
ALTER TABLE provider_category_verification_cases DROP CONSTRAINT provider_category_attempt_identity;
DROP INDEX provider_legal_current_attempt,provider_category_current_attempt;
ALTER TABLE provider_workspace_verification_cases DROP COLUMN superseded_by;
ALTER TABLE provider_category_verification_cases DROP COLUMN superseded_by;
