-- +goose Up
-- 00005 copies the whole pre-existing population atomically. Do not enrol
-- accounts registered after that point. Keep individual identities private.
CREATE VIEW provider_legacy_identity_pages AS
WITH numbered AS (
 SELECT (row_number() OVER (ORDER BY a.legacy_id)-1)/1000 AS page,
 a.legacy_id,a.account_id,a.review_state,d.id AS bound_id
 FROM provider_legacy_accounts a LEFT JOIN domain_accounts d ON d.id=a.account_id
)
SELECT page,count(*) AS entries,count(bound_id) AS matched,
 encode(sha256(convert_to(string_agg(legacy_id::text || '/' || account_id::text || '/' || review_state,',' ORDER BY legacy_id),'UTF8')),'hex') AS digest
FROM numbered GROUP BY page;

CREATE TABLE provider_legacy_identity_manifest (
 page bigint PRIMARY KEY CHECK(page>=0),
 entries integer NOT NULL CHECK(entries BETWEEN 1 AND 1000),
 digest text NOT NULL CHECK(digest ~ '^[0-9a-f]{64}$'),
 recorded_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO provider_legacy_identity_manifest(page,entries,digest)
 SELECT page,entries,digest FROM provider_legacy_identity_pages;
CREATE TRIGGER provider_identity_seal BEFORE UPDATE OR DELETE ON provider_legacy_identity_manifest
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- +goose Down
-- Only the recomputable audit index is removed. Source mappings are unchanged.
DROP TABLE provider_legacy_identity_manifest;
DROP VIEW provider_legacy_identity_pages;
