-- +goose Up
-- Existing quotes with a hold already use the hold's terminal transition.
-- Retain all original digests, timestamps and snapshots.
ALTER TABLE vendor_commerce_quotes ADD COLUMN awaiting_hold boolean NOT NULL DEFAULT true;
UPDATE vendor_commerce_quotes q SET awaiting_hold=false
 WHERE q.expires_at<=now() OR EXISTS(SELECT FROM vendor_checkout_holds h WHERE h.quote_id=q.id);
CREATE INDEX vendor_unheld_quote_due ON vendor_commerce_quotes(expires_at,id) WHERE awaiting_hold;

-- +goose Down
DROP INDEX vendor_unheld_quote_due;
ALTER TABLE vendor_commerce_quotes DROP COLUMN awaiting_hold;
