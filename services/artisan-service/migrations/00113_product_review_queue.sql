-- +goose Up
-- New policy activations immediately change the queue, without rewriting the
-- product, a prior review, or any of the buyer's accepted snapshots.
CREATE VIEW vendor_product_review_queue AS
 SELECT p.workspace_id,p.id,p.version,v.schema_version,rule.schema_version AS required_schema_version,rule.id AS policy_id,
 CASE WHEN (rule.policy->>'retired')::boolean THEN 'RETIRED'
      WHEN rule.schema_version<>v.schema_version THEN 'SCHEMA' ELSE 'REVIEW' END AS reason
 FROM vendor_products p
 JOIN vendor_product_versions v ON v.product_id=p.id AND p.version=v.version
 LEFT JOIN vendor_publication_reviews pr ON pr.product_id=p.id AND pr.version=p.version
 CROSS JOIN LATERAL (
     SELECT id,policy,schema_version FROM provider_publication_policies
     WHERE type_id=p.category_type_id AND effective_at<=now() ORDER BY revision DESC LIMIT 1
 ) rule
 WHERE p.state<>'ARCHIVED' AND ((rule.policy->>'retired')::boolean
    OR rule.schema_version<>v.schema_version OR pr.policy_id<>rule.id);

CREATE INDEX vendor_product_visible_page ON vendor_products(id)
 INCLUDE (category_type_id,workspace_id,version) WHERE state='PUBLISHED' AND recall_state='';

-- +goose Down
DROP INDEX vendor_product_visible_page;
DROP VIEW vendor_product_review_queue;
