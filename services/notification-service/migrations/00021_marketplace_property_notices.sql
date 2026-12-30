-- +goose Up
-- Never send an address, a price, a name or a direct link.
INSERT INTO notification_templates(template_id,template_key,version,locale,category,channels,required_variables,
 push_title,push_body,ttl_seconds,status,created_by_service,created_at)
SELECT id,template,1,'en',category,ARRAY['PUSH'],ARRAY[]::text[],title,body,86400,'ACTIVE','notification-service',now()
FROM(VALUES
 ('01a11d00-0000-7000-8000-000000000561'::uuid,'marketplace.property_match','ACTIVITY','A place you follow changed','Open Marketplace to see what changed.'),
 ('01a11d00-0000-7000-8000-000000000562'::uuid,'marketplace.property_update','TRANSACTIONAL','Property update','Open Marketplace to see the update and what you need to do.')
) AS templates(id,template,category,title,body);
-- +goose Down
DELETE FROM notification_templates WHERE template_id IN ('01a11d00-0000-7000-8000-000000000561','01a11d00-0000-7000-8000-000000000562');
