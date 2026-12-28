"""Account recovery by identity check: the same seven steps in every service with sign-in."""
UUID = {"type": "string", "format": "uuid"}
TIME = {"type": "string", "format": "date-time"}
TOKEN = {"type": "string", "maxLength": 60, "writeOnly": True}
CONTACT = {"type": "object", "additionalProperties": False, "minProperties": 1, "maxProperties": 1,
           "properties": {"email": {"type": "string", "format": "email", "maxLength": 254}, "phone": {"type": "string", "pattern": "^\\+[1-9][0-9]{7,14}$"}}}


def obj(properties, required=None):
    return {"type": "object", "additionalProperties": False, "properties": properties, "required": list(properties) if required is None else required}


STATUS = obj({"status": {"enum": ["EVIDENCE_NEEDED", "IN_REVIEW", "APPROVED", "COMPLETED", "REFUSED", "CANCELLED", "EXPIRED"]},
              "ready_at": {**TIME, "description": "When an approved recovery completes, unless it is stopped before."}}, ["status"])
HANDLE = {"type": "object", "additionalProperties": False, "minProperties": 1, "maxProperties": 1,
          "properties": {"recovery_token": TOKEN, "cancel_code": {"type": "string", "maxLength": 60, "writeOnly": True}}}
BASE = "/auth/identity-recovery"
# (path, name, note, body, answer, status)
STEPS = [
    (BASE, "startAccountRecovery", "Recover an account after losing its email address, phone number or second factor. Name the account's confirmed contact and the one to sign in with from now on, which may be the same. A code goes to the latter. The answer never says whether an account exists.",
     obj({"account": CONTACT, "contact": CONTACT}), obj({"challenge_id": UUID, "channel": {"enum": ["EMAIL", "SMS"]}, "expires_at": TIME, "resend_after_seconds": {"type": "integer"}}), 202),
    (BASE + "/verify", "proveRecoveryContact", "Confirm the new contact. The token opens the remaining steps for a limited time.",
     obj({"challenge_id": UUID, "code": {"type": "string", "pattern": "^[0-9]{6}$", "writeOnly": True}}),
     obj({"recovery_token": {"type": "string"}, "expires_at": TIME, "evidence_required": {"type": "array", "items": {"type": "string"}}}), 200),
    (BASE + "/evidence", "prepareRecoveryEvidence", "Prepare the upload of the identity document or of the photo of the applicant with it. The file goes to the Media & Document Service with the returned instructions.",
     obj({"recovery_token": TOKEN, "evidence_type": {"enum": ["IDENTITY_DOCUMENT", "PHOTO_WITH_DOCUMENT"]}, "filename": {"type": "string", "minLength": 1, "maxLength": 200},
          "mime_type": {"type": "string", "minLength": 3, "maxLength": 100}, "size_bytes": {"type": "integer", "minimum": 1}, "checksum_sha256": {"type": "string", "pattern": "^[a-f0-9]{64}$"}}),
     obj({"media_id": UUID, "upload": {"type": "object"}}), 201),
    (BASE + "/evidence/complete", "completeRecoveryEvidence", "Say that a file was uploaded, which starts its scan.", obj({"recovery_token": TOKEN, "media_id": UUID}), None, 204),
    (BASE + "/submit", "submitAccountRecovery", "Hand both files in. A member of staff decides whether the applicant is the person of the account. The account's own contacts are told and can stop it, also during the waiting time after approval.",
     obj({"recovery_token": TOKEN, "full_name": {"type": "string", "minLength": 2, "maxLength": 120}}), STATUS, 202),
    (BASE + "/status", "readAccountRecovery", "Read where the recovery is. Completion replaces the contact, removes the second factor and ends every session; the person then signs in with a code.", obj({"recovery_token": TOKEN}), STATUS, 200),
    (BASE + "/cancel", "stopAccountRecovery", "Stop a recovery with its token, or with the code from the notice.", HANDLE, None, 204),
]
OPERATIONS = ["POST " + step[0] for step in STEPS]
