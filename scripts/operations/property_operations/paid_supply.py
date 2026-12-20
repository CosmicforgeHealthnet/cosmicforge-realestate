"""Opt-in synthetic paid Owner order for the isolated migration rehearsal."""
from base64 import b64encode
import json

from catalogue import HERE, ROOT, ORIGINS
from sandbox import Sandbox


def seed(db):
    if not isinstance(db, Sandbox):
        raise TypeError("disposable PostgreSQL required")
    database, service, _ = ORIGINS["OWNER"]
    raw = db.run("go", "run", str(HERE / "paid_supply_fixture.go"), cwd=ROOT / "services" / service)
    data = json.loads(raw)
    encoded = b64encode(raw).decode("ascii")
    db.sql(database, f"""
    BEGIN;
    CREATE TEMP TABLE paid ON COMMIT DROP AS
      SELECT (j->>'owner')::uuid AS owner, (j->>'authority')::uuid AS authority,
             j->'grant' AS grant_data, j->'history' AS history, j->'history'->-1 AS final,
             (j->>'receipt')::uuid AS receipt, j->>'hash' AS request_hash, j->'response' AS response
      FROM (SELECT convert_from(decode('{encoded}','base64'),'UTF8')::jsonb AS j) src;
    INSERT INTO property_supply_orders(id,principal_id,property_id,authority_id,created_by,approval_id,
       amount_minor,grant_data,projection,version,state)
    SELECT (final->>'id')::uuid,owner,(final->>'property_id')::uuid,authority,owner,
       (grant_data->>'approval_id')::uuid,(final#>>'{{terms,amount_minor}}')::bigint,
       grant_data,final,(final->>'version')::bigint,final->>'state' FROM paid;
    INSERT INTO property_supply_history(order_id,version,actor_id,actor_service,state,projection)
    SELECT (h->>'id')::uuid,n,CASE WHEN n<6 THEN owner END,
       CASE WHEN n=6 THEN 'individual-owner-service' END,h->>'state',h
    FROM paid CROSS JOIN LATERAL jsonb_array_elements(history) WITH ORDINALITY AS x(h,n);
    INSERT INTO idempotency_records(id,scope,caller_type,caller_id,idempotency_key,request_hash,
        status,response_code,response_body,expires_at)
    SELECT receipt,'owner.checkoutSupply','USER','individual-owner:'||owner,'paid-supply-checkout',
        request_hash,'COMPLETED',200,convert_to(response::text,'UTF8'),now()+interval '1 day' FROM paid;
    COMMIT;""")
    return data


def verify_paid(db, database, schema, data):
    # Compare every source projection, including the original pending checkout
    # and later funded observation. A matching net total alone is insufficient.
    actual = db.sql(database, f"""
    BEGIN READ ONLY;
    SET LOCAL search_path TO "{schema}";
    SELECT jsonb_build_object('owner',o.principal_id,'authority',o.authority_id,'grant',o.grant_data,
           'history',(SELECT jsonb_agg(h.projection ORDER BY h.version) FROM property_supply_history h
              WHERE h.order_id=o.id AND h.version=(h.projection->>'version')::int AND h.state=h.projection->>'state'
                AND ((h.version<6 AND h.actor_id=o.principal_id)
                  OR (h.version=6 AND h.actor_service='individual-owner-service' AND h.projection=o.projection))),
           'receipt',r.id,'hash',r.request_hash,'response',convert_from(r.response_body,'UTF8')::jsonb)
    FROM property_supply_orders o CROSS JOIN idempotency_records r
    WHERE o.created_by=o.principal_id AND o.approval_id=(o.grant_data->>'approval_id')::uuid
      AND o.state='ACCEPTED' AND o.version=6 AND o.amount_minor=10100
      AND r.scope='owner.checkoutSupply' AND r.caller_type='USER'
      AND r.caller_id='individual-owner:'||o.principal_id AND r.idempotency_key='paid-supply-checkout'
      AND r.response_code=200 AND r.status='COMPLETED'
      AND (SELECT count(*) FROM property_supply_orders)=1
      AND (SELECT count(*) FROM property_supply_history)=6
      AND (SELECT count(*) FROM idempotency_records WHERE scope='owner.checkoutSupply')=1;
    COMMIT;""")
    if not actual or json.loads(actual) != data:
        raise ValueError(f"{schema}: paid order, immutable history or checkout receipt changed")
    order = data["history"][-1]
    payment = order["payment"]
    allocation = payment["allocation"]
    invoice = order["provider"]["invoice"]
    if not (order["provider"]["id"] == invoice["order_id"] and invoice["command_id"] == order["id"]
            and order["payment_digest"] == invoice["digest"] and invoice["source_digest"] == order["digest"]
            and data["response"]["data"]["intent_id"] == payment["intent_id"]
            and payment["state"] == "VERIFIED_SUCCESS" and payment["funding_confirmed"]
            and payment["settlement_state"] == "PENDING" and payment["currency"] == "NGN"
            and payment["amount_minor"] == 10100 and allocation["seller_minor"] == 9800
            and allocation["released_minor"] == payment["refunded_minor"] == payment["reversed_minor"] == 0):
        raise ValueError("invalid synthetic payment chain")
