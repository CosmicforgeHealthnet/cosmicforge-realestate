-- +goose Up
CREATE TABLE artisan_job_clarifications (
    id uuid PRIMARY KEY,
    request_id uuid NOT NULL REFERENCES artisan_job_requests(id),
    request_version bigint NOT NULL CHECK(request_version>1),
    actor_role text NOT NULL CHECK(actor_role IN ('BUYER','ARTISAN')),
    actor_ref uuid NOT NULL,
    kind text NOT NULL CHECK(kind IN ('INTEREST','INVITATION_ACCEPTED','QUESTION','ANSWER')),
    topic text NOT NULL,
    detail text NOT NULL,
    question_id uuid UNIQUE,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(request_id,id),
    UNIQUE(request_id,request_version),
    FOREIGN KEY(request_id,question_id) REFERENCES artisan_job_clarifications(request_id,id),
    CHECK((kind='ANSWER')=(question_id IS NOT NULL)),
    CHECK((kind IN ('QUESTION','ANSWER') AND topic IN ('SCOPE','EQUIPMENT','MATERIALS','DIMENSIONS','TIMING','WARRANTY')
         AND length(detail) BETWEEN 3 AND 500)
       OR (kind IN ('INTEREST','INVITATION_ACCEPTED') AND actor_role='ARTISAN' AND topic='' AND detail=''))
);
CREATE UNIQUE INDEX artisan_job_interest_once ON artisan_job_clarifications(request_id,kind) WHERE kind IN ('INTEREST','INVITATION_ACCEPTED');
CREATE TRIGGER artisan_job_clarification_fixed BEFORE UPDATE OR DELETE ON artisan_job_clarifications
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    LOCK TABLE artisan_job_clarifications IN ACCESS EXCLUSIVE MODE;
    IF EXISTS (SELECT FROM artisan_job_clarifications) THEN
        RAISE EXCEPTION 'Retain job invitation and clarification history';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE artisan_job_clarifications;
