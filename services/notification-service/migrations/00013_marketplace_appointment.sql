-- +goose Up
-- Never send a worker name, report, address, code or direct link.
INSERT INTO notification_templates(template_id,template_key,version,locale,category,channels,required_variables,
 push_title,push_body,ttl_seconds,status,created_by_service,created_at)
SELECT id,template,1,'en',category,ARRAY['PUSH'],ARRAY[]::text[],title,body,900,'ACTIVE','notification-service',now()
FROM(VALUES
 ('01a11d00-0000-7000-8000-000000000527'::uuid,'marketplace.product_recall','TRANSACTIONAL','Product recall confirmed','Check your Marketplace purchase history for the affected product and support options.'),
 ('01a11d00-0000-7000-8000-000000000523'::uuid,'marketplace.visit_team','TRANSACTIONAL','Service team update','Review your current team before granting access.'),
 ('01a11d00-0000-7000-8000-000000000524'::uuid,'marketplace.visit_status','TRANSACTIONAL','Appointment update','Review the current service visit status.'),
 ('01a11d00-0000-7000-8000-000000000525'::uuid,'marketplace.visit_due','ACTIVITY','Upcoming service','Check the latest appointment time.'),
 ('01a11d00-0000-7000-8000-000000000526'::uuid,'marketplace.visit_missed','TRANSACTIONAL','Schedule update','Review your service schedule and replacement options.')
) AS templates(id,template,category,title,body);
-- +goose Down
DELETE FROM notification_templates WHERE template_id BETWEEN '01a11d00-0000-7000-8000-000000000523' AND '01a11d00-0000-7000-8000-000000000527';
