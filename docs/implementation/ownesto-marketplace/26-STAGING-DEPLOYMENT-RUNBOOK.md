# Staging runbook

The stack, its order and the first people are in the
[system runbook](../system-closure/DEPLOYMENT_RUNBOOK.md). The customer side adds no image: still
eleven. Production promotion stays closed.

## Before

1. Set `OWNESTO_LOOKUP_KEY` (at least 32 random characters) for `verification-service` and keep it for good.
2. Decide `LEGAL_REVIEW_GRACE`: how long listings from before may stay without a review.
3. Use the broker file of the repository; it lets the new consumers of Marketplace read.

4. Validate every existing connection between Marketplace and a hotel once more. New ones get
   `RESERVATION_CHANGE`; without it guests cannot cancel a held or confirmed booking.

## Order

Migrations of all services, then `verification`, `media`, `payment`, `notification`,
`professional-services`, `vendor-artisan`, `property-manager`, `property-operations`, `marketplace`,
`admin`, the gateway. New columns have defaults, so older processes keep working while the others
start.

## After

| Look at | Expect |
|---|---|
| `GET /api/v1/marketplace/properties/search` | Places appear as owners' listings are read again, 20 at a time |
| `GET /me/ownesto-id` of an old account | An ID after seconds, `PENDING` before |
| Admin: property reviews | Listings without a review |
| Alerts | None firing |

Then one journey with test accounts: register, find, view, apply, sign, pay in the sandbox.

## Back

Start the images from before. The migrations stay: they only added. A migration goes back only on
an empty system; with purchases, projects, links or partner requests it refuses to delete them.
The migrations with indexes only (`00031`, `00032` of Marketplace) may go back at
any time.

## Backups

`marketplace_db`, `verification_db` and `property_operations_db` belong together: restore them to
the same moment. After a restore the workers read customers, listings and passports again.
