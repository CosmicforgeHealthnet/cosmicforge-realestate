-- +goose Up
-- These fixed templates include no identifiers, personal data or direct links.
INSERT INTO notification_templates(template_id,template_key,version,locale,category,channels,required_variables,
 push_title,push_body,email_subject,email_text,email_html,ttl_seconds,status,created_by_service,created_at)
SELECT id,template,1,'en',category,ARRAY['EMAIL','PUSH'],ARRAY[]::text[],
 title,body,title,'Sign in to CosmicForge Vendor and Artisan. '||body,
 '<p>Sign in to CosmicForge Vendor and Artisan. '||body||'</p>',
 CASE WHEN category='SECURITY' THEN 3600 ELSE 86400 END,'ACTIVE','notification-service',now()
FROM(VALUES
 ('01a11d00-0000-7000-8000-000000000518'::uuid,'artisan.provider_publication','TRANSACTIONAL','Listing review','Check your listing status before offering goods or services.'),
 ('01a11d00-0000-7000-8000-000000000519'::uuid,'artisan.provider_staff','ACCOUNT','Team access changed','Review the current team permissions.'),
 ('01a11d00-0000-7000-8000-000000000520'::uuid,'artisan.provider_rfq','ACTIVITY','Quotation activity','Review the request and its current deadline.'),
 ('01a11d00-0000-7000-8000-000000000522'::uuid,'artisan.provider_attendance','TRANSACTIONAL','Attendance review','Review the decision on your team attendance records.')
) AS notices(id,template,category,title,body);
-- +goose Down
DELETE FROM notification_templates WHERE template_id BETWEEN '01a11d00-0000-7000-8000-000000000518' AND '01a11d00-0000-7000-8000-000000000522';
