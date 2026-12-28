# 17. Administration is complete here; Centralized Admin stays optional

Status: accepted.

**Context.** The Admin Service covered governance cases, commission policies
and parts of the vendor domain. CosmicForge has a Centralized Admin whose
connection is planned but not authorised yet.

**Decision.** The Admin Service covers every service itself, from one
catalogue of capabilities. It acts only through the endpoints of the owning
services. The protocol of Centralized Admin is implemented on the same
catalogue and switched off.

**Consequences.** Administration is usable and tested without any other
CosmicForge system. A new list or action is one catalogue entry; a test
refuses a list a service offers that the catalogue does not have. Connecting
later is configuration and enrolment, not development. Listings are moderated
at their owners (owners' listings in Property Operations, company listings by
the platform hold in Business Operations); the marketplace follows them and
has no second moderation decision of its own.
