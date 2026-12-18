-- +goose Up
CREATE TABLE vendor_order_notes (
 id uuid PRIMARY KEY,
 order_id uuid NOT NULL REFERENCES vendor_seller_orders(id),
 order_version bigint NOT NULL CHECK(order_version>0),
 author_id uuid NOT NULL REFERENCES domain_accounts(id),
 note text NOT NULL CHECK(length(note) BETWEEN 3 AND 1500),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX vendor_order_notes_newest ON vendor_order_notes(order_id,id DESC);
CREATE TRIGGER immutable_order_note BEFORE UPDATE OR DELETE ON vendor_order_notes FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

CREATE TABLE vendor_order_disputes (
 id uuid PRIMARY KEY,
 line_id uuid NOT NULL REFERENCES vendor_order_lines(id),
 reason text NOT NULL CHECK(reason IN ('QUALITY','DELIVERY','PAYMENT','WARRANTY','COUNTERFEIT','FRAUD','CONTRACT','RETURN','MIXED')),
 detail text NOT NULL CHECK(length(detail) BETWEEN 10 AND 1500),
 evidence uuid[] NOT NULL CHECK(cardinality(evidence)<=8),
 order_version bigint NOT NULL CHECK(order_version>0),
 digest text NOT NULL CHECK(length(digest)=64),
 version bigint NOT NULL DEFAULT 1,
 state text NOT NULL CHECK(state IN ('PENDING','REJECTED','APPEALED','UPHELD','PARTIALLY_UPHELD','RESOLVED')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 next_check timestamptz DEFAULT now(),
 admin_case uuid UNIQUE,
 outcome text CHECK(outcome IN ('UPHELD','PARTIALLY_UPHELD','REJECTED')),
 proposed_by uuid, decided_by uuid, decided_at timestamptz,
 grounds text,
 appeal_digest text CHECK(length(appeal_digest)=64),
 appealed_at timestamptz,
 appeal_case uuid UNIQUE,
 appeal_outcome text CHECK(appeal_outcome IN ('UPHELD','OVERTURNED')),
 appeal_proposed_by uuid, appeal_decided_by uuid, appeal_decided_at timestamptz,
 acknowledgement text, resolved_at timestamptz,
 UNIQUE(line_id,reason),
 CHECK ((next_check IS NOT NULL)=(state IN ('PENDING','APPEALED'))),
 CHECK ((state='RESOLVED')=(resolved_at IS NOT NULL AND acknowledgement IS NOT NULL)),
 CHECK ((state='PENDING')=(outcome IS NULL)),
 CHECK (outcome IS NULL OR (admin_case IS NOT NULL AND proposed_by IS NOT NULL AND decided_by IS NOT NULL AND proposed_by<>decided_by AND decided_at IS NOT NULL)),
 CHECK (appeal_digest IS NULL OR (outcome='REJECTED' AND grounds IS NOT NULL AND appealed_at IS NOT NULL)),
 CHECK (appeal_outcome IS NULL OR (appeal_digest IS NOT NULL AND appeal_case IS NOT NULL AND appeal_case<>admin_case AND appeal_proposed_by IS NOT NULL AND appeal_decided_by IS NOT NULL AND appeal_proposed_by<>appeal_decided_by AND appeal_decided_at IS NOT NULL))
);
CREATE INDEX vendor_order_disputes_due ON vendor_order_disputes(next_check,id) WHERE next_check IS NOT NULL;
CREATE VIEW vendor_order_dispute_status AS
 SELECT d.id,d.line_id,o.id order_id,o.workspace_id,q.buyer_ref,
 jsonb_strip_nulls(jsonb_build_object('id',d.id,'order_id',o.id,'line_id',d.line_id,'version',d.version,'state',d.state,'reason',d.reason,
 'created_at',d.created_at,'decision',d.outcome,'decided_at',d.decided_at,'appealed_at',d.appealed_at,'appeal_decision',d.appeal_outcome,
 'appeal_decided_at',d.appeal_decided_at,'resolved_at',d.resolved_at)) summary,
 d.state NOT IN ('REJECTED','RESOLVED') unresolved
 FROM vendor_order_disputes d JOIN vendor_order_lines l ON l.id=d.line_id JOIN vendor_seller_orders o ON o.id=l.order_id
 JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id;

ALTER VIEW provider_open_commitments RENAME TO provider_before_order_dispute_commitments;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_before_order_dispute_commitments
 UNION ALL SELECT workspace_id,'VENDOR','ORDER_DISPUTE',id FROM vendor_order_dispute_status WHERE unresolved;
ALTER VIEW provider_communication_resources RENAME TO provider_before_order_dispute_resources;
CREATE VIEW provider_communication_resources AS
 SELECT * FROM provider_before_order_dispute_resources
 UNION ALL SELECT 'DISPUTE',id,workspace_id,buyer_ref,'marketplace',NULL::uuid FROM vendor_order_dispute_status WHERE unresolved;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_order_disputes) OR EXISTS(SELECT FROM vendor_order_notes)
 THEN RAISE EXCEPTION 'retain order disputes and order notes'; END IF;
END $$;
-- +goose StatementEnd
DROP VIEW provider_communication_resources;
ALTER VIEW provider_before_order_dispute_resources RENAME TO provider_communication_resources;
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_order_dispute_commitments RENAME TO provider_open_commitments;
DROP VIEW vendor_order_dispute_status;
DROP TABLE vendor_order_disputes,vendor_order_notes;
