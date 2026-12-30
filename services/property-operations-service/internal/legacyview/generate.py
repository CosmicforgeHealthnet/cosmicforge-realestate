"""Compile the pinned public/internal origin inventory to the immutable feature allowlist."""
import argparse
import json
import re
from pathlib import Path

HERE = Path(__file__).resolve().parent
INVENTORY = HERE.parents[3] / 'docs/implementation/property-operations-consolidation/legacy-origin-operations.json'
OUTPUT = HERE / 'routes.tsv'

# Match the service-level grants in individual-owner-service/internal/authz.
# The origin still owns per-action, resource, actor and assignment checks.
OWNER = {
    'Admin actor': 'admin-service',
    'Artisan assigned work or supply grant': 'artisan-service',
    'Artisan with Marketplace resident': 'artisan-service',
    'Manager mandate plus capability': 'property-manager-service',
    'Marketplace or Admin': 'marketplace-service,admin-service',
    'Marketplace or Professional grantee': 'marketplace-service,professional-services-service',
    'Marketplace resident or buyer': 'marketplace-service',
    'Professional assignee': 'professional-services-service',
}
BUSINESS = {
    'property-manager-service': 'property-manager-service',
    'marketplace-service': 'marketplace-service',
    'artisan-service': 'artisan-service',
    'professional-services-service': 'professional-services-service',
    'professional-services-service (declared Signed Professional Services only)': 'professional-services-service',
    'media-document-service, professional-services-service': 'media-document-service,professional-services-service',
    'artisan-service, professional-services-service, admin-service, property-manager-service':
        'artisan-service,professional-services-service,admin-service,property-manager-service',
    # The origin's route group is wider than its handler. Use the stricter
    # published caller for transitions and Payment cashier attestations.
    'artisan-service, professional-services-service, admin-service, property-manager-service (declared signed:artisan-service|professional-services-service|admin-service)':
        'artisan-service,professional-services-service,admin-service',
    'payment-service, admin-service (declared signed:payment-service)': 'payment-service',
    'payment-service, admin-service (declared signed:financial-owner)': 'payment-service,admin-service',
}
# The account, session, partner credential and anonymous entry points must
# continue through their own dedicated authentication boundaries.
PRIVATE_AUTH = {'auth', 'account', 'me', 'devices', 'memberships', 'sessions'}

PROJECT_PAYMENTS = (
    ('GET', '/payables', 'projectPayables'),
    ('POST', '/preview', 'previewProjectCharge'),
    ('POST', '/authorize', 'authorizeProjectCharge'),
    ('GET', '/{charge}', 'readProjectCharge'),
    ('POST', '/{charge}/checkout', 'checkoutProjectCharge'),
    ('POST', '/{charge}/allocate', 'allocateProjectCharge'),
    ('POST', '/{charge}/external', 'recordExternalProjectCharge'),
    ('POST', '/{charge}/release', 'releaseProjectCharge'),
    ('GET', '/{charge}/refunds/{refund}', 'readProjectChargeRefund'),
)

PASSPORT = (
    ('GET', '', 'readPropertyPassport'),
    ('GET', '/offers', 'listPassportOffers'),
    ('POST', '/components/{component_id}/decide', 'decidePassportComponent'),
    ('GET', '/components/{component_id}/report', 'readPassportReport'),
    ('GET', '/grants', 'listPassportGrants'),
    ('POST', '/grants', 'sharePassport'),
    ('POST', '/grants/{grant_id}/revoke', 'unsharePassport'),
    ('GET', '/legal-reviews', 'listLegalReviews'),
    ('POST', '/legal-reviews', 'requestLegalReview'),
    ('GET', '/cases', 'listPropertyCases'),
    ('POST', '/cases/{case_id}/answer', 'answerPropertyCase'),
)

# What companies offer on Marketplace, and the desk its customers use.
MARKET = tuple(
    (method, 'api', '/' + kind + '-offers' + path, name + kind.capitalize() + 'Offer', 'api-gateway')
    for kind in ('market', 'development')
    for method, path, name in (('GET', '', 'list'), ('POST', '', 'create'), ('GET', '/{id}', 'get'), ('POST', '/{id}/transitions', 'move'))
) + (
    ('GET', 'internal', '/market-offers/{id}', 'readOfferForCustomer', 'marketplace-service'),
    ('POST', 'internal', '/customer-records', 'createCustomerRecord', 'marketplace-service'),
    ('GET', 'internal', '/customer-records/{domain}/{id}', 'readCustomerRecord', 'marketplace-service'),
    ('POST', 'internal', '/customer-records/{domain}/{id}/actions', 'actOnCustomerRecord', 'marketplace-service'),
    ('GET', 'internal', '/reservations/{id}/guest-view', 'readGuestStay', 'marketplace-service'),
    ('POST', 'internal', '/reservations/{id}/guest-requests', 'askAsGuest', 'marketplace-service'),
    ('POST', 'internal', '/reservations/{id}/guest-requests/{request_id}/withdraw', 'withdrawGuestRequest', 'marketplace-service'),
    ('GET', 'api', '/stay-desk/requests', 'listStayDeskRequests', 'api-gateway'),
    ('POST', 'api', '/stay-desk/requests/{id}/answer', 'answerStayDeskRequest', 'api-gateway'),
)


def generate():
    ledger = json.loads(INVENTORY.read_text(encoding='utf-8'))
    rows, seen = [], set()
    for entry in ledger['operations']:
        personal = entry['origin'] == 'personal'
        method = entry['method']
        path = entry['legacy_paths'][0]
        if (method, path) in {('GET', '/.well-known/jwks.json'),
                              ('POST', '/webhooks/v1/business-channels/{provider}/{connection_id}')}:
            if entry['feature_view'] is not None:
                raise ValueError(f'Origin-specific endpoint cannot be mapped as a feature {path}')
            continue
        if entry['source_service'] != ('individual-owner-service' if personal else 'business-operations-service'):
            raise ValueError(f'Unexpected service for {path}')
        internal = path.startswith('/internal/')
        boundary = '/internal/v1/' if internal else '/api/v1/'
        legacy = boundary + ('owner/' if personal else 'business-supply/' if internal else 'business/')
        prefix = boundary + 'property-operations/' + ('personal/' if personal else 'business/')
        suffix = path.removeprefix(legacy)
        template = prefix + suffix
        key = (method, re.sub(r'\{[^}]+\}', '{}', template))
        if (not path.startswith(legacy) or entry['feature_view'] != template or key in seen or
                method not in {'GET', 'POST', 'PATCH', 'PUT', 'DELETE'} or
                not re.fullmatch(r'[a-z0-9_{}\-/]+', suffix)):
            raise ValueError(f'Unrecognized or ambiguous mapping {method} {path}')
        seen.add(key)
        policy = entry['authorization_review']
        if internal:
            callers = (OWNER if personal else BUSINESS)[policy]
        else:
            bearer = 'OwnerBearer' if personal else 'BusinessBearer'
            authenticated = policy.split(' / ')[0] == bearer
            if not authenticated and not policy.startswith(('PartnerKey / ', 'No declared bearer')):
                raise ValueError(f'Unexpected public credential type for {path}')
            callers = 'api-gateway' if authenticated and suffix.split('/')[0] not in PRIVATE_AUTH else '-'
        fields = [method, template, entry['operation_id'], callers]
        if any(not field or any(c in field for c in '\t\r\n') for field in fields):
            raise ValueError(f'Invalid operation {method} {path}')
        rows.append('\t'.join(fields))
    for origin in ('personal', 'business'):
        resource = f'property-operations/{origin}/project-authorizations/{{id}}'
        additions = [
            (method, '/api/v1/' + resource + '/payments' + path, name, 'api-gateway')
            for method, path, name in PROJECT_PAYMENTS
        ]
        additions += [
            (method, f'/api/v1/property-operations/{origin}/properties/{{property_id}}/passport' + path, name, 'api-gateway')
            for method, path, name in PASSPORT
        ]
        additions.append(('GET', '/internal/v1/' + resource + '/charges/{charge}',
                          'readAuthorizedProjectCharge', 'artisan-service,payment-service'))
        if origin == 'personal':
            additions.append(('GET', '/internal/v1/property-operations/personal/managed/properties/{property_id}/controls',
                              'managerPropertyControls', 'property-manager-service'))
            additions.append(('GET', '/internal/v1/property-operations/personal/managed/properties/{property_id}/reservations',
                              'managerListReservations', 'property-manager-service'))
        if origin == 'business':
            additions += [(method, f'/{boundary}/v1/property-operations/business' + path, name, caller)
                          for method, boundary, path, name, caller in MARKET]
        for method, path, name, caller in additions:
            key = (method, re.sub(r'\{[^}]+\}', '{}', path))
            if key in seen:
                raise ValueError(f'Duplicate added mapping {method} {path}')
            seen.add(key)
            rows.append('\t'.join((method, path, name, caller)))
    return ('\n'.join(sorted(rows)) + '\n').encode()


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--check', action='store_true')
    data = generate()
    if parser.parse_args().check:
        if OUTPUT.read_bytes().replace(b'\r\n', b'\n') != data:
            raise SystemExit('Regenerate legacyview/routes.tsv')
    else:
        OUTPUT.write_bytes(data)
