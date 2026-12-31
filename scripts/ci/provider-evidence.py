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

try:
    import provider_candidate as candidate
except ModuleNotFoundError:  # imported with python -m unittest from the repository root
    from scripts.ci import provider_candidate as candidate

REPO = "CosmicforgeHealthnet/cosmicforge-realestate"
GATES = ("backend", "contracts", "security", "images", "structure")
CHECK = Path(__file__).with_name("check-provider-staging.py")


def github(*args):
    return subprocess.check_output(["gh", *args], text=True, encoding="utf-8")


def validate_manifest(sha, artifact, consolidated=False):
    # Read configuration and catalogue inputs from the commit. Only run the
    # local checker, never executable code extracted from another revision.
    variants = ["services/artisan-service", "services/vendor-artisan-service"]
    selected = subprocess.check_output(
        ["git", "ls-tree", "-d", "--name-only", sha, "--", *variants],
        cwd=CHECK.parents[2], text=True).splitlines()
    if len(selected) != 1 or selected[0] not in variants:
        raise SystemExit("Expected one Provider source component")
    seed = selected[0] + "/catalogue/provider-taxonomy-1.1.0"
    inputs = ["infrastructure/docker/staging/docker-compose.yml",
              "infrastructure/docker/staging/.env.example",
              "infrastructure/docker/staging/broker.conf",
              "infrastructure/docker/service-env/*.example",
              seed + ".json", seed + ".sha256"]
    if consolidated:
        if selected != ["services/vendor-artisan-service"]:
            raise SystemExit("Expected the retained Provider component")
        inputs.extend(candidate.INPUTS)
    archive = subprocess.check_output(
        ["git", "-c", "core.autocrlf=false", "archive", "--format=zip", sha, "--", *inputs],
        cwd=CHECK.parents[2])
    with tempfile.TemporaryDirectory() as tmp, zipfile.ZipFile(io.BytesIO(archive)) as files:
        files.extractall(tmp)
        local = Path(tmp) / "scripts/ci" / CHECK.name
        local.parent.mkdir(parents=True)
        local.write_bytes(CHECK.read_bytes())
        command = [sys.executable, str(local), str(artifact.resolve())]
        if consolidated:
            local.with_name("provider_candidate.py").write_bytes(CHECK.with_name("provider_candidate.py").read_bytes())
            command.extend(["--property-operations", sha])
        subprocess.run(command, check=True)
        return candidate.layout(Path(tmp)) if consolidated else {}


def journey_results(sha, folder, staging_check=None, layout=None):
    # Use the test map committed on this SHA. Never treat a matching test
    # name in a different package as coverage, or copy raw logs to the report.
    source = "docs/implementation/vendor-artisan-requirements-matrix.json"
    raw = subprocess.check_output(["git", "show", f"{sha}:{source}"], cwd=CHECK.parents[2])
    matrix = json.loads(raw)
    extra = {}
    audit = None
    if layout is not None:
        audit = candidate.LogAudit(folder, layout["backend_modules"], REPO)
        def read_source(path):
            return subprocess.check_output(["git", "show", f"{sha}:{path}"], cwd=CHECK.parents[2]).decode()
        extra["retained_sources_sha256"] = candidate.verify_origins(matrix, read_source)
        extra["matrix_sha256"] = hashlib.sha256(raw).hexdigest()
    results = {}
    timings = []
    observed = set()
    provider_tests = ("services/vendor-artisan-service/tests/integration"
                      if b"services/vendor-artisan-service/tests/integration/" in raw
                      else "services/artisan-service/tests/integration")
    required_load = {
        "TestMultiSellerCommitments": ("stock", 200),
        "TestCompanyFieldTeams": ("crew", 201),
        "TestRentalReservationContention": ("rental", 200),
    }
    queues = []
    artifacts = {}
    passing_logs = set()
    for path in sorted(folder.rglob("test-results.jsonl")):
        artifacts[path.relative_to(folder).as_posix()] = hashlib.sha256(path.read_bytes()).hexdigest()
        with path.open(encoding="utf-8") as lines:
            for line in lines:
                record = json.loads(line)
                if audit:
                    audit.observe(path, record)
                package = record.get("Package", "").removeprefix("github.com/" + REPO + "/")
                test = record.get("Test")
                if not test:
                    continue
                if record.get("Action") in ("pass", "fail", "skip"):
                    if (package, test) in results:
                        results[package, test] = {"result": "duplicate"}
                    else:
                        results[package, test] = {"result": record["Action"], "seconds": record.get("Elapsed")}
                if record.get("Action") == "pass" and "/" not in test:
                    passing_logs.add(path.parent.name)
                if package == "tests/e2e":
                    match = re.search(r"outbox service=([a-z-]+) total=(\d+) pending=(\d+) dead=(\d+)", record.get("Output", ""))
                    if match:
                        queues.append({"test": test, "service": match[1], "total": int(match[2]),
                                       "pending": int(match[3]), "dead": int(match[4])})
                if package in (provider_tests, "tests/e2e"):
                    output = record.get("Output", "")
                    if package == provider_tests and test in required_load:
                        kind, status = required_load[test]
                        sample = re.search(r"contention=(\w+) requests=(\d+) outcomes=map\[(\d+):1 409:(\d+)\]", output)
                        if (sample and sample[1] == kind and int(sample[2]) >= 100
                                and int(sample[3]) == status and int(sample[4]) == int(sample[2]) - 1):
                            observed.add(kind)
                        if test == "TestMultiSellerCommitments" and re.search(
                                r"role pause blocked \d{3,} attempts \([1-9]\d* confirmed in flight\) with no reservation or stock movement", output):
                            observed.add("role_pause")
                    if "contention=" in output:
                        timings.append(output[output.index("contention="):].strip())
    if audit:
        extra["test_inventories_sha256"] = audit.verify()

    def report(rows, expectation):
        entries = []
        for row in rows:
            tests = {}
            for test, path in row.get("test_sources", {}).items():
                original = path
                if audit:
                    path = candidate.origin_source(original)
                package = Path(path).parent.as_posix()
                tests[test] = {"source": path, **results.get((package, test), {"result": "missing"})}
                if path != original:
                    tests[test]["original_source"] = original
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

    return {**extra, "journeys": report(matrix["journeys"], "acceptance"),
            "legacy_v5": report(matrix.get("legacy_v5", {}).get("rows", []), "topic"),
            "legacy_document_sha256": matrix.get("legacy_v5", {}).get("sha256"),
            "requirements": report(matrix["requirements"], "requirement"),
            "contention": timings, "outboxes": queues, "test_logs_sha256": artifacts,
            "passing_logs": sorted(passing_logs),
            "verified_load_scenarios": sorted(observed),
            "nonpassing_cases": sum(t["result"] != "pass" for t in results.values()),
            "test_totals": {state: sum(item["result"] == state for (_, name), item in results.items()
                                       if "/" not in name)
                            for state in ("pass", "fail", "skip", "duplicate")}}


def review_gaps(evidence):
    """Report absent observations as gaps, including when a job produced no logs."""
    consolidated = evidence.get("profile") == candidate.PROFILE
    gaps = candidate.gaps(evidence) if consolidated else []
    if not evidence.get("five_gates_passed"):
        gaps.append("five successful staging workflows and eleven consolidated images" if consolidated
                    else "five successful staging workflows and twelve matching images")
    for group, expected in (("requirements", 428), ("journeys", 43), ("legacy_v5", 133)):
        rows = evidence.get(group, [])
        if len(rows) != expected or len({r["id"] for r in rows}) != expected:
            gaps.append(f"{expected} distinct {group}")
        for row in rows:
            if row["status_in_reviewed_matrix"] != "DONE" or not row["reviewed_evidence_passed"]:
                gaps.append(row["id"])
    if evidence.get("legacy_document_sha256") != "c77223aa0d0a40d66142d17a012ef8cf1861ff977ade28458f1b4dc340a67ebc":
        gaps.append("original Artisan V5.0 source")
    missing = {"crew", "rental", "role_pause", "stock"} - set(evidence.get("verified_load_scenarios", []))
    gaps.extend("load " + case for case in sorted(missing))
    required = {"verification-service", "artisan-service", "admin-service",
                "media-document-service", "notification-service"}
    outboxes = evidence.get("outboxes", [])
    gaps.extend("outbox " + name for name in sorted(required - {o["service"] for o in outboxes}))
    if any(o["pending"] or o["dead"] for o in outboxes):
        gaps.append("unresolved outbox deliveries")
    expected_logs = {f"backend-tests-{index}" for index in range(12 if consolidated else 13)}
    if consolidated:
        expected_logs.update(("backend-tests-e2e-ownesto", "backend-tests-e2e-manager"))
    expected_logs.update(("backend-tests-e2e-platform", "backend-tests-e2e-professional", "backend-tests-e2e-provider"))
    gaps.extend("missing passing results from " + name for name in
                sorted(expected_logs - set(evidence.get("passing_logs", []))))
    if evidence.get("nonpassing_cases", 0):
        gaps.append("nonpassing tests or subtests")
    totals = evidence.get("test_totals", {})
    if not totals.get("pass") or any(totals.get(bad) for bad in ("fail", "skip", "duplicate")):
        gaps.append("test results missing, failed, skipped or duplicated")
    return gaps


def staging_report(evidence):
    """Render the same revision as the JSON without embedding raw test output."""
    sha = evidence["sha"]
    repo = f"https://github.com/{REPO}"
    gaps = evidence["review_gaps"]
    out = ["# Vendor and Artisan staging evidence", "",
           f"[Staging revision {sha}]({repo}/commit/{sha})", "",
           f"**{len(gaps)} open review checks**" if gaps else "**Automated evidence checks passed**",
           "", "This report covers internal checks. Deployment and live activation require separate approval.",
           "", "## Push workflows", "", "| Workflow | Result | Attempt |", "| --- | --- | --- |"]
    if evidence.get("profile") == candidate.PROFILE:
        out[0] += " (Property Operations candidate)"
        out.insert(5, "This optional profile cannot authorize promotion. The ten database owners and "
                      "retained source paths are recorded in the accompanying JSON.\n")
    for key in GATES:
        gate = evidence["gates"][key]
        label = f"[{key}]({gate['html_url']})" if gate.get("html_url") else key
        out.append(f"| {label} | {gate.get('conclusion') or gate['status']} | {gate.get('run_attempt', '-')} |")
    if not gaps:
        out.extend(["", "VENDOR_ARTISAN_BACKEND_COMPLETE \u2014 EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING",
                    "", "428 requirement groups, 43 journeys and 133 Artisan V5.0 source paragraphs passed review."])
    if gaps:
        out.extend(["", "## Outstanding checks", "", ", ".join(gaps)])
    images = evidence.get("images", {})
    if images:
        out.extend(["", "## Verified image manifest", "",
                    f"Manifest SHA-256 `{evidence['image_manifest_sha256']}`", "",
                    "| Component variable | Immutable digest |", "| --- | --- |"])
        out.extend(f"| `{key}` | `{value}` |" for key, value in sorted(images.items()))
    if "test_totals" not in evidence:
        return "\n".join(out + ["", "Backend test evidence is unavailable for this revision.", ""])
    totals = evidence["test_totals"]
    out.extend(["", "## Backend tests", "",
                f"{totals['pass']} passed, {totals['fail']} failed, {totals['skip']} skipped and "
                f"{totals['duplicate']} duplicate top-level results. "
                f"{evidence['nonpassing_cases']} nonpassing results including subtests.", "",
                "Verified contention scenarios include " + ", ".join(evidence["verified_load_scenarios"]) + "."
                if evidence["verified_load_scenarios"] else "No contention scenarios verified.", "",
                f"{len(evidence['outboxes'])} outbox observations. "
                f"{len(evidence['unresolved_outboxes'])} observations have pending or dead entries.", "",
                "The accompanying JSON contains timings, package paths, outbox observations and individual test log hashes. "
                "The matrix status records the review at commit time. A passing test alone does not close a requirement."])
    for key, heading in (("journeys", "Process journeys"), ("requirements", "Requirement groups"),
                         ("legacy_v5", "Original Artisan V5.0 paragraphs")):
        out.extend(["", f"## {heading}", "",
                    "| ID | Matrix status | Evidence | Named checks |", "| --- | --- | --- | --- |"])
        for row in evidence.get(key, []):
            tests = [f"[{name}]({repo}/blob/{sha}/{item['source']}) ({item['result']})"
                     for name, item in row["tests"].items()]
            if row["source_check"]:
                check = row["source_check"]
                tests.append(f"[Staging configuration]({repo}/blob/{sha}/{check['source']}) ({check['result']})")
            result = "pass" if row["reviewed_evidence_passed"] else "unverified"
            out.append(f"| {row['id']} | {row['status_in_reviewed_matrix']} | {result} | {', '.join(tests) or 'missing'} |")
    return "\n".join(out) + "\n"


def collect(sha, folder, require_complete=False, profile="legacy"):
    if profile not in ("legacy", candidate.PROFILE):
        raise SystemExit("Unknown evidence profile")
    consolidated = profile == candidate.PROFILE
    if consolidated:
        folder = folder / profile
        require_complete = True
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
    layout = None
    if consolidated:
        evidence["profile"] = profile
        checked = {}
        for file in ("provider-evidence.py", "provider_candidate.py", CHECK.name):
            path = "scripts/ci/" + file
            blob = subprocess.check_output(["git", "show", f"{sha}:{path}"], cwd=CHECK.parents[2])
            if CHECK.with_name(file).read_bytes().replace(b"\r\n", b"\n") != blob:
                raise SystemExit("Candidate checker revision mismatch: " + file)
            checked[path] = hashlib.sha256(blob).hexdigest()
        evidence["checker_files_sha256"] = checked
    if gates["images"].get("conclusion") == "success":
        with tempfile.TemporaryDirectory() as tmp:
            github("run", "download", str(gates["images"]["id"]), "--repo", REPO,
                   "--name", "image-digests", "--dir", tmp)
            artifact = Path(tmp) / "image-digests.env"
            body = artifact.read_text(encoding="utf-8")
            if body.splitlines()[:1] != [f"# staging @ {sha}"]:
                raise SystemExit("Image manifest has a different staging commit")
            if consolidated:
                layout = validate_manifest(sha, artifact, True)
                evidence.update(layout)
            else:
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
    evidence["five_gates_passed"] = passed and (set(evidence.get("images", {})) == candidate.DIGESTS if consolidated
                                                else len(evidence.get("images", {})) == 12)
    if gates["backend"].get("conclusion") == "success" and (not consolidated or layout is not None):
        with tempfile.TemporaryDirectory() as tmp:
            github("run", "download", str(gates["backend"]["id"]), "--repo", REPO,
                   "--pattern", "backend-tests-*", "--dir", tmp)
            evidence.update(journey_results(sha, Path(tmp), evidence.get("staging_check"), layout))
        rows = evidence["requirements"] + evidence["journeys"] + evidence["legacy_v5"]
        evidence["unverified_checks"] = [r["id"] for r in rows if not r["reviewed_evidence_passed"]]
        evidence["incomplete_scope"] = [r["id"] for r in rows if r["status_in_reviewed_matrix"] != "DONE"]
        evidence["unresolved_outboxes"] = [o for o in evidence["outboxes"] if o["pending"] or o["dead"]]
        print(f'{len(evidence["unverified_checks"])} rows without complete check evidence, '
              f'{len(evidence["incomplete_scope"])} rows awaiting acceptance.')
        print("Named test results are supporting evidence. Review each journey against its acceptance criteria.")
    evidence["review_gaps"] = review_gaps(evidence)
    path = folder / f"{sha}.json"
    path.write_text(json.dumps(evidence, indent=2) + "\n", encoding="utf-8")
    summary = path.with_suffix(".md")
    summary.write_text(staging_report(evidence), encoding="utf-8", newline="\n")
    print(path)
    print(summary)
    for workflow, gate in gates.items():
        print(workflow, gate.get("conclusion") or gate["status"], gate.get("html_url", ""))
    if require_complete and evidence["review_gaps"]:
        print(f'{len(evidence["review_gaps"])} review gaps. See the evidence file.')
        return 2
    return 0 if evidence["five_gates_passed"] else 1


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("sha")
    parser.add_argument("output", type=Path)
    parser.add_argument("--require-complete", action="store_true",
                        help="Also fail on incomplete matrix rows, missing load tests, skipped tests or undrained outboxes.")
    parser.add_argument("--profile", choices=("legacy", candidate.PROFILE), default="legacy",
                        help="Property Operations always requires complete, revision-bound evidence.")
    args = parser.parse_args()
    try:
        raise SystemExit(collect(args.sha, args.output, args.require_complete, args.profile))
    except ValueError as exc:
        raise SystemExit(str(exc)) from exc
