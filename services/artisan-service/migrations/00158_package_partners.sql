-- +goose Up
-- Partnered offers require separate contracts and independently
-- authenticated seller and installer signatures on one snapshot.
CREATE TABLE provider_package_partners (
 package_id uuid PRIMARY KEY REFERENCES provider_mixed_packages(id),
 installer uuid NOT NULL REFERENCES provider_workspaces(id),
 installer_owner uuid NOT NULL,
 seller_verification uuid NOT NULL,
 installer_verification uuid NOT NULL,
 terms_digest text UNIQUE NOT NULL CHECK(terms_digest ~ '^[0-9a-f]{64}$'),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 FOREIGN KEY(installer,installer_owner) REFERENCES provider_workspace_memberships(workspace_id,account_id)
);
CREATE INDEX partner_workspace ON provider_package_partners(installer,package_id DESC);
CREATE TABLE provider_package_decisions(
 package_id uuid NOT NULL REFERENCES provider_package_partners(package_id),
 action text NOT NULL CHECK(action IN ('ACCEPT','DECLINE','WITHDRAW')),
 actor_id uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(package_id,action)
);
CREATE TABLE provider_installation_authorities(
 booking_id uuid PRIMARY KEY REFERENCES provider_mixed_checkouts(booking_id),
 package_id uuid NOT NULL REFERENCES provider_package_partners(package_id),
 approved_by uuid NOT NULL REFERENCES domain_accounts(id),
 verification_ref uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER package_partners_fixed BEFORE UPDATE OR DELETE ON provider_package_partners
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER package_decisions_fixed BEFORE UPDATE OR DELETE ON provider_package_decisions
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER installation_authorities_fixed BEFORE UPDATE OR DELETE ON provider_installation_authorities
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

CREATE VIEW provider_package_partner_status AS
 SELECT a.*,CASE WHEN d.action IS NOT NULL THEN 'DECLINED' WHEN f.action IS NOT NULL THEN 'WITHDRAWN'
 WHEN c.action IS NOT NULL THEN 'ACCEPTED' ELSE 'PROPOSED' END state
 FROM provider_package_partners a
 LEFT JOIN provider_package_decisions c ON c.package_id=a.package_id AND c.action='ACCEPT'
 LEFT JOIN provider_package_decisions d ON d.package_id=a.package_id AND d.action='DECLINE'
 LEFT JOIN provider_package_decisions f ON f.package_id=a.package_id AND f.action='WITHDRAW';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_package_partners) THEN
  RAISE EXCEPTION 'retain partner contracts and separate earnings mandates';
 END IF;
END $$;
-- +goose StatementEnd
DROP VIEW provider_package_partner_status;
DROP TABLE provider_installation_authorities,provider_package_decisions,provider_package_partners;
