-- Property-manager reminder and privacy templates (version 1, English): a
-- report due within a day, and an update on the manager's own privacy
-- request. Activity category: subject to the recipient's channel preferences
-- in property-manager-service before they are requested.

-- +goose Up
INSERT INTO notification_templates (template_id, template_key, version, locale, category, channels, required_variables,
    push_title, push_body, email_subject, email_text, email_html, sms_text, ttl_seconds, status, created_by_service, created_at) VALUES
('01a11d00-0000-7000-8000-000000000301', 'manager.report_due', 1, 'en', 'ACTIVITY', ARRAY['EMAIL'], ARRAY['report_ref','due_at'],
 NULL, NULL,
 'Report due {{due_at}}',
 'Your scheduled report {{report_ref}} is due by {{due_at}}. Review the draft, add your summary and submit it in your CosmicForge manager workspace.',
 '<p>Your scheduled report {{report_ref}} is due by <strong>{{due_at}}</strong>.</p><p>Review the draft, add your summary and submit it in your CosmicForge manager workspace.</p>',
 NULL, 172800, 'ACTIVE', 'notification-service', now()),
('01a11d00-0000-7000-8000-000000000302', 'manager.privacy_request_updated', 1, 'en', 'ACTIVITY', ARRAY['EMAIL'], ARRAY['request_ref','status'],
 NULL, NULL,
 'Your privacy request is {{status}}',
 'Your privacy request {{request_ref}} is now {{status}}. Open your CosmicForge manager workspace for details.',
 '<p>Your privacy request {{request_ref}} is now <strong>{{status}}</strong>.</p><p>Open your CosmicForge manager workspace for details.</p>',
 NULL, 604800, 'ACTIVE', 'notification-service', now());

-- +goose Down
DELETE FROM notification_templates WHERE template_id IN ('01a11d00-0000-7000-8000-000000000301','01a11d00-0000-7000-8000-000000000302');
