-- +goose Up
-- These fixed templates include no identifiers, personal data or direct links.
INSERT INTO notification_templates(template_id,template_key,version,locale,category,channels,required_variables,
 push_title,push_body,email_subject,email_text,email_html,ttl_seconds,status,created_by_service,created_at)
SELECT id,template,1,'en',category,ARRAY['EMAIL','PUSH'],ARRAY[]::text[],
 title,body,title,'Sign in to CosmicForge Vendor and Artisan. '||body,
 '<p>Sign in to CosmicForge Vendor and Artisan. '||body||'</p>',
 CASE WHEN category='SECURITY' THEN 3600 ELSE 86400 END,'ACTIVE','notification-service',now()
FROM(VALUES
 ('01a11d00-0000-7000-8000-000000000501'::uuid,'artisan.provider_role','ACCOUNT','Provider access review','Check your role and category status before accepting new work.'),
 ('01a11d00-0000-7000-8000-000000000502'::uuid,'artisan.provider_stock','ACTIVITY','Inventory movement','Review recent stock transfers.'),
 ('01a11d00-0000-7000-8000-000000000503'::uuid,'artisan.provider_order','TRANSACTIONAL','Order update','Review the current order status and any required action.'),
 ('01a11d00-0000-7000-8000-000000000504'::uuid,'artisan.provider_payment','TRANSACTIONAL','Financial update','Check the latest payment or invoice status before taking action.'),
 ('01a11d00-0000-7000-8000-000000000505'::uuid,'artisan.provider_delivery','TRANSACTIONAL','Shipment update','Review the shipment and its acceptance status.'),
 ('01a11d00-0000-7000-8000-000000000506'::uuid,'artisan.provider_production','ACTIVITY','Manufacturing milestone','Review the current production stage.'),
 ('01a11d00-0000-7000-8000-000000000507'::uuid,'artisan.provider_rental','TRANSACTIONAL','Equipment rental update','Review the latest rental terms and return obligations.'),
 ('01a11d00-0000-7000-8000-000000000508'::uuid,'artisan.provider_quote','ACTIVITY','Quote update','Review the latest request or quotation.'),
 ('01a11d00-0000-7000-8000-000000000509'::uuid,'artisan.provider_job','TRANSACTIONAL','Service visit update','Check the current visit status before attending.'),
 ('01a11d00-0000-7000-8000-000000000510'::uuid,'artisan.provider_recurring','ACTIVITY','Service schedule update','Review the recurring service schedule.'),
 ('01a11d00-0000-7000-8000-000000000511'::uuid,'artisan.provider_warranty','TRANSACTIONAL','Warranty update','Review coverage and any open claims.'),
 ('01a11d00-0000-7000-8000-000000000512'::uuid,'artisan.provider_incident','SECURITY','Safety alert','Check the safety record before resuming any affected work.'),
 ('01a11d00-0000-7000-8000-000000000513'::uuid,'artisan.provider_dispute','TRANSACTIONAL','Resolution update','Check the case status and required action.'),
 ('01a11d00-0000-7000-8000-000000000514'::uuid,'artisan.provider_recall','SECURITY','Product safety review','Check the current safety decision before supplying goods.'),
 ('01a11d00-0000-7000-8000-000000000515'::uuid,'artisan.provider_privacy','ACCOUNT','Privacy request update','Review your privacy request.'),
 ('01a11d00-0000-7000-8000-000000000516'::uuid,'artisan.provider_security','SECURITY','Provider security alert','Check your account access and report unfamiliar activity.'),
 ('01a11d00-0000-7000-8000-000000000517'::uuid,'artisan.provider_maintenance','ACTIVITY','Preventive service due','Review your maintenance recommendation.')
) AS notices(id,template,category,title,body);
-- +goose Down
DELETE FROM notification_templates WHERE template_id BETWEEN '01a11d00-0000-7000-8000-000000000501' AND '01a11d00-0000-7000-8000-000000000517';
