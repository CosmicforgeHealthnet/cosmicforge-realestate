-- +goose Up
-- Project hires reuse the managed reservation, payment and return ledgers.
-- One signed equipment line cannot reserve multiple serials or be reissued.
CREATE TABLE project_equipment_hires (
 request_id uuid PRIMARY KEY REFERENCES managed_supply_requests(id),
 contract_id uuid NOT NULL,
 line_id uuid NOT NULL,
 source_domain text NOT NULL CHECK(source_domain IN ('individual-owner','business-operations')),
 grant_id uuid NOT NULL,
 contractor uuid NOT NULL,
 inspector uuid NOT NULL CHECK(inspector<>contractor),
 digest text NOT NULL CHECK(length(digest)=64),
 boq_version bigint NOT NULL CHECK(boq_version>0),
 item jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(contract_id,line_id),
 CHECK(item ?& ARRAY['kind','id','equipment','ceiling_minor'] AND item->>'kind'='EQUIPMENT' AND (item->>'id')::uuid=line_id)
);
CREATE TRIGGER project_equipment_hire_immutable BEFORE UPDATE OR DELETE ON project_equipment_hires
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- Only a fully reconciled hire contributes to project acceptance. Keep the
-- financial identifiers, personal data and actual inspection media private.
CREATE VIEW project_equipment_outcomes AS
SELECT h.request_id,h.contract_id,h.line_id,h.source_domain,h.grant_id,h.contractor,h.inspector,h.digest,
jsonb_build_object(
 'line_id',h.line_id,'request_id',h.request_id,
 'amount_minor',(h.item->>'ceiling_minor')::bigint-(b.agreement->>'refunded_minor')::bigint,
 'evidence_digest',encode(sha256(convert_to(jsonb_build_array(h.digest,h.line_id,b.id,b.agreement->>'digest',i.invoice->>'digest',
    b.agreement->>'usage_minutes',b.agreement->>'refunded_minor',c.decision_id,r.decision_id,b.version)::text,'UTF8')),'hex'),
 'hire',jsonb_build_object('agreement_digest',b.agreement->>'digest','invoice_digest',i.invoice->>'digest',
    'usage_minutes',(b.agreement->>'usage_minutes')::bigint,'refunded_deposit_minor',(b.agreement->>'refunded_minor')::bigint)
) payload
FROM project_equipment_hires h
JOIN vendor_rentals b ON b.id=h.request_id AND b.state='CLOSED' AND b.handed_at IS NOT NULL AND b.returned_at IS NOT NULL
JOIN managed_rental_invoices i ON i.request_id=h.request_id AND i.source_domain=h.source_domain
JOIN managed_rental_decisions c ON c.rental_id=b.id AND c.action='CONFIRM_RENTAL'
JOIN managed_rental_decisions r ON r.rental_id=b.id AND r.action='RETURN_RENTAL' AND r.version>c.version
WHERE b.equipment_id=(h.item#>>'{equipment,equipment_id}')::uuid AND (b.agreement->>'damage_minor')::bigint=0
 AND (b.agreement->>'refunded_minor')::bigint=(h.item#>>'{equipment,rental_deposit_minor}')::bigint;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM project_equipment_hires) THEN
 RAISE EXCEPTION 'retain project hire evidence';
 END IF;
END
$$;
-- +goose StatementEnd
DROP VIEW project_equipment_outcomes;
DROP TABLE project_equipment_hires;
