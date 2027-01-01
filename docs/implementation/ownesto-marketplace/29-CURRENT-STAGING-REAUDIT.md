# Audit of staging after the last certification

| | |
|---|---|
| Last certification | `2ae375c612b017cff48ad2144cf96b7b8398633d` (tests recorded on `fbe245d7`) |
| Staging when this work began | `be4bcf0ec06d6d2e3f98108510fe2f3035f20bb1`, 1 January 2027 |
| `main` | `3349956bad374ac2cd809c88da2d27777f5bbb83`, not touched |

## What had changed

36 commits and 353 files lay between the two, nearly all of them the web and Flutter application of
Property Manager and the services behind it: assignments, receipts, offers, professional
decisions, scoped guest requests. Five of them reach customers:

| Change | For the customer side |
|---|---|
| Professional contracts stay with the verified principal; access is checked at the source on every request | Projects and professional requests were run again |
| Guest requests belong to a verified booking and property | Hotel journey run again |
| Supplier bookings and feedback need a confirmed visit | Artisan journeys run again |
| Customer access, documents, financing and remedies are scoped to a workspace | Construction and rental journeys run again |
| The contracts of the owner and company origins grew | The published contract no longer fitted the routes; repaired |

No requirement, operation or test of the last certification was removed by them.

## The state of the workflows then

On `be4bcf0e` Contracts, Architecture, Security and Images had passed. Backend had failed
([53141138432](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53141138432)):
accepting an owner agreement whose term was over gave `500`, and the owner contract differed from
its routes. Professional Services acceptance failed with it, because it waits for Backend. Both causes are corrected
([32](32-BACKEND-CORRECTIONS.md), 8 and 9). The Property Manager workflow had failed in its iPhone job.

## What the last certification left open

| Finding | Now |
|---|---|
| 462 of 543 operations had a recorded success, 14 only a refusal, 67 nothing | Each has its line in [30](30-API-EXECUTION-COVERAGE.csv); the 81 stand in [31](31-PREVIOUS-81-OPERATIONS-CLOSURE.md) |
| A success of the service alone, next to doubles of our own services, counted as evidence | It no longer does: only the real gateway with the real services counts |
| Most answers were described as "an object" | Every answer is described and held against its description ([34](34-CONTRACT-CONFORMANCE.md)) |
| Nothing stopped an operation from losing its test | The Backend workflow fails when one does |

## The list of operations

It comes from four places that must say the same: the routes the service registers
(`TestPublicContractMatchesTheRoutes`), the contract, the routes of the gateway
(`TestEveryMarketplaceOperationIsRegistered`) and the recorded calls
(`scripts/closure/exercised.py`). There are 551: the 543 of the last certification, none of them
removed, and eight new ones. Three are for the devices of a customer (`GET /auth/sessions`,
`DELETE /auth/sessions/{id}`, `POST /auth/logout-all`), four for a change of who lives in a rented
place (`GET` and `POST /occupancy-changes`, `/withdraw`, `/agree`), one for interest in a joint
venture (`POST /joint-ventures`). They close requirements that had been marked as done without the
function ([32](32-BACKEND-CORRECTIONS.md), 13, 15, 18 and 19).

## How the work was done

In a separate worktree. Nothing was forced, no history was rewritten, no work of others was
changed except where a correction needed it, and `main` and production were left alone.
