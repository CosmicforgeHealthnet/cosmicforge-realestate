-- +goose Up
-- What the email provider reports after it accepted a message, and the
-- addresses that get no optional mail because they refuse it or complained.
ALTER TABLE notification_deliveries DROP CONSTRAINT notification_deliveries_receipt_status_check;
ALTER TABLE notification_deliveries ADD CONSTRAINT notification_deliveries_receipt_status_check
 CHECK (receipt_status IN ('NONE','DELAYED','DELIVERED','READ','BOUNCED','FAILED','COMPLAINED'));
CREATE INDEX notification_deliveries_provider_message_idx ON notification_deliveries (provider, provider_message_id) WHERE provider_message_id IS NOT NULL;

CREATE TABLE delivery_receipts (
    provider             text        NOT NULL,
    event_id             text        NOT NULL CHECK (char_length(event_id) BETWEEN 1 AND 200),
    delivery_id          uuid        NOT NULL REFERENCES notification_deliveries (delivery_id),
    event_type           text        NOT NULL,
    receipt_status       text        NOT NULL CHECK (receipt_status IN ('DELAYED','DELIVERED','BOUNCED','FAILED','COMPLAINED')),
    permanent            boolean     NOT NULL,
    occurred_at          timestamptz NOT NULL,
    received_at          timestamptz NOT NULL,
    PRIMARY KEY (provider, event_id)
);
CREATE INDEX delivery_receipts_delivery_idx ON delivery_receipts (delivery_id);
CREATE INDEX delivery_receipts_received_idx ON delivery_receipts (received_at);

CREATE TABLE email_suppressions (
    address              text        PRIMARY KEY CHECK (address = lower(address)),
    reason               text        NOT NULL CHECK (reason IN ('BOUNCED','COMPLAINED')),
    delivery_id          uuid        NOT NULL REFERENCES notification_deliveries (delivery_id),
    created_at           timestamptz NOT NULL
);
CREATE INDEX email_suppressions_delivery_idx ON email_suppressions (delivery_id);

-- +goose Down
DROP TABLE email_suppressions;
DROP TABLE delivery_receipts;
DROP INDEX notification_deliveries_provider_message_idx;
ALTER TABLE notification_deliveries DROP CONSTRAINT notification_deliveries_receipt_status_check;
UPDATE notification_deliveries SET receipt_status = 'NONE' WHERE receipt_status = 'DELAYED';
UPDATE notification_deliveries SET receipt_status = 'BOUNCED' WHERE receipt_status IN ('FAILED','COMPLAINED');
ALTER TABLE notification_deliveries ADD CONSTRAINT notification_deliveries_receipt_status_check
 CHECK (receipt_status IN ('NONE','DELIVERED','READ','BOUNCED'));
