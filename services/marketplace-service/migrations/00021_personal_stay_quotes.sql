-- +goose Up
-- Pricing and occupancy remain Owner decisions. This is the exact offer a
-- single Marketplace guest can submit for one booking attempt.
CREATE TABLE personal_stay_quotes (
 id uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
 account_id uuid NOT NULL REFERENCES domain_accounts(id),
 listing_id uuid NOT NULL,
 check_in date NOT NULL,
 check_out date NOT NULL CHECK (check_out-check_in BETWEEN 1 AND 366),
 guests integer NOT NULL CHECK (guests BETWEEN 1 AND 100),
 pricing_version_id uuid NOT NULL,
 currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
 total_minor bigint NOT NULL CHECK (total_minor>0),
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 booking_id uuid UNIQUE,
 CHECK (expires_at>created_at)
);
CREATE INDEX personal_stay_quotes_expiry ON personal_stay_quotes(expires_at);

-- +goose StatementBegin
CREATE FUNCTION protect_personal_stay_quote() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.booking_id IS NOT NULL OR NEW.booking_id IS NULL OR
    (to_jsonb(OLD)-'booking_id') IS DISTINCT FROM (to_jsonb(NEW)-'booking_id') THEN
   RAISE EXCEPTION 'a stay quote can only be bound to one booking' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER personal_stay_quote_guard BEFORE UPDATE ON personal_stay_quotes
 FOR EACH ROW EXECUTE FUNCTION protect_personal_stay_quote();

-- +goose Down
DROP TABLE personal_stay_quotes;
DROP FUNCTION protect_personal_stay_quote();
