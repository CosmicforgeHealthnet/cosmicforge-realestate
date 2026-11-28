-- +goose Up
-- PM-12 notifications (spec §16, S16-02): operational notifications to
-- managers go through notification-service only after the manager's own
-- preferences are applied (channel opt-out suppresses, quiet hours defer).
-- One request per reference; the delivery state is read back.

CREATE TABLE notification_requests (
    id               uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    account_id       uuid        NOT NULL REFERENCES domain_accounts(id),
    template_key     text        NOT NULL CHECK (template_key ~ '^manager\.[a-z_]+$'),
    variables        jsonb       NOT NULL,
    reference        text        NOT NULL UNIQUE CHECK (length(reference) BETWEEN 3 AND 200),
    state            text        NOT NULL DEFAULT 'QUEUED' CHECK (state IN ('QUEUED','SENT','DELIVERED','SUPPRESSED','FAILED')),
    reason_code      text,
    notification_id  uuid,
    attempts         integer     NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at  timestamptz NOT NULL DEFAULT now(),
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX notification_requests_due_idx ON notification_requests (next_attempt_at) WHERE state IN ('QUEUED','SENT');
CREATE INDEX notification_requests_account_idx ON notification_requests (account_id, created_at DESC);

-- +goose Down
DROP TABLE notification_requests;
