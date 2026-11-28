-- Property-manager operational templates (version 1, English): a mandate
-- the manager holds changed at its source, and a handover opened after an
-- agreement ended. Activity category: subject to the recipient's channel
-- preferences in property-manager-service before they are requested.

-- +goose Up
INSERT INTO notification_templates (template_id, template_key, version, locale, category, channels, required_variables,
    push_title, push_body, email_subject, email_text, email_html, sms_text, ttl_seconds, status, created_by_service, created_at) VALUES
('01a11d00-0000-7000-8000-000000000202', 'manager.mandate_updated', 1, 'en', 'ACTIVITY', ARRAY['EMAIL'], ARRAY['property_ref','status'],
 NULL, NULL,
 'Mandate update: {{status}}',
 'A property owner changed your management mandate for property {{property_ref}}. It is now {{status}}. Open your CosmicForge manager workspace for details.',
 '<p>A property owner changed your management mandate for property {{property_ref}}.</p><p>It is now <strong>{{status}}</strong>.</p><p>Open your CosmicForge manager workspace for details.</p>',
 NULL, 604800, 'ACTIVE', 'notification-service', now()),
('01a11d00-0000-7000-8000-000000000203', 'manager.handover_opened', 1, 'en', 'ACTIVITY', ARRAY['EMAIL'], ARRAY['agreement_ref','due_at'],
 NULL, NULL,
 'Handover opened for agreement {{agreement_ref}}',
 'Your management agreement {{agreement_ref}} has ended and a handover is open. Return keys and documents, close open tasks and settle balances by {{due_at}}.',
 '<p>Your management agreement {{agreement_ref}} has ended and a handover is open.</p><p>Return keys and documents, close open tasks and settle balances by {{due_at}}.</p>',
 NULL, 604800, 'ACTIVE', 'notification-service', now());

-- +goose Down
DELETE FROM notification_templates WHERE template_id IN ('01a11d00-0000-7000-8000-000000000202','01a11d00-0000-7000-8000-000000000203');
