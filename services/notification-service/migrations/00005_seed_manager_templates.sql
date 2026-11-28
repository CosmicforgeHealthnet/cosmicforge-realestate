-- Property-manager domain templates (version 1, English). The secret
-- invitation link is a template variable delivered by email only; template
-- versions are immutable once seeded.

-- +goose Up
INSERT INTO notification_templates (template_id, template_key, version, locale, category, channels, required_variables,
    push_title, push_body, email_subject, email_text, email_html, sms_text, ttl_seconds, status, created_by_service, created_at) VALUES
('01a11d00-0000-7000-8000-000000000201', 'manager.staff_invitation', 1, 'en', 'SECURITY', ARRAY['EMAIL'], ARRAY['firm_name','role_name','accept_url','expires_at'],
 NULL, NULL,
 'Invitation to join {{firm_name}} on CosmicForge',
 'You have been invited to join {{firm_name}} as {{role_name}} on CosmicForge. Accept before {{expires_at}}: {{accept_url}} If you did not expect this invitation, ignore this email.',
 '<p>You have been invited to join {{firm_name}} as {{role_name}} on CosmicForge.</p><p><a href="{{accept_url}}">Accept the invitation</a> before {{expires_at}}.</p><p>If you did not expect this invitation, ignore this email.</p>',
 NULL, 604800, 'ACTIVE', 'notification-service', now());

-- +goose Down
DELETE FROM notification_templates WHERE template_id IN ('01a11d00-0000-7000-8000-000000000201');
