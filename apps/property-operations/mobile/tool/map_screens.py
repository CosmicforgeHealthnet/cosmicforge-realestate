"""Refresh the designer's operation index from the public legacy route inventory."""
import argparse
import csv
import io
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[4]
DOCS = ROOT / 'docs/implementation/property-operations-consolidation'
OWNER = ROOT / 'apps/individual-owner/mobile/assets/modules.json'
OUTPUT = DOCS / 'screen-api-permission-index.csv'

# These are presentation groupings. They never imply a caller grant.
PERSONAL = {
    'dashboard': 'dashboard calendar',
    'identity': 'auth me verification sessions',
    'financial': 'financial-business financial-wallet payout-accounts payout-preferences tax-profile statutory-obligations',
    'ownership': 'co-owner-invitations consents ownership-transfers',
    'properties': 'properties',
    'listings': 'listings campaigns',
    'pricing': 'market-insights',
    'inquiries': 'inquiries',
    'viewings': 'viewing-slots viewings',
    'applications': 'applications',
    'tenancies': 'agreements agreement-templates tenancies notices notice-templates',
    'rent': 'rent-obligations transactions',
    'renewals': 'renewals',
    'utilities': 'utility-bills utilities service-charge-budgets',
    'commercial': 'commercial-lois',
    'sales': 'offers',
    'shortlets': 'shortlet',
    'managers': 'manager-agreements manager-appointments manager-approval-requests manager-assignments manager-fees manager-proposals manager-quotes managers',
    'maintenance': 'maintenance preventive-schedules supply',
    'professionals': 'professional-appointments project-authorizations',
    'reports': 'statements reports',
    'safety': 'disputes assistance',
    'settings': 'account profile privacy audit',
    'financing': 'financing',
    'insurance': 'insurance',
    'access': 'access',
}
NESTED = {
    'pricing': 'pricing price-history cost-preview',
    'verification': 'verification verification-summary',
    'availability': 'availability confirm-availability',
    'ownership': 'ownership ownership-transfer claim co-owners legal-policy consents',
    'utilities': 'meter-readings utilities utility-bills service-charge-budgets',
    'renewals': 'renewal renewals',
    'rent': 'rent-obligations deposit',
    'land': 'land-terms parcels',
    'commercial': 'commercial-terms',
    'shortlets': 'shortlet',
    'maintenance': 'preventive-schedules',
    'notifications': 'announcements',
    'managers': 'manager-reports',
    'reports': 'insights valuations',
}
BUSINESS = {
    'Identity and account': 'auth account profile devices sessions privacy-requests',
    'Organisation and staff': 'organisation staff roles teams memberships permissions approvals approval-policies branches departments regions capabilities delegations authority business-changes verification',
    'Portfolio': 'assets blocks buildings common-areas facilities floors imports inventory inventory-nodes inventory-pools portfolios properties units',
    'Overview and reporting': 'action-cards ai benchmarks dashboards reports market-benchmarks',
    'Development and sales': 'closing-milestones commercial data-room-grants data-rooms development-phases developments due-diligence land parcels projects sales',
    'Brand and distribution': 'attribution brand campaigns channels channel-conflicts channel-settlements content-suggestions conversion integrations listing-templates listings partner promotions sellable-products storefront',
    'Customers and pipeline': 'crm corporate-customers groups lead-assignments lead-sources leads rental-applications segments viewings',
    'Residential': 'agreements deposits move-outs notices renewals rent-obligations residential tenancies utility-accounts',
    'Pricing and revenue': 'availability corporate-rates packages rate-plans rate-plan-versions rate-quotes rates restrictions revenue',
    'Bookings and capacity': 'allotments calendar holds reservation-command-center reservation-conflicts reservation-overbooking-policies reservation-overbooking-quotes reservation-policies reservations shortlet waitlist waitlist-automation-policies waitlist-automation-runs',
    'Front desk and stays': 'front-desk hospitality-access-configurations hospitality-arrival-automation hospitality-arrival-runs hospitality-day-automation hospitality-day-automation-runs hospitality-exceptions hospitality-policies hotel night-audit room-assignments room-reconciliations room-status room-types rooms stays',
    'Guests and extras': 'events add-ons guest-merges guest-requests guest-segments guest-source-projections guests loyalty upsell-acceptances upsell-offers',
    'Guest service and quality': 'housekeeping linen-stock lost-found quality-issues quality-tasks reputation review-disputes review-responses reviews service-recovery',
    'Finance and controls': 'budgets business-day-closes cash-drawers cashier-shifts cost-centres currency-policy expense-requests finance financial-exceptions financial-obligations fiscal-periods folio-close-reviews folios fx-rates master-folios payout-change-requests payout-destinations reconciliation-tasks revenue-splits tax-policy tax-profiles',
    'Maintenance and supply': 'maintenance preventive-maintenance provider-assignments service-contracts supply warranties work-orders',
    'Managers and professionals': 'manager-agreements manager-appointments manager-approval-requests manager-assignments manager-fees manager-quotes manager-reports managers professional-appointments project-authorizations',
    'Communications': 'communication-contexts guest-notification-templates guest-notifications inbox messaging-connections',
    'Access and security': 'access access-grants audit-events branch-incidents break-glass incidents',
    'Support and compliance': 'closure-cases compliance-holds disputes legal-holds protection-cases risk risk-cases support-cases',
    'Insurance and financing': 'financing insurance',
    'Configuration and sync': 'automation-rules migrations offline-sync',
}
ADAPTER = {
    'owner/auth/login', 'owner/auth/register', 'owner/auth/mfa/send', 'owner/auth/mfa/verify',
    'owner/me/email/verification', 'owner/me/email/verification/confirm',
    'business/auth/login', 'business/auth/register', 'business/auth/mfa/verify',
    'business/auth/organisation', 'business/memberships',
    'business/staff/invitations/accept', 'business/auth/mfa/enrol', 'business/auth/mfa/confirm',
}


FEATURE_DETAILS = {'owner/properties/{property_id}', 'business/properties/{id}', 'business/inventory-nodes/{id}/hierarchy'}


def lookup(groups, value):
    areas = [area for area, terms in groups.items() if value in terms.split()]
    if len(areas) != 1:
        raise ValueError(f'Assign exactly one presentation area to {value}')
    return areas[0]


def personal_screen(parts):
    if parts[0] in ('properties', 'listings', 'tenancies'):
        for area, terms in NESTED.items():
            if set(parts[1:]).intersection(terms.split()):
                return area
    return lookup(PERSONAL, parts[0])


def generate():
    ops = json.loads((DOCS / 'legacy-origin-operations.json').read_text(encoding='utf-8'))['operations']
    modules = {m['slug']: m['title'] for m in json.loads(OWNER.read_text(encoding='utf-8'))}
    stream = io.StringIO(newline='')
    writer = csv.writer(stream, lineterminator='\n')
    writer.writerow(['origin', 'screen_group', 'owner_review_route', 'mobile_adapter', 'method',
                     'legacy_path', 'legacy_aliases', 'origin_authorization_review', 'operation_id', 'source_contract'])
    used, seen, mapped = set(), set(), set()
    for op in ops:
        public = [path for path in op['legacy_paths'] if path.startswith('/api/v1/')]
        if not public:
            continue
        path, *aliases = public
        origin, *parts = path.removeprefix('/api/v1/').split('/')
        if origin == 'owner':
            area = personal_screen(parts)
            mapped.add(area)
            title = modules[area]
            route = '/' if area == 'dashboard' else f'/workspace/{area}'
        elif origin == 'business':
            title = lookup(BUSINESS, parts[0])
            route = ''
        else:
            raise ValueError(f'Unexpected mobile origin {origin}')
        key = path.removeprefix('/api/v1/')
        connected = key in ADAPTER and op['method'] == ('GET' if key == 'business/memberships' else 'POST')
        if connected:
            used.add(key)
        feature = op['method'] == 'GET' and key in FEATURE_DETAILS
        if feature:
            used.add(key)
        for alias in public:
            pair = (op['method'], alias)
            if pair in seen:
                raise ValueError(f'Duplicate legacy operation {pair}')
            seen.add(pair)
        writer.writerow([op['origin'], title, route, 'ORIGIN_CLIENT' if connected else 'CANONICAL_DETAIL' if feature else 'REFERENCE_ONLY',
                         op['method'], path, ' '.join(aliases), op['authorization_review'],
                         op['operation_id'], op['contract']])
    if used != (ADAPTER | FEATURE_DETAILS) or mapped != set(modules):
        raise ValueError(f'Check source alignment for {(ADAPTER | FEATURE_DETAILS) ^ used} and {set(modules) ^ mapped}')
    return stream.getvalue().encode('utf-8')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--check', action='store_true')
    data = generate()
    if parser.parse_args().check:
        if OUTPUT.read_bytes().replace(b'\r\n', b'\n') != data:
            raise SystemExit('Mobile screen mapping is out of date')
    else:
        OUTPUT.write_bytes(data)
