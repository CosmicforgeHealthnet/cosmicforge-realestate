# External activation

General items (email, SMS, file store, payments, servers) are in the
[system register](../system-closure/EXTERNAL_ACTIVATION_REGISTER.md). This page adds what the
customer side needs. Nothing here is simulated as done.

| Waits for | Until then | To switch on |
|---|---|---|
| **CosmicForge Pay** sandbox, later live | Labelled double in tests; no payment page in an installation | Keys, then `PAYMENT_PROVIDER_CONFIG` whose `categories` name every policy key of [15](15-PAYMENTS-AND-RECONCILIATION.md) and whose `max_minor` covers a purchase. Financial policies are approved in Admin by two people |
| Recurring mandate of the payment provider | Reminders and one payment page a month | An offer of the provider and its contract |
| **Resend, Termii** | States `UNAVAILABLE`; nothing says delivered | Keys and sender names |
| Firebase, WhatsApp | Alerts in the application only | Project; provider and consent |
| **Verification provider** for registers, liveness and faces | A person decides, `basis` says so | Contract and data agreement, then an adapter |
| Legal reviewers | Listings wait for review | Staff accounts with the review permission; `LEGAL_REVIEW_REQUIRED=true`, `LEGAL_REVIEW_GRACE` for old listings |
| Finance and insurance partners | Products of recorded partners only; a request without a connection is refused | Agreement, licence, then a connection of type `Partner` |
| CF Meet calls | A time is agreed in the conversation | A published call contract |
| Land registry | "Documents reviewed", never "registered" | Access agreement |
| Routes and travel times | Straight-line distance, marked as estimate | Map licence |
| Currency conversion | One currency per deal | Provider and policy |
| Door locks, meters | Codes and readings are entered by people | Vendor bridge |
| Utility suppliers | Bills and receipts are recorded | Biller contract |
| Translated texts | Stable codes and a language setting | Translations in the app |

New settings of this assignment:

| Setting | Service | Meaning |
|---|---|---|
| `OWNESTO_LOOKUP_KEY` | verification | Key of the contact digests. Must stay the same |
| `LEGAL_REVIEW_REQUIRED`, `LEGAL_REVIEW_GRACE` | property-operations | Review before publication; time for old listings |
| `VERIFICATION_SERVICE_URL`, `PROPERTY_OPERATIONS_SERVICE_URL` | marketplace | Already set in the stack files |
