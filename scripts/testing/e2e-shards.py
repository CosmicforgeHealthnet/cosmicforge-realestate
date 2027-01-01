"""Runs tests of the process suite side by side, each in a process of its own.

scripts/testing/e2e-binaries.sh <bin>, then
python scripts/testing/e2e-shards.py <bin> <out> <how many at once> <regex> [<regex to leave out>]

Each test has its own databases, broker and services. The databases have fixed
names, so each lane starts a PostgreSQL cluster of its own (PG_BIN, by default
/usr/lib/postgresql/16/bin) and removes it at the end. <out> receives one log
and one call log per test, and results.jsonl in the form of go test -json.
"""
import concurrent.futures
import json
import os
import pathlib
import queue
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import time

ROOT = pathlib.Path(__file__).resolve().parents[2]
PACKAGE = "github.com/CosmicforgeHealthnet/cosmicforge-realestate/tests/e2e"


PG = os.environ.get("PG_BIN", "/usr/lib/postgresql/16/bin")


class Cluster:
    """A disposable PostgreSQL that nothing else uses."""

    def __init__(self):
        self.home = tempfile.mkdtemp(prefix="cf-lane-")
        with socket.socket() as s:
            s.bind(("127.0.0.1", 0))
            self.port = s.getsockname()[1]
        if os.getuid() == 0:  # PostgreSQL refuses to run as root
            shutil.chown(self.home, "postgres")
        self.command("initdb", "-D", f"{self.home}/data", "-U", "postgres", "-A", "trust")
        self.command("pg_ctl", "-D", f"{self.home}/data", "-l", f"{self.home}/log", "-w", "-o",
                     f"-p {self.port} -k {self.home} -c listen_addresses=127.0.0.1 -c max_connections=500 -c max_locks_per_transaction=256 -c fsync=off", "start")
        self.url = f"postgres://postgres@127.0.0.1:{self.port}/postgres?sslmode=disable"

    def command(self, name, *args):
        who = {"user": "postgres", "group": "postgres", "extra_groups": []} if os.getuid() == 0 else {}
        subprocess.run([f"{PG}/{name}", *args], check=True, stdout=subprocess.DEVNULL, cwd=self.home, **who)

    def close(self):
        self.command("pg_ctl", "-D", f"{self.home}/data", "-m", "immediate", "-w", "stop")
        shutil.rmtree(self.home)


def run(binary, out, name, lanes):
    cluster = lanes.get()
    try:
        return one(binary, out, name, cluster.url)
    finally:
        lanes.put(cluster)


def one(binary, out, name, database):
    log, calls = out / f"{name}.log", out / f"{name}.calls"
    calls.unlink(missing_ok=True)
    start = time.time()
    with log.open("w") as w:
        code = subprocess.run([binary, "-test.v", "-test.count=1", "-test.timeout=45m", f"-test.run=^{name}$"], cwd=ROOT / "tests/e2e", stdout=w, stderr=subprocess.STDOUT,
                              env={**os.environ, "CF_CALL_LOG": str(calls), "CF_TEST_POSTGRES_URL": database}).returncode
    text = log.read_text(errors="replace")
    state = "fail" if code else "skip" if re.search(rf"^--- SKIP: {name} ", text, re.M) else "pass"
    return {"Action": state, "Package": PACKAGE, "Test": name, "Elapsed": round(time.time() - start, 1)}


def main():
    folder, out, lanes, want = pathlib.Path(sys.argv[1]).resolve(), pathlib.Path(sys.argv[2]).resolve(), int(sys.argv[3]), re.compile(sys.argv[4])
    leave = re.compile(sys.argv[5]) if len(sys.argv) > 5 else None
    out.mkdir(parents=True, exist_ok=True)
    binary = folder / "e2e.test"
    env = {**os.environ, "CF_TEST_POSTGRES_URL": ""}
    names = subprocess.run([binary, "-test.list", ".*"], cwd=ROOT / "tests/e2e", env=env, capture_output=True, text=True, check=True).stdout.split()
    names = [n for n in names if want.search(n) and not (leave and leave.search(n))]
    os.environ["CF_E2E_BINARIES"] = str(folder)
    failed, clusters = 0, []
    try:
        ready = queue.Queue()
        for _ in range(min(lanes, len(names))):
            clusters.append(Cluster())
            ready.put(clusters[-1])
        with (out / "results.jsonl").open("a") as results, concurrent.futures.ThreadPoolExecutor(lanes) as pool:
            for done in concurrent.futures.as_completed([pool.submit(run, binary, out, n, ready) for n in names]):
                r = done.result()
                failed += r["Action"] == "fail"
                results.write(json.dumps(r) + "\n")
                results.flush()
                print(r["Action"], r["Test"], r["Elapsed"], flush=True)
    finally:
        for c in clusters:
            c.close()
    sys.exit(bool(failed))


if __name__ == "__main__":
    main()
