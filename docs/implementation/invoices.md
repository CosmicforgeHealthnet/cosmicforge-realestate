# Commercial documents and earnings

The Provider finance API records commercial obligations in NGN. Amounts use integer minor units. No invoice operation posts a journal or initiates a refund. Payment owns collections, allocations, bank destinations, account controls, settlement and payouts.

## Source and authorization

The active workspace owner may draft an invoice with `POST /finance/invoices`. Supply `workspace_id`, `source`, `source_id` and `due_at`. Each source can have only one invoice per legal workspace and direction. An eligible role must exist at draft and issue. The server snapshots source items and amounts under a lock. Supported sources are seller orders, production receipts, rentals, POS receipts, supply orders, matched purchase obligations, completed service visits and approved crew obligations.

Issue with `POST /finance/invoices/{id}/issue` after email step-up, specifying the reviewed `version` and `amount_minor`. A changed item or amount blocks issuance. A credit note requires step-up, the latest version, a unique reference, reason, amount and explicit tax portion. A credit cannot exceed the remaining price, non-tax basis or tax component. Rental deposits are protected from credits. The original issue and credit documents remain distinct from cash and payment facts.

`GET /finance/invoices/{id}` shows the items, credits and current amounts. `GET /finance/invoices`, `/finance/expenses`, `/finance/earnings`, `/finance/statements` and `/finance/reconciliation` take a workspace and optional role and warehouse filters. Vendor and Artisan amounts stay separate by role, direction and source. A production advance contributes only once its allocation is known. A rejected or unallocated collection does not reduce a receivable. Cash receipts stay in a separate category. Credits awaiting refund or changed source obligations go to review. A worker records one overdue reminder per issued invoice using row locks and the transactional outbox.

Migration 95 keeps manufacturing installments separate and schedules a fresh signed Payment readback every ten minutes after allocation. An allocated advance can appear in the dashboard before production finishes. The final invoice still requires the production receipt and the agreed price. Only a known fee on each installment gives an aggregate fee. A missing fee remains unknown during upgrade. A reversed installment no longer reduces the receivable and puts an existing invoice into review. A refresh of a previously paid deposit cannot settle the balance. Existing payment readbacks must be retained during rollback.

Migration 104 excludes reversed or explicitly unfunded service and register collections from verified receipts. A reversal sends the issued invoice to review. It does not restock goods, cancel work or initiate another charge. A confirmed partial or full refund remains a separate adjustment. A production invoice excludes only the affected installment. The rollback guard preserves known reversal and funding exceptions.

An issued invoice can include `release.released_minor` and `release.checked_at` for a directly funded service visit or electronic register sale. The amount is the sum of unique beneficiary lines returned by Payment. Missing, duplicate, inconsistent or disputed lines leave release unknown. A release does not establish payout or wallet availability.

`POST /finance/expenses` records a referenced cost and can assign it to a compatible invoice or warehouse. Margin is reported against recorded costs when the tax and fee bases are known. Missing bases are counted explicitly. This does not constitute inventory valuation, statutory reporting, payroll or automatic tax filing.

## Recurring periods and manufacturing milestones

Migration 166 preserves the reviewed line items for each draft version. A recurring service uses the same `SERVICE` source as a single appointment. Supply the individual booking ID as `source_id`. Only that occurrence's completed and customer-accepted report qualifies. A booking hold, missed visit, future appointment or cancellation creates no new invoice. The schedule records its contract and booking digests, actual appointment dates, time zone and accepted report. `GET /finance/contracts/{id}/invoices` returns each occurrence and its own document and outstanding amount for the authorized workspace owner. A renewal has a distinct contract. These records grant no automatic charge authority.

A manufacturing invoice remains a single commercial document. Its schedule itemizes the approved deposit and balance with each Payment reference, tax and total. Active phases must reconcile to the original accepted price. Approval of a revised installment requires review of any unissued draft based on the earlier terms.

If an unissued obligation changes, fetch the invoice again and check `current_source_amount_minor`. With recent step-up, post the reviewed `amount_minor` and `version` to `/finance/invoices/{id}/refresh`. A stale version, different price or unchanged source is refused. Refresh preserves the old draft, including the original amount, and increments the version. An issued document cannot be refreshed. The readback includes prior draft totals in `draft_history`. Neither a refresh nor an invoice creates a monetary journal or payment.

## Statement downloads

`POST /finance/statement-exports` requires a stepped-up owner, one workspace and role, and RFC3339 `from` and `until` values spanning up to 31 days. The worker snapshots documents issued and expenses incurred within the interval, including the start and excluding the end. Balances reflect the capture time. `GET /finance/statement-exports/{id}` returns a pending response until completion, then a JSON attachment. Access requires the original session and current step-up. The download expires after 20 minutes. The worker deletes expired snapshots.

## Payment readback and payouts

`GET /finance/wallet-readback?workspace_id=…&authority_id=…` checks the local earnings authorization, owner, role and step-up. Payment independently checks the signed account or organization, wallet identity, beneficiary authority and current verification. Only the referenced allocation lines and their payout attempts are returned. This prevents a personal wallet shared across workspaces from leaking unrelated transactions. Supported authorities include ready-stock seller orders, manufacturing installments, rentals, combined service bookings, direct paid Artisan visits, authorized managed supply invoices and allocated electronic register sales. A cash receipt has no Payment authority. A service visit needs its own approved authority before payout.

`POST /finance/payout-requests` accepts a workspace, authority, line, Payment approval, approved payout account and amount. The wallet is resolved from the verified authority. Payment checks the line, current funds, recovery, destination, policy, verification, approval chain and one-use approval. The operation key is stable across retries for the same approval. An unknown outcome remains unknown until Payment reconciles it. No bank or provider recipient details are exposed. These endpoints do not edit beneficiaries or destinations.

## Evidence and limits

Focused race tests cover `TestCommercialInvoices` and `TestManufacturing` in Provider, and `TestManufacturingAdvanceRefund`, `TestManufacturingBalanceRefund` and `TestManufacturingCompanyPayout` in Payment. Provider tests use service doubles. Payment tests exercise the real financial lifecycle against PostgreSQL with an isolated transfer adapter. The company scenario rejects missing chain approval and revoked verification, checks generic wallet isolation and confirms a single transfer after three requests.

Direct visit and register payment tests cover company payouts separately. Migration 90 reconciles an issued register document once a full credit and tax credit match the actual full receipt adjustment. An electronic refund also requires the recorded dual Admin approval and confirmed Payment outcome. A restored lot does not permit a second invoice against the returned receipt.

The joined gateway scenario `TestVendorArtisanPublicRouteCompatibility` includes the following financial checks.

- The accepted company service visit uses the current business verification, scoped earnings authority and an approved fee policy. The fixture checks a rejected destination reference, missing corporate approval chain, insufficient session step-up and an unrelated allocation. The signed Verification and Admin commands authorize a test recipient and one withdrawal. The gateway request is replayed. A separately verified transfer must match the released amount and appear once in the wallet readback.
- The production invoice is issued after the balance quote locks and before settlement. It checks the allocated advance, outstanding balance and subsequent collection.
- The register sale separates a credit note from a refund, then verifies a confirmed refund and an unrelated external cash sale in a warehouse statement. A cost in another currency and a duplicate expense must be rejected.

The transfer double is enabled only in that isolated compatibility test. This scenario uses service-signed destination and withdrawal commands. It does not certify external bank onboarding, production rails, automated tax filing or full package profitability.
