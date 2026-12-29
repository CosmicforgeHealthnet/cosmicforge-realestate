-- +goose Up
-- An approved company also takes repairs under its owner's account. Those jobs
-- keep it from closing, as they already do for an individual provider.
ALTER VIEW provider_open_commitments RENAME TO provider_before_company_repairs;
CREATE VIEW provider_open_commitments AS
 WITH company AS (SELECT w.id,w.created_by FROM provider_workspaces w JOIN provider_role_grants g ON g.workspace_id=w.id AND g.role='ARTISAN' WHERE w.legal_type='BUSINESS')
 SELECT workspace_id,role,kind,resource_id FROM provider_before_company_repairs
 UNION SELECT w.id,'ARTISAN','BUSINESS_QUOTE',q.id FROM quote_requests q JOIN company w ON w.created_by=q.artisan_account_id WHERE q.state IN ('REQUESTED','SUBMITTED')
 UNION SELECT w.id,'ARTISAN','OWNER_ASSIGNMENT',r.id FROM owner_work_requests r JOIN company w ON w.created_by=r.provider_ref WHERE r.status NOT IN ('CANCELLED','COMPLETED')
 UNION SELECT w.id,'ARTISAN','BUSINESS_WORK',r.id FROM work_requests r JOIN company w ON w.created_by=r.artisan_account_id WHERE r.state IN ('OFFERED','ACCEPTED','ON_SITE')
 UNION SELECT w.id,'ARTISAN','BUSINESS_WARRANTY',r.id FROM warranties r JOIN company w ON w.created_by=r.artisan_account_id WHERE r.state='CLAIMED' OR r.state='ACTIVE' AND r.expires_at>now()
 UNION SELECT w.id,'ARTISAN','OWNER_WORK',r.id FROM owner_work_requests r JOIN owner_work_quotes q ON q.work_request_id=r.id JOIN company w ON w.created_by=q.artisan_account_id
 WHERE r.status NOT IN ('CANCELLED','COMPLETED') AND (r.selected_quote_id=q.id OR r.selected_quote_id IS NULL AND (q.valid_until IS NULL OR q.valid_until>now()));

-- +goose Down
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_company_repairs RENAME TO provider_open_commitments;
