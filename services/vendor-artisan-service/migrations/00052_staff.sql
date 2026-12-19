-- +goose Up
-- Staff authority stays separate from the owner-only onboarding foreign keys.
CREATE TABLE provider_staff (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 invited_by uuid NOT NULL,
 invitee_email text NOT NULL CHECK(invitee_email=lower(invitee_email)),
 account_id uuid REFERENCES domain_accounts(id),
 permissions text[] NOT NULL CHECK(cardinality(permissions)>0 AND permissions <@ ARRAY['VENDOR_CASHIER','VENDOR_WAREHOUSE','VENDOR_REPORTS','ARTISAN_FIELD','ARTISAN_REPORTS','COMBINED_REPORTS']::text[]),
 warehouse_id uuid,
 state text NOT NULL DEFAULT 'INVITED' CHECK(state IN ('INVITED','ACTIVE','DECLINED','REVOKED','EXPIRED')),
 version bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL DEFAULT now()+interval '72 hours',
 notification_recipient uuid NOT NULL,
 notification_id uuid UNIQUE,
 notification_attempts integer NOT NULL DEFAULT 0,
 notify_after timestamptz NOT NULL DEFAULT now(),
 accepted_at timestamptz,
 ended_at timestamptz,
 reason text,
 FOREIGN KEY(workspace_id,invited_by) REFERENCES provider_workspace_memberships(workspace_id,account_id),
 FOREIGN KEY(workspace_id,warehouse_id) REFERENCES vendor_warehouses(workspace_id,id),
 CHECK((warehouse_id IS NOT NULL)=('VENDOR_WAREHOUSE'=ANY(permissions) OR 'VENDOR_CASHIER'=ANY(permissions))),
 CHECK(NOT 'COMBINED_REPORTS'=ANY(permissions) OR permissions @> ARRAY['VENDOR_REPORTS','ARTISAN_REPORTS']::text[]),
 CHECK(state<>'ACTIVE' OR (account_id IS NOT NULL AND accepted_at IS NOT NULL AND account_id<>invited_by))
);
CREATE UNIQUE INDEX provider_staff_invited ON provider_staff(workspace_id,invitee_email) WHERE state IN ('INVITED','ACTIVE');
CREATE UNIQUE INDEX provider_staff_active ON provider_staff(workspace_id,account_id) WHERE state='ACTIVE';
CREATE INDEX provider_staff_roster ON provider_staff(workspace_id,id DESC);
CREATE INDEX provider_staff_account ON provider_staff(account_id,id DESC) WHERE state='ACTIVE';
CREATE INDEX provider_staff_inbox ON provider_staff(invitee_email,id DESC) WHERE state='INVITED';
CREATE INDEX provider_invitation_due ON provider_staff(expires_at) WHERE state='INVITED';
CREATE INDEX provider_invitation_notify ON provider_staff(notify_after)
 WHERE state='INVITED' AND notification_id IS NULL AND notification_attempts<5;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_staff) THEN RAISE EXCEPTION 'retain invitation and membership history'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE provider_staff;
