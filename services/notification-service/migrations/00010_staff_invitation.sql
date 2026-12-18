-- +goose Up
INSERT INTO notification_templates(template_id,template_key,version,locale,category,channels,required_variables,
 email_subject,email_text,email_html,ttl_seconds,status,created_by_service,created_at) VALUES
('01a11d00-0000-7000-8000-000000000403','artisan.staff_invitation',1,'en','ACCOUNT',ARRAY['EMAIL'],ARRAY[]::text[],
 'CosmicForge staff invitation',
 'You have a staff invitation. Sign in to CosmicForge Vendor & Artisan with this email address and open Staff to review it. Invitations expire after 72 hours. If you did not expect this invitation, you can ignore it.',
 '<p>You have a staff invitation. Sign in to CosmicForge Vendor &amp; Artisan with this email address and open Staff to review it.</p><p>Invitations expire after 72 hours. If you did not expect this invitation, you can ignore it.</p>',
 86400,'ACTIVE','notification-service',now());
-- +goose Down
DELETE FROM notification_templates WHERE template_key='artisan.staff_invitation' AND version=1;
