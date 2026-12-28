-- +goose Up
-- Professional Services tells its clients, who sign in to other services,
-- about their own work. A mandatory notice (safety, a restriction, a licence)
-- ignores preferences and quiet hours.
INSERT INTO notification_templates(template_id,template_key,version,locale,category,channels,required_variables,
 push_title,push_body,email_subject,email_text,ttl_seconds,status,created_by_service,created_at)
VALUES ('01a11d00-0000-7000-8000-000000000532'::uuid,'professional.client_update',1,'en','TRANSACTIONAL',
 ARRAY['PUSH','EMAIL'],ARRAY['title','message'],'{{title}}','{{message}}','{{title}}','{{message}}',86400,'ACTIVE','notification-service',now()),
 ('01a11d00-0000-7000-8000-000000000533'::uuid,'professional.mandatory_notice',1,'en','SECURITY',
 ARRAY['PUSH','EMAIL'],ARRAY['title','message'],'{{title}}','{{message}}','{{title}}','{{message}}',86400,'ACTIVE','notification-service',now());
-- +goose Down
DELETE FROM notification_templates WHERE template_id IN ('01a11d00-0000-7000-8000-000000000532','01a11d00-0000-7000-8000-000000000533');
