# Project payments

A project budget and an independently accepted bill of quantities establish what may be bought. Each deposit, instalment, milestone or final charge needs its own payer authorization. Source checks bind that authorization to the exact original project, property, sponsor, payable, seller, schedule, policy, amount, fee and tax. Amounts use minor units. An in-app charge collects and allocates through Payment, and an external record uses a verified off-platform statement. Both modes use the same project and payable limits.

## Source API

Under either `/api/v1/owner` or `/api/v1/business`, use `/project-authorizations/{id}/payments`. The canonical paths are `/api/v1/property-operations/personal` and `/api/v1/property-operations/business` with the same suffix, the current selected workspace and a verified canonical grant for the original property.

| Operation | Behavior |
| --- | --- |
| `GET /payables` | Returns current material invoice or trade booking references from the signed Provider response. An accepted delivery or independent trade finding supplies the receipt digest used for settlement. |
| `POST /preview` | Binds the proposed charge UUID, payer wallet, phase, payment mode, amount, fee, tax, expiry and effective Payment policy to the exact payable. |
| `POST /authorize` | Confirms the preview digest. Business also supplies the existing approved `COMMERCIAL_EXPENSE_APPROVAL` request. The Owner confirms with fresh authentication and the current property consent. The source reserves the amount atomically within the project, line and payable. |
| `POST /{charge}/checkout` | Opens or resumes the existing Payment intent. A verified supplier or artisan confirms the exact earnings authority using the existing Provider account. The deposit phase uses Payment's protected refundable allocation. |
| `POST /{charge}/allocate` | Reads verified funding and idempotently allocates the same charge. The payee amount, fee, tax and any refundable deposit remain separate. |
| `POST /{charge}/release` | Refreshes the signed accepted invoice or trade receipt and sends release evidence to Payment. Payment requires settled funds and applies its existing policy to the exact net payee amount. |
| `POST /{charge}/external` | Records a statement read from an approved dedicated test or activated institution adapter. Payment compares the seller, project binding, authorized time, currency and amount and reserves the statement reference once. |
| `GET /{charge}` | Returns the exact source authorization and current Payment receipt. |
| `GET /{charge}/refunds/{refund}` | Returns the scoped original-instrument refund from Payment. Refund issuance uses the existing Admin financial case and Payment remedy controls. |

Business uses its existing hierarchy and limit checks. The approval amount equals the proposed charge, and the approval operation includes the exact preview digest. The project still uses the original committed budget line. Payment checks the live company wallet owner and verifies the source approval again before opening a fresh charge. For an Owner the legal payer is the original account on the property. Neither path authorizes spending another workspace's funds.

The checkout, allocation and release keys come from the charge. A retry resolves the same record or reads the authoritative Payment result. The separate external record has its own Payment confirmation and creates no platform collection or wallet credit. A recorded external payment cannot enter checkout. Existing Admin refund decisions retain the original funding instrument and audit trail.

## Local verification

The canonical source integration passed a concurrent in-app and external attempt against the same payable. With an earlier deposit authorized, exactly one further instalment fit under the cap. A second origin and second sponsor could not read the charge. The PostgreSQL migration round-trip and populated authority guard passed. Raw log SHA-256 `f2781676154469fde0644d33a3776de29bf92a02255f9ad95c7f17acfa9d2fdf`.

The isolated Provider cases passed exact personal and Business source and seller proofs, accepted split invoices and inspected trade, the transition from an empty receipt to the exact accepted receipt, protected deposits and external collection denial, and scoped replay. Raw log SHA-256 `50cec1b641757f24de6bab9a8115d8b9f5306c1021c557e0605446defb9383aa`.

The source release and original-instrument refund clients passed 20 signed response checks, including unreadable or mismatched charge and financial case, denied release, replay and exact net readback. Raw log SHA-256 `52ab8f6a62224bb8617af8bdc76b2a0b6d67ead36c868337281544ed5d50f769`.

Eight final Payment checks passed. They exercised original-instrument partial refunds on protected deposits, concurrent requests against one signed company authorization, refusal of a short final payment, exact remaining balance, rejection of external evidence before the authorization time, and verified external recording without a collection. They also checked real JetStream startup and signed API route and schema parity. Raw log SHA-256 `da8dcfb7ccf01f3e9aac99aad25b8b4c34aaebc1b8f616c08566df31494a2940`. The prior 126-test local Payment regression passed before the final-balance check. Raw log SHA-256 `79322dbf1bacba39bca822febc1c534e22f7847a538712fb28f240e7f804eefd`.

The final real `TestVendorArtisanPublicRouteCompatibility` passed in 748.27 seconds. Business approved a separate 50,500-minor-unit NGN instalment against the exact accepted 600-bag project invoice. The local Payment provider verified funding and returned one protected 49,000-minor-unit supplier allocation, with 1,000 fee and 500 tax on the original authorization. A changed amount and an unrelated signed company were refused, and the approval and allocation replays retained the original IDs. Raw log SHA-256 `fdee09411691654341407f41fe1c32a601669ecf4a6e6cec3ce9dcbf8ba88920`.

The real signed canonical Owner fixture selected the original property and session, reached the Owner's approval check and denied unrelated workspaces, incorrect grants and stale provenance. Raw log SHA-256 `92529d8f34ed4eee8594d53106ba2b71ee959013a3818558eda467fa431c20a7`. Twelve final Payment checks passed, including denial of cross-company and wrong-actor reads on the case, refund, and protected deposit. Raw log SHA-256 `b81d94aaa571174df6068ed52fc02f3293ac750e17918639aee7e8e30c559437`.

Live provider credentials, external statement providers and production settlement activation remain pending. The local Payment fixtures use approved test routes and disposable recorded statements.

## Company colleagues

A colleague with company finance permission can use the project payment routes in the company workspace even when another person verified the property. The grant must belong to this company and its property must be granted and currently verified. The company's own permission, step-up and independent approval checks are unchanged.
