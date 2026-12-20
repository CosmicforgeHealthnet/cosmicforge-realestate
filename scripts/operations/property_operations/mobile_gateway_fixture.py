"""Opt-in mobile contract rehearsal against disposable Gateway, origins and canonical runtime."""
import argparse
import base64
import contextlib
import http.client
import json
import os
import re
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import time
from uuid import UUID

from cryptography.hazmat.primitives import hashes
from cryptography.hazmat.primitives.twofactor.totp import TOTP

import process_fixture as fixture

GATEWAY = fixture.ROOT / 'gateway/api-gateway'
MOBILE = fixture.ROOT / 'apps/property-operations/mobile'


def binary(name):
    exe = shutil.which(name)
    if not exe:
        raise RuntimeError(f'{name} must be installed locally')
    return Path(exe).resolve(strict=True)


def post(port, endpoint, payload, bearer=None, *, retry_limited=False):
    """Issue a synthetic Business setup request. Never log inputs or raw responses."""
    conn = http.client.HTTPConnection('127.0.0.1', port, timeout=20)
    try:
        headers = {'Content-Type': 'application/json', 'Idempotency-Key': secrets.token_hex(18)}
        if bearer:
            headers['Authorization'] = f'Bearer {bearer}'
        conn.request('POST', '/api/v1/business/auth/' + endpoint, json.dumps(payload), headers)
        response = conn.getresponse()
        data = response.read()
        if response.status not in (200, 201):
            problem = json.loads(data).get('error', {})
            code = problem.get('code', '')
            if not isinstance(code, str) or not code.replace('_', '').isalpha() or not code.isupper() or len(code) > 48:
                code = 'unclassified'
            if retry_limited and response.status == 429 and code == 'RATE_LIMITED':
                retry = response.getheader('Retry-After', '')
                if not retry.isdigit() or not 1 <= int(retry) <= 6:
                    raise RuntimeError('Expected a bounded Gateway Retry-After')
                conn.close()
                time.sleep(int(retry) + 0.1)
                return post(port, endpoint, payload, bearer)
            raise RuntimeError(f'Origin fixture {endpoint} returned {response.status} ({code})')
        return json.loads(data)['data']
    finally:
        conn.close()


def setup_source(port, *, organisation_name='Local mobile fixture', separate_login=False,
                 account_email=None, pace=False):
    """Enroll a real synthetic TOTP method. Flutter then consumes one issued recovery code."""
    if account_email is not None and not re.fullmatch(r'linked-[a-f0-9]{24}@fixture\.invalid', account_email):
        raise RuntimeError('Only a generated linked fixture address is allowed')

    def issue(endpoint, payload, bearer=None):
        return post(port, endpoint, payload, bearer, retry_limited=pace)

    creds = {'email': account_email or f'mobile-{secrets.token_hex(8)}@fixture.invalid',
             'password': secrets.token_urlsafe(27) + 'a7!D'}
    reg = issue('register', creds | {'display_name': 'Fixture staff', 'organisation_name': organisation_name})
    session = issue('login', creds)['tokens']['access_token']
    seed = issue('mfa/enrol', {'password': creds['password'], 'kind': 'TOTP'}, session)['secret']
    totp = TOTP(base64.b32decode(seed), 6, hashes.SHA1(), 30)
    confirm = issue('mfa/confirm', {'code': totp.generate(int(time.time())).decode('ascii')}, session)
    data = {'EMAIL': creds['email'], 'PASSWORD': creds['password'], 'METHOD': 'RECOVERY_CODE',
            'CODE': confirm['recovery_codes'][0], 'ORIGIN': 'BUSINESS'}
    if separate_login:
        # Keep the optional Business verification setup login independent of Flutter.
        data['SETUP_CODE'] = confirm['recovery_codes'][1]
    return UUID(reg['account_id']), UUID(reg['organisation_id']), data


def seed_grants(db, source, organisation):
    # The fixture simulates a completed, proven import. Registration and both
    # sign-ins go through real handlers. No credential, session or MFA row is seeded.
    account, party, workspace, prop, branch, inventory = [UUID(v) for v in db.sql(
        fixture.TARGET, 'SELECT uuidv7(),uuidv7(),uuidv7(),uuidv7(),uuidv7(),uuidv7();').split('|')]
    if inventory == prop:
        raise RuntimeError('Distinct canonical and source property IDs required')
    db.sql(fixture.TARGET, f"""
    BEGIN;
    SET LOCAL search_path=property_operations,public;
    INSERT INTO accounts(id,state) VALUES ('{account}','ACTIVE');
    INSERT INTO account_origins(origin,source_account_id,account_id,state,evidence_ref)
       VALUES ('BUSINESS','{source}','{account}','LINKED',uuidv7());
    INSERT INTO legal_parties(id,kind,state,verification_ref) VALUES ('{party}','BUSINESS','VERIFIED',uuidv7());
    INSERT INTO workspaces(id,kind,party_id,name,state,legacy_organisation_id)
       VALUES ('{workspace}','BUSINESS','{party}','Fixture portfolio','ACTIVE','{organisation}');
    INSERT INTO memberships(workspace_id,account_id,role,state)
       VALUES ('{workspace}','{account}','OWNER','ACTIVE');
    -- The origin inventory triggers, including deferred integrity checks, must
    -- use the origin search path through COMMIT.
    SET LOCAL search_path=po_business,public;
    INSERT INTO po_business.branches(id,organisation_id,name,timezone,currency)
       VALUES ('{branch}','{organisation}','Fixture branch','Europe/Rome','EUR');
    INSERT INTO po_business.inventory_nodes(id,organisation_id,branch_id,kind,code,name,timezone,currency,created_by,updated_by)
       VALUES ('{inventory}','{organisation}','{branch}','PROPERTY','TEST','Fixture building',
               'Europe/Rome','EUR','{source}','{source}');
    INSERT INTO property_operations.properties(id,state) VALUES ('{prop}','DRAFT');
    INSERT INTO property_operations.property_origins(origin,source_property_id,property_id) VALUES ('BUSINESS','{inventory}','{prop}');
    INSERT INTO property_operations.property_workspace_grants(property_id,workspace_id,authority_ref,state)
       VALUES ('{prop}','{workspace}',uuidv7(),'ACTIVE');
    COMMIT;
    """)
    return {'WORKSPACE': str(workspace), 'PROPERTY': str(prop), 'ORGANISATION': str(organisation),
            'INVENTORY': str(inventory)}


@contextlib.contextmanager
def mobile_gateway(runtime):
    db = runtime['db']
    gateway = db.base / ('gateway.exe' if os.name == 'nt' else 'gateway')
    db.run('go', 'build', '-mod=readonly', '-o', gateway, './cmd/api', cwd=GATEWAY,
           variables={'CGO_ENABLED': '0'})
    redis_port, gateway_port = fixture.ports(2)
    redis_config = db.base / 'mobile-redis.conf'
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
    }
    with contextlib.ExitStack() as stack:
        children = {'Redis': stack.enter_context(fixture.process(
            db.base, binary('redis-server'), redis_config.name, env=fixture.os_defaults()))}
        # On Windows the Cygwin Redis port expects a basename relative to its
        # working directory. Probe authenticated Redis before starting the edge.
        def redis_ready():
            with socket.create_connection(('127.0.0.1', redis_port), timeout=2) as conn:
                conn.sendall(f'AUTH {password}\r\nPING\r\n'.encode('ascii'))
                with conn.makefile('rb') as reply:
                    return reply.readline() == b'+OK\r\n' and reply.readline() == b'+PONG\r\n'

        fixture.wait_for(redis_ready, children, 'mobile Redis')
        children['Gateway'] = stack.enter_context(fixture.process(db.base, gateway, env=env))
        fixture.wait_for(lambda: fixture.get(gateway_port, '/ready')[0] == 200, children, 'mobile gateway')
        try:
            yield gateway_port
        except RuntimeError:
            diagnostic = (db.base / 'gateway.log').read_bytes()
            if b'rate limiter backend unavailable' in diagnostic:
                print('Gateway Redis rate limiter unavailable', flush=True)
            raise
        if any(child.poll() is not None for child in children.values()):
            raise RuntimeError('Mobile gateway dependency exited unexpectedly')


def run_flutter(env, db, source, organisation):
    def transition(previous, desired):
        affected = db.sql(fixture.TARGET, f"""SET search_path=po_business,public;
            UPDATE po_business.staff_memberships
            SET status='{desired}' WHERE account_id='{source}' AND organisation_id='{organisation}'
            AND status='{previous}' RETURNING 1;""")
        if affected != '1':
            raise RuntimeError('Expected exactly one Business membership transition')

    return run_checkpoints(env, db, 'tool/local_gateway_test.dart', [
        ('suspend', lambda: transition('ACTIVE', 'SUSPENDED')),
        ('restore', lambda: transition('SUSPENDED', 'ACTIVE')),
    ])


def run_checkpoints(env, db, target, transitions):
    # Markers are empty files under the freshly allocated sandbox. Only this
    # parent touches PostgreSQL. Flutter gets no database credential or peer key.
    barrier = db.base / 'mobile-checkpoints'
    barrier.mkdir(mode=0o700)
    env['PO_MOBILE_FIXTURE_CHECKPOINTS'] = str(barrier)
    stages = iter(transitions)
    stage = next(stages)
    deadline = time.monotonic() + 180
    with subprocess.Popen([binary('flutter'), '--no-version-check', 'test', '--no-pub',
                           '--concurrency=1', '--reporter=expanded', target],
                          env=env, cwd=MOBILE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT) as child:
        try:
            while time.monotonic() < deadline:
                if stage and (barrier / stage[0]).exists():
                    name, action = stage
                    action()
                    (barrier / (name + '.done')).touch(exist_ok=False)
                    stage = next(stages, None)
                try:
                    output, _ = child.communicate(timeout=0.25)
                except subprocess.TimeoutExpired:
                    continue
                if child.returncode == 0 and stage:
                    raise RuntimeError('Missing source membership checks')
                return subprocess.CompletedProcess(child.args, child.returncode, output)
            raise RuntimeError('Flutter rehearsal timeout')
        finally:
            if child.poll() is None:
                child.kill()


def flutter_env(port, data):
    data['URL'] = f'http://127.0.0.1:{port}'
    paths = ('USERPROFILE', 'LOCALAPPDATA', 'APPDATA', 'PUB_CACHE', 'PATHEXT', 'COMSPEC',
             'PROGRAMDATA', 'HOMEDRIVE', 'HOMEPATH', 'PROGRAMFILES', 'FLUTTER_ROOT')
    env = fixture.os_defaults() | {k: v for k, v in os.environ.items() if k.upper() in paths}
    env.update({'PO_MOBILE_FIXTURE_' + k: v for k, v in data.items()})
    env.update(FLUTTER_SUPPRESS_ANALYTICS='true', DART_SUPPRESS_ANALYTICS='true', NO_PROXY='127.0.0.1')
    return env


def exercise(runtime):
    with mobile_gateway(runtime) as port:
        source, organisation, credentials = setup_source(port)
        data = seed_grants(runtime['db'], source, organisation)
        data.update(credentials)
        env = flutter_env(port, data)
        result = run_flutter(env, runtime['db'], source, organisation)
        if result.returncode:
            # Print only a fixed public test phase if available.
            phases = re.findall(rb'PO_FIXTURE_PHASE ([a-zA-Z0-9_-]+)', result.stdout)
            allowed = {'login', 'mfa', 'organisation', 'exchange', 'workspaces', 'switch', 'list',
                       'rotate', 'property', 'binding', 'details', 'suspend', 'suspension', 'restore',
                       'logout', 'revocation', 'header', 'cache', 'inventory', 'NOT_FOUND', 'AUTH_REQUIRED',
                       'SESSION_REVOKED', 'PERMISSION_DENIED', 'INVALID_REQUEST', 'INTERNAL_ERROR',
                       'UNAVAILABLE', 'UNAUTHENTICATED'}
            safe = [p.decode('ascii') for p in phases if p.decode('ascii') in allowed
                    or re.fullmatch(rb'response-[1-5][0-9]{2}', p)]
            phase = ' '.join(safe[-4:]) or 'startup'
            raise RuntimeError(f'Mobile Gateway rehearsal failed at {phase}')
        print('Flutter passed Business MFA, organisation selection, canonical exchange, workspace and grant reads, '
              'rotation, Business alias binding, staff suspension denial, restoration, logout and denied replay.', flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--pg-bin', type=Path)
    parser.add_argument('--nats-bin', type=Path)
    args = parser.parse_args()
    if not (MOBILE / '.dart_tool/package_config.json').is_file():
        parser.error('Resolve the mobile app dependencies offline first')
    binary('redis-server')
    binary('flutter')
    with fixture.running(pg_bin=args.pg_bin, nats_bin=args.nats_bin) as runtime:
        exercise(runtime)


if __name__ == '__main__':
    main()
