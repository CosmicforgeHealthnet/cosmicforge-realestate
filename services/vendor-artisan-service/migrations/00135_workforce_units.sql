-- +goose Up
-- Placement describes the organisation. All functional authority remains
-- in the membership, warehouse, shift and approval checks.
CREATE TABLE provider_staff_units (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 kind text NOT NULL CHECK(kind IN ('BRANCH','DEPARTMENT','TEAM')),
 parent_id uuid,
 label text NOT NULL CHECK(length(btrim(label)) BETWEEN 2 AND 100),
 region text,
 version bigint NOT NULL DEFAULT 1 CHECK(version>0),
 retired_at timestamptz,
 UNIQUE(workspace_id,id),
 FOREIGN KEY(workspace_id,parent_id) REFERENCES provider_staff_units(workspace_id,id),
 CHECK((kind='BRANCH')=(parent_id IS NULL)),
 CHECK((kind='BRANCH')=(region IS NOT NULL)),
 CHECK(region IS NULL OR region ~ '^[A-Z]{2}-[A-Z0-9]{1,3}$')
);
CREATE UNIQUE INDEX provider_unit_names ON provider_staff_units(workspace_id,kind,parent_id,lower(label)) NULLS NOT DISTINCT WHERE retired_at IS NULL;
CREATE INDEX provider_unit_page ON provider_staff_units(workspace_id,kind,id DESC);
CREATE UNIQUE INDEX provider_staff_workspace_member ON provider_staff(workspace_id,id);
CREATE TABLE provider_staff_placements (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 membership_id uuid NOT NULL,
 team_id uuid NOT NULL,
 version bigint NOT NULL CHECK(version>0),
 assigned_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 ended_at timestamptz,
 UNIQUE(membership_id,version),
 FOREIGN KEY(workspace_id,membership_id) REFERENCES provider_staff(workspace_id,id),
 FOREIGN KEY(workspace_id,team_id) REFERENCES provider_staff_units(workspace_id,id)
);
CREATE UNIQUE INDEX provider_staff_current_placement ON provider_staff_placements(membership_id) WHERE ended_at IS NULL;
CREATE INDEX provider_staff_team_members ON provider_staff_placements(team_id,id DESC) WHERE ended_at IS NULL;

-- Scope revocation and the roster must agree even if the departing employee
-- was removed by a closure workflow instead of the membership endpoint.
-- +goose StatementBegin
CREATE FUNCTION provider_end_placement() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 UPDATE provider_staff_placements SET ended_at=clock_timestamp()
 WHERE membership_id=NEW.id AND ended_at IS NULL;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER provider_departure_placement AFTER UPDATE OF state ON provider_staff
 FOR EACH ROW WHEN(OLD.state='ACTIVE' AND NEW.state<>'ACTIVE') EXECUTE FUNCTION provider_end_placement();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_staff_units) THEN
   RAISE EXCEPTION 'retain company organisation and placement history';
 END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER provider_departure_placement ON provider_staff;
DROP FUNCTION provider_end_placement();
DROP TABLE provider_staff_placements;
DROP INDEX provider_staff_workspace_member;
DROP TABLE provider_staff_units;
