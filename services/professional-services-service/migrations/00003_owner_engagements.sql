-- +goose Up
-- Owner engagements: Individual Owner professional appointments naming this
-- service's professional (owner.professional_appointment.updated.v1, whose
-- professional_ref is the professional's profile id or account id). The
-- owner service is the authority for the appointment (purpose, status, fee,
-- data-room grant); the professional's quote, decline, start and signed
-- report are delivered to the owner as professional.engagement.updated.v1.
-- Owner ids are references only.

CREATE TABLE owner_engagements (
    id                        uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    owner_appointment_id      uuid        NOT NULL UNIQUE,
    professional_account_id   uuid        NOT NULL REFERENCES domain_accounts(id),
    professional_ref          uuid        NOT NULL,
    property_id               uuid,
    sale_id                   uuid,
    purpose                   text        NOT NULL,
    scope                     text        NOT NULL DEFAULT '',
    status                    text        NOT NULL CHECK (status IN ('REQUESTED','QUOTING','APPOINTED','IN_PROGRESS','REPORT_SUBMITTED','ACCEPTED','DISPUTED','CANCELLED')),
    data_room_grant_id        uuid,
    due_by                    date,
    owner_version             bigint      NOT NULL CHECK (owner_version > 0),
    created_at                timestamptz NOT NULL DEFAULT now(),
    updated_at                timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX owner_engagements_professional ON owner_engagements (professional_account_id, created_at DESC);
-- +goose StatementBegin
CREATE FUNCTION owner_engagements_guard() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF TG_OP='DELETE' THEN RAISE EXCEPTION 'owner_engagements are retained' USING ERRCODE='23514'; END IF;
    IF NEW.owner_version < OLD.owner_version THEN
        RAISE EXCEPTION 'owner appointment version cannot move backwards' USING ERRCODE='23514';
    END IF;
    IF NEW.owner_appointment_id <> OLD.owner_appointment_id OR NEW.professional_account_id <> OLD.professional_account_id OR NEW.professional_ref <> OLD.professional_ref THEN
        RAISE EXCEPTION 'owner engagement identity is immutable' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER owner_engagements_guard BEFORE UPDATE OR DELETE ON owner_engagements FOR EACH ROW EXECUTE FUNCTION owner_engagements_guard();

CREATE TABLE owner_engagement_updates (
    id                uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    engagement_id     uuid        NOT NULL REFERENCES owner_engagements(id),
    update_type       text        NOT NULL CHECK (update_type IN ('QUOTE','DECLINE','START','REPORT')),
    body              jsonb       NOT NULL,
    created_by        uuid        NOT NULL REFERENCES domain_accounts(id),
    created_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX owner_engagement_updates_engagement ON owner_engagement_updates (engagement_id, created_at);
-- +goose StatementBegin
CREATE FUNCTION owner_engagement_updates_append_only() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    RAISE EXCEPTION 'owner_engagement_updates is append-only' USING ERRCODE='23514';
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER owner_engagement_updates_immutable BEFORE UPDATE OR DELETE ON owner_engagement_updates FOR EACH ROW EXECUTE FUNCTION owner_engagement_updates_append_only();

-- +goose Down
SELECT 1;
