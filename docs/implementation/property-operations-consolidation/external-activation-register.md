# External activation register

| Boundary | Development evidence | Activation |
| --- | --- | --- |
| Payment providers and settlement | Local provider doubles verified original-instrument refunds, independent wallet scope, readback and replay. | No activation performed. Live collections, custody, transfer and payout stay disabled in the review inputs. |
| Email, SMS and push | The signed Owner gateway fixture used the Notification API and worker with a local SMTP capture to complete MFA. | No external delivery test performed. Provider credentials and delivery routing remain outside the candidate. |
| Verification providers | Local signed identity and property evidence included expiry, revocation and mismatched caller cases. | Live provider outcomes and data migration remain pending authorized deployment work. |
| CF Meet and other adapters | Ownership and route references are listed in the integration register. | Live adapter activation and internally reproducible outage tests remain open. |
| Broker, origin routing and data | Loopback JetStream, Redis and PostgreSQL supported signed process and recovery tests. | Live broker permissions, endpoint switch, data import and origin retirement are pending an authorized handover. |

[Integration register](cross-service-integration-register.md) · [Staging review](staging-topology-review.md)
