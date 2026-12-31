-- +goose Up
-- Payments that a customer started on a receivable that the company's
-- finance staff approved. The obligation stays the one record of what is
-- owed. A row only follows its payment until the money is settled.
CREATE TABLE customer_collections(
 obligation_id uuid NOT NULL,organisation_id uuid NOT NULL,attempt int NOT NULL CHECK(attempt BETWEEN 1 AND 100),
 record_kind text NOT NULL CHECK(record_kind IN ('rent_obligation','deposit_obligation','closing_milestone')),record_id uuid NOT NULL,
 customer_id uuid NOT NULL CHECK(substring(customer_id::text,15,1)='7'),business_ref text NOT NULL UNIQUE CHECK(length(business_ref) BETWEEN 3 AND 200),
 quote_id uuid NOT NULL,intent_id uuid NOT NULL UNIQUE,component text NOT NULL CHECK(length(component) BETWEEN 2 AND 40),role text NOT NULL CHECK(role IN ('CORPORATE_OWNER','DEVELOPER')),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),currency text NOT NULL CHECK(currency~'^[A-Z]{3}$'),authority_id uuid NOT NULL,
 state text NOT NULL DEFAULT 'OPEN' CHECK(state IN ('OPEN','DIVIDED','SETTLED','ENDED')),reason text NOT NULL DEFAULT '' CHECK(length(reason)<=80),
 attempts int NOT NULL DEFAULT 0 CHECK(attempts>=0),next_attempt_at timestamptz NOT NULL,created_at timestamptz NOT NULL,updated_at timestamptz NOT NULL,
 PRIMARY KEY(obligation_id,attempt),FOREIGN KEY(organisation_id,obligation_id) REFERENCES financial_obligations(organisation_id,id)
);
CREATE UNIQUE INDEX customer_collections_live ON customer_collections(obligation_id) WHERE state<>'ENDED';
CREATE INDEX customer_collections_due ON customer_collections(next_attempt_at) WHERE state IN ('OPEN','DIVIDED');

-- What a customer can pay now, for the company's part of their matters.
-- +goose StatementBegin
CREATE FUNCTION market_payables(customer uuid) RETURNS TABLE(domain text,id uuid) LANGUAGE sql STABLE SET search_path FROM CURRENT AS $fn$
 SELECT x.domain,x.id FROM market_customer_records('marketplace-service:account:'||customer::text) x
 JOIN financial_obligations o ON o.organisation_id=x.organisation_id AND o.source_type='CONTRACT' AND o.source_reference=x.domain||':'||x.id::text AND o.direction='RECEIVABLE' AND o.amount_minor>o.settled_minor
 WHERE x.domain IN ('rent_obligation','deposit_obligation','closing_milestone') AND x.state NOT IN ('SETTLED','HELD','EVIDENCED','CONFIRMED','WAIVED','CANCELLED')
 AND (o.state='APPROVED' OR o.state='PAYMENT_REQUESTED' AND (SELECT c.state FROM customer_collections c WHERE c.obligation_id=o.id ORDER BY c.attempt DESC LIMIT 1)='ENDED')
$fn$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $guard$ BEGIN
 IF EXISTS(SELECT FROM customer_collections) THEN RAISE EXCEPTION 'retain customer payments'; END IF;
END $guard$;
-- +goose StatementEnd
DROP FUNCTION market_payables(uuid);
DROP TABLE customer_collections;
