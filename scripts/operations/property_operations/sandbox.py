"""Run PostgreSQL tools only against a fresh, isolated, local rehearsal cluster."""
import contextlib
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import tempfile


class Sandbox:
    def __init__(self, base, binaries, port):
        self.base = base
        self.bin = binaries
        self.data = base / "data"
        self.env = {k: v for k, v in os.environ.items() if not k.startswith(("PG", "DATABASE_URL"))}
        self.env.update(PGHOST="127.0.0.1", PGPORT=str(port), PGUSER="po_rehearsal",
                        PGPASSWORD=secrets.token_hex(24), PGSSLMODE="disable", PGCLIENTENCODING="UTF8",
                        PGCONNECT_TIMEOUT="5", PGDATABASE="postgres", GOWORK="off", GOMAXPROCS="1",
                        GOFLAGS="-p=1", GOMEMLIMIT="320MiB", LC_ALL="C")
        self.env["PGOPTIONS"] = "-c timezone=UTC -c datestyle=ISO,YMD -c intervalstyle=postgres -c bytea_output=hex"

    def run(self, tool, *args, data=None, output=None, cwd=None, variables=None):
        command = str(self.bin / tool) if tool != "go" else tool
        # On Windows the postmaster would inherit a pg_ctl pipe and keep it open.
        stream = subprocess.DEVNULL if tool == "pg_ctl" else subprocess.PIPE
        proc = subprocess.run([command, *args], input=data, stdout=output or stream,
                              stderr=stream, env=self.env | (variables or {}), cwd=cwd)
        if proc.returncode:
            # No archive contents, row values or temporary credentials in operator output.
            import re
            codes = re.findall(rb"(?:ERROR|FATAL):\s+([0-9A-Z]{5}):", proc.stderr or b"")
            state = codes[0].decode("ascii") if codes else "TOOL_ERROR"
            location = re.search(rb"psql:.*?:(\d+):", proc.stderr or b"")
            line = " line " + location[1].decode("ascii") if location else ""
            raise RuntimeError(f"{tool} failed ({state}{line}, exit {proc.returncode})")
        return proc.stdout

    def sql(self, database, text, cwd=None):
        result = self.run("psql", "-XqAt", "-v", "ON_ERROR_STOP=1", "-v", "VERBOSITY=verbose",
                          "-d", database, "-f", "-", data=text.encode(), cwd=cwd)
        return result.decode("utf-8").strip()

    def create(self, database):
        self.run("createdb", "--template=template0", database)

    def migrate(self, database, service, *, existing=False):
        if not existing:
            self.create(database)
        dsn = f"postgres://po_rehearsal@127.0.0.1:{self.env['PGPORT']}/{database}?sslmode=disable"
        self.run("go", "run", "./cmd/migrate", "up", cwd=service, variables={"DATABASE_URL": dsn})


@contextlib.contextmanager
def isolated(bindir=None, port=0):
    executable = shutil.which("initdb")
    if not bindir and not executable:
        raise ValueError("Supply --pg-bin containing the PostgreSQL 18 tools")
    binaries = Path(bindir).resolve() if bindir else Path(executable).parent
    with socket.socket() as check:
        check.bind(("127.0.0.1", port))
        port = check.getsockname()[1]
    with tempfile.TemporaryDirectory(prefix="po-offline-") as tmp:
        base = Path(tmp)
        db = Sandbox(base, binaries, port)
        if b" 18." not in db.run("initdb", "--version"):
            raise ValueError("The catalogue is pinned to PostgreSQL 18")
        password = base / "init.txt"
        password.write_text(db.env["PGPASSWORD"] + "\n", encoding="ascii")
        db.run("initdb", "-D", db.data, "-U", db.env["PGUSER"], "--pwfile", password,
               "--auth=scram-sha-256", "--no-locale", "-E", "UTF8", "--no-sync")
        password.unlink()
        config = db.data / "postgresql.conf"
        with config.open("a", encoding="ascii") as f:
            f.write("\nlisten_addresses = '127.0.0.1'\nunix_socket_directories = ''\n")
            f.write(f"port = {port}\nmax_connections = 24\nshared_buffers = '24MB'\n")
            f.write("max_parallel_workers_per_gather = 0\njit = off\nlog_min_error_statement = panic\n")
        db.run("pg_ctl", "-D", db.data, "-l", base / "postgres.log", "-w", "start")
        try:
            yield db
        finally:
            db.run("pg_ctl", "-D", db.data, "-m", "fast", "-w", "stop")
