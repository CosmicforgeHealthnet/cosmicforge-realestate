-- +goose Up
-- Version 4 proves an account and a trade credential, but has no legal type
-- or signatory authority. Retain the identity and queue the legal decision.
CREATE TABLE provider_legacy_accounts (
    legacy_domain  text        NOT NULL CHECK (legacy_domain = 'artisan'),
    legacy_id      uuid        NOT NULL,
    account_id     uuid        NOT NULL UNIQUE REFERENCES domain_accounts(id),
    review_state   text        NOT NULL CHECK (review_state = 'REVIEW_REQUIRED'),
    recorded_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (legacy_domain, legacy_id),
    CHECK (legacy_id = account_id)
);

INSERT INTO provider_legacy_accounts (legacy_domain, legacy_id, account_id, review_state)
SELECT 'artisan', id, id, 'REVIEW_REQUIRED'
FROM domain_accounts;

-- +goose Down
DROP TABLE provider_legacy_accounts;
