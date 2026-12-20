# Staging readiness

**Candidate under local verification. Release gates remain open.**

The real process fixture ran 11 components with 10 database owners after mounting both source origins in Property Operations. The repository staging configuration uses the combined runtime, scoped origin credentials and separate API, worker and migrate database inputs. The offline checker verified the final inventory and rejected mixed or incomplete examples. No Compose or promotion command was applied.

| Gate | State |
| --- | --- |
| Code and data | Signed compatibility, scoped canonical access and disposable recovery have evidence. The complete feature and regression matrix remains open. |
| Artifact selection | The Images workflow builds the exact eleven deployable identities. The retired Business smoke image is tested locally on the runner and excluded from publication and digest evidence. |
| Deployment review | The committed source layout and ACL passed offline validation. Actual staging credentials, source snapshots and the writer handover are managed separately. |
| Hosted evidence | Exact-final-SHA Backend, Architecture structure, Contracts, Security and Images results and immutable digests are absent. |
| Operations | No live provider activation, database import, alias handover or origin retirement was performed. |

[Topology review](staging-topology-review.md) · [Activation register](external-activation-register.md) · [Recovery runbook](cutover-and-rollback.md)
