"""Business staff invitation, admission and suspension through disposable signed processes."""
import argparse
import contextlib
import http.client
import json
import os
from pathlib import Path
import queue
import re
import secrets
import time
from uuid import UUID

import mobile_gateway_fixture as mobile
import owner_mobile_fixture as capture
import process_fixture as fixture

VERIFICATION_DB = 'mobile_verification_db'
SOURCE = '/api/v1/business'
CANONICAL = '/api/v1/property-operations'


@contextlib.contextmanager
def verification(db, business_public, *, owner_public=None):
    """Serve the real signed case API. No provider workers or evidence uploads."""
    service = fixture.ROOT / 'services/verification-service'
    folder = db.base / 'verification'
    folder.mkdir(mode=0o700)
    db.migrate(VERIFICATION_DB, service)
    password = secrets.token_hex(24)
    db.sql(VERIFICATION_DB, f"""
    CREATE ROLE po_mobile_verify LOGIN PASSWORD '{password}';
    GRANT CONNECT ON DATABASE mobile_verification_db TO po_mobile_verify;
    GRANT USAGE ON SCHEMA public TO po_mobile_verify;
    GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public TO po_mobile_verify;
    GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO po_mobile_verify;
    REVOKE INSERT,UPDATE,DELETE ON public.goose_db_version FROM po_mobile_verify;
    """)
    binary = folder / ('api.exe' if os.name == 'nt' else 'api')
    print('Building local Verification API', flush=True)
    db.run('go', 'build', '-mod=readonly', '-o', binary, './cmd/api', cwd=service,
           variables={'CGO_ENABLED': '0'})
    api, unused = fixture.ports(2)
    private, public = fixture.signing_pair()
    trusted = [{'service': fixture.BUSINESS, 'keys': [business_public]},
               {'service': 'verification-service', 'keys': [public]}]
    if owner_public is not None:
        trusted.append({'service': fixture.OWNER, 'keys': [owner_public]})
    env = fixture.os_defaults() | {
        'APP_ENV': 'test', 'GOMAXPROCS': '1', 'GOMEMLIMIT': '220MiB', 'DB_MAX_CONNS': '3',
        'DATABASE_URL': f"postgres://po_mobile_verify@127.0.0.1:{db.env['PGPORT']}/{VERIFICATION_DB}?sslmode=disable",
        'PGPASSWORD': password, 'SERVICE_AUTH_KEY_ID': public['kid'],
        'SERVICE_AUTH_PRIVATE_KEY': private, 'SERVICE_AUTH_TRUSTED_KEYS': json.dumps(trusted),
        'HTTP_ADDR': f'127.0.0.1:{api}', 'MEDIA_SERVICE_URL': f'http://127.0.0.1:{unused}',
        'SANDBOX_KYC_CALLBACK_SECRET': secrets.token_hex(32),
    }
    with fixture.process(folder, binary, env=env) as child:
        fixture.wait_for(lambda: fixture.get(api, '/ready')[0] == 200, {'verification': child}, 'Verification')
        yield api
        if child.poll() is not None:
            raise RuntimeError('Verification API exited during mobile test')


def request(port, route, bearer, body=None, *, status=200, method='POST', canonical=False, paced=False):
    """Loopback Gateway only. Never log the body, credential, email or IDs."""
    connection = http.client.HTTPConnection('127.0.0.1', port, timeout=20)
    try:
        headers = {'Content-Type': 'application/json', 'Idempotency-Key': secrets.token_hex(18)}
        if bearer:
            headers['Authorization'] = f'Bearer {bearer}'
        connection.request(method, (CANONICAL if canonical else SOURCE) + route,
                           None if body is None else json.dumps(body), headers)
        response = connection.getresponse()
        payload = json.loads(response.read())
        if response.status != status:
            code = payload.get('error', {}).get('code', '')
            if not isinstance(code, str) or not re.fullmatch('[A-Z_]{1,48}', code):
                code = 'unclassified'
            if (response.status == 429 and code == 'RATE_LIMITED' and paced
                    and canonical and route == '/auth/exchange'):
                retry = response.getheader('Retry-After', '')
                if not retry.isdigit() or not 1 <= int(retry) <= 6:
                    raise RuntimeError('Gateway did not provide the expected bounded Retry-After')
                print('Gateway returned 429 RATE_LIMITED and a bounded Retry-After', flush=True)
                connection.close()
                time.sleep(int(retry) + 0.1)
                return request(port, route, bearer, body, canonical=True)
            label = '/staff/{staff_id}' if route.startswith('/staff/') else route
            raise RuntimeError(f'{method} {label} returned {response.status} ({code})')
        return payload['data']
    finally:
        connection.close()


def invite(port, mailbox, *, branch_reader=False, foreign_branch=False):
    account, org, owner = mobile.setup_source(
        port, organisation_name='Branch fixture' if branch_reader else 'Local mobile fixture')
    login = mobile.post(port, 'login', {
        'email': owner['EMAIL'], 'password': owner['PASSWORD'], 'organisation_id': str(org),
    })
    proof = mobile.post(port, 'mfa/verify', {
        'mfa_token': login['mfa_token'], 'code': owner['CODE'], 'recovery': True,
    })['access_token']
    branches = []
    if foreign_branch:
        foreign = request(port, '/branches', proof, {'name': 'Original company'}, status=201)
        branches.append(str(UUID(foreign['id'])))
    if branch_reader:
        for name in ('Assigned branch', 'Other branch'):
            branch = request(port, '/branches', proof, {'name': name}, status=201)
            branches.append(str(UUID(branch['id'])))
        role = UUID(request(port, '/roles', proof, {
            'name': 'Branch reader', 'capabilities': ['hierarchy:read'],
        }, status=201)['role_id'])
        scope = {'scope_kind': 'BRANCH', 'scope_id': branches[0]}
        capability = 'hierarchy:read'
    else:
        roles = request(port, '/roles', proof, method='GET')['items']
        options = [r for r in roles if 'maintenance:read' in (r['capabilities'] or [])]
        role = UUID(min(options, key=lambda r: len(r['capabilities']))['role_id'])
        scope = {'scope_kind': 'COMPANY', 'scope_id': str(org)}
        capability = 'maintenance:read'
    receipt = request(port, '/staff', proof, {
        'email': mailbox.recipient, 'role_id': str(role), 'kind': 'EMPLOYEE', **scope,
        'grants': [{'capability': capability, **scope, 'inherit': True}],
        'reason': 'Local read-only staff rehearsal',
    }, status=201)
    if (receipt['status'] != 'INVITED' or receipt['notification_status'] != 'QUEUED'
            or account == UUID(receipt['account_id'])):
        raise RuntimeError('Invitation did not create an independent provisional membership')
    try:
        invitation = mailbox.codes.get(timeout=40)
    except queue.Empty:
        raise RuntimeError('No Business invitation reached the private SMTP recipient') from None
    print('Received real staff invitation through loopback Notification', flush=True)
    return org, proof, UUID(receipt['staff_id']), role, invitation, UUID(receipt['account_id']), branches


def verify_business(db, port, proof, org, *, second=False):
    request(port, '/organisation', proof, {
        'version': 1, 'registered_name': 'Branch fixture Ltd' if second else 'Local mobile fixture Ltd',
        'registration_number': 'RC7654321' if second else 'RC1234567',
        'jurisdiction': 'NG',
    }, method='PATCH')
    case = request(port, '/organisation/verification', proof, {}, status=202)
    key = UUID(case['verification_id'])
    # Only the disposable Verification decision is synthetic. Business must
    # read it via the signed API, then Property Operations independently does so.
    updated = db.sql(VERIFICATION_DB, f"""
        UPDATE verification_cases SET status='VERIFIED', decided_at=statement_timestamp(),
            expires_at=statement_timestamp()+interval '1 hour', updated_at=statement_timestamp()
        WHERE verification_id='{key}' AND verification_type='BUSINESS' AND status='DRAFT'
            AND subject_domain='business-operations' AND subject_type='BUSINESS' AND subject_id='{org}'
        RETURNING 1;
    """)
    if updated != '1':
        raise RuntimeError('Expected exactly one disposable Business verification case')
    refreshed = request(port, '/organisation/verification/refresh', proof, {})
    if (refreshed['status'] != 'VERIFIED' or UUID(refreshed['verification_id']) != key
            or UUID(refreshed['subject']['subject_id']) != org
            or request(port, '/organisation', proof, method='GET')['state'] != 'ACTIVE'):
        raise RuntimeError('Business did not adopt the matching signed Verification result')
    print('Business refreshed a synthetic KYB decision using the real Verification API', flush=True)


def adopt(db, port, proof, *, file='workspace'):
    session = request(port, '/auth/exchange', None,
                      {'origin': 'BUSINESS', 'access_token': proof, 'create_account': True}, canonical=True, paced=True)
    ws = request(port, '/workspaces/import-origin', session['access_token'], {'origin': 'BUSINESS'}, canonical=True)
    if ws['role'] != 'REPRESENTATIVE' or ws['kind'] != 'BUSINESS':
        raise RuntimeError('Workspace was not established by its verified representative')
    # Only the workspace UUID issued by the API crosses this barrier.
    (db.base / 'mobile-checkpoints' / file).write_text(str(UUID(ws['id'])), encoding='ascii')


def suspend(db, port, proof, member, org, role, logins):
    # One consumed recovery code per fresh employee login. No code hashes or
    # token values leave the database. The selected membership must still be live.
    matches = db.sql(fixture.TARGET, f"""SELECT count(*)
        FROM po_business.staff_memberships m
        JOIN po_business.business_mfa_methods a ON a.account_id=m.account_id AND a.status='ACTIVE'
        JOIN po_business.business_mfa_recovery_codes c ON c.method_id=a.id AND c.consumed_at IS NOT NULL
        JOIN property_operations.memberships active ON active.source_membership_id=m.id
        JOIN property_operations.sessions s ON s.account_id=active.account_id
          AND s.source_account_id=m.account_id AND s.source_workspace_id=m.organisation_id
        JOIN po_business.business_sessions b ON b.id=s.source_session_id
          AND b.account_id=m.account_id AND b.mfa_at IS NOT NULL AND b.revoked_at IS NULL
        WHERE m.id='{member}' AND active.role='STAFF' AND active.state='ACTIVE' AND m.status='ACTIVE'
          AND s.revoked_at IS NULL AND s.source_origin='BUSINESS' AND b.organisation_id=m.organisation_id;""")
    if matches != str(logins):
        raise RuntimeError('Expected one consumed recovery code per signed employee login')
    print(f'Verified {logins} consumed employee recovery codes for {logins} fresh logins', flush=True)
    current = request(port, f'/staff/{member}', proof, method='GET')
    if (current['status'] != 'ACTIVE' or current['kind'] != 'EMPLOYEE'
            or current['role_id'] != str(role) or current['staff_id'] != str(member)
            or current['scope_kind'] != 'COMPANY' or current['scope_id'] != str(org)
            or len(current['grants']) != 1):
        raise RuntimeError('Unexpected role or scope on accepted invitation')
    grant = current['grants'][0]
    if (grant['capability'] != 'maintenance:read' or grant['deny'] or not grant['inherit']
            or grant['scope_kind'] != 'COMPANY' or grant['scope_id'] != str(org)):
        raise RuntimeError('Unexpected role or scope on accepted invitation')
    result = request(port, f'/staff/{member}', proof, {
        'version': current['version'], 'status': 'SUSPENDED',
        'reason': 'Suspend local staff after signing in',
    }, method='PATCH')
    if result['status'] != 'SUSPENDED':
        raise RuntimeError('Original membership was not suspended')


def run(runtime, mailbox, multiple):
    db = runtime['db']
    with mobile.mobile_gateway(runtime) as port:
        org, proof, member, role, invitation, staff, original = invite(port, mailbox, foreign_branch=multiple)
        inputs = {'EMAIL': mailbox.recipient, 'PASSWORD': secrets.token_urlsafe(27) + 'z9#M',
                  'ORGANISATION': str(org), 'INVITATION': invitation}
        steps = [('verification', lambda: verify_business(db, port, proof, org)),
                 ('representative', lambda: adopt(db, port, proof))]
        if multiple:
            # Both representatives share loopback. Reserve the next two slots
            # before six sensitive requests for the second company (10/min).
            time.sleep(13)
            other, rep, other_member, branch_role, token, employee, branches = invite(
                port, mailbox, branch_reader=True)
            if staff != employee or org == other or member == other_member or invitation == token:
                raise RuntimeError('Invitations must bind one employee to distinct memberships')
            inputs.update(SECOND=str(other), SECOND_INVITATION=token, BRANCH_ROLE=str(branch_role),
                          BRANCH=branches[0], SIBLING=branches[1], FOREIGN=original[0])
            def establish_other():
                verify_business(db, port, rep, other, second=True)
                adopt(db, port, rep, file='other')
            steps.append(('other_representative', establish_other))
        steps.append(('suspend', lambda: suspend(db, port, proof, member, org, role, 3 if multiple else 1)))
        result = mobile.run_checkpoints(mobile.flutter_env(port, inputs), db, 'tool/local_staff_test.dart', steps)
        for steps in re.findall(rb'PO_STAFF_LIMIT (accept|replay|enroll|confirm|login|recovery|select|exchange|logout)', result.stdout):
            print(f'Flutter observed HTTP 429 at {steps.decode()}. Waited before retry.', flush=True)
        for action, code in re.findall(rb'PO_STAFF_BRANCH (self|list|read|sibling|foreign|write) ([1-5][0-9]{2})', result.stdout):
            print(f'Business branch test {action.decode()} returned HTTP {code.decode()}', flush=True)
        for action, code in re.findall(rb'PO_STAFF_CROSS (properties|switch) ([1-5][0-9]{2})', result.stdout):
            print(f'Cross-company {action.decode()} returned HTTP {code.decode()}', flush=True)
        for status in re.findall(rb'PO_STAFF_IMPORT ([1-5][0-9]{2})', result.stdout):
            print(f'First staff import returned HTTP {status.decode()}', flush=True)
        for marker in re.findall(rb'PO_STAFF_CODE ([A-Z_]{1,32})', result.stdout):
            if marker in {b'PERMISSION_DENIED', b'UNAVAILABLE', b'AUTH_REQUIRED', b'RATE_LIMITED',
                          b'INVALID_REQUEST', b'INTERNAL_ERROR', b'ROUTE_NOT_FOUND'}:
                print(f'First staff import decision {marker.decode()}', flush=True)
        if result.returncode:
            for name in ('api.log', 'verification/api.log'):
                codes = []
                for line in (db.base / name).read_bytes().splitlines():
                    try:
                        record = json.loads(line)
                    except (ValueError, UnicodeDecodeError):
                        continue
                    if not isinstance(record, dict):
                        continue
                    status = record.get('status')
                    if (type(status) is int and 100 <= status <= 599
                            and record.get('method') in ('GET', 'POST')):
                        codes.append((record['method'], status))
                print(f'{name} final statuses {codes[-8:]}', flush=True)
            errors = set(re.findall(rb'Problem\.([a-zA-Z]{1,28})', result.stdout))
            for err in sorted(errors):
                if err in {b'denied', b'contract', b'revoked', b'expired', b'unavailable', b'limited', b'conflict'}:
                    print(f'Flutter observed {err.decode()}', flush=True)
            phases = re.findall(rb'PO_STAFF_PHASE (accept|replay|verify|login|enroll|confirm|mfa|recovery|select|exchange|'
                                rb'first|representative|join|scope|suspend|denied|existing|companies|branch|cross|isolated|logout)', result.stdout)
            stage = phases[-1].decode() if phases else 'startup'
            raise RuntimeError(f'Staff mobile rehearsal failed at {stage}')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--pg-bin', type=Path)
    parser.add_argument('--nats-bin', type=Path)
    parser.add_argument('--multiple-companies', action='store_true',
                        help='Also exercise existing-account admission and signed branch isolation')
    args = parser.parse_args()
    if not (mobile.MOBILE / '.dart_tool/package_config.json').is_file():
        parser.error('Resolve the mobile app dependencies offline first')
    mobile.binary('redis-server')
    mobile.binary('flutter')
    with capture.local_recipient(f'staff-{secrets.token_hex(12)}@fixture.invalid', invitation=True) as mailbox:
        @contextlib.contextmanager
        def services(db, paths, public):
            with capture.notification(db, paths, public, mailbox=mailbox, caller=fixture.BUSINESS) as notify:
                with verification(db, public) as verify:
                    yield notify, verify

        with fixture.running(pg_bin=args.pg_bin, nats_bin=args.nats_bin, business_admission=services) as runtime:
            run(runtime, mailbox, args.multiple_companies)
    if args.multiple_companies:
        print('Flutter passed two company memberships, branch filtering, sibling, foreign and write denials, '
              'cross-workspace refusal, isolated suspension and logout revocation.', flush=True)
    print('Flutter passed staff acceptance, replay denial, MFA, denied first workspace, role-bound admission, '
          'and immediate suspension denial.', flush=True)


if __name__ == '__main__':
    main()
