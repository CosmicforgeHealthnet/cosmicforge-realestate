# Commercial documents and earnings

The Provider finance API records commercial obligations in NGN. Amounts use integer minor units. No invoice operation posts a journal or initiates a refund. Payment owns collections, allocations, bank destinations, account controls, settlement and payouts.

## Source and authorization

The active workspace owner may draft an invoice with `POST /finance/invoices`. Supply `workspace_id`, `source`, `source_id` and `due_at`. Each source can have only one invoice per legal workspace and direction. An eligible role must exist at draft and issue. The server snapshots source items and amounts under a lock. Supported sources are seller orders, production receipts, rentals, POS receipts, supply orders, matched purchase obligations, completed service visits and approved crew obligations.

Issue with `POST /finance/invoices/{id}/issue` after email step-up, specifying the reviewed `version` and `amount_minor`. A changed item or amount blocks issuance. A credit note requires step-up, the latest version, a unique reference, reason, amount and explicit tax portion. A credit cannot exceed the remaining price, non-tax basis or tax component. Rental deposits are protected from credits. The original issue and credit documents remain distinct from cash and payment facts.

`GET /finance/invoices/{id}` shows the items, credits and current amounts. `GET /finance/invoices`, `/finance/expenses`, `/finance/earnings`, `/finance/statements` and `/finance/reconciliation` take a workspace and optional role and warehouse filters. Vendor and Artisan amounts stay separate by role, direction and source. A production advance contributes only once its allocation is known. A rejected or unallocated collection does not reduce a receivable. Cash receipts stay in a separate category. Credits awaiting refund or changed source obligations go to review. A worker records one overdue reminder per issued invoice using row locks and the transactional outbox.

`POST /finance/expenses` records a referenced cost and can assign it to a compatible invoice or warehouse. Margin is reported against recorded costs when the tax and fee bases are known. Missing bases are counted explicitly. This does not constitute inventory valuation, statutory reporting, payroll or automatic tax filing.

## Statement downloads

`POST /finance/statement-exports` requires a stepped-up owner, one workspace and role, and RFC3339 `from` and `until` values spanning up to 31 days. The worker snapshots documents issued and expenses incurred within the interval, including the start and excluding the end. Balances reflect the capture time. `GET /finance/statement-exports/{id}` returns a pending response until completion, then a JSON attachment. Access requires the original session and current step-up. The download expires after 20 minutes. The worker deletes expired snapshots.

## Payment readback and payouts

`GET /finance/wallet-readback?workspace_id=…&authority_id=…` checks the local earnings authorization, owner, role and step-up. Payment independently checks the signed account or organization, wallet identity, beneficiary authority and current verification. Only the referenced allocation lines and their payout attempts are returned. This prevents a personal wallet shared across workspaces from leaking unrelated transactions. Ready-stock seller orders, manufacturing installments and rental authorities are supported. Standalone Artisan earnings require their own approved service authority before payout.

`POST /finance/payout-requests` accepts a workspace, authority, line, Payment approval, approved payout account and amount. The wallet is resolved from the verified authority. Payment checks the line, current funds, recovery, destination, policy, verification, approval chain and one-use approval. The operation key is stable across retries for the same approval. An unknown outcome remains unknown until Payment reconciles it. No bank or provider recipient details are exposed. These endpoints do not edit beneficiaries or destinations.

## Evidence and limits

Focused race tests cover `TestCommercialInvoices` and `TestManufacturing` in Provider, and `TestManufacturingAdvanceRefund`, `TestManufacturingBalanceRefund` and `TestManufacturingCompanyPayout` in Payment. Provider tests use service doubles. Payment tests exercise the real financial lifecycle against PostgreSQL with an isolated transfer adapter. The company scenario rejects missing chain approval and revoked verification, checks generic wallet isolation and confirms a single transfer after three requests.

A joined multi-process J38 run, broader standalone service payout authorities and full package profitability still require independent evidence. Missing upstream financial facts remain unknown. No production provider was activated.
