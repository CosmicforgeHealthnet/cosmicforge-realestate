-- +goose Up
-- Reminders are durable requests to Notification. Keep the underlying proof
-- and policy references local, including when a delivery is retried.
ALTER TABLE provider_activity_notices
 ADD COLUMN renewal_kind text,
 ADD COLUMN renewal_id uuid,
 ADD CONSTRAINT provider_renewal_scope CHECK (
    (template_key <> 'artisan.provider_renewal' AND renewal_kind IS NULL AND renewal_id IS NULL)
 OR (template_key = 'artisan.provider_renewal' AND category='ACCOUNT' AND workspace_id IS NOT NULL
     AND renewal_kind IS NOT NULL AND renewal_kind IN ('ELIGIBILITY','INSURANCE') AND renewal_id IS NOT NULL));
CREATE UNIQUE INDEX provider_renewal_once ON provider_activity_notices
 (recipient_id,workspace_id,renewal_kind,renewal_id,expires_at) WHERE renewal_id IS NOT NULL;
CREATE INDEX provider_review_deadline ON provider_eligibility_reviews(expires_at,category_case_id) WHERE state='APPROVED';
CREATE INDEX provider_cover_deadline ON provider_cover_checks(valid_until,policy_id) WHERE status='VERIFIED';

CREATE VIEW provider_upcoming_renewals AS
WITH active AS NOT MATERIALIZED (
 SELECT w.id AS workspace_id,w.created_by AS recipient_id,g.role,g.category_case_id,r.expires_at
 FROM provider_category_grants g
 JOIN provider_role_grants a ON a.id=g.role_id AND a.state='ACTIVE'
 JOIN provider_workspaces w ON w.id=g.workspace_id AND w.closed_at IS NULL
 JOIN provider_workspace_memberships m ON m.workspace_id=w.id AND m.account_id=w.created_by AND m.membership='OWNER'
 JOIN provider_eligibility_reviews r ON r.category_case_id=g.category_case_id AND r.state='APPROVED'
 JOIN provider_workspace_verification_cases l ON l.id=r.legal_case_id AND l.workspace_id=w.id AND l.superseded_by IS NULL
   AND l.verification_id=r.legal_verification_id
 JOIN provider_category_verification_cases c ON c.id=g.category_case_id AND c.workspace_id=w.id AND c.superseded_by IS NULL
   AND c.verification_id=r.category_verification_id
 WHERE g.state='ACTIVE' AND r.expires_at>now()
)
SELECT workspace_id,recipient_id,'ELIGIBILITY'::text AS renewal_kind,category_case_id AS renewal_id,expires_at
FROM active WHERE expires_at<=now()+interval '7 days'
UNION ALL
-- Personal employee cover belongs to the worker. Other cover belongs to
-- the workspace owner. Never reroute a departed worker's reminder.
SELECT a.workspace_id,p.created_by,'INSURANCE',p.id,h.valid_until
FROM active a JOIN provider_cover_versions p USING(workspace_id,role,category_case_id)
JOIN provider_cover_checks h ON h.policy_id=p.id
WHERE h.status='VERIFIED' AND p.starts_at<=now() AND h.valid_until<=p.ends_at
  AND h.valid_until>now() AND h.valid_until<=now()+interval '7 days'
  AND ((p.membership_id IS NULL AND p.created_by=a.recipient_id) OR EXISTS(
   SELECT FROM provider_staff s WHERE s.id=p.membership_id AND s.workspace_id=a.workspace_id
    AND s.account_id=p.created_by AND p.subject_type='USER' AND p.subject_id=s.account_id
    AND s.state='ACTIVE' AND 'ARTISAN_FIELD'=ANY(s.permissions)))
  AND NOT EXISTS(SELECT FROM provider_evidence_signals sig WHERE sig.precedence>=3
    AND ((sig.source_kind='media' AND sig.source_id=p.evidence)
      OR (sig.source_kind='verification' AND sig.source_id=p.verification_id)));
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_activity_notices WHERE renewal_id IS NOT NULL) THEN
  RAISE EXCEPTION 'retain renewal notice requests and receipts';
 END IF;
END $$;
-- +goose StatementEnd
DROP VIEW provider_upcoming_renewals;
DROP INDEX provider_cover_deadline;
DROP INDEX provider_review_deadline;
DROP INDEX provider_renewal_once;
ALTER TABLE provider_activity_notices DROP CONSTRAINT provider_renewal_scope,
 DROP COLUMN renewal_kind, DROP COLUMN renewal_id;
