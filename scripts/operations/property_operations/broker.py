"""Local NATS JetStream setup with unique credentials and empty upstream streams."""
import json
import secrets
import socket

PREFIX = "pocheck"
UPSTREAM = {
    "verification": ["verification.>"],
    "media": ["media.>"],
    "finance": ["finance.>"],
    "property_manager": ["property_manager.>", "manager.mandate.>", "manager.activity.>"],
    "artisan": ["artisan.>"],
    "professional": ["professional.>"],
    "marketplace": ["marketplace.>"],
}


def configuration(folder, port, monitor):
    urls = {}
    accounts = []
    service_subjects = {"owner": ["owner.>", "property.>"],
                        "business": ["business.>", "business_operations.>"],
                        "canonical": ["property_operations.>"]}
    setup = secrets.token_hex(24)
    accounts.append({"user": "bootstrap", "password": setup, "permissions": {
        "publish": ["$JS.API.STREAM.CREATE.>"], "subscribe": ["_INBOX.>"]}})
    for user, subjects in service_subjects.items():
        password = secrets.token_hex(24)
        users_stream = {"owner": "owner", "business": "business_operations",
                        "canonical": "property_operations"}[user]
        name = f"{PREFIX}_{users_stream}".upper()
        publish = ["$JS.API.INFO", "$JS.API.STREAM.INFO.>", "$JS.API.STREAM.NAMES",
                   "$JS.API.STREAM.CREATE." + name, "$JS.API.STREAM.UPDATE." + name]
        if user != "canonical":
            publish.extend(["$JS.API.CONSUMER.>", "$JS.ACK.>"])
        publish.extend(PREFIX + "." + s for s in subjects)
        accounts.append({"user": user, "password": password, "permissions": {
            "publish": publish, "subscribe": ["_INBOX.>"]}})
        urls[user] = f"nats://{user}:{password}@127.0.0.1:{port}"
    settings = {"listen": f"127.0.0.1:{port}", "http": f"127.0.0.1:{monitor}",
                "jetstream": {"store_dir": (folder / "jetstream").as_posix(),
                              "max_memory_store": 64 * 1024**2, "max_file_store": 512 * 1024**2},
                "authorization": {"users": accounts}}
    path = folder / "broker.conf"
    path.write_text(json.dumps(settings), encoding="utf-8")
    return path, setup, urls


def seed_upstreams(port, password):
    """Minimal request/reply to the disposable server. No users from another environment."""
    auth = json.dumps({"user": "bootstrap", "pass": password, "verbose": False}).encode()
    with socket.create_connection(("127.0.0.1", port), timeout=5) as conn, conn.makefile("rb") as reader:
        if not reader.readline().startswith(b"INFO "):
            raise RuntimeError("expected local NATS INFO")
        conn.sendall(b"CONNECT " + auth + b"\r\nSUB _INBOX.setup 1\r\n")
        for area, subjects in UPSTREAM.items():
            name = f"{PREFIX}_{area}".upper()
            payload = json.dumps({"name": name, "storage": "memory",
                                  "subjects": [PREFIX + "." + subject for subject in subjects]}).encode()
            request = f"PUB $JS.API.STREAM.CREATE.{name} _INBOX.setup {len(payload)}\r\n"
            conn.sendall(request.encode() + payload + b"\r\n")
            while True:
                line = reader.readline()
                if line.startswith(b"MSG _INBOX.setup "):
                    body = json.loads(reader.read(int(line.split()[-1])))
                    if reader.read(2) != b"\r\n" or body.get("config", {}).get("name") != name:
                        raise RuntimeError(f"unable to create upstream {name}")
                    break
                if line == b"PING\r\n":
                    conn.sendall(b"PONG\r\n")
                elif not line.startswith((b"+OK", b"INFO ")):
                    raise RuntimeError("NATS handshake or permission failure")
