# Fraud prevention

## Before a listing is public

A listing needs a verified owner or company, a current proof of authority, and a legal review of
the documents by the platform (`LEGAL_REVIEW_REQUIRED`, on by default). The review records who
looked, at what, how, with which limits and until when. Listings from before the rule have the
time of `LEGAL_REVIEW_GRACE`.

The proof is looked at again on changes, before each commitment and continuously by workers. A
lapsed proof pauses the listing (`PROOF_ENDED`), removes it from the search and refuses new
steps with `409`. Only the holder can resume it, after a new review where one is needed.

## Signals

Both registries are compared: the same parcel or title number, the same address, drawn
boundaries that share ground, an open dispute, the same document at two properties. A match
opens a case for a person. It holds nothing by itself, so a false claim cannot take a true
listing down.

## Cases

`OPEN → HELD → ANSWERED → CLEARED or CONFIRMED`, and one appeal that somebody else decides. A
hold stops new commitments for the property, not the running tenancy. The holder learns what
they must answer, never who reported or whose record matched. The reporter learns that it was
looked at and how it ended.

Customers report under `/protection-requests` (fraud, safety, dispute, utility, trust, privacy).
Safety reports are urgent, show the local emergency numbers and are never lost when another
service is away. Conversations hide contact details until both sides share them and warn when
somebody asks to pay outside the platform.

## Words

| Shown | Means |
|---|---|
| Identity checked | Verification decided, with its basis |
| Authority proved | A current record shows who may offer |
| Documents reviewed | A person of the platform or a professional read them |
| Officially confirmed | A register answered. No register is connected, so this is not used |

No answer says "risk free" or "guaranteed".
