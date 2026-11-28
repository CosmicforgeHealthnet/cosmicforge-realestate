-- Owner security template: a delegated property manager revoked an access
-- grant under the mandate's explicit access.revoke authority.

-- +goose Up
INSERT INTO notification_templates (template_id, template_key, version, locale, category, channels, required_variables,
    push_title, push_body, email_subject, email_text, email_html, sms_text, ttl_seconds, status, created_by_service, created_at) VALUES
('01a11d00-0000-7000-8000-000000000204', 'owner.access_revoked_by_manager', 1, 'en', 'SECURITY', ARRAY['PUSH','EMAIL'], ARRAY['principal_label','device_label','reason_code'],
 'Access revoked by your manager', 'Your property manager revoked access for {{principal_label}} through {{device_label}} ({{reason_code}}).',
 'Access revoked by your manager - CosmicForge',
 'Your property manager revoked access for {{principal_label}} through {{device_label}}. Reason: {{reason_code}}. Open the CosmicForge owner app for details.',
 '<p>Your property manager revoked access for {{principal_label}} through {{device_label}}.</p><p>Reason: {{reason_code}}.</p><p>Open the CosmicForge owner app for details.</p>',
 NULL, 3600, 'ACTIVE', 'notification-service', now());

-- +goose Down
DELETE FROM notification_templates WHERE template_id = '01a11d00-0000-7000-8000-000000000204';
