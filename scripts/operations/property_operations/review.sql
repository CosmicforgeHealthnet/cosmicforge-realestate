-- Read-only account reconciliation and qualified property references.
-- An account ID that both origins use, or an address that one origin uses twice,
-- is held for an operator. The same address in the two origins is not: nothing is
-- joined, and at the first sign-in the person proves the address and the second
-- factor of the company account, then attaches it or keeps it separate (ADR-0016).
CREATE VIEW po_import.account_refs AS
WITH candidates AS (
 SELECT 'OWNER' AS origin, account_id AS source_account_id,
        nullif(lower(btrim(email)), '') AS candidate FROM po_owner.owner_accounts
 UNION ALL
 SELECT 'BUSINESS', id, nullif(lower(btrim(email)), '') FROM po_business.business_accounts
)
SELECT origin, source_account_id, CASE
 WHEN count(*) OVER (PARTITION BY source_account_id)>1
 OR (candidate IS NOT NULL AND count(*) OVER (PARTITION BY origin,candidate)>1)
 OR substring(source_account_id::text,15,1)<>'7' THEN 'QUARANTINED'
 ELSE 'UNLINKED' END AS state
FROM candidates;

CREATE VIEW po_import.property_refs AS
WITH candidates AS (
 SELECT 'OWNER' AS origin,id AS source_property_id,owner_account_id AS source_workspace_id
 FROM po_owner.properties
 UNION ALL
 SELECT 'BUSINESS',id,organisation_id FROM po_business.properties
)
SELECT origin,source_property_id,source_workspace_id,
 CASE WHEN source_workspace_id IS NULL THEN 'INVALID_SCOPE' ELSE 'UNLINKED' END AS state,
 count(*) OVER (PARTITION BY source_property_id)>1 AS shared_source_id
FROM candidates;
