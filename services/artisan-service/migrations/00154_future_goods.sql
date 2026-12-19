-- +goose Up
-- These are demand schedules. Each release needs a fresh, accepted quote,
-- an ordinary stock hold and independent payer authority.
CREATE TABLE vendor_goods_schedules (
 id uuid PRIMARY KEY,
 buyer_ref uuid NOT NULL,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 model text NOT NULL CHECK(model IN ('BACKORDER','PREORDER','RECURRING')),
 requested jsonb NOT NULL,
 starts_at timestamptz NOT NULL,
 interval_days integer NOT NULL,
 occurrences integer NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK((model='RECURRING' AND interval_days BETWEEN 1 AND 365 AND occurrences BETWEEN 2 AND 52)
 OR (model<>'RECURRING' AND interval_days=0 AND occurrences=1))
);
CREATE INDEX goods_schedule_seller ON vendor_goods_schedules(workspace_id,id DESC);
CREATE INDEX goods_schedule_buyer ON vendor_goods_schedules(buyer_ref,id DESC);
CREATE TABLE vendor_goods_proposals (
 schedule_id uuid PRIMARY KEY REFERENCES vendor_goods_schedules(id),
 proposed jsonb NOT NULL,
 ceiling_minor bigint NOT NULL CHECK(ceiling_minor>0),
 expires_at timestamptz NOT NULL,
 terms_digest text UNIQUE NOT NULL CHECK(terms_digest ~ '^[0-9a-f]{64}$'),
 offered_by uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE vendor_goods_schedule_decisions (
 schedule_id uuid NOT NULL REFERENCES vendor_goods_schedules(id),
 action text NOT NULL CHECK(action IN ('ACCEPT','CANCEL')),
 actor_ref uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(schedule_id,action)
);
CREATE TABLE vendor_goods_releases (
 schedule_id uuid NOT NULL REFERENCES vendor_goods_proposals(schedule_id),
 occurrence int NOT NULL CHECK(occurrence BETWEEN 1 AND 52),
 checkout_id uuid NOT NULL UNIQUE,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(schedule_id,occurrence)
);
CREATE TRIGGER goods_schedule_fixed BEFORE UPDATE OR DELETE ON vendor_goods_schedules
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER goods_proposal_fixed BEFORE UPDATE OR DELETE ON vendor_goods_proposals
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER goods_decision_fixed BEFORE UPDATE OR DELETE ON vendor_goods_schedule_decisions
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER goods_release_fixed BEFORE UPDATE OR DELETE ON vendor_goods_releases
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE VIEW vendor_goods_schedule_status AS
 SELECT s.*,p.proposed,p.ceiling_minor,p.terms_digest,p.expires_at,
 CASE WHEN c.action IS NOT NULL THEN 'CANCELLED'
 WHEN a.action IS NOT NULL AND now()>=s.starts_at+((s.occurrences-1)*s.interval_days+1)*interval '24 hours' THEN 'ENDED'
 WHEN a.action IS NOT NULL THEN 'ACCEPTED'
 WHEN now()>=least(p.expires_at,s.starts_at+interval '24 hours') THEN 'EXPIRED'
 WHEN p.schedule_id IS NULL THEN 'REQUESTED'
 ELSE 'OFFERED' END state
 FROM vendor_goods_schedules s LEFT JOIN vendor_goods_proposals p ON p.schedule_id=s.id
 LEFT JOIN vendor_goods_schedule_decisions c ON c.schedule_id=s.id AND c.action='CANCEL'
 LEFT JOIN vendor_goods_schedule_decisions a ON a.schedule_id=s.id AND a.action='ACCEPT';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_goods_schedules) THEN
  RAISE EXCEPTION 'retain scheduled purchase terms and checkout references';
 END IF;
END $$;
-- +goose StatementEnd
DROP VIEW vendor_goods_schedule_status;
DROP TABLE vendor_goods_releases,vendor_goods_schedule_decisions,vendor_goods_proposals,vendor_goods_schedules;
