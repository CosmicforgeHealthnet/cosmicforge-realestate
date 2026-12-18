"""Collect GitHub push evidence for one staging SHA without changing any run."""
import argparse
import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile

REPO = "CosmicforgeHealthnet/cosmicforge-realestate"
GATES = ("backend", "contracts", "security", "images", "structure")
CHECK = Path(__file__).with_name("check-provider-staging.py")


def github(*args):
    return subprocess.check_output(["gh", *args], text=True, encoding="utf-8")


def journey_results(sha, folder):
    # Use the test map committed on this SHA. Never treat a matching test
    # name in a different package as coverage, or copy raw logs to the report.
    source = "docs/implementation/vendor-artisan-requirements-matrix.json"
    raw = subprocess.check_output(["git", "show", f"{sha}:{source}"], cwd=CHECK.parents[2])
    matrix = json.loads(raw)
    results = {}
    timings = []
    for path in sorted(folder.rglob("test-results.jsonl")):
        with path.open(encoding="utf-8") as lines:
            for line in lines:
                record = json.loads(line)
                package = record.get("Package", "").removeprefix("github.com/" + REPO + "/")
                test = record.get("Test")
                if not test:
                    continue
                if record.get("Action") in ("pass", "fail", "skip"):
                    results[package, test] = {"result": record["Action"], "seconds": record.get("Elapsed")}
                if package == "services/artisan-service/tests/integration":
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
            entries.append({"id": row["id"], "expected": row[expectation],
                            "status_in_reviewed_matrix": row["status"], "tests": tests,
                            "review_note": row["evidence"],
                            "all_named_tests_passed": bool(tests) and all(t["result"] == "pass" for t in tests.values())})
        return entries

    return {"journeys": report(matrix["journeys"], "acceptance"),
            "requirements": report(matrix["requirements"], "requirement"),
            "contention": timings}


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
            subprocess.run([sys.executable, str(CHECK), str(artifact)], check=True)
            evidence["images"] = dict(line.split("=", 1) for line in body.splitlines() if line and not line.startswith("#"))
            (folder / f"{sha}.env").write_bytes(artifact.read_bytes())
    passed = all(gate["status"] == "completed" and gate.get("conclusion") == "success" for gate in gates.values())
    evidence["five_gates_passed"] = passed and len(evidence.get("images", {})) == 12
    if gates["backend"].get("conclusion") == "success":
        with tempfile.TemporaryDirectory() as tmp:
            github("run", "download", str(gates["backend"]["id"]), "--repo", REPO,
                   "--pattern", "backend-tests-*", "--dir", tmp)
            evidence.update(journey_results(sha, Path(tmp)))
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
