"""Collect GitHub push evidence for one staging SHA without changing any run."""
import argparse
import hashlib
import io
import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import zipfile

REPO = "CosmicforgeHealthnet/cosmicforge-realestate"
GATES = ("backend", "contracts", "security", "images", "structure")
CHECK = Path(__file__).with_name("check-provider-staging.py")


def github(*args):
    return subprocess.check_output(["gh", *args], text=True, encoding="utf-8")


def validate_manifest(sha, artifact):
    # Read configuration and catalogue inputs from the commit. Only run the
    # local checker, never executable code extracted from another revision.
    seed = "services/artisan-service/catalogue/provider-taxonomy-1.1.0"
    inputs = ["infrastructure/docker/staging/docker-compose.yml",
              "infrastructure/docker/staging/.env.example",
              "infrastructure/docker/staging/broker.conf",
              "infrastructure/docker/service-env/*.example",
              seed + ".json", seed + ".sha256"]
    archive = subprocess.check_output(
        ["git", "-c", "core.autocrlf=false", "archive", "--format=zip", sha, "--", *inputs],
        cwd=CHECK.parents[2])
    with tempfile.TemporaryDirectory() as tmp, zipfile.ZipFile(io.BytesIO(archive)) as files:
        files.extractall(tmp)
        local = Path(tmp) / "scripts/ci" / CHECK.name
        local.parent.mkdir(parents=True)
        local.write_bytes(CHECK.read_bytes())
        subprocess.run([sys.executable, str(local), str(artifact.resolve())], check=True)


def journey_results(sha, folder, staging_check=None):
    # Use the test map committed on this SHA. Never treat a matching test
    # name in a different package as coverage, or copy raw logs to the report.
    source = "docs/implementation/vendor-artisan-requirements-matrix.json"
    raw = subprocess.check_output(["git", "show", f"{sha}:{source}"], cwd=CHECK.parents[2])
    matrix = json.loads(raw)
    results = {}
    timings = []
    queues = []
    artifacts = {}
    for path in sorted(folder.rglob("test-results.jsonl")):
        artifacts[path.relative_to(folder).as_posix()] = hashlib.sha256(path.read_bytes()).hexdigest()
        with path.open(encoding="utf-8") as lines:
            for line in lines:
                record = json.loads(line)
                package = record.get("Package", "").removeprefix("github.com/" + REPO + "/")
                test = record.get("Test")
                if not test:
                    continue
                if record.get("Action") in ("pass", "fail", "skip"):
                    if (package, test) in results:
                        results[package, test] = {"result": "duplicate"}
                    else:
                        results[package, test] = {"result": record["Action"], "seconds": record.get("Elapsed")}
                if package == "tests/e2e":
                    match = re.search(r"outbox service=([a-z-]+) total=(\d+) pending=(\d+) dead=(\d+)", record.get("Output", ""))
                    if match:
                        queues.append({"test": test, "service": match[1], "total": int(match[2]),
                                       "pending": int(match[3]), "dead": int(match[4])})
                if package in ("services/artisan-service/tests/integration", "tests/e2e"):
                    output = record.get("Output", "")
                    if "contention=" in output:
                        timings.append(output[output.index("contention="):].strip())
    def report(rows, expectation):
        entries = []
        for row in rows:
            tests = {}
            for test, path in row.get("test_sources", {}).items():
                package = Path(path).parent.as_posix()
                tests[test] = {"source": path, **results.get((package, test), {"result": "missing"})}
            check = None
            if not tests and row.get("test_name") == "scripts/ci/check-provider-staging.py":
                check = staging_check or {"source": row["test_name"], "result": "missing"}
            entries.append({"id": row["id"], "expected": row[expectation],
                            "source_check": check,
                            "reviewed_evidence_passed": (all(t["result"] == "pass" for t in tests.values())
                                                         if tests else bool(check and check["result"] == "pass")),
                            "status_in_reviewed_matrix": row["status"], "tests": tests,
                            "review_note": row["evidence"],
                            "all_named_tests_passed": bool(tests) and all(t["result"] == "pass" for t in tests.values())})
        return entries

    return {"journeys": report(matrix["journeys"], "acceptance"),
            "requirements": report(matrix["requirements"], "requirement"),
            "contention": timings, "outboxes": queues, "test_logs_sha256": artifacts}


def collect(sha, folder):
    if not re.fullmatch("[0-9a-f]{40}", sha):
        raise SystemExit("Supply the full lowercase staging SHA")
    folder.mkdir(parents=True, exist_ok=True)
    records = json.loads(github("api", f"repos/{REPO}/actions/runs?branch=staging&event=push&head_sha={sha}&per_page=100"))
    gates = {}
    for workflow in GATES:
        matches = [run for run in records["workflow_runs"]
                   if run["head_sha"] == sha and run["head_branch"] == "staging" and run["event"] == "push"
                   and run["path"] == f".github/workflows/{workflow}.yml"
                   and run["repository"]["full_name"].lower() == REPO.lower()]
        if not matches:
            gates[workflow] = {"status": "missing"}
            continue
        run = max(matches, key=lambda x: (x["run_number"], x["run_attempt"]))
        gates[workflow] = {key: run[key] for key in ("id", "run_attempt", "html_url", "status", "conclusion", "updated_at")}
    evidence = {"repository": REPO, "sha": sha, "branch": "staging", "gates": gates}
    if gates["images"].get("conclusion") == "success":
        with tempfile.TemporaryDirectory() as tmp:
            github("run", "download", str(gates["images"]["id"]), "--repo", REPO,
                   "--name", "image-digests", "--dir", tmp)
            artifact = Path(tmp) / "image-digests.env"
            body = artifact.read_text(encoding="utf-8")
            if body.splitlines()[:1] != [f"# staging @ {sha}"]:
                raise SystemExit("Image manifest has a different staging commit")
            validate_manifest(sha, artifact)
            reviewed = subprocess.check_output(
                ["git", "show", f"{sha}:scripts/ci/check-provider-staging.py"], cwd=CHECK.parents[2])
            local = CHECK.read_bytes().replace(b"\r\n", b"\n")
            evidence["staging_check"] = {
                "source": "scripts/ci/check-provider-staging.py",
                "result": "pass" if local == reviewed else "checker_revision_mismatch",
                "checker_sha256": hashlib.sha256(local).hexdigest(),
            }
            evidence["image_manifest_sha256"] = hashlib.sha256(artifact.read_bytes()).hexdigest()
            evidence["images"] = dict(line.split("=", 1) for line in body.splitlines() if line and not line.startswith("#"))
            (folder / f"{sha}.env").write_bytes(artifact.read_bytes())
    passed = all(gate["status"] == "completed" and gate.get("conclusion") == "success" for gate in gates.values())
    evidence["five_gates_passed"] = passed and len(evidence.get("images", {})) == 12
    if gates["backend"].get("conclusion") == "success":
        with tempfile.TemporaryDirectory() as tmp:
            github("run", "download", str(gates["backend"]["id"]), "--repo", REPO,
                   "--pattern", "backend-tests-*", "--dir", tmp)
            evidence.update(journey_results(sha, Path(tmp), evidence.get("staging_check")))
        rows = evidence["requirements"] + evidence["journeys"]
        evidence["unverified_checks"] = [r["id"] for r in rows if not r["reviewed_evidence_passed"]]
        evidence["incomplete_scope"] = [r["id"] for r in rows if r["status_in_reviewed_matrix"] != "DONE"]
        evidence["unresolved_outboxes"] = [o for o in evidence["outboxes"] if o["pending"] or o["dead"]]
        print(f'{len(evidence["unverified_checks"])} rows without complete check evidence, '
              f'{len(evidence["incomplete_scope"])} rows awaiting acceptance.')
        print("Named test results are supporting evidence. Review each journey against its acceptance criteria.")
    path = folder / f"{sha}.json"
    path.write_text(json.dumps(evidence, indent=2) + "\n", encoding="utf-8")
    print(path)
    for workflow, gate in gates.items():
        print(workflow, gate.get("conclusion") or gate["status"], gate.get("html_url", ""))
    return 0 if evidence["five_gates_passed"] else 1


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("sha")
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    raise SystemExit(collect(args.sha, args.output))
