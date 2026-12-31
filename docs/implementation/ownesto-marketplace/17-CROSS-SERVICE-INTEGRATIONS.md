# How the services work together

Calls are signed for one receiver and name the acting account; the receiver checks caller,
audience, scope and then its own rules. Events carry IDs, never private content; the receiver
reads what it needs.

| Marketplace asks | For |
|---|---|
| Property Operations `/internal/v1/property-operations/personal`, `/business`, `/customers`, `/passports` | Listings, records of a customer, steps, purchases, projects, access, conversations, reviews |
| Payment | Payment pages, statements, refunds |
| Verification | Identity standing, Ownesto IDs, links |
| Professional Services, Vendor and Artisan, Property Manager | Their customer sides |
| Media | Upload, links, small and marked copies |
| Notification | Messages of alerts |

| Marketplace listens to | Stream |
|---|---|
| Listings and records of private owners | `REALESTATE_OWNER` |
| Offers, rooms, rates and records of companies | `REALESTATE_BUSINESS_OPERATIONS` |
| "Read this customer again" | `REALESTATE_PROPERTY_OPERATIONS` (`customer_record.changed`) |
| Managers | `REALESTATE_PROPERTY_MANAGER` |

An event may come twice, late or never. A listing keeps its newest statement by time and version;
records are read again after an event, when the customer looks and in the background; a
listing is read again when somebody opens it and before every step, and a place that is missing
although its owner offers it is brought back by the worker.

**When a neighbour is away:** the search, saved things and lists work from the index and say how
old they are. A command answers `503` and nothing happened. Safety reports and drafts are kept.
A payment without an answer is never repeated blindly.

**Staff** work in `admin-service`, which calls each owner: reviews and cases of properties,
purchases and claims, customer cases and trust items, links, partners, rewards, moderation. The
person who reported or decided first cannot decide the appeal. Centralized Admin and CosmicForge AI
stay switched off.
