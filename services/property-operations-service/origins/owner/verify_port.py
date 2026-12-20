"""Check the retained Owner source and migrations against the staging baseline."""
import io
from pathlib import Path
import runpy
import subprocess
import tarfile

PIN = "12ede77a2df4c784309bd038a1b513e91fbe387f"
SOURCE = "services/individual-owner-service/"
TARGET = "services/property-operations-service/origins/owner/"
MODULE = "github.com/CosmicforgeHealthnet/cosmicforge-realestate/"
HERE = Path(__file__).resolve().parent
REPO = HERE.parents[3]

# These are the only retained files with composition changes.
COMPOSITION = {
    "internal/app/app.go",
    "internal/app/worker_health.go",
    "internal/apidoc/apidoc_test.go",
    "internal/http/router.go",
    "internal/usecases/login.go",
}
ADDITIONS = {"owner.go", "internal/http/canonical.go", "internal/usecases/owner_report.go", "internal/usecases/owner_report_test.go"}


def normalize(data):
    return data.replace(b"\r\n", b"\n")


def main():
    archive = subprocess.check_output(
        ["git", "-c", "core.autocrlf=false", "archive", PIN, SOURCE + "internal", SOURCE + "migrations"],
        cwd=REPO,
    )
    covered = set()
    with tarfile.open(fileobj=io.BytesIO(archive)) as files:
        for record in files:
            if not record.isfile() or not record.name.endswith((".go", ".sql")):
                continue
            path = record.name.removeprefix(SOURCE)
            original = normalize(files.extractfile(record).read())
            expected = original.replace((MODULE + SOURCE).encode(), (MODULE + TARGET).encode()) if path.endswith(".go") else original
            if path == "internal/apidoc/handoff_test.go":
                expected = expected.replace(b"../../../../", b"../../../../../../")
            if path in {"internal/usecases/manager_commands.go", "internal/usecases/maintenance.go"}:
                # The assignment ID never changes. Continue serializing spend and approvals
                # while allowing the denial receipt's FK check on another connection.
                lock = b"SELECT id FROM manager_assignments WHERE id=$1 FOR UPDATE"
                if expected.count(lock) != 1:
                    raise SystemExit("Review the assignment lock in " + path)
                expected = expected.replace(lock, lock.replace(b"FOR UPDATE", b"FOR NO KEY UPDATE"))
            if path == "internal/usecases/consumers.go":
                # Only the professional event precheck may use the signed report metadata read.
                original_check = b'return s.CheckProviderEvidence(ctx, actor(p.ProfessionalRef), p.MediaRefs(), "DOCUMENT", "IMAGE")'
                if expected.count(original_check) != 1:
                    raise SystemExit("Review the Owner professional evidence consumer")
                expected = expected.replace(original_check, b'return s.professionalReportEvidence(ctx, actor(p.ProfessionalRef), e, p)')
            if path == "internal/usecases/verification.go":
                # Both reads in SyncMyVerification must see the command transaction.
                # A pool read after reconciliation returns the previous decision.
                read = b"s.q.GetVerificationLink(ctx, s.Pool, verificationID)"
                if expected.count(read) != 2:
                    raise SystemExit("Review the Owner verification projection reads")
                expected = expected.replace(read, read.replace(b"s.Pool", b"s.dbq(ctx)"))
            current = normalize((HERE / path).read_bytes())
            if path not in COMPOSITION and current != expected:
                raise SystemExit(f"Unreviewed source change at {path}")
            covered.add(path)
    actual = {
        file.relative_to(HERE).as_posix()
        for file in HERE.rglob("*")
        if file.suffix in {".go", ".sql"} and file.is_file()
    }
    provider = runpy.run_path(str(HERE.parent / "verify_provider_tests.py"))["verify"]("owner")
    if actual != covered | ADDITIONS | provider:
        raise SystemExit("Owner origin file inventory differs from the pinned source port")
    if len(covered) != 233 or sum(path.endswith(".sql") for path in covered) != 41:
        raise SystemExit("Owner origin source or migration coverage changed")
    print(f"{PIN} {len(covered)} ported files including 41 migrations and all source test files")


if __name__ == "__main__":
    main()
