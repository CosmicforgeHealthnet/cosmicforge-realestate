-- +goose Up
-- Contacts never carry a domain account ID. Scope each walk-in by controller
-- and purpose. A matching email or phone conveys no platform identity.
CREATE TABLE provider_crm_contacts (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 role text NOT NULL CHECK(role IN ('VENDOR','ARTISAN')),
 purpose text NOT NULL CHECK((role='VENDOR' AND purpose='PURCHASE_SUPPORT') OR (role='ARTISAN' AND purpose='SERVICE_SUPPORT')),
 label text,
 organization text,
 group_name text,
 email text,
 phone text,
 channel text NOT NULL CHECK(channel IN ('NONE','EMAIL','PHONE')),
 retain_until timestamptz NOT NULL,
 state text NOT NULL DEFAULT 'ACTIVE' CHECK(state IN ('ACTIVE','RESTRICTED','ERASED')),
 version bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(state<>'ACTIVE' OR (label IS NOT NULL AND num_nonnulls(email,phone)>0)),
 CHECK(state='ACTIVE' OR channel='NONE'),
 CHECK(channel<>'EMAIL' OR email IS NOT NULL),
 CHECK(channel<>'PHONE' OR phone IS NOT NULL),
 CHECK(state<>'ERASED' OR num_nonnulls(label,organization,group_name,email,phone)=0)
);
CREATE UNIQUE INDEX provider_crm_email ON provider_crm_contacts(workspace_id,role,email) WHERE email IS NOT NULL;
CREATE UNIQUE INDEX provider_crm_phone ON provider_crm_contacts(workspace_id,role,phone) WHERE phone IS NOT NULL;
CREATE INDEX provider_crm_scope ON provider_crm_contacts(workspace_id,role,id DESC);
CREATE INDEX provider_crm_due ON provider_crm_contacts(retain_until) WHERE state<>'ERASED';
CREATE TABLE provider_crm_consent (
 contact_id uuid NOT NULL REFERENCES provider_crm_contacts(id),
 version bigint NOT NULL,
 decision text NOT NULL CHECK(decision IN ('GRANTED','REVOKED')),
 evidence_ref uuid NOT NULL,
 recorded_by uuid NOT NULL REFERENCES domain_accounts(id),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(contact_id,version),
 UNIQUE(contact_id,evidence_ref)
);
CREATE TRIGGER fixed_crm_consent BEFORE UPDATE OR DELETE ON provider_crm_consent
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE provider_crm_notes (
 id uuid PRIMARY KEY,
 contact_id uuid NOT NULL REFERENCES provider_crm_contacts(id),
 detail text NOT NULL CHECK(length(detail) BETWEEN 3 AND 1000),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX provider_crm_note_owner ON provider_crm_notes(contact_id,id);
CREATE TABLE vendor_crm_receipts (
 receipt_id uuid PRIMARY KEY REFERENCES vendor_pos_receipts(id),
 contact_id uuid NOT NULL REFERENCES provider_crm_contacts(id),
 evidence_ref uuid NOT NULL
);
CREATE INDEX vendor_crm_customer_sales ON vendor_crm_receipts(contact_id);
CREATE TABLE provider_crm_exports (
 id uuid PRIMARY KEY,
 contact_id uuid NOT NULL REFERENCES provider_crm_contacts(id),
 version bigint NOT NULL,
 requested_by uuid NOT NULL REFERENCES domain_accounts(id),
 session_id uuid NOT NULL,
 valid_until timestamptz NOT NULL
);
CREATE INDEX provider_crm_export_due ON provider_crm_exports(valid_until);
-- A preservation flag cannot be released by a merchant.
CREATE TABLE provider_crm_holds (
 contact_id uuid PRIMARY KEY REFERENCES provider_crm_contacts(id),
 case_ref uuid NOT NULL,
 opened_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE vendor_supplier_prices (
 id uuid PRIMARY KEY,
 supplier_id uuid NOT NULL REFERENCES vendor_supplier_profiles(id),
 type_id uuid NOT NULL REFERENCES provider_taxonomy_nodes(id),
 unit text NOT NULL REFERENCES provider_taxonomy_seed_units(code),
 brand text NOT NULL,
 grade text NOT NULL,
 version bigint NOT NULL CHECK(version>0),
 currency text NOT NULL CHECK(currency='NGN'),
 unit_minor bigint NOT NULL CHECK(unit_minor BETWEEN 1 AND 9000000000000000),
 terms text NOT NULL,
 valid_until timestamptz NOT NULL,
 approved_by uuid NOT NULL REFERENCES domain_accounts(id),
 approved_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(supplier_id,type_id,unit,brand,grade,version)
);
CREATE TRIGGER fixed_supplier_prices BEFORE UPDATE OR DELETE ON vendor_supplier_prices
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE vendor_supplier_disputes (
 id uuid PRIMARY KEY,
 order_id uuid NOT NULL REFERENCES vendor_purchase_orders(id),
 reported_by uuid NOT NULL REFERENCES domain_accounts(id),
 reason text NOT NULL,
 opened_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 resolved_at timestamptz,
 resolution text,
 CHECK((resolved_at IS NULL)=(resolution IS NULL))
);
CREATE UNIQUE INDEX one_open_supplier_dispute ON vendor_supplier_disputes(order_id) WHERE resolved_at IS NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_crm_contacts) OR EXISTS(SELECT FROM vendor_supplier_prices)
 OR EXISTS(SELECT FROM vendor_supplier_disputes) THEN RAISE EXCEPTION 'retain customer privacy and supplier history'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_supplier_disputes,vendor_supplier_prices,provider_crm_holds,provider_crm_exports,vendor_crm_receipts,provider_crm_notes,provider_crm_consent,provider_crm_contacts;
