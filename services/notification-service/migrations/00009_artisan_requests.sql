-- +goose Up
INSERT INTO notification_templates(template_id,template_key,version,locale,category,channels,required_variables,
 push_title,push_body,email_subject,email_text,email_html,ttl_seconds,status,created_by_service,created_at) VALUES
('01a11d00-0000-7000-8000-000000000401','artisan.service_request',1,'en','ACTIVITY',ARRAY['EMAIL','PUSH'],ARRAY[]::text[],
 'New service request','Check your Artisan workspace for details.',
 'New service request','Sign in to your Artisan workspace to review the request and respond.',
 '<p>Sign in to your Artisan workspace to review the request and respond.</p>',86400,'ACTIVE','notification-service',now()),
('01a11d00-0000-7000-8000-000000000402','artisan.urgent_request',1,'en','ACTIVITY',ARRAY['EMAIL','PUSH'],ARRAY[]::text[],
 'Urgent service request','Check current availability in your Artisan workspace.',
 'Urgent service request','Sign in to your Artisan workspace to review an urgent request. Check the latest status before responding.',
 '<p>Sign in to your Artisan workspace to review an urgent request. Check the latest status before responding.</p>',900,'ACTIVE','notification-service',now());
-- +goose Down
DELETE FROM notification_templates WHERE template_key IN ('artisan.service_request','artisan.urgent_request') AND version=1;
