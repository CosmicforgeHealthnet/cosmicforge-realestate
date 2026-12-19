-- +goose Up
INSERT INTO notification_templates(template_id,template_key,version,locale,category,channels,required_variables,
 push_title,push_body,ttl_seconds,status,created_by_service,created_at)
VALUES ('01a11d00-0000-7000-8000-000000000530'::uuid,'marketplace.claim_changed',1,'en','TRANSACTIONAL',
 ARRAY['PUSH'],ARRAY[]::text[],'Claim update','Sign in to check the latest decision or action required on your claim.',900,'ACTIVE','notification-service',now()),
 ('01a11d00-0000-7000-8000-000000000531'::uuid,'artisan.provider_renewal',1,'en','ACCOUNT',
 ARRAY['PUSH'],ARRAY[]::text[],'Renewal reminder','Credentials or insurance are approaching expiry. Check your workspace requirements.',900,'ACTIVE','notification-service',now());
UPDATE notification_templates SET channels=ARRAY['EMAIL','PUSH'],email_subject=push_title,email_text=push_body
 WHERE template_id='01a11d00-0000-7000-8000-000000000531';
-- +goose Down
DELETE FROM notification_templates WHERE template_id IN ('01a11d00-0000-7000-8000-000000000530','01a11d00-0000-7000-8000-000000000531');
