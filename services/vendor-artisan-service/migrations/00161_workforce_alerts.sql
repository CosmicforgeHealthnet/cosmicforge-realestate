-- +goose Up
-- Reference the reviewed identity and shortest credential deadline locally.
-- Never put staff identifiers, operational dates or evidence in the broker.
CREATE TABLE artisan_workforce_alerts (
 id uuid PRIMARY KEY,
 event_id uuid NOT NULL UNIQUE,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 qualification_id uuid NOT NULL REFERENCES artisan_worker_checks(id),
 assignment_id uuid REFERENCES artisan_crew_assignments(id),
 kind text NOT NULL CHECK(kind IN ('QUALIFICATION_EXPIRING','SHIFT_ENDING','QUALIFICATION_LOST')),
 deadline timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK((assignment_id IS NULL)=(kind='QUALIFICATION_EXPIRING'))
);
CREATE UNIQUE INDEX artisan_workforce_alert_once ON artisan_workforce_alerts
 (kind,coalesce(assignment_id,qualification_id),deadline);
CREATE INDEX artisan_workforce_alert_workspace ON artisan_workforce_alerts(workspace_id,id DESC);
CREATE INDEX artisan_shift_deadlines ON artisan_worker_shifts(ends_at,eligible_until) WHERE withdrawn_at IS NULL;
CREATE TRIGGER immutable_workforce_alert BEFORE UPDATE OR DELETE ON artisan_workforce_alerts
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- Work still in the field takes precedence over a stale shift. Only a
-- supervisor can act on this projection. Expiry never confirms attendance.
CREATE VIEW artisan_workforce_risks AS
 WITH duties AS NOT MATERIALIZED (
  SELECT w.id AS workspace_id,w.created_by AS owner_id,q.id AS qualification_id,
   sh.id AS shift_id,sh.ends_at,sh.eligible_until,
   EXISTS(SELECT FROM provider_evidence_signals sig WHERE sig.precedence>=3 AND (
     (sig.source_kind='verification' AND sig.source_id IN (q.identity_case,q.trade_case)) OR
     (sig.source_kind='media' AND sig.source_id IN (q.identity_media,q.trade_media)))) AS lost
  FROM artisan_worker_shifts sh
  JOIN artisan_worker_checks q ON q.id=sh.qualification_id
  JOIN provider_staff g ON g.id=q.membership_id AND g.state='ACTIVE' AND 'ARTISAN_FIELD'=ANY(g.permissions)
  JOIN provider_workspaces w ON w.id=g.workspace_id AND w.closed_at IS NULL AND w.legal_type='BUSINESS'
  WHERE sh.withdrawn_at IS NULL AND sh.ends_at>now()
 )
 SELECT DISTINCT workspace_id,owner_id,qualification_id,NULL::uuid AS assignment_id,
  'QUALIFICATION_EXPIRING'::text AS kind,eligible_until AS deadline
 FROM duties WHERE NOT lost AND eligible_until<=now()+interval '7 days'
 UNION ALL
 SELECT d.workspace_id,d.owner_id,d.qualification_id,ca.id,
  CASE WHEN d.lost THEN 'QUALIFICATION_LOST' ELSE 'SHIFT_ENDING' END,d.ends_at
 FROM duties d JOIN artisan_crew_assignments ca ON ca.shift_id=d.shift_id AND ca.released_at IS NULL AND ca.departed_at IS NULL
 JOIN artisan_service_bookings b ON b.id=ca.booking_id AND b.slot_id=ca.slot_id AND b.state='CONFIRMED'
  AND b.visit_state IN ('SCHEDULED','CHECKED_IN','WORKING','PAUSED')
 JOIN artisan_service_slots t ON t.id=b.slot_id AND t.closed_at IS NULL
 WHERE d.lost OR d.ends_at<=now()+interval '1 hour';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_workforce_alerts) THEN
  RAISE EXCEPTION 'retain workforce alert history';
 END IF;
END $$;
-- +goose StatementEnd
DROP VIEW artisan_workforce_risks;
DROP INDEX artisan_shift_deadlines;
DROP TABLE artisan_workforce_alerts;
