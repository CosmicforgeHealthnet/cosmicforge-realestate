"""Synthetic people who used passwords before the cutover, with the second factors they still hold.

The two old databases get complete sign-in data: verified contacts, a password hash, an active
authenticator, recovery codes, live sessions and unfinished password steps. The keys live in this
process only, so that a rehearsal can prove afterwards that the same second factors still work.
"""
import base64
from dataclasses import dataclass, field
import hashlib
import hmac
import os
import secrets
import struct
import time

from catalogue import ORIGINS
from cryptography.hazmat.primitives.ciphers.aead import AESGCM

PREFIX = "01900000-0000-7000-8000-0000000"


def uid(tail):
    return PREFIX + tail


# One person with a personal account and an earlier company sign-in at the same address.
ADA, ADA_COMPANY = uid("00a01"), uid("00a02")
# A company representative and an employee, neither with a personal account.
BO, CY = uid("00b01"), uid("00c01")
COMPANY, BRANCH, SITE = uid("00d01"), uid("00d02"), uid("00d03")
HOUSE = uid("00e01")
EMAILS = {"ADA": "ada@people.example.invalid", "BO": "bo@people.example.invalid", "CY": "cy@people.example.invalid"}
PHONE = "+2348030000101"


def totp(seed, step=None):
    counter = struct.pack(">Q", int(time.time()) // 30 if step is None else step)
    digest = hmac.new(seed, counter, hashlib.sha1).digest()
    at = digest[-1] & 15
    return f"{(struct.unpack('>I', digest[at:at + 4])[0] & 0x7fffffff) % 1_000_000:06d}"


@dataclass
class Factor:
    """An authenticator and recovery codes issued before the cutover."""
    seed: bytes = field(default_factory=lambda: secrets.token_bytes(20))
    codes: list = field(default_factory=lambda: [secrets.token_hex(5) for _ in range(6)])
    used: int = 0

    def recovery(self):
        return self.codes.pop()

    def current(self):
        # A step is accepted once. Wait for the next one instead of replaying it.
        while (step := int(time.time()) // 30) <= self.used:
            time.sleep(0.5)
        self.used = step
        return totp(self.seed, step)


class People:
    def __init__(self):
        self.pepper = {origin: secrets.token_hex(32) for origin in ORIGINS}
        self.sealing = {origin: secrets.token_bytes(32) for origin in ORIGINS}
        self.key_id = {origin: "before-cutover-" + secrets.token_hex(4) for origin in ORIGINS}
        self.ada, self.ada_company, self.bo = Factor(), Factor(), Factor()

    def runtime(self):
        """The secrets that the operator carries over unchanged."""
        owner, business = "PROPERTY_OPERATIONS_OWNER_OWNER_", "PROPERTY_OPERATIONS_BUSINESS_BUSINESS_"
        encoded = {k: base64.b64encode(v).decode() for k, v in self.sealing.items()}
        return {owner + "CODE_PEPPER": self.pepper["OWNER"], business + "CODE_PEPPER": self.pepper["BUSINESS"],
                owner + "MFA_ENCRYPTION_KEY_ID": self.key_id["OWNER"], owner + "MFA_ENCRYPTION_KEY": encoded["OWNER"],
                business + "MFA_KEY_ID": self.key_id["BUSINESS"], business + "MFA_KEY": encoded["BUSINESS"]}

    def seal(self, origin, factor, account, method):
        nonce = os.urandom(12)
        aad = (f"owner-totp:{account}:{method}" if origin == "OWNER" else f"{account}:{method}").encode()
        return (nonce + AESGCM(self.sealing[origin]).encrypt(nonce, factor.seed, aad)).hex()

    def owner_code(self, account, code):
        parts = b"".join(struct.pack(">I", len(p)) + p for p in (b"RECOVERY", account.encode(), code.encode()))
        return hmac.new(self.pepper["OWNER"].encode(), parts, hashlib.sha256).hexdigest()

    def company_code(self, method, code):
        return hmac.new(self.pepper["BUSINESS"].encode(), f"recovery:{method}\0{code}".encode(), hashlib.sha256).hexdigest()

    def owner_sql(self):
        method = uid("00a10")
        codes = ",".join(f"(uuidv7(),'{ADA}','{uid('00a11')}','{self.owner_code(ADA, c)}',now())" for c in self.ada.codes)
        challenges = ",".join(
            f"(uuidv7(),'{ADA}','{purpose}','{channel}','{digit * 64}',5,'ACCEPTED','{context}',now(),now()+interval '1 hour')"
            for purpose, channel, digit, context in (
                ("PASSWORD_RESET", "EMAIL", "1", "{}"), ("LOGIN_MFA", "NONE", "2", '{"auth_method":"PASSWORD"}'),
                ("PHONE_CHANGE", "SMS", "3", "{}")))
        return f"""
INSERT INTO owner_accounts(account_id,status,email,email_verified_at,phone_e164,phone_verified_at,display_name,
  password_hash,password_changed_at,mfa_enabled,status_changed_at,created_at,updated_at)
VALUES('{ADA}','ACTIVE','{EMAILS["ADA"]}',now(),'{PHONE}',now(),'Ada Person','$argon2id$offline-fixture',now(),true,now(),now(),now());
INSERT INTO mfa_totp_credentials(credential_id,account_id,status,secret_ciphertext,key_id,created_at,confirmed_at)
VALUES('{method}','{ADA}','ACTIVE',decode('{self.seal("OWNER", self.ada, ADA, method)}','hex'),'{self.key_id["OWNER"]}',now(),now());
INSERT INTO mfa_recovery_codes(code_id,account_id,batch_id,code_hash,created_at) VALUES {codes};
INSERT INTO auth_sessions(id,account_id,created_at,expires_at,last_refreshed_at,auth_method,mfa_method,authenticated_at)
VALUES('{uid("00a12")}','{ADA}',now(),now()+interval '30 days',now(),'PASSWORD','TOTP',now());
INSERT INTO auth_refresh_tokens(id,session_id,token_hash,issued_at,expires_at)
VALUES('{uid("00a13")}','{uid("00a12")}',repeat('a',64),now(),now()+interval '30 days');
INSERT INTO auth_challenges(challenge_id,account_id,purpose,channel,secret_hash,max_attempts,delivery_status,context,created_at,expires_at)
VALUES {challenges};
INSERT INTO properties(id,owner_account_id,status,category,property_type,title,timezone,created_at,updated_at)
VALUES('{HOUSE}','{ADA}','ACTIVE','RESIDENTIAL','HOUSE','Ada house','Africa/Lagos',now(),now());
INSERT INTO ownership_records(id,property_id,claimant_account_id,claim_type,status,is_primary,created_at,updated_at)
VALUES('{uid("00e02")}','{HOUSE}','{ADA}','SOLE','VERIFIED',true,now(),now());
INSERT INTO ownership_parties(id,ownership_record_id,property_id,party_role,account_id,display_name,share_bps,status,created_at,updated_at)
VALUES('{uid("00e03")}','{uid("00e02")}','{HOUSE}','OWNER','{ADA}','Ada Person',10000,'ACTIVE',now(),now());
"""

    def business_sql(self):
        ada, bo = uid("00a20"), uid("00b20")
        codes = ",".join(f"(uuidv7(),'{method}','{self.company_code(method, c)}')"
                         for method, factor in ((ada, self.ada_company), (bo, self.bo)) for c in factor.codes)
        members = ((uid("00d11"), BO, uid("00d21"), "OWNER"), (uid("00d12"), CY, uid("00d22"), "EMPLOYEE"),
                   (uid("00d13"), ADA_COMPANY, uid("00d22"), "EMPLOYEE"))
        staff = ",".join(f"('{m}','{COMPANY}','{a}','{r}','{k}','ACTIVE',now()-interval '1 day','{COMPANY}')" for m, a, r, k in members)
        grants = "\n".join(f"""INSERT INTO staff_scope_grants(id,organisation_id,membership_id,capability,scope_kind,scope_id,inherit,effective_at)
SELECT uuidv7(),'{COMPANY}','{m}',permission,'COMPANY','{COMPANY}',true,now()-interval '1 day' FROM role_permissions WHERE role_id='{r}';"""
                           for m, _, r, _ in members)
        accounts = ((ADA_COMPANY, "ADA"), (BO, "BO"), (CY, "CY"))
        return f"""
INSERT INTO business_accounts(id,email,display_name) VALUES {",".join(f"('{a}','{EMAILS[n]}','{n.title()} Person')" for a, n in accounts)};
INSERT INTO business_credentials(account_id,password_hash) SELECT id,'$argon2id$offline-fixture' FROM business_accounts;
INSERT INTO organisations(id,representative_account_id,name,registered_name,registration_number,jurisdiction,currency,state)
VALUES('{COMPANY}','{BO}','Acme Homes','Acme Homes Ltd','RC0000001','NG','NGN','KYB_PENDING');
INSERT INTO permissions(code,description) VALUES
 ('organisation:read','Read company'),('staff:read','Read staff'),('hierarchy:read','Read branches'),('property:read','Read properties')
 ON CONFLICT DO NOTHING;
INSERT INTO role_templates(id,organisation_id,role_key,name,version) VALUES
 ('{uid("00d21")}','{COMPANY}',uuidv7(),'Owner',1),('{uid("00d22")}','{COMPANY}',uuidv7(),'Branch reader',1);
INSERT INTO role_permissions(role_id,permission) SELECT '{uid("00d21")}',code FROM permissions;
INSERT INTO role_permissions(role_id,permission) VALUES('{uid("00d22")}','hierarchy:read'),('{uid("00d22")}','organisation:read');
INSERT INTO staff_memberships(id,organisation_id,account_id,role_id,kind,status,effective_at,scope_id) VALUES {staff};
{grants}
INSERT INTO branches(id,organisation_id,name,timezone,currency) VALUES('{BRANCH}','{COMPANY}','Lagos','Africa/Lagos','NGN');
INSERT INTO inventory_nodes(id,organisation_id,branch_id,kind,code,name,timezone,currency,created_by,updated_by)
VALUES('{SITE}','{COMPANY}','{BRANCH}','PROPERTY','ACME','Acme tower','Africa/Lagos','NGN','{BO}','{BO}');
INSERT INTO cost_centres(id,organisation_id,code,name,property_id,created_by)
VALUES('{uid("00d31")}','{COMPANY}','ACME','Acme tower','{SITE}','{BO}');
INSERT INTO financial_obligations(id,organisation_id,property_id,cost_centre_id,direction,category,counterparty_reference,
 source_type,source_reference,original_amount_minor,amount_minor,currency,due_on,created_by) VALUES
 ('{uid("00d32")}','{COMPANY}','{SITE}','{uid("00d31")}','PAYABLE','repairs','external-worker','MANUAL','acme-1',250000,250000,'NGN','2026-03-15','{BO}'),
 ('{uid("00d33")}','{COMPANY}','{SITE}','{uid("00d31")}','RECEIVABLE','rent','external-tenant','MANUAL','acme-2',900000,900000,'NGN','2026-04-01','{BO}');
INSERT INTO business_mfa_methods(id,account_id,kind,status,key_id,encrypted_secret,confirmed_at) VALUES
 ('{ada}','{ADA_COMPANY}','TOTP','ACTIVE','{self.key_id["BUSINESS"]}',decode('{self.seal("BUSINESS", self.ada_company, ADA_COMPANY, ada)}','hex'),now()),
 ('{bo}','{BO}','TOTP','ACTIVE','{self.key_id["BUSINESS"]}',decode('{self.seal("BUSINESS", self.bo, BO, bo)}','hex'),now());
INSERT INTO business_mfa_recovery_codes(id,method_id,code_hash) VALUES {codes};
INSERT INTO business_sessions(id,account_id,organisation_id,created_at,expires_at,last_refreshed_at,mfa_at)
VALUES('{uid("00b30")}','{BO}','{COMPANY}',now(),now()+interval '30 days',now(),now());
INSERT INTO business_refresh_tokens(id,session_id,token_hash,issued_at,expires_at)
VALUES('{uid("00b31")}','{uid("00b30")}',repeat('b',64),now(),now()+interval '30 days');
INSERT INTO business_mfa_challenges(id,account_id,token_hash,purpose,expires_at,consumed_at) VALUES
 (uuidv7(),'{BO}',repeat('1',64),'LOGIN',now()+interval '1 hour',NULL),
 (uuidv7(),'{BO}',repeat('2',64),'LOGIN',now()+interval '1 hour',now());
"""


def seed(db, people):
    for origin, text in (("OWNER", people.owner_sql()), ("BUSINESS", people.business_sql())):
        db.sql(ORIGINS[origin][0], "BEGIN;\n" + text + "COMMIT;")
