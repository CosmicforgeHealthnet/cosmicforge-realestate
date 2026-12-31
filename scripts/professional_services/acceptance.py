#!/usr/bin/env python3
"""Acceptance evidence of Professional Services for one exact staging commit.

    acceptance.py <sha> <folder> [--wait <minutes>] [--record]

Reads the five push workflows, the test logs and the image digests of that
commit and judges every requirement line of the same commit by them. Writes
acceptance.json and acceptance.md to the folder and exits with an error when
anything is missing, failed or skipped. It changes no run. --record also writes
the results that documents.py reads. The checked-out files must be the commit's.
"""
import argparse
import hashlib
import io
import json
import pathlib
import re
import subprocess
import sys
import tempfile
import time
import zipfile

import results

ROOT = results.ROOT
DOCS = results.OUT.parent
REPO = "CosmicforgeHealthnet/cosmicforge-realestate"
GATES = ("backend", "contracts", "security", "images", "structure")
IMAGES = "ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/"
SERVICES = ("admin-service", "api-gateway", "marketplace-service", "media-document-service", "notification-service", "payment-service",
            "professional-services-service", "property-manager-service", "property-operations-service", "vendor-artisan-service", "verification-service")


def git(*args):
    return subprocess.check_output(["git", "-C", str(ROOT), *args], text=True).strip()


def api(path):
    for attempt in range(5):
        done = subprocess.run(["gh", "api", f"repos/{REPO}/{path}"], capture_output=True)
        if done.returncode == 0:
            return done.stdout
        time.sleep(5 * attempt + 5)
    sys.exit(f"GitHub did not answer {path}: {done.stderr.decode()[-300:]}")


def pages(path, key):
    out, page = [], 1
    while True:
        rows = json.loads(api(f"{path}{'&' if '?' in path else '?'}per_page=100&page={page}"))[key]
        out += rows
        if len(rows) < 100:
            return out
        page += 1


def gates(sha, minutes):
    """The latest run of each required workflow, once all of them ended."""
    end = time.time() + minutes * 60
    while True:
        runs = pages(f"actions/runs?branch=staging&event=push&head_sha={sha}", "workflow_runs")
        found = {}
        for name in GATES:
            same = [r for r in runs if r["path"] == f".github/workflows/{name}.yml" and r["head_sha"] == sha]
            if same:
                found[name] = max(same, key=lambda r: (r["run_number"], r["run_attempt"]))
        waiting = [n for n in GATES if n not in found or found[n]["status"] != "completed"]
        if not waiting or time.time() > end:
            return found, waiting
        print("waiting for", ", ".join(waiting), flush=True)
        time.sleep(60)


def fetch(run, wanted, folder):
    """Downloads the artifacts of one run and checks each against its digest.

    A repeated job adds another artifact of the same name; the newest one counts."""
    newest = {}
    for a in pages(f"actions/runs/{run}/artifacts", "artifacts"):
        if wanted(a["name"]) and a["id"] > newest.get(a["name"], {"id": 0})["id"]:
            newest[a["name"]] = a
    for a in newest.values():
        body = api(f"actions/artifacts/{a['id']}/zip")
        if a.get("digest") and a["digest"] != "sha256:" + hashlib.sha256(body).hexdigest():
            sys.exit(f"{a['name']} differs from its recorded digest")
        zipfile.ZipFile(io.BytesIO(body)).extractall(folder / a["name"])


def judge(sha, found, waiting):
    problems = [f"{n} has no finished run" for n in waiting]
    suites = {}
    evidence = {"repository": REPO, "commit": sha, "workflows": {}, "images": {}, "suites": {}, "logs_sha256": []}
    for name, run in found.items():
        jobs = pages(f"actions/runs/{run['id']}/jobs?filter=latest", "jobs")
        latest = {j["id"] for j in jobs}
        repeated = sorted({f"{name}: {j['name']}, attempt {j['run_attempt']}, {j['conclusion']}" for j in pages(f"actions/runs/{run['id']}/jobs?filter=all", "jobs")
                           if j["id"] not in latest and j["conclusion"] != "success"})
        bad = [f"{j['name']}: {j['conclusion']}" for j in jobs if j["conclusion"] != "success"]
        evidence["workflows"][name] = {"run": run["id"], "attempt": run["run_attempt"], "url": run["html_url"], "conclusion": run["conclusion"], "jobs": len(jobs), "repeated": repeated}
        if run["conclusion"] != "success" or bad:
            problems.append(f"{name} is {run['conclusion']} ({', '.join(bad)})")
    with tempfile.TemporaryDirectory() as tmp:
        tmp = pathlib.Path(tmp)
        if "images" in found:
            fetch(found["images"]["id"], lambda n: n == "image-digests", tmp)
            manifest = tmp / "image-digests/image-digests.env"
            body = manifest.read_text() if manifest.exists() else ""
            if body.splitlines()[:1] != [f"# staging @ {sha}"]:
                problems.append("the image digests are missing or name another commit")
            else:
                evidence["logs_sha256"].append({"digest": hashlib.sha256(manifest.read_bytes()).hexdigest(), "file": "image-digests.env"})
                for key, digest in re.findall(r"^([A-Z_]+)_DIGEST=(sha256:[0-9a-f]{64})$", body, re.M):
                    evidence["images"][key.lower().replace("_", "-")] = IMAGES + key.lower().replace("_", "-") + "@" + digest
        if sorted(evidence["images"]) != sorted(SERVICES):
            problems.append("the image digests do not name exactly the eleven components")
        if "backend" in found:
            fetch(found["backend"]["id"], lambda n: n.startswith("backend-tests-"), tmp)
            for log in sorted(tmp.glob("backend-tests-*/**/test-results.jsonl")):
                name, suite = log.relative_to(tmp).parts[0].removeprefix("backend-tests-"), {"totals": {}, "packages": {}, "tests": {}}
                results.read(log, suite)
                if name.isdigit() and suite["packages"]:  # a job of the module matrix
                    name = "/".join(min(suite["packages"]).split("/")[:2])
                evidence["logs_sha256"].append({"digest": hashlib.sha256(log.read_bytes()).hexdigest(), "file": name})
                suites[name] = suite
    for name, suite in sorted(suites.items()):
        evidence["suites"][name] = {"tests": sum(len(p) for p in suite["tests"].values()), "with_subtests": suite["totals"], "packages": len(suite["packages"])}
        if not suite["totals"].get("pass") or suite["totals"].get("fail") or suite["totals"].get("skip") or "fail" in suite["packages"].values():
            problems.append(f"suite {name} has failed, skipped or no tests")
    expected = {"shared/go", "gateway/api-gateway", "e2e-platform", "e2e-manager", "e2e-ownesto", "e2e-professional", "e2e-provider"} | {f"services/{s}" for s in SERVICES if s != "api-gateway"}
    problems += [f"suite {name} has no log" for name in sorted(expected - set(suites))]
    before, after = results.functions(results.BASE), results.functions(sha)
    evidence["inventory"] = {"reference": results.BASE, "before": len(before), "after": len(after), "removed": sorted(before - after)}
    problems += [f"{t} is no longer tested" for t in evidence["inventory"]["removed"]]
    evidence["migration_heads"] = {s: max(p.name for p in (ROOT / "services" / s / "migrations").glob("*.sql")) for s in SERVICES if (ROOT / "services" / s / "migrations").exists()}
    clean, lines = not problems, []
    for row in json.loads((DOCS / "REQUIREMENTS_TRACEABILITY.json").read_text())["requirements"]:
        ran = {}
        for t in row["tests"]:
            where = {str(pathlib.PurePosixPath(at).parent) for at in t["at"]}
            seen = [r[0] for s in suites.values() for package, r in s["tests"].get(t["name"], {}).items() if package in where]
            ran[t["name"]] = "missing" if not seen else "pass" if set(seen) == {"pass"} else "fail"
        ok = bool(ran) and set(ran.values()) == {"pass"} and row["status"] != "INTERNAL_BLOCKER_REMAINS" and (clean or not row.get("workflows"))
        if not ok:
            problems.append(f"{row['id']} is not proven by the logs of this commit: {ran}")
        equivalent = row["status"] == "EQUIVALENT_IMPLEMENTATION_VERIFIED"
        lines.append({"id": row["id"], "status": "INTERNAL_BLOCKER_REMAINS" if not ok else row["status"] if equivalent else "PASS_VERIFIED", "external": row["external"], "tests": ran})
    evidence["requirements"] = lines
    evidence["problems"] = problems
    evidence["verdict"] = "INTERNAL_BLOCKER_REMAINS" if problems else "INTERNAL_ENGINEERING_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING"
    return evidence, suites


def report(e):
    status = {}
    for r in e["requirements"]:
        status[r["status"]] = status.get(r["status"], 0) + 1
    text = ["# Professional Services acceptance", "", f"**{e['verdict']}**", "", f"Staging commit `{e['commit']}`. Nothing was deployed and no external provider was activated.", "",
            "| Workflow | Run | Attempt | Jobs | Result |", "|---|---|---:|---:|---|"]
    text += [f"| {n} | [{w['run']}]({w['url']}) | {w['attempt']} | {w['jobs']} | {w['conclusion']} |" for n, w in e["workflows"].items()]
    again = [x for w in e["workflows"].values() for x in w["repeated"]]
    text += ["", "Repeated after a failure on this commit: " + ("; ".join(again) if again else "none") + "."]
    text += ["", "| Suite | Top-level tests | Passed, with subtests | Failed | Skipped |", "|---|---:|---:|---:|---:|"]
    text += [f"| {n} | {s['tests']} | {s['with_subtests'].get('pass', 0)} | {s['with_subtests'].get('fail', 0)} | {s['with_subtests'].get('skip', 0)} |" for n, s in e["suites"].items()]
    i = e["inventory"]
    text += ["", f"Test functions: {i['before']} at the reference commit, {i['after']} now, {len(i['removed'])} removed.", "", "| Image |", "|---|", *[f"| `{v}` |" for _, v in sorted(e["images"].items())],
             "", "| Migration head | |", "|---|---|", *[f"| {k} | {v} |" for k, v in e["migration_heads"].items()], "", "| Requirement status | Lines |", "|---|---:|", *[f"| {k} | {v} |" for k, v in sorted(status.items())],
             "", "| Journey | Status | Tests |", "|---|---|---|"]
    text += [f"| {r['id']} | {r['status']} | {', '.join(f'{t} ({a})' for t, a in r['tests'].items())} |" for r in e["requirements"] if r["id"].startswith("PS-J")]
    text += ["", "## Problems", "", *([f"- {p}" for p in e["problems"]] or ["None."]), ""]
    return "\n".join(text)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("sha")
    p.add_argument("folder", type=pathlib.Path)
    p.add_argument("--wait", type=int, default=0)
    p.add_argument("--record", action="store_true")
    a = p.parse_args()
    if not re.fullmatch("[0-9a-f]{40}", a.sha) or git("rev-parse", "HEAD") != a.sha or git("status", "--porcelain"):
        sys.exit("Check out exactly that commit first")
    evidence, suites = judge(a.sha, *gates(a.sha, a.wait))
    a.folder.mkdir(parents=True, exist_ok=True)
    (a.folder / "acceptance.json").write_text(json.dumps(evidence, indent=1, ensure_ascii=False) + "\n")
    (a.folder / "acceptance.md").write_text(report(evidence))
    if a.record:
        results.OUT.write_text(json.dumps({"commit": a.sha, "inventory": evidence["inventory"], "suites": suites}, indent=1, sort_keys=True) + "\n")
        keep = {k: evidence[k] for k in ("commit", "verdict", "problems", "workflows", "images", "suites", "inventory", "migration_heads", "logs_sha256")}
        (DOCS / "ci-results.json").write_text(json.dumps(keep, indent=1, ensure_ascii=False) + "\n")
    print(evidence["verdict"], *evidence["problems"], sep="\n")
    sys.exit(bool(evidence["problems"]))


if __name__ == "__main__":
    main()
