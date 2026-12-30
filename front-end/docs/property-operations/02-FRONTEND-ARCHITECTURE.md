# Frontend architecture

`apps/property-operations/web` is the gateway-backed Next.js application. `apps/property-operations/mobile/lib/main.dart` is the gateway-backed Flutter application. The original owner apps remain design and regression references. Their data sources are fictional and separate from the gateway-backed entry points.

Web uses a same-origin Next.js session API with a fixed set of actions, validated parameters and an opaque HttpOnly cookie. Account and origin credentials stay on the server. Current session persistence is in one Next.js process. Horizontal deployment and persistence across restarts require a shared session store with coordinated refresh.

Flutter uses Dio and the existing scoped session controller. The app persists the canonical refresh credential in platform storage, keeps bearer credentials in memory and checks workspace selection against the signed authority. Existing canonical property lookup and business inventory views are retained. The business and individual legacy sign-in tests cover historical behavior independently of the current entry.

The API matrix is regenerated from all current public OpenAPI declarations. A change to an operation or its local schema dependencies changes the checked-in inventory. Request and response types are validated at implemented boundaries.

[Remaining work](21-REMAINING-GAPS.md)

Run `python scripts/operations/property_operations/frontend_policies.py --check` to compare policy options with the business service. The generator extracts governed actions and required commercial capabilities and omits the out-of-scope AI feature. Company, branch, department and team writes use the canonical policy routes. For other scopes, use the company origin ID with the verified business bearer. The canonical adapter only accepts the four organisational kinds and canonical property IDs while policy history returns source IDs.
