-- +goose Up
INSERT INTO notification_templates(template_id,template_key,version,locale,category,channels,required_variables,
 push_title,push_body,ttl_seconds,status,created_by_service,created_at)
VALUES ('01a11d00-0000-7000-8000-000000000528'::uuid,'admin.provider_escalation',1,'en','TRANSACTIONAL',
 ARRAY['PUSH'],ARRAY[]::text[],'Review deadline passed','Open your case queue to check overdue work.',900,'ACTIVE','notification-service',now());
-- +goose Down
DELETE FROM notification_templates WHERE template_id='01a11d00-0000-7000-8000-000000000528';
