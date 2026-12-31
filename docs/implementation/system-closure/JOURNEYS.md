# End-to-end journeys

Each test starts the gateway, the real service programs with their workers, ten
PostgreSQL databases, Redis, JetStream and an S3-compatible store, and acts only
through public routes, except where a line says otherwise. Payment uses a labelled
double of a gateway behind the optional Paystack adapter (CosmicForge Pay has its own
tests, also against its sandbox code); messages are captured instead of sent; people and companies are
checked by the sandbox provider. The results are those of the certified commit in
[ACCEPTANCE_REPORT.md](ACCEPTANCE_REPORT.md).

| Journey | What it walks | Tests |
|---|---|---|
| A. Owner | Registration, proof, property, documents, listing, sale or stay, payment, refund, management | `TestOwnerFunctionalJourneyWithRealServices`, `TestOwnerDomainJourneyThroughGateway`, `TestOwnerShortletPaymentRefundRealProcess` |
| B. Company | Workspace, verification, representative and successor, staff, portfolio, reservations, records | `TestCrossServiceCertificationFlows`, `TestBusinessRepresentativeHandoverRealProcess`, `TestJourneyJ31CompleteBusinessOperatingLifecycle` |
| C. Property manager | Registration, verification, directory, mandate, tenancy, rent, repair, fee and refund, report, handover | `TestPMJ01…` to `TestPMJ22…` |
| D. Vendor and artisan | Company, trade approval by administration, offer, order, job, delivery, return, invoice, payment, dispute | `TestVendorArtisanPublicRouteCompatibility`, `TestVendorCleaningAgencyRealProcess`, `TestVendorEmergencyAndRecurringRealProcess`, `TestVendorRentalAndVerifiedReviewRealProcess` |
| E. Professional | Licence, service, request, conflict check, quote, mandate, visit, signed report, invoice, payment, closing | `TestProfessionalCustomerJourneyRealProcess`, `TestProfessionalSourcesRealProcess` |
| F. Building from abroad | One property from the first enquiry to its upkeep, see below | `TestVendorArtisanPublicRouteCompatibility`, `TestProfessionalRemoteOwnerRealProcess` |
| G. Fraud | Forged tokens and references, foreign companies, publication without proof by every route, unauthorized staff, investigation | `TestPublicationNeedsProvenAuthorityRealProcess`, `TestPMGatewayForgedTokensAndMassAssignmentRealProcess`, `TestAdministrationAcrossServices`, `TestCrossServiceTenantIsolationAndConcurrentInventory` |
| H. Failure | Services, broker, worker and databases lost in the middle of work | `TestDependencyOutagesFailClosedRealProcess`, `TestProfessionalRemoteOwnerRealProcess`, `TestPlatformMixedLoadRealProcess`, `TestPMJ22EventResilienceAndWorkerRestartRealProcess` |
| I. Earlier journeys | Every journey of the five specifications | [REQUIREMENTS_REGISTER.md](REQUIREMENTS_REGISTER.md) |

## F, in one run

`buildFromAbroad` is one continuous sequence on one set of databases:

1. A buyer abroad asks about a listed plot; its owner's authority is verified.
2. Lawyer, surveyor and valuer are appointed, check for conflicts and sign reports.
3. The sale closes step by step, with evidence and the buyer's own confirmation.
4. Title passes; the seller's access ends.
5. Designers, a quantity surveyor and a planner work under separate mandates; a tender
   with sealed bids chooses the contractor.
6. Materials are ordered for the project from an approved vendor, delivered in parts,
   received, paid.
7. Progress is inspected; a payment needs the inspection and the owner's instruction.
8. Handover, a new manager within a limit, and an independent inspection.
9. A repair is reported by the manager, quoted and done by an approved artisan, and
   its warranty is read by the owner.

It runs twice. In the vendor journey, step 6 uses a vendor and step 9 an artisan who
were verified and approved by administration in the same run. In the other, all ten
databases are destroyed after step 6 and restored, and the people go on without
signing in again.

## Not claimed

The journeys of customers stand in
[their own document](../ownesto-marketplace/21-END-TO-END-JOURNEYS.md). The tests do not contact live banks, registries, message carriers, CF Meet or an AI
service.
