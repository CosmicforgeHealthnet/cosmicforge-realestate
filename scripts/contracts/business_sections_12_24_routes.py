"""Reviewed executable contracts for Sections 12-24 handlers.

Contracts are derived from the real Go handlers (request type, authorizing
capability, success status and step-up requirement) with explicit, reviewed
overrides for compatibility aliases. A handler without a derivable contract
fails generation; no route is documented without an executable handler.
"""
import re
from pathlib import Path

from business_ops_domains import contract_entries, domain_notes

FILES = ['operational_comms.go', 'operational_comms_ai.go', 'operational_reputation.go', 'operational_marketing.go', 'operational_finance.go', 'operational_domains_hooks.go', 'operational_analytics.go', 'operational_domains_annex_d.go', 'operational_webhook_delivery.go', 'operational_manager_appointments.go', 'operational_manager_amendments.go', 'operational_manager_fees.go']

# Reviewed overrides: compatibility aliases reuse owning schemas exactly.
OVERRIDES = {
 'projectList': ('development:read', None, 'List:Node', 200, False),
 'projectCreate': ('development:write', 'InventoryCreate', 'Node', 201, False),
 'projectPhases': ('development:read', None, 'List:Node', 200, False),
 'projectPhaseCreate': ('development:write', 'InventoryCreate', 'Node', 201, False),
 'taxPolicyGet': ('tax:read', None, 'List:CommercialTaxProfile', 200, False),
 'taxPolicyPut': ('tax:write', 'CommercialTaxCreate', 'CommercialTaxProfile', 201, True),
 'listingPreview': ('content:read', None, 'CommercialContentReadiness', 200, False),
 'listingSubmitApproval': ('content:write', 'CommercialStateChange', 'CommercialListing', 200, True),
 'listingQualityAlias': ('content:read', None, 'CommercialContentReadiness', 200, False),
 'authorityVerification': ('inventory:verify', 'InventoryVerification', 'VerificationProjection', 200, True),
 'authorityCreate': ('inventory:verify', 'AuthorityCreate', 'VerificationProjection', 200, True),
 'authorityList': ('property:read', None, 'S1224List', 200, False),
 'corporateRates': ('corporate:read', None, 'CRMRawList', 200, False),
 'corporateRateSave': ('corporate:write', 'S1224Object', 'CRMCorporateContract', 201, True),
 'privacyRequestCreate': ('guest_privacy:write', 'S1224Object', 'CRMPrivacyRequestView', 201, False),
 'rmsRecommendationApprove': ('rms:write', 'S1224Object', 'RMSRecommendation', 200, True),
 'rmsRecommendationOverride': ('rms:write', 'S1224Object', 'RMSRecommendation', 200, True),
 'reservationExtend': ('pms:write', 'PMSStayExtensionCommand', 'PMSStayExtensionResult', 201, True),
 'folioEnsure': ('folios:read', 'FolioEnsureCommand', 'S1224Object', 200, False),
 'saleOfferDecision': ('sales:approve', 'SaleOfferDecision', 'OpsRecord', 200, True),
 'integrationHealth': ('integrations:read', None, 'S1224Object', 200, False),
 'residentialArrears': ('residential:read', None, 'S1224List', 200, False),
 'assetServiceHistory': ('maintenance:read', None, 'S1224List', 200, False),
 # Annex D.36 outbound partner webhook delivery.
 'webhookSubscriptionHealth': ('integrations:read', None, 'S1224Object', 200, False),
 'webhookDeliveries': ('integrations:read', None, 'S1224List', 200, False),
 'webhookDeliveryGet': ('integrations:read', None, 'S1224Object', 200, False),
 'webhookDeliveryReplay': ('integrations:replay', 'WebhookReplayCommand', 'S1224Object', 200, True),
 'webhookSigningSecretRotation': ('integrations:write', 'WebhookSecretRotationCommand', 'OpsRecord', 200, True),
 'internalReviewReceipt': None, 'internalFunnelObservation': None, 'internalManagerAuthorization': None, 'internalDataRoomAuthorization': None,
}

WEBHOOK_NOTES = {
 'webhookSubscriptionHealth': 'Annex D.36 delivery health of one webhook subscription: 24-hour attempt success rate (basis points), last success and failure with failure class, backlog (PENDING/RETRY/IN_FLIGHT), quarantined, delivered and cancelled counts. No secret or payload is returned.',
 'webhookDeliveries': 'Annex D.36 deliveries of one subscription, newest first. Filters: status (PENDING, IN_FLIGHT, DELIVERED, RETRY, QUARANTINED, CANCELLED) and event_type; limit 1-100, offset. Each delivery is one stable logical id per (subscription, source event); payloads are omitted from the list.',
 'webhookDeliveryGet': 'Annex D.36 delivery detail: the authorized payload snapshot exactly as signed and sent, every append-only attempt across replay chains (HTTP status, failure class, fencing token, signature count; never secrets or response bodies) and replay records.',
 'webhookDeliveryReplay': 'Annex D.36 authorized replay of a DELIVERED or QUARANTINED delivery to an ACTIVE subscription. Requires the elevated integrations:replay capability, recent MFA, the delivery version, a reason and Idempotency-Key. The same logical delivery id (X-CF-Webhook-Id) is resent under a new attempt chain; the request is recorded in partner_webhook_replays, operations history and audit.',
 'webhookSigningSecretRotation': 'Annex D.36 signing-secret rotation by secret-manager reference only (secret values are never accepted, stored or returned). START requires a resolvable next_signing_secret_reference; deliveries then carry two v1 signatures. COMPLETE promotes it and keeps signing with the predecessor for previous_valid_hours (1-168, default 24). CANCEL withdraws an unfinished rotation. Current version, recent MFA and Idempotency-Key required.',
}

MANAGER_NOTES = {
 'managerAgreementFees': 'PM-11 the fees of one manager agreement, read live from property-manager-service (amounts from the accepted agreement version; the organisation is the payer). managers:read on the agreement property.',
 'managerFeeGet': 'PM-11 the organisation’s invoice for one manager fee: amount, due date, payment-service component reference, the manager’s earnings wallet and whether it is payable now, with this organisation’s payments of it. managers:read on the agreement property.',
 'managerFeePayerWallet': 'PM-11 registers the organisation at payment-service as an ORGANIZATION party (idempotent; no user actor: the wallet is the organisation’s) and returns its wallet_id with the canonical legal_party_reference (business-operations:<organisation>) that a manager-fee checkout names. finance:write with recent MFA; NGN only.',
 'managerFeeCheckout': 'PM-11 pays one manager fee from an organisation wallet: Business resolves the Admin-authored MANAGER_FEE policy, locks the quote (payer BUSINESS, payer_wallet_id, legal_party_reference, consent_reference) and starts the payment-service collection (provider checkout URL when applicable). finance:write with recent MFA on the agreement property, a reason and Idempotency-Key. The worker allocates the manager’s share to an authority Business issues for the canonical manager assignment (payment-service posts the policy commission), releases it on MANDATE, FEE_AGREEMENT and SERVICE_PERIOD evidence and asks property-manager-service to read the allocation back; only payment-service’s line state settles the fee.',
 'managerFeeServiceDecision': 'PM-11 approves (payable) or rejects an additional service fee the manager requested. managers:write on the agreement property; Idempotency-Key required.',
 'managerFeeDispute': 'PM-11 disputes one manager fee with a reason: only that fee is held and an admin-service FEE_DISPUTE case is raised by property-manager-service. managers:write on the agreement property; Idempotency-Key required.',
 'managerAssignmentRating': 'PM-10 the organisation’s verified rating (1-5, optional comment) of the manager of an activated assignment; one per relationship, kept by property-manager-service. managers:write on the assignment property; Idempotency-Key required.',
 'managerAssignmentComplaint': 'PM-10 the organisation’s complaint about the manager of an activated assignment (category, description); property-manager-service raises it in admin-service, which decides it under maker-checker. managers:write on the assignment property; Idempotency-Key required.',
 'managerSearch': 'PM-04 discovery: verified property managers and their published offers, read live from property-manager-service. Filters: region_code (ISO 3166-2), service_code, property_category, language, emergency, currency, max_from_price_minor, capacity_available, cursor, limit. 503 when property-manager-service is not configured.',
 'managerProfile': 'PM-04 one verified manager profile with its published packages and price books, read live from property-manager-service.',
 'managerQuoteCreate': 'PM-04 locks a quote on the published price book of the manager. Requires managers:write on every property; each must be an ACTIVE, authority-VERIFIED property of this organisation, and region_code must be in its jurisdiction. Business attests the canonical property id, category, ISO region and the canonical UNIT ids from the inventory graph (the property itself when it has no units). Prices are computed and locked by property-manager-service; a changed price book returns PRICE_CHANGED. Idempotency-Key required.',
 'managerQuoteGet': 'PM-04 quote readback (scoped to this organisation by the signed delegation) after managers:read on every quoted property.',
 'managerAppointmentCreate': 'PM-04 requests the appointment at a locked quote (the organisation consents to the quoted price); manager capacity is held. managers:write on every quoted property. Idempotency-Key required.',
 'managerAppointmentGet': 'PM-04 appointment readback with its quote after managers:read on every quoted property.',
 'managerAppointmentCancel': 'PM-04 cancels before activation; held capacity is released. managers:write on every quoted property, a reason and Idempotency-Key.',
 'managerAgreementGet': 'PM-04 agreement readback: terms, digest, acceptances and the manager account named in the assignment.',
 'managerAmendmentCreate': 'PM-04/J06 proposes an amendment: the full new scope of 1-50 properties this organisation attests (each ACTIVE and authority-VERIFIED, region in its jurisdiction, canonical units from the inventory graph), add-ons, term_months (from the agreement start), optional price_book_id of the same manager and service, effective_on and a reason. property-manager-service prices it on an amendment quote with the disclosed proration and a new agreement version (QUOTED). managers:write on every current and proposed property. Nothing changes until both parties accept. Idempotency-Key required.',
 'managerAmendmentGet': 'PM-04/J06 amendment readback (quote, proposed terms and digest, proration, added/removed properties, acceptances) after managers:read on every affected property.',
 'managerAmendmentAccept': 'PM-04/J06 accepts the exact proposed version (digest) with managers:write and recent MFA on every affected property. When this completes both acceptances the change is applied at once: PROPOSED manager_assignments for added properties (capabilities optionally narrowed), revocation of removed properties, and the amended term on the rest. Idempotency-Key required.',
 'managerAmendmentApply': 'PM-04/J06 applies an amendment both parties accepted when the manager accepted last (same effects as acceptance completing the pair). managers:write and recent MFA; 409 AMENDMENT_NOT_ACCEPTED otherwise. The worker then reports it; property-manager-service makes the version effective only after reading back the bindings (added assignments must be ACTIVE through the governed ACTIVATE).',
 'managerAmendmentReject': 'PM-04/J06 rejects a quoted amendment, or declines to apply an accepted one, with a reason. managers:write on every affected property. Idempotency-Key required.',
 'managerAgreementTerminate': 'PM-04 ends a manager agreement: every live manager_assignment made under it is revoked at once (access ends here; manager.assignment.updated.v1 is published) with managers:write and recent MFA on every property; the worker records the termination at property-manager-service (retried; PM then opens the handover of keys, documents, open tasks and balances). Idempotency-Key required.',
 'managerApprovalList': 'PM-05 approval requests from delegated managers on a property (query: property_id), after managers:read on it. Each covers one exact action digest and optional amount.',
 'managerApprovalDecide': 'PM-05 approves or rejects a manager approval request with managers:write and recent MFA on the property, at its current version. The approval covers exactly the action and payload digest the manager asked for, for one command. Idempotency-Key required.',
 'managerAgreementAccept': 'PM-04 accepts the exact agreement version (digest) with managers:write and recent MFA on every property. Once both parties have accepted, one PROPOSED manager_assignment per property is created naming property-manager-service:account:<manager>, with mandate_reference = the PM agreement id and the delegable capabilities implied by the agreed service (optionally narrowed, never widened). Activation remains the governed ACTIVATE transition (recent MFA, evidence, EXTERNAL_MANAGER_ACCESS approval). The worker binds each assignment back to property-manager-service as PROPOSED, then ACTIVE once activated, retrying with backoff. Replays create nothing new.',
}

NOTES = {
 'scheduled': 'Provider acknowledgement only: unknown outcomes stay UNKNOWN_PENDING_READBACK and are read back with the same client message id before any retry.',
}


def _bodies(text):
    out = {}
    for m in re.finditer(r'^func \(h \*Handler\) (\w+)\(w http\.ResponseWriter, r \*http\.Request\) \{\n(.*?)^\}', text, re.S | re.M):
        out[m[1]] = m[2]
    for m in re.finditer(r'^func \(h \*Handler\) (\w+)\(w http\.ResponseWriter, r \*http\.Request\) \{ (.*?) \}$', text, re.M):
        out[m[1]] = m[2]
    return out


def derive(root):
    service = root / 'services/business-operations-service/internal/http'
    bodies, helpers = {}, {}
    for f in FILES:
        text = (service / f).read_text(encoding='utf-8')
        bodies.update(_bodies(text))
        for m in re.finditer(r'^func \(h \*Handler\) (\w+)\(([^)]*)\)[^{]*\{\n(.*?)^\}', text, re.S | re.M):
            helpers[m[1]] = m[3]
    data = {}
    for name, body in bodies.items():
        if name in OVERRIDES:
            if OVERRIDES[name]:
                data[name] = OVERRIDES[name]
            continue
        req = re.search(r'var in (\w+)\n', body)
        caps = re.findall(r'"([a-z_]+:[a-z_]+)"', body)
        cap = caps[0] if caps else ''
        if not cap:
            # Thin wrappers delegate to a shared command with the capability.
            hb, seen = body, set()
            for _ in range(4):
                helper = next((x for x in re.findall(r'h\.(\w+)\(', hb) if x in helpers and x not in seen), None)
                if helper is None:
                    break
                seen.add(helper)
                hb = helpers[helper]
                c2 = re.findall(r'"([a-z_]+:[a-z_]+)"', hb)
                if c2:
                    cap = c2[0]
                    break
        statuses = [int(s) for s in re.findall(r'(?:return |reply\(w, r, )(20[0-2])', body)]
        status = 201 if 201 in statuses else 202 if 202 in statuses else 200
        mfa = bool(re.search(r'(execute|financeCommand|opsRecordProperty|Command)\([^\n]*,\s*true,', body)) or 'mfa := true' in body
        typed = re.findall(r'opsGet\[(\w+)\]', body)
        response = typed[-1] if typed else 'S1224Object'
        if req is None and ('opsList' in body or 'financeList' in body):
            response = 'S1224List'
        if not cap:
            raise RuntimeError('Sections 12-24 handler lacks a derivable contract: ' + name)
        data[name] = (cap, req[1] if req else None, response, status, mfa)
    data.update(contract_entries())
    return data


def register_sections_12_24(root, s, obj, arr, ref, typ):
    s['S1224Object'] = {'type': 'object', 'additionalProperties': True}
    s['S1224List'] = obj({'items': arr({'type': 'object', 'additionalProperties': True}), 'limit': {'type': 'integer'}, 'offset': {'type': 'integer'}}, ['items', 'limit', 'offset'], True)
    for name in ('OpsRecordList',):
        s[name] = obj({'items': arr({'type': 'object', 'additionalProperties': True}), 'limit': {'type': 'integer'}, 'offset': {'type': 'integer'}}, ['items', 'limit', 'offset'], True)
    # Raw JSON fields are free-form objects/arrays in typed schemas.
    for schema in s.values():
        for k, v in list(schema.get('properties', {}).items()):
            if v.get('$ref', '').endswith('/RawMessage'):
                schema['properties'][k] = {}
    return derive(root)


def notes(handler):
    if handler in WEBHOOK_NOTES:
        return WEBHOOK_NOTES[handler]
    if handler in MANAGER_NOTES:
        return MANAGER_NOTES[handler]
    n = domain_notes().get(handler)
    if n:
        return n
    if 'Scheduled' in handler or 'reply' in handler.lower():
        return NOTES['scheduled']
    return ''
