# Staging readiness

**Candidate under local verification. Release gates remain open.**

The real process fixture ran 11 components with 10 database owners after mounting the two source origins in Property Operations. The in-memory topology review models the final layout, and the inactive staging template supplies API, worker and migrate commands and separate secret-file inputs. In the template, both API and worker origin runners remain disabled. The live Compose and promotion inputs were never applied.

| Gate | State |
| --- | --- |
| Code and data | Signed compatibility, scoped canonical access and disposable recovery have evidence. The complete feature and regression matrix remains open. |
| Artifact selection | Current CI builds an additive mixed image set. That set cannot pass the exact final 11-identity check. |
| Deployment review | Final origin retirement, complete broker ACL and gateway validation, exact roles and release staging inputs require a reviewed revision. |
| Hosted evidence | Exact-final-SHA Backend, Architecture structure, Contracts, Security and Images results and immutable digests are absent. |
| Operations | No live provider activation, database import, alias handover or origin retirement was performed. |

[Topology review](staging-topology-review.md) · [Activation register](external-activation-register.md) · [Recovery runbook](cutover-and-rollback.md)
