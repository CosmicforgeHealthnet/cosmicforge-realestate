-- +goose Up
-- A hotel offers several kinds of room through one connection. Each listing
-- keeps its own content and calendar, and one that is paused leaves the
-- others on sale.
ALTER TABLE listing_projections ADD COLUMN listing_id uuid;
UPDATE listing_projections SET listing_id=CASE WHEN payload->>'listing_id' ~ '^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$' THEN (payload->>'listing_id')::uuid ELSE connection_id END;
ALTER TABLE listing_projections ALTER COLUMN listing_id SET NOT NULL;
ALTER TABLE listing_projections DROP CONSTRAINT listing_projections_pkey;
ALTER TABLE listing_projections ADD PRIMARY KEY (connection_id, listing_id, kind);
CREATE INDEX listing_projections_listing ON listing_projections (listing_id);

-- What a customer booked keeps the listing that it was booked from.
ALTER TABLE checkouts ADD COLUMN listing_id uuid;

-- The nights that bookings close at a private host. The host's own calendar
-- stays the authority: a quote asks it again.
CREATE TABLE market_booked_nights (
    booking_id  uuid PRIMARY KEY,
    listing_id  uuid NOT NULL,
    check_in    date NOT NULL,
    check_out   date NOT NULL CHECK (check_out > check_in),
    closes      boolean NOT NULL,
    version     bigint NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_booked_nights_listing ON market_booked_nights (listing_id, check_in) WHERE closes;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM listing_projections GROUP BY connection_id,kind HAVING count(*)>1) THEN
        RAISE EXCEPTION 'a connection offers several listings';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE market_booked_nights;
ALTER TABLE checkouts DROP COLUMN listing_id;
ALTER TABLE listing_projections DROP CONSTRAINT listing_projections_pkey;
ALTER TABLE listing_projections ADD PRIMARY KEY (connection_id, kind);
ALTER TABLE listing_projections DROP COLUMN listing_id;
