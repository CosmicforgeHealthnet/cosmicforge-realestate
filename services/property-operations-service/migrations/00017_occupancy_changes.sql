-- Who lives in a rented place may change while the tenancy goes on: a roommate
-- leaves, another one joins. The tenant asks, the holder of the place decides,
-- and who joins agrees to the words of the addendum. The tenancy stays with
-- whoever signed it.

-- +goose Up
CREATE TABLE property_operations.occupancy_changes (
    id uuid PRIMARY KEY,
    customer_id uuid NOT NULL,
    source_domain text NOT NULL CHECK (source_domain IN ('individual-owner','business-operations')),
    tenancy_id uuid NOT NULL,
    property_id uuid NOT NULL,
    unit_id uuid,
    title text NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    leaving_name text NOT NULL DEFAULT '' CHECK (length(leaving_name) <= 200),
    joining_id uuid CHECK (joining_id<>customer_id),
    joining_name text NOT NULL DEFAULT '' CHECK (length(joining_name) <= 200),
    joining_role text NOT NULL DEFAULT '' CHECK (joining_role IN ('','ROOMMATE','CO_TENANT','OCCUPANT')),
    takes_over text NOT NULL DEFAULT '' CHECK (length(takes_over) <= 1000),
    effective_on date NOT NULL,
    reason text NOT NULL CHECK (length(reason) BETWEEN 3 AND 1000),
    state text NOT NULL CHECK (state IN ('REQUESTED','APPROVED','REFUSED','WITHDRAWN','DECLINED','AGREED')),
    conditions text NOT NULL DEFAULT '' CHECK (length(conditions) <= 2000),
    releases_leaving boolean NOT NULL DEFAULT false,
    answered_by uuid,
    answered_at timestamptz,
    addendum text NOT NULL DEFAULT '',
    addendum_digest text NOT NULL DEFAULT '' CHECK (addendum_digest ~ '^([0-9a-f]{64})?$'),
    agreed_at timestamptz,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CHECK (leaving_name<>'' OR joining_id IS NOT NULL),
    CHECK ((joining_id IS NULL) = (joining_name='') AND (joining_id IS NULL) = (joining_role='') AND (joining_id IS NULL) = (takes_over='')),
    CHECK (state NOT IN ('APPROVED','REFUSED','DECLINED','AGREED') OR (answered_by IS NOT NULL AND answered_at IS NOT NULL)),
    CHECK (state NOT IN ('APPROVED','DECLINED','AGREED') OR (addendum<>'' AND addendum_digest<>'')),
    CHECK ((state='AGREED') = (agreed_at IS NOT NULL))
);
CREATE UNIQUE INDEX occupancy_changes_open ON property_operations.occupancy_changes(tenancy_id) WHERE state IN ('REQUESTED','APPROVED');
CREATE INDEX occupancy_changes_customer ON property_operations.occupancy_changes(customer_id,id);
CREATE INDEX occupancy_changes_joining ON property_operations.occupancy_changes(joining_id,id) WHERE joining_id IS NOT NULL;
CREATE INDEX occupancy_changes_property ON property_operations.occupancy_changes(source_domain,property_id,id);

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM property_operations.occupancy_changes) THEN
        RAISE EXCEPTION 'retain changes of who lives in a place';
    END IF;
END
$guard$;
-- +goose StatementEnd
DROP TABLE property_operations.occupancy_changes;
