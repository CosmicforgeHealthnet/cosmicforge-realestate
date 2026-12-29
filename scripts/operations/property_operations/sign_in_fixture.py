"""Cutover rehearsal: import, migrate, then sign in with one-time codes through the signed gateway.

People who used passwords in the two old databases come back with a code and the second factor
they already had. Nothing on this page has a password. All services, data and messages are local.
"""
import argparse
import contextlib
import http.client
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import socket
import time

import people as before
import process_fixture as fixture
from catalogue import baseline, write_catalogue
from offline import rehearse
from restore import TARGET
from sandbox import isolated

GATEWAY = fixture.ROOT / 'gateway/api-gateway'
CANONICAL, OWNER, BUSINESS = '/api/v1/property-operations', '/api/v1/owner', '/api/v1/business'


@contextlib.contextmanager
def signed_gateway(runtime):
    """The real edge in front of the runtime, with its own Redis."""
    server = shutil.which('redis-server')
    if not server:
        raise RuntimeError('redis-server must be installed locally')
    db = runtime['db']
    gateway = db.base / ('gateway.exe' if os.name == 'nt' else 'gateway')
    db.run('go', 'build', '-mod=readonly', '-o', gateway, './cmd/api', cwd=GATEWAY,
           variables={'CGO_ENABLED': '0'})
    redis_port, gateway_port = fixture.ports(2)
    redis_config = db.base / 'gateway-redis.conf'
    password = secrets.token_hex(24)
    redis_config.write_text(f'bind 127.0.0.1\nport {redis_port}\nsave ""\nappendonly no\nrequirepass {password}\n',
                            encoding='ascii')
    signing_key, public = runtime['signing']['api-gateway']
    issuers = [{'issuer': name, 'domain': name.removesuffix('-service'), 'keys': [key]}
               for name, (_, key) in runtime['tokens'].items()]
    env = fixture.os_defaults() | {
        'APP_ENV': 'test', 'GOMAXPROCS': '1', 'GOMEMLIMIT': '240MiB',
        'HTTP_ADDR': f'127.0.0.1:{gateway_port}', 'REDIS_ADDR': f'127.0.0.1:{redis_port}',
        'REDIS_PASSWORD': password, 'SERVICE_AUTH_KEY_ID': public['kid'],
        'SERVICE_AUTH_PRIVATE_KEY': signing_key, 'GATEWAY_TRUSTED_ISSUERS': json.dumps(issuers),
        'GATEWAY_UPSTREAM_PROPERTY_OPERATIONS_SERVICE_URL': runtime['api_url'],
        'GATEWAY_PROPERTY_OPERATIONS_ROUTE_ORIGINS': 'true',
        # Every rehearsed person shares one loopback address.
        'GATEWAY_RATE_LIMIT_AUTH_SENSITIVE': '240/1m',
    }
    with contextlib.ExitStack() as stack:
        children = {'Redis': stack.enter_context(fixture.process(
            db.base, Path(server), redis_config.name, env=fixture.os_defaults()))}
        # On Windows the Cygwin Redis port expects a basename relative to its
        # working directory. Probe authenticated Redis before starting the edge.
        def redis_ready():
            with socket.create_connection(('127.0.0.1', redis_port), timeout=2) as conn:
                conn.sendall(f'AUTH {password}\r\nPING\r\n'.encode('ascii'))
                with conn.makefile('rb') as reply:
                    return reply.readline() == b'+OK\r\n' and reply.readline() == b'+PONG\r\n'

        fixture.wait_for(redis_ready, children, 'gateway Redis')
        children['Gateway'] = stack.enter_context(fixture.process(db.base, gateway, env=env))
        fixture.wait_for(lambda: fixture.get(gateway_port, '/ready')[0] == 200, children, 'gateway')
        try:
            yield gateway_port
        except RuntimeError:
            diagnostic = (db.base / 'gateway.log').read_bytes()
            if b'rate limiter backend unavailable' in diagnostic:
                print('Gateway Redis rate limiter unavailable', flush=True)
            raise
        if any(child.poll() is not None for child in children.values()):
            raise RuntimeError('A gateway dependency exited unexpectedly')


@contextlib.contextmanager
def notification(db, paths, signing):
    """The real Notification API and worker. Messages end in a private capture file."""
    folder = db.base / 'notification'
    folder.mkdir(mode=0o700)
    service = fixture.ROOT / 'services/notification-service'
    database = 'local_notification_db'
    db.migrate(database, service)
    password = secrets.token_hex(24)
    db.sql(database, f"""
    CREATE ROLE po_local_notify LOGIN PASSWORD '{password}';
    GRANT CONNECT ON DATABASE local_notification_db TO po_local_notify;
    GRANT USAGE ON SCHEMA public TO po_local_notify;
    GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public TO po_local_notify;
    GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO po_local_notify;
    REVOKE INSERT,UPDATE,DELETE ON public.goose_db_version FROM po_local_notify;
    """)
    commands = {}
    for kind in ('api', 'worker'):
        print('Building local Notification ' + kind, flush=True)
        binary = folder / (kind + ('.exe' if os.name == 'nt' else ''))
        db.run('go', 'build', '-mod=readonly', '-o', binary, './cmd/' + kind, cwd=service,
               variables={'CGO_ENABLED': '0'})
        commands[kind] = binary
    api, worker, broker, monitor = fixture.ports(4)
    secret = secrets.token_hex(24)
    broker_config = folder / 'nats.conf'
    broker_config.write_text(json.dumps({
        'listen': f'127.0.0.1:{broker}', 'http': f'127.0.0.1:{monitor}',
        'jetstream': {'store_dir': (folder / 'stream').as_posix(), 'max_memory_store': 64 * 1024**2,
                      'max_file_store': 192 * 1024**2},
        'authorization': {'user': 'notification', 'password': secret},
    }), encoding='utf8')
    private, public = fixture.signing_pair()
    trusted = [{'service': name, 'keys': [signing[name][1]]} for name in (fixture.OWNER, fixture.BUSINESS)]
    trusted.append({'service': 'notification-service', 'keys': [public]})
    capture = folder / 'messages.jsonl'
    env = fixture.os_defaults() | {
        'APP_ENV': 'test', 'GOMAXPROCS': '1', 'GOMEMLIMIT': '220MiB', 'DB_MAX_CONNS': '3',
        'DATABASE_URL': f"postgres://po_local_notify@127.0.0.1:{db.env['PGPORT']}/{database}?sslmode=disable",
        'PGPASSWORD': password, 'SERVICE_AUTH_KEY_ID': public['kid'],
        'SERVICE_AUTH_PRIVATE_KEY': private, 'SERVICE_AUTH_TRUSTED_KEYS': json.dumps(trusted),
        'NATS_URL': f'nats://notification:{secret}@127.0.0.1:{broker}', 'NATS_SUBJECT_PREFIX': fixture.PREFIX,
        'DISPATCH_POLL_INTERVAL': '100ms', 'OUTBOX_POLL_INTERVAL': '100ms',
        'NOTIFY_EMAIL_PROVIDER': 'dev', 'NOTIFY_SMS_PROVIDER': 'dev', 'NOTIFY_DEV_CAPTURE_FILE': str(capture),
    }
    with contextlib.ExitStack() as stack:
        services = {'notification-broker': stack.enter_context(fixture.process(
            folder, paths['nats-server'], '-c', broker_config, env=fixture.os_defaults()))}
        fixture.wait_for(lambda: fixture.get(monitor, '/healthz')[0] == 200, services, 'Notification broker')
        for kind, port in (('api', api), ('worker', worker)):
            services[kind] = stack.enter_context(fixture.process(
                folder, commands[kind], env=env | {'HTTP_ADDR': f'127.0.0.1:{port}'}))
            fixture.wait_for(lambda: fixture.get(port, '/ready')[0] == 200, services, 'Notification ' + kind)
        yield api, capture
        if any(proc.poll() is not None for proc in services.values()):
            raise RuntimeError('A Notification dependency exited during the rehearsal')


@contextlib.contextmanager
def peers(db, paths, signing):
    with notification(db, paths, signing) as (port, capture):
        url = f'http://127.0.0.1:{port}'
        db.messages = capture
        yield {'PROPERTY_OPERATIONS_OWNER_NOTIFICATION_SERVICE_URL': url,
               'PROPERTY_OPERATIONS_BUSINESS_NOTIFICATION_SERVICE_URL': url,
               'PROPERTY_OPERATIONS_BUSINESS_BUSINESS_INVITATION_ACCEPT_URL': 'https://staff.fixture.invalid/accept'}


class Client:
    """Requests through the gateway. Failures name the step and the code, never a value."""

    def __init__(self, port, messages):
        self.port, self.messages = port, messages

    def call(self, status, method, path, body=None, bearer=None):
        connection = http.client.HTTPConnection('127.0.0.1', self.port, timeout=25)
        try:
            headers = {'Content-Type': 'application/json', 'Idempotency-Key': secrets.token_hex(18)}
            if bearer:
                headers['Authorization'] = f'Bearer {bearer}'
            connection.request(method, path, None if body is None else json.dumps(body), headers)
            response = connection.getresponse()
            raw = response.read()
            answer = json.loads(raw) if raw else {}
        finally:
            connection.close()
        code = str(answer.get('error', {}).get('code', ''))
        allowed = status if isinstance(status, tuple) else (status,)
        if response.status not in allowed:
            label = re.sub('[0-9a-f-]{36}', '{id}', path)
            raise RuntimeError(f'{method} {label} returned {response.status} ({code if re.fullmatch("[A-Z_]{1,48}", code) else "unclassified"})')
        return answer.get('data', code)

    def sent(self, contact, pattern=r'\b[0-9]{6}\b'):
        found = []
        if self.messages.exists():
            for line in self.messages.read_text(encoding='utf-8').splitlines():
                message = json.loads(line)
                if message.get('destination') == contact:
                    found += re.findall(pattern, message.get('body', ''))
        return found

    def fresh(self, contact, known, **how):
        end = time.monotonic() + 40
        while time.monotonic() < end:
            if len(found := self.sent(contact, **how)) > known:
                return found[-1]
            time.sleep(0.1)
        raise RuntimeError('no message arrived')

    def auth(self, step, body, status=200, bearer=None):
        return self.call(status, 'POST', CANONICAL + '/auth/' + step, body, bearer)

    def prove(self, step, body, contact):
        """Ask for a code and answer it."""
        known = len(self.sent(contact))
        challenge = self.auth(step, body, 202)['challenge_id']
        return self.auth('otp/verify', {'challenge_id': challenge, 'code': self.fresh(contact, known)})

    def second(self, answer, method, code, status=200):
        expect(answer['status'] == 'MFA_REQUIRED', 'the existing second factor was not asked for')
        return self.auth('mfa/verify', {'mfa_token': answer['mfa_token'], 'method': method, 'code': code}, status)

    def enrol(self, answer):
        """A new authenticator for somebody without one."""
        expect(answer['status'] == 'SETUP_REQUIRED' and 'MFA_ENROLMENT' in answer['required'], 'no second factor was asked for')
        token = answer['setup_token']
        text = self.auth('setup/mfa/start', {'setup_token': token}, 201)['secret']
        factor = before.Factor(seed=before.base64.b32decode(text + '=' * (-len(text) % 8)))
        done = self.auth('setup/mfa/confirm', {'setup_token': token, 'code': factor.current()})
        factor.codes = done['recovery_codes']
        return token, done['required'], factor

    def finish(self, token):
        return Session(self, self.auth('setup/complete', {'setup_token': token}))

    def attach(self, token, factor=None):
        """Decide about the company account from before the cutover."""
        choice = {'setup_token': token, 'decision': 'ATTACH'}
        asked = self.auth('setup/company/start', {'setup_token': token})
        if factor is None:
            expect(asked['status'] == 'CONSENT_REQUIRED', 'an unknown second factor was asked for')
        else:
            expect(asked['status'] == 'MFA_REQUIRED', 'the earlier second factor was not asked for')
            choice |= {'mfa_token': asked['mfa_token'], 'method': 'TOTP'}
            self.auth('setup/company', choice | {'code': '000000'}, (401, 422))
            choice['code'] = factor.current()
        self.auth('setup/company', choice)


class Session:
    def __init__(self, client, answer):
        expect(answer['status'] == 'AUTHENTICATED', 'sign-in did not finish')
        self.client, self.tokens = client, answer['tokens']

    @property
    def bearer(self):
        return self.tokens['access_token']

    def origin(self, organisation=None, status=200):
        body = {'origin': 'BUSINESS', 'organisation_id': organisation} if organisation else {'origin': 'OWNER'}
        answer = self.client.auth('origin-access', body, status, self.bearer)
        return answer['access_token'] if status == 200 else answer


def expect(condition, problem):
    if not condition:
        raise RuntimeError(problem)


def refused_passwords(client):
    """No old route or field accepts a password again."""
    for path in ('forgot', 'reset', 'change'):
        expect(client.auth('password/' + path, {}, 410) == 'PASSWORDS_NOT_USED', 'password route is not closed')
    client.auth('login', {'email': before.EMAILS['ADA'], 'password': 'offline-fixture'}, 400)
    client.call((400, 422), 'POST', OWNER + '/auth/login', {'email': before.EMAILS['ADA'], 'password': 'offline-fixture'})
    client.call(410, 'POST', BUSINESS + '/auth/login', {'email': before.EMAILS['BO'], 'password': 'offline-fixture'})
    client.auth('login', {'email': 'nobody@people.example.invalid'}, 202)
    print('Passwords refused on every earlier route', flush=True)


def migrated_people(client, people):
    # Ada had a personal account and, at the same address, a company sign-in.
    ada, company = before.EMAILS['ADA'], before.COMPANY
    answer = client.second(client.prove('login', {'email': ada}, ada), 'RECOVERY_CODE', people.ada.recovery())
    expect(answer['required'] == ['COMPANY_IDENTITY'], 'the earlier company account was not offered')
    client.attach(answer['setup_token'], people.ada_company)
    session = client.finish(answer['setup_token'])
    homes = client.call(200, 'GET', OWNER + '/properties', bearer=session.origin())
    expect([p['id'] for p in homes] == [before.HOUSE], 'the owned property is missing')
    expect(client.call(200, 'GET', BUSINESS + '/organisation', bearer=session.origin(company))['name'] == 'Acme Homes',
           'the company is missing')
    print('Ada: address, earlier recovery code, earlier company authenticator, property and company', flush=True)

    # The number and the authenticator from before the cutover work as well.
    again = client.second(client.prove('login', {'phone': before.PHONE}, before.PHONE), 'TOTP', people.ada.current())
    Session(client, again)
    print('Ada: phone number and earlier authenticator', flush=True)

    # Bo and Cy only ever had a company sign-in.
    sessions = {}
    for name, factor in (('BO', people.bo), ('CY', None)):
        email = before.EMAILS[name]
        token, steps, _ = client.enrol(client.prove('login', {'email': email}, email))
        expect(steps == ['COMPANY_IDENTITY'], 'the earlier company account was not offered')
        client.attach(token, factor)
        sessions[name] = client.finish(token)
    representative = sessions['BO'].origin(company)
    staff = client.call(200, 'GET', BUSINESS + '/staff', bearer=representative)['items']
    expect({s['account_id'] for s in staff} == {before.BO, before.CY, before.ADA_COMPANY}
           and {s['status'] for s in staff} == {'ACTIVE'}, 'company memberships changed')
    employee = sessions['CY'].origin(company)
    expect(client.call(200, 'GET', BUSINESS + '/organisation', bearer=employee)['name'] == 'Acme Homes', 'the employer is missing')
    client.call(403, 'GET', BUSINESS + '/staff', bearer=employee)
    print('Bo and Cy: company accounts attached, three memberships kept, employee limits kept', flush=True)
    return sessions


def new_people(client, db, representative):
    """The same identity for somebody who arrives after the cutover."""
    email, phone = f'dee-{secrets.token_hex(6)}@people.example.invalid', '+23480300002' + f'{secrets.randbelow(100):02d}'
    token, _, factor = client.enrol(client.prove('register', {'email': email, 'phone': phone, 'display_name': 'Dee Person'}, email))
    dee = client.finish(token)
    own = client.call(201, 'POST', CANONICAL + '/companies', {'name': 'Dee Homes'}, dee.bearer)['organisation_id']
    boss = dee.origin(own)
    roles = client.call(200, 'GET', BUSINESS + '/roles', bearer=boss)['items']
    role = min((r for r in roles if 'maintenance:read' in (r['capabilities'] or [])), key=lambda r: len(r['capabilities']))['role_id']

    cy = before.EMAILS['CY']
    invited = client.call(201, 'POST', BUSINESS + '/staff', {
        'email': cy, 'role_id': role, 'kind': 'EMPLOYEE', 'scope_kind': 'COMPANY', 'scope_id': own,
        'grants': [{'capability': 'maintenance:read', 'scope_kind': 'COMPANY', 'scope_id': own, 'inherit': True}],
        'reason': 'Second employer for the rehearsal'}, boss)
    invitation = client.fresh(cy, 0, pattern=r'cfbi_[A-Za-z0-9_-]{43}')
    employee = representative['CY']
    client.auth('invitations/accept', {'invitation_token': invitation}, bearer=employee.bearer)
    client.auth('invitations/accept', {'invitation_token': invitation}, (400, 401, 403, 404, 409, 410, 422), employee.bearer)
    client.call(403, 'POST', BUSINESS + '/branches', {'name': 'Not allowed'}, employee.origin(own))
    employee.origin(before.COMPANY)
    client.auth('origin-access', {'origin': 'BUSINESS', 'organisation_id': own}, (403, 404), representative['BO'].bearer)

    member = client.call(200, 'GET', f"{BUSINESS}/staff/{invited['staff_id']}", bearer=boss)
    client.call(200, 'PATCH', f"{BUSINESS}/staff/{invited['staff_id']}",
                {'version': member['version'], 'status': 'SUSPENDED', 'reason': 'End of the rehearsal'}, boss)
    client.auth('origin-access', {'origin': 'BUSINESS', 'organisation_id': own}, (403, 404), employee.bearer)
    employee.origin(before.COMPANY)
    print('New person, new company, invitation, second employer, isolation and suspension', flush=True)

    known = len(client.sent(phone))
    asked = client.auth('phone/start', {'phone': phone}, 202, dee.bearer)
    client.auth('phone/confirm', {'challenge_id': asked['challenge_id'], 'code': client.fresh(phone, known)}, bearer=dee.bearer)
    old = dee.tokens['refresh_token']
    client.auth('refresh', {'refresh_token': old})
    client.auth('refresh', {'refresh_token': old}, 401)
    client.call(401, 'GET', CANONICAL + '/account', bearer=dee.bearer)
    back = client.second(client.prove('login', {'phone': phone}, phone), 'RECOVERY_CODE', factor.recovery())
    session = Session(client, back)
    client.auth('logout', {}, 204, session.bearer)
    client.call(401, 'GET', CANONICAL + '/account', bearer=session.bearer)
    print('Replayed refresh token ended the session; phone sign-in, logout and denied replay', flush=True)


def reconcile(db):
    """Signing in linked the imported records. It created no second copy of anybody and joined nobody else."""
    counts = db.sql(TARGET, f"""
        SELECT (SELECT count(*) FROM property_operations.account_origins WHERE state='LINKED' AND origin='BUSINESS'
                   AND source_account_id IN ('{before.ADA_COMPANY}','{before.BO}','{before.CY}')),
               (SELECT count(DISTINCT account_id) FROM property_operations.account_origins WHERE state='LINKED' AND origin='BUSINESS'
                   AND source_account_id IN ('{before.ADA_COMPANY}','{before.BO}','{before.CY}')),
               (SELECT count(*) FROM po_business.business_accounts WHERE email LIKE '%@people.example.invalid'),
               (SELECT count(*) FROM po_owner.owner_accounts WHERE email='{before.EMAILS['ADA']}'),
               (SELECT count(*) FROM property_operations.account_origins WHERE state='QUARANTINED' AND account_id IS NULL),
               (SELECT sum(amount_minor) FROM po_business.financial_obligations WHERE organisation_id='{before.COMPANY}'),
               (SELECT count(*) FROM po_owner.ownership_records WHERE property_id='{before.HOUSE}' AND status='VERIFIED');""")
    # Dee's own company account is the fourth.
    expect(counts == '3|3|4|1|2|1150000|1', f'unexpected account, ownership or finance totals {counts}')
    print('Three earlier company accounts linked to three people, none joined by address alone', flush=True)


def rehearsal(db, paths, *, hold=False):
    spec = baseline(db)
    write_catalogue(spec, check=True)
    people = before.People()
    rehearse(db, spec, argparse.Namespace(empty=False, save=None, snapshot=None), people=people)
    with fixture.exercise(db, paths, peers=peers, carried=people.runtime()) as runtime:
        with signed_gateway(runtime) as port:
            client = Client(port, db.messages)
            refused_passwords(client)
            new_people(client, db, migrated_people(client, people))
            reconcile(db)
            if hold:
                print(f'Gateway http://127.0.0.1:{port}  messages {db.messages}', flush=True)
                input('Press Enter to stop. ')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--pg-bin', type=Path)
    parser.add_argument('--nats-bin', type=Path)
    parser.add_argument('--hold', action='store_true', help='keep the services running afterwards for a local client')
    args = parser.parse_args()
    with isolated(args.pg_bin) as db:
        rehearsal(db, fixture.binaries(db, args.nats_bin), hold=args.hold)
    print('Migrated accounts, memberships, ownership and finance are usable with one-time codes only.', flush=True)


if __name__ == '__main__':
    main()
