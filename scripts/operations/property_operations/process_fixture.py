"""Executable Property Operations readiness rehearsal. Uses only local, disposable resources."""
import argparse
import base64
import contextlib
import http.client
import json
import os
from pathlib import Path
import secrets
import socket
import subprocess
import time

from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from cryptography.hazmat.primitives import serialization

from broker import configuration, PREFIX, seed_upstreams, UPSTREAM
from catalogue import ORIGINS, ROOT, chain, validate_history
from restore import TARGET
from sandbox import isolated

APP = "property-operations-service"
SERVICE = ROOT / "services" / APP
OWNER = "individual-owner-service"
BUSINESS = "business-operations-service"


def ports(n):
    with contextlib.ExitStack() as stack:
        values = []
        for _ in range(n):
            sock = stack.enter_context(socket.socket())
            sock.bind(("127.0.0.1", 0))
            values.append(sock.getsockname()[1])
        return values


def encode(value):
    return base64.urlsafe_b64encode(value).decode().rstrip("=")


def signing_pair():
    key = Ed25519PrivateKey.generate()
    raw = serialization.Encoding.Raw
    private = key.private_bytes(raw, serialization.PrivateFormat.Raw, serialization.NoEncryption())
    public = key.public_key().public_bytes(raw, serialization.PublicFormat.Raw)
    return encode(private), {"kid": secrets.token_hex(8), "public_key": encode(public)}


def settings(urls, unused):
    signing = {service: signing_pair() for service in (APP, OWNER, BUSINESS, "api-gateway")}
    trust = json.dumps([{"service": name, "keys": [public]} for name, (_, public) in signing.items()])
    tokens = {service: signing_pair() for service in (APP, OWNER, BUSINESS)}
    issuers = [{"issuer": name, "domain": name.removesuffix("-service"), "keys": [tokens[name][1]]}
               for name in (OWNER, BUSINESS)]
    values = {"APP_ENV": "test", "DB_MAX_CONNS": "3", "PROPERTY_OPERATIONS_RUN_ORIGINS": "true",
              "NATS_SUBJECT_PREFIX": PREFIX, "NATS_URL": urls["canonical"],
              "USER_TOKEN_KEY_ID": tokens[APP][1]["kid"], "USER_TOKEN_PRIVATE_KEY": tokens[APP][0],
              "PROPERTY_OPERATIONS_ORIGIN_TRUSTED_ISSUERS": json.dumps(issuers)}
    for service, origin in [(APP, ""), (OWNER, "OWNER"), (BUSINESS, "BUSINESS")]:
        prefix = f"PROPERTY_OPERATIONS_{origin}_" if origin else ""
        key, peer = signing[service]
        scoped = {"SERVICE_AUTH_PRIVATE_KEY": key, "SERVICE_AUTH_KEY_ID": peer["kid"],
                  "SERVICE_AUTH_TRUSTED_KEYS": trust}
        if origin:
            access = "OWNER_ACCESS_TOKEN_" if origin == "OWNER" else "BUSINESS_ACCESS_"
            mfa = "OWNER_MFA_ENCRYPTION_" if origin == "OWNER" else "BUSINESS_MFA_"
            scoped.update({
                "NATS_URL": urls[origin.lower()], "NOTIFICATION_SERVICE_URL": unused,
                "VERIFICATION_SERVICE_URL": unused, origin + "_CODE_PEPPER": secrets.token_hex(32),
                access + "PRIVATE_KEY": tokens[service][0], access + "KEY_ID": tokens[service][1]["kid"],
                mfa + "KEY_ID": secrets.token_hex(8),
                mfa + "KEY": base64.b64encode(secrets.token_bytes(32)).decode()})
        values.update({prefix + k: v for k, v in scoped.items()})
    return values, signing, tokens


def binaries(db, nats):
    paths = {}
    for name in ("migrate", "api", "worker", "nats-server"):
        if name == "nats-server" and nats:
            paths[name] = nats.resolve(strict=True)
            continue
        path = db.base / (name + (".exe" if os.name == "nt" else ""))
        print("Building", name, flush=True)
        if name == "nats-server":
            db.run("go", "build", "-mod=readonly", "-o", path, "github.com/nats-io/nats-server/v2",
                   cwd=ROOT / "shared/go")
        else:
            db.run("go", "build", "-mod=readonly", "-o", path, "./cmd/" + name, cwd=SERVICE,
                   variables={"CGO_ENABLED": "0"})
        paths[name] = path
    return paths


def database(db, migrate):
    db.create(TARGET)
    dsn = "postgres://{}@127.0.0.1:" + db.env["PGPORT"] + "/" + TARGET + "?sslmode=disable"
    env = {"DATABASE_URL": dsn.format("po_rehearsal"), "PGPASSWORD": db.env["PGPASSWORD"],
           "GOMAXPROCS": "1", **os_defaults()}
    for cmd in ("preflight", "up", "up"):
        proc = subprocess.run([migrate, cmd], cwd=db.base, env=env, capture_output=True, timeout=180)
        if proc.returncode:
            raise RuntimeError(f"unified migrate {cmd} failed")
    versions = list((SERVICE / "migrations").glob("*.sql"))
    validate_history(db, TARGET, "public", len(versions))
    for _, service, schema in ORIGINS.values():
        validate_history(db, TARGET, schema, len(chain(service)["migrations"]))
    password = secrets.token_hex(24)
    db.sql(TARGET, f"""
    CREATE ROLE po_process LOGIN PASSWORD '{password}';
    GRANT CONNECT ON DATABASE {TARGET} TO po_process;
    GRANT USAGE ON SCHEMA public,property_operations,po_owner,po_business TO po_process;
    GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public,property_operations,po_owner,po_business TO po_process;
    GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public,property_operations,po_owner,po_business TO po_process;
    REVOKE INSERT,UPDATE,DELETE ON public.goose_db_version,po_owner.goose_db_version,po_business.goose_db_version FROM po_process;
    """)
    return {"DATABASE_URL": dsn.format("po_process"), "PGPASSWORD": password}


def os_defaults():
    return {k: v for k, v in os.environ.items()
            if k.upper() in ("PATH", "SYSTEMROOT", "WINDIR", "TMP", "TEMP", "TMPDIR", "LANG", "HOME")}


@contextlib.contextmanager
def process(base, executable, *args, env):
    with (base / (executable.stem + ".log")).open("wb") as stream:
        child = subprocess.Popen([executable, *args], env=env, cwd=base,
                                 stdout=stream, stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL)
        try:
            yield child
        finally:
            if child.poll() is None:
                child.terminate()
            try:
                child.wait(timeout=12)
            except subprocess.TimeoutExpired:
                child.kill()
                child.wait()


def get(port, path, method="GET"):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=3)
    try:
        conn.request(method, path, body=b"{}" if method == "POST" else None,
                     headers={"Content-Type": "application/json"})
        response = conn.getresponse()
        return response.status, response.read()
    finally:
        conn.close()


def wait_for(check, children, label):
    end = time.monotonic() + 45
    while time.monotonic() < end:
        for name, child in children.items():
            if child.poll() is not None:
                raise RuntimeError(f"{name} exited with code {child.returncode} during {label}")
        try:
            if check():
                return
        except (OSError, http.client.HTTPException):
            pass
        time.sleep(0.25)
    raise RuntimeError(f"timeout waiting for {label}")


def ready(port):
    code, raw = get(port, "/ready")
    return code == 200 and json.loads(raw)["service"] == APP and json.loads(raw)["status"] == "ready"


def streams(monitor):
    code, raw = get(monitor, "/jsz?streams=true&accounts=true&consumers=true")
    if code != 200:
        return False
    details = {s["name"]: s for a in json.loads(raw).get("account_details", [])
               for s in a.get("stream_detail", [])}
    expected = {
        "business_operations": {"business-operations-notifications-v1", "business-operations-guest-history-v1",
                                "business-operations-partner-webhooks-v1"},
        "owner": set(), "property_operations": set(),
    }
    names = {"finance": "payment", "property_manager": "property-manager", "professional": "professional-services"}
    for area in UPSTREAM:
        expected[area] = {OWNER + "--" + names.get(area, area)}
    expected["verification"].add("business-operations-verification-v1")
    for area, consumers in expected.items():
        name = f"{PREFIX}_{area}".upper()
        if name not in details or consumers != {c["name"] for c in details[name].get("consumer_detail", [])}:
            return False
    return True


@contextlib.contextmanager
def exercise(db, paths, *, owner_notification=None, business_admission=None, linked_verification=None):
    api, worker, broker, monitor, unused = ports(5)
    config, bootstrap, urls = configuration(db.base, broker, monitor)
    values, signing, tokens = settings(urls, f"http://127.0.0.1:{unused}")
    owner_kid = tokens[OWNER][1]["kid"]
    env = os_defaults() | values | database(db, paths["migrate"]) | {"GOMAXPROCS": "1", "GOMEMLIMIT": "320MiB"}
    children = {}
    with contextlib.ExitStack() as stack:
        children["nats"] = stack.enter_context(process(db.base, paths["nats-server"], "-c", config, env=os_defaults()))
        wait_for(lambda: get(monitor, "/healthz")[0] == 200, children, "NATS JetStream")
        seed_upstreams(broker, bootstrap)
        if owner_notification is not None:
            # Optional real Notification capture for a disposable Owner login.
            # The caller supplies only a port and cannot select a remote host.
            notify_port = stack.enter_context(owner_notification(db, paths, signing[OWNER][1]))
            if type(notify_port) is not int or not 1 <= notify_port <= 65535:
                raise RuntimeError("expected a local Notification port")
            env["PROPERTY_OPERATIONS_OWNER_NOTIFICATION_SERVICE_URL"] = f"http://127.0.0.1:{notify_port}"
        if linked_verification is not None:
            if business_admission is not None:
                raise ValueError('Use one verification fixture only')
            verification_port = stack.enter_context(linked_verification(
                db, signing[BUSINESS][1], owner_public=signing[OWNER][1]))
            if type(verification_port) is not int or not 1 <= verification_port <= 65535:
                raise RuntimeError('expected a local Verification port')
            for origin in ('OWNER', 'BUSINESS'):
                env[f'PROPERTY_OPERATIONS_{origin}_VERIFICATION_SERVICE_URL'] = f'http://127.0.0.1:{verification_port}'
        if business_admission is not None:
            notify_port, verify_port = stack.enter_context(business_admission(db, paths, signing[BUSINESS][1]))
            if not all(type(p) is int and 1 <= p <= 65535 for p in (notify_port, verify_port)):
                raise RuntimeError("expected local Notification and Verification ports")
            env.update({
                "PROPERTY_OPERATIONS_BUSINESS_NOTIFICATION_SERVICE_URL": f"http://127.0.0.1:{notify_port}",
                "PROPERTY_OPERATIONS_BUSINESS_VERIFICATION_SERVICE_URL": f"http://127.0.0.1:{verify_port}",
                # A non-routable destination. The local mailbox extracts only
                # the invitation fragment. The URL is never followed.
                "PROPERTY_OPERATIONS_BUSINESS_BUSINESS_INVITATION_ACCEPT_URL": "https://staff.fixture.invalid/accept",
            })
        for name, port in (("api", api), ("worker", worker)):
            children[name] = stack.enter_context(process(db.base, paths[name],
                env=env | {"HTTP_ADDR": f"127.0.0.1:{port}"}))
            wait_for(lambda: ready(port), children, name)
            probe = subprocess.run([paths[name], "healthcheck"], cwd=db.base,
                                   env=os_defaults() | {"HTTP_ADDR": f"127.0.0.1:{port}"},
                                   timeout=6, capture_output=True)
            if probe.returncode:
                raise RuntimeError(f"{name} binary healthcheck failed")
            print(name, "ready", flush=True)
        wait_for(lambda: streams(monitor), children, "three origin streams and durable consumers")
        code, raw = get(api, "/api/v1/owner/.well-known/jwks.json")
        if code != 200 or owner_kid not in {k["kid"] for k in json.loads(raw)["keys"]}:
            raise RuntimeError("Owner JWKS missing")
        for path, method in (("/api/v1/business/auth/login", "POST"), ("/api/v1/property-operations/workspaces", "GET")):
            code, _ = get(api, path, method)
            if code not in (401, 403):
                raise RuntimeError(f"unexpected unauthenticated result for {path}: {code}")
        if not ready(api) or not ready(worker):
            raise RuntimeError("readiness lost after origin startup")
        print("Verified migration replay, scoped credentials, origin routes, streams and consumers.", flush=True)
        yield {"api_url": f"http://127.0.0.1:{api}", "db": db,
               "signing": signing, "tokens": tokens}
        if any(child.poll() is not None for child in children.values()):
            raise RuntimeError("fixture dependency exited during caller's tests")


@contextlib.contextmanager
def running(pg_bin=None, port=0, nats_bin=None, *, owner_notification=None, business_admission=None, linked_verification=None):
    """Provide private in-memory runtime keys only to trusted, same-process loopback tests."""
    with isolated(pg_bin, port) as db:
        with exercise(db, binaries(db, nats_bin), owner_notification=owner_notification,
                      business_admission=business_admission, linked_verification=linked_verification) as runtime:
            yield runtime


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--pg-bin", type=Path)
    parser.add_argument("--nats-bin", type=Path, help="optional local nats-server executable")
    parser.add_argument("--port", type=int, default=0, help="unused PostgreSQL loopback port")
    args = parser.parse_args()
    with running(args.pg_bin, args.port, args.nats_bin):
        pass


if __name__ == "__main__":
    main()
