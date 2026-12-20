"""Opt-in Owner mobile rehearsal through the real loopback Notification API and worker."""
import argparse
import base64
import contextlib
import email.policy
import email.parser
import http.client
import json
import os
from pathlib import Path
import queue
import re
import secrets
import socketserver
import subprocess
import threading
import time
from uuid import UUID

from cryptography.hazmat.primitives import hashes
from cryptography.hazmat.primitives.twofactor.totp import TOTP

import mobile_gateway_fixture as mobile
import process_fixture as fixture


class Capture(socketserver.StreamRequestHandler):
    """Test recipient like tests/e2e/smtp_capture_test.go. No forwarding or logging."""

    def handle(self):
        self.connection.settimeout(8)
        self.wfile.write(b'220 localhost TEST SMTP\r\n')
        recipient = False
        while raw := self.rfile.readline(1024):
            line = raw.strip().upper()
            if line.startswith((b'EHLO ', b'HELO ', b'MAIL FROM:')):
                recipient = False
                reply = b'250 localhost'
            elif line.startswith(b'RCPT TO:'):
                recipient = line[8:].strip().strip(b'<>') == self.server.recipient.upper().encode()
                reply = b'250 OK' if recipient else b'550 test recipient only'
            elif line == b'DATA' and recipient:
                self.wfile.write(b'354 Send test message\r\n')
                message = bytearray()
                while len(message) < 65536:
                    part = self.rfile.readline(2048)
                    if not part:
                        return
                    if part == b'.\r\n':
                        break
                    message.extend(part[1:] if part.startswith(b'..') else part)
                else:
                    return
                parsed = email.parser.BytesParser(policy=email.policy.default).parsebytes(message)
                body = parsed.get_body(preferencelist=('plain', 'html'))
                if body and (code := self.server.pattern.search(body.get_content())):
                    self.server.codes.put(code[0])
                recipient = False
                reply = b'250 TEST accepted'
            elif line == b'QUIT':
                self.wfile.write(b'221 Bye\r\n')
                return
            else:
                reply = b'502 unsupported'
            self.wfile.write(reply + b'\r\n')


@contextlib.contextmanager
def local_recipient(address, *, invitation=False):
    # Windows does not support NOTIFY_DEV_CAPTURE_FILE. The SMTP adapter
    # connects exclusively to this in-memory receiver at a fresh loopback port.
    with socketserver.ThreadingTCPServer(('127.0.0.1', 0), Capture) as server:
        server.daemon_threads = True
        server.recipient = address
        server.pattern = re.compile(r'cfbi_[a-zA-Z0-9_-]{43}' if invitation else r'\b[0-9]{6}\b')
        server.codes = queue.Queue()
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            yield server
        finally:
            server.shutdown()
            thread.join()


@contextlib.contextmanager
def notification(db, paths, source_public, *, mailbox, caller=fixture.OWNER):
    folder = db.base / 'notification'
    folder.mkdir(mode=0o700)
    service = fixture.ROOT / 'services/notification-service'
    database = 'mobile_notification_db'
    db.migrate(database, service)
    password = secrets.token_hex(24)
    db.sql(database, f"""
    CREATE ROLE po_mobile_notify LOGIN PASSWORD '{password}';
    GRANT CONNECT ON DATABASE mobile_notification_db TO po_mobile_notify;
    GRANT USAGE ON SCHEMA public TO po_mobile_notify;
    GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public TO po_mobile_notify;
    GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO po_mobile_notify;
    REVOKE INSERT,UPDATE,DELETE ON public.goose_db_version FROM po_mobile_notify;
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
    if caller not in (fixture.OWNER, fixture.BUSINESS):
        raise RuntimeError('invalid Notification caller')
    trusted = [{'service': caller, 'keys': [source_public]},
               {'service': 'notification-service', 'keys': [public]}]
    env = fixture.os_defaults() | {
        'APP_ENV': 'test', 'GOMAXPROCS': '1', 'GOMEMLIMIT': '220MiB', 'DB_MAX_CONNS': '3',
        'DATABASE_URL': f"postgres://po_mobile_notify@127.0.0.1:{db.env['PGPORT']}/{database}?sslmode=disable",
        'PGPASSWORD': password, 'SERVICE_AUTH_KEY_ID': public['kid'],
        'SERVICE_AUTH_PRIVATE_KEY': private, 'SERVICE_AUTH_TRUSTED_KEYS': json.dumps(trusted),
        'NATS_URL': f'nats://notification:{secret}@127.0.0.1:{broker}', 'NATS_SUBJECT_PREFIX': fixture.PREFIX,
        'DISPATCH_POLL_INTERVAL': '100ms', 'OUTBOX_POLL_INTERVAL': '100ms',
        'NOTIFY_EMAIL_PROVIDER': 'smtp', 'SMTP_HOST': '127.0.0.1',
        'SMTP_PORT': str(mailbox.server_address[1]), 'SMTP_REQUIRE_TLS': 'false',
        'SMTP_FROM': 'notification@fixture.invalid',
    }
    with contextlib.ExitStack() as stack:
        services = {'notification-broker': stack.enter_context(fixture.process(
            folder, paths['nats-server'], '-c', broker_config, env=fixture.os_defaults()))}
        fixture.wait_for(lambda: fixture.get(monitor, '/healthz')[0] == 200, services, 'Notification broker')
        for kind, port in (('api', api), ('worker', worker)):
            services[kind] = stack.enter_context(fixture.process(
                folder, commands[kind], env=env | {'HTTP_ADDR': f'127.0.0.1:{port}'}))
            fixture.wait_for(lambda: fixture.get(port, '/ready')[0] == 200, services, 'Notification ' + kind)
        yield api
        if any(proc.poll() is not None for proc in services.values()):
            raise RuntimeError('A Notification dependency exited during the mobile rehearsal')


def post(port, endpoint, payload, bearer=None):
    connection = http.client.HTTPConnection('127.0.0.1', port, timeout=20)
    try:
        headers = {'Content-Type': 'application/json', 'Idempotency-Key': secrets.token_hex(18)}
        if bearer:
            headers['Authorization'] = f'Bearer {bearer}'
        connection.request('POST', '/api/v1/owner/' + endpoint, json.dumps(payload), headers)
        response = connection.getresponse()
        data = json.loads(response.read())
        if response.status not in (200, 201):
            code = data.get('error', {}).get('code', '')
            if not isinstance(code, str) or not re.fullmatch('[A-Z_]{1,48}', code):
                code = 'unclassified'
            raise RuntimeError(f'Owner fixture {endpoint} returned {response.status} ({code})')
        return data['data']
    finally:
        connection.close()


def setup_source(port, mailbox):
    creds = {'email': mailbox.recipient, 'password': secrets.token_urlsafe(27) + 'a7!D'}
    reg = post(port, 'auth/register', creds | {'display_name': 'Local Owner'})
    session = reg['tokens']['access_token']
    verification = reg['email_verification']
    challenge = str(UUID(verification['challenge_id']))
    try:
        code = mailbox.codes.get(timeout=25)
    except queue.Empty:
        raise RuntimeError('No Owner verification email reached local capture') from None
    confirmed = post(port, 'me/email/verification/confirm', {'challenge_id': challenge, 'code': code}, session)
    if confirmed['status'] != 'ACTIVE':
        raise RuntimeError('Owner contact verification did not activate this account')
    post(port, 'auth/step-up', {'method': 'PASSWORD', 'password': creds['password']}, session)
    secret = post(port, 'me/mfa/totp/setup', {}, session)['secret']
    totp = TOTP(base64.b32decode(secret + '=' * (-len(secret) % 8)), 6, hashes.SHA1(), 30)
    confirm = post(port, 'me/mfa/totp/confirm', {'code': totp.generate(int(time.time())).decode('ascii')}, session)
    return {'EMAIL': creds['email'], 'PASSWORD': creds['password'], 'METHOD': 'RECOVERY_CODE',
            'CODE': confirm['recovery_codes'][0], 'ORIGIN': 'OWNER'}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--pg-bin', type=Path)
    parser.add_argument('--nats-bin', type=Path)
    args = parser.parse_args()
    if not (mobile.MOBILE / '.dart_tool/package_config.json').is_file():
        parser.error('Resolve the mobile app dependencies offline first')
    mobile.binary('redis-server')
    mobile.binary('flutter')
    with local_recipient(f'owner-{secrets.token_hex(12)}@fixture.invalid') as mailbox:
        def capture(db, paths, owner_public):
            return notification(db, paths, owner_public, mailbox=mailbox)

        with fixture.running(pg_bin=args.pg_bin, nats_bin=args.nats_bin, owner_notification=capture) as runtime:
            with mobile.mobile_gateway(runtime) as port:
                inputs = setup_source(port, mailbox)
                env = mobile.flutter_env(port, inputs)
                result = subprocess.run([mobile.binary('flutter'), '--no-version-check', 'test', '--no-pub',
                                         '--concurrency=1', '--reporter=expanded', 'tool/local_owner_test.dart'],
                                        cwd=mobile.MOBILE, env=env, capture_output=True, timeout=160)
                if result.returncode:
                    phases = re.findall(rb'PO_OWNER_PHASE (login|mfa|exchange|account|rotate|logout|revocation)',
                                        result.stdout)
                    stage = phases[-1].decode() if phases else 'startup'
                    raise RuntimeError(f'Owner mobile rehearsal failed at {stage}')
    print('Owner SMTP capture, email confirmation, real MFA, account creation without grants, '
          'rotation, logout and denied replay passed.', flush=True)


if __name__ == '__main__':
    main()
