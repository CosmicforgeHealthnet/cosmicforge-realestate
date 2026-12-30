-- +goose Up
-- Messages about linked Ownesto accounts. They go to both sides and are
-- security notices: a person cannot switch them off.
INSERT INTO notification_templates (template_id, template_key, version, locale, category, channels, required_variables,
    push_title, push_body, email_subject, email_text, email_html, sms_text, ttl_seconds, status, created_by_service, created_at) VALUES
('01a11d00-0000-7000-8000-000000000020', 'account.link_code', 1, 'en', 'SECURITY', ARRAY['EMAIL','SMS'], ARRAY['code','app'],
 NULL, NULL,
 'Confirm this address for linking Ownesto accounts',
 'Someone using {{app}} wants to find an Ownesto account by this address. If it was you, enter the code {{code}}. It expires in 10 minutes. If it was not you, ignore this message and give the code to nobody.',
 '<p>Someone using {{app}} wants to find an Ownesto account by this address.</p><p>If it was you, enter the code <strong>{{code}}</strong>. It expires in 10 minutes.</p><p>If it was not you, ignore this message and give the code to nobody.</p>',
 'Ownesto: {{code}} confirms this contact for linking accounts in {{app}}. Expires in 10 minutes. Not you? Give it to nobody.', 600, 'ACTIVE', 'notification-service', now()),
('01a11d00-0000-7000-8000-000000000021', 'account.link_notice', 1, 'en', 'SECURITY', ARRAY['PUSH','EMAIL','SMS'], ARRAY['summary'],
 'Linked accounts', '{{summary}}',
 'Your linked Ownesto accounts',
 '{{summary}} You can see and change this under Connected accounts in the app. If this was not you, report the link there.',
 '<p>{{summary}}</p><p>You can see and change this under Connected accounts in the app. If this was not you, report the link there.</p>',
 '{{summary}} Not you? Report it under Connected accounts in the app.', 172800, 'ACTIVE', 'notification-service', now());

-- +goose Down
DELETE FROM notification_templates WHERE template_id IN ('01a11d00-0000-7000-8000-000000000020', '01a11d00-0000-7000-8000-000000000021');
