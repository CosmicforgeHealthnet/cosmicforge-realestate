-- Decisions of platform administration about a company or one of its listings.
-- A company cannot lift them; only a later platform decision does.
-- +goose Up
ALTER TABLE organisations ADD COLUMN platform_hold text NOT NULL DEFAULT '' CHECK(platform_hold IN ('','RESTRICTED','SUSPENDED'));
ALTER TABLE organisations ADD CONSTRAINT organisations_held_not_active CHECK(platform_hold='' OR state<>'ACTIVE');
ALTER TABLE listings ADD COLUMN platform_hold boolean NOT NULL DEFAULT false;
ALTER TABLE listings ADD CONSTRAINT listings_held_not_published CHECK(NOT platform_hold OR state<>'PUBLISHED');
CREATE TABLE platform_decisions (
 id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),
 organisation_id uuid NOT NULL REFERENCES organisations(id),
 listing_id uuid,
 decision text NOT NULL CHECK(decision IN ('RESTRICT','SUSPEND','RELEASE','PAUSE','WITHDRAW')),
 reason text NOT NULL CHECK(length(reason) BETWEEN 5 AND 1000),
 reference text NOT NULL UNIQUE CHECK(length(reference) BETWEEN 3 AND 200),
 decided_by uuid NOT NULL,
 decided_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(organisation_id,listing_id) REFERENCES listings(organisation_id,id)
);
CREATE INDEX platform_decisions_company ON platform_decisions(organisation_id,id);
CREATE TRIGGER platform_decisions_append_only BEFORE UPDATE OR DELETE OR TRUNCATE ON platform_decisions FOR EACH STATEMENT EXECUTE FUNCTION business_immutable_history();

-- +goose Down
DROP TABLE platform_decisions;
ALTER TABLE listings DROP CONSTRAINT listings_held_not_published, DROP COLUMN platform_hold;
ALTER TABLE organisations DROP CONSTRAINT organisations_held_not_active, DROP COLUMN platform_hold;
