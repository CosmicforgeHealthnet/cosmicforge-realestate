# Changes since the baseline

- 81ad0507 updated the Go generator, public and internal docs and Postman. Public responses use typed DTOs and explicit composites. No-content operations omit the response body. Professional proxy schemas follow upstream paths. Authority binding excludes protected client-supplied values. Fixed source path enums, omitted queries and embedded request fields. Portfolio counts now include records beyond the previous cap. This still loads records before slicing.
- c3280257 added two public progress methods and migration 00029. e4c7c7ec reconciled generated service inventories.
- 9e19ef42 described agreement versions, adjustments, checklist items and events. Handover checks both decision choices and repeats eligibility checks on completion. Firm access requires current mandate response authority for handover. Membership effective dates apply to agreement and appointment lists.
- Inspection detail now reads items from the exact immutable checklist version. The contract describes inspection responses and excludes geographic coordinates from that view.

Reconciliation remains open for supplier and professional pass-through data, arbitrary source records, dynamic fields, error variants, step-up semantics and complete examples. The operation directory is not a conformance certificate.

## Delegated actions

GET delegated-actions accepts optional paired mandate_source and mandate_id. Without them the original registry is unchanged. With both, match source grants to firm capabilities, current effective scope, active term and freshness. GET delegated-commands optionally filters by command_key within the current actor. Future owner terms, stale writes and missing staff scope are refused. TestDelegatedCommandsAgainstOwnerSource exercises malformed and mismatched selectors, hidden mandates, revocation and key recovery. The pm-commands rerun records 92 passing service and gateway tests.

Fee detail and readback now declare firm_id. Fee allocation snapshots include reserved amounts, typed payment data and typed change history. Requests follow Payment Service availability (released less reserved, with paid included in reserved). A snapshot without reservation information requires a refresh. P165 accepts expected line, currency, amount and payout account as optional conditions and returns a conflict if they change. Statements reject an inverted interval even with an implicit end. No payment authority moved to the client.

Staff grants and replacement must fit active membership. A shift cannot exceed its assigned member's term or run backwards. The last active administrator check also applies to an early end to their term. See pm-firm for five focused service checks. Media classifies an incorporation certificate as CAC_CERTIFICATE while KYB expects INCORPORATION_CERTIFICATE. Both clients use the corresponding vocabulary.

P227 searches professionals and cannot supply the offering reference that P220 requires. Added P286 and P287 through the existing Professional Services gateway. Both check membership, current authority and professionals.appoint before a signed directory read. A second read on the client catches stale listings. TestManagerWorksWithProfessionalsUnderMandate verifies both positive reads and no downstream calls for unassigned, unprivileged or revoked requests. The upstream remains a test double in this test.

P169/P170 now validate paired distinct 24-hour quiet hours and reject duplicate channels. Recovery upload and report/privacy downloads have typed transfer tickets. P239 checks active firm, membership dates, role and effective grant or all-mandate access before sorting and paging. Removed the authorship bypass. Added firm_id, limit, offset and has_more. Report snapshot fields are typed including inspections, approval history and custody. P244 and P245 reject ordinary draft use on an ended mandate. Submission checks snapshot freshness and source version, retaining the end-of-assignment path.
