-- +goose Up
-- What a guest who booked through Marketplace asks of the hotel. A request
-- changes no booking, room or bill: staff answer it, and use the existing
-- reservation, stay and folio commands for what they agree to.
CREATE TABLE stay_desk_requests(
 id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),organisation_id uuid NOT NULL REFERENCES organisations(id),property_id uuid NOT NULL,reservation_id uuid NOT NULL,stay_id uuid,
 customer_id uuid NOT NULL CHECK(substring(customer_id::text,15,1)='7'),
 kind text NOT NULL CHECK(kind IN ('GUEST_DETAILS','ARRIVAL_TIME','SPECIAL_REQUEST','EARLY_CHECK_IN','LATE_CHECK_OUT','ONLINE_CHECK_IN','CHANGE_DATES','EXTEND_STAY','CANCEL_ROOMS','CHANGE_ROOM','LEAVE_EARLY','HOUSEKEEPING','MAINTENANCE','SERVICE','ACCESSIBILITY','MEALS','SPA','LAUNDRY','TRANSFER','TOUR','EVENT','LOST_PROPERTY','INCIDENT','EMERGENCY','CHARGE_QUESTION','OTHER')),
 state text NOT NULL DEFAULT 'OPEN' CHECK(state IN ('OPEN','ACKNOWLEDGED','DONE','DECLINED','WITHDRAWN')),
 statement text NOT NULL CHECK(length(statement) BETWEEN 1 AND 2000),details jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(details)='object' AND octet_length(details::text)<=8192),
 answer text NOT NULL DEFAULT '' CHECK(length(answer)<=2000),outcome_reference text NOT NULL DEFAULT '' CHECK(length(outcome_reference)<=300),guest_request_id uuid,answered_by uuid REFERENCES business_accounts(id),
 request_key text NOT NULL CHECK(length(request_key) BETWEEN 8 AND 200),request_digest text NOT NULL CHECK(request_digest~'^[0-9a-f]{64}$'),
 version bigint NOT NULL DEFAULT 1 CHECK(version>0),created_at timestamptz NOT NULL,updated_at timestamptz NOT NULL,
 FOREIGN KEY(organisation_id,property_id,reservation_id) REFERENCES reservations(organisation_id,property_id,id),FOREIGN KEY(organisation_id,property_id,stay_id) REFERENCES stay_records(organisation_id,property_id,id),
 FOREIGN KEY(organisation_id,guest_request_id) REFERENCES guest_requests(organisation_id,id),UNIQUE(organisation_id,id),UNIQUE(customer_id,request_key),CHECK(state NOT IN ('DONE','DECLINED') OR (answer<>'' AND answered_by IS NOT NULL))
);
CREATE INDEX stay_desk_requests_reservation ON stay_desk_requests(organisation_id,reservation_id,id);
CREATE INDEX stay_desk_requests_waiting ON stay_desk_requests(organisation_id,property_id,(kind='EMERGENCY') DESC,created_at) WHERE state IN ('OPEN','ACKNOWLEDGED');
CREATE TRIGGER stay_desk_requests_guard BEFORE UPDATE OR DELETE ON stay_desk_requests FOR EACH ROW EXECUTE FUNCTION business_ops_state_guard('OPEN>ACKNOWLEDGED,OPEN>DONE,OPEN>DECLINED,OPEN>WITHDRAWN,ACKNOWLEDGED>DONE,ACKNOWLEDGED>DECLINED,ACKNOWLEDGED>WITHDRAWN');

-- +goose Down
DROP TABLE stay_desk_requests;
