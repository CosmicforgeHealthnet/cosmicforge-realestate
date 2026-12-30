-- +goose Up
-- The summary names no property, person or price.
INSERT INTO notification_templates(template_id,template_key,version,locale,category,channels,required_variables,
 push_title,push_body,email_subject,email_text,email_html,ttl_seconds,status,created_by_service,created_at)
VALUES('01a11d00-0000-7000-8000-000000000563','property.claim_update',1,'en','TRANSACTIONAL',ARRAY['PUSH','EMAIL'],ARRAY['summary'],
 'Property claim','{{summary}}','Your property claim','{{summary}} Open Ownesto Property Operations to see it.',
 '<p>{{summary}}</p><p>Open Ownesto Property Operations to see it.</p>',172800,'ACTIVE','notification-service',now());
-- +goose Down
DELETE FROM notification_templates WHERE template_id='01a11d00-0000-7000-8000-000000000563';
