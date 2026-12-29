"""Checks the monitoring files against the code and the stack.

Every alert watches something that is really measured, has an entry in the guide,
and every service of the stack is probed. With promtool and amtool in PATH their own
checks and the rule tests run too; --tools fails when they are missing.

    python3 scripts/monitoring/check.py [--tools]
"""
import json
import pathlib
import re
import shutil
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parents[2]
HOME = ROOT / "infrastructure/monitoring"
RULES = HOME / "rules/platform.yml"
problems = []


def need(ok, text):
    if not ok:
        problems.append(text)


def words(expression):
    """The values that a label matcher may name."""
    return [w for w in re.split(r"[|]", expression) if re.fullmatch(r"\w+", w)]


rules = RULES.read_text(encoding="utf-8")
guide = (ROOT / "docs/deployment/monitoring.md").read_text(encoding="utf-8")
board = json.loads((HOME / "grafana/platform.json").read_text(encoding="utf-8"))
queries = [t["expr"] for p in board["panels"] for t in p.get("targets", [])]

# What the services measure: 'family','kind','STATE' in their Go sources.
measured = {}
for path in [*ROOT.glob("services/*/internal/**/measures.go"), ROOT / "shared/go/vitals/vitals.go"]:
    for family, kind, state in re.findall(r"SELECT '(\w+)','(\w+)',('\w+'|\w+)", path.read_text(encoding="utf-8")):
        measured.setdefault((family, kind), set()).add(state)
kinds = {}
for family, kind in measured:
    kinds.setdefault(family, set()).add(kind)

watched = set()
for text in [rules, *queries]:
    for selector in re.findall(r"cf_observation\{([^}]*)\}", text):
        labels = dict((k, (op, v)) for k, op, v in re.findall(r'(\w+)(=~|!=|=)"([^"]*)"', selector))
        family = labels.get("family", ("", ""))[1]
        need(family in kinds, f"nothing measures the family {family!r}")
        op, kind = labels.get("kind", ("", ""))
        for name in words(kind) if op == "=~" else [kind]:
            need(name in kinds.get(family, ()), f"nothing measures {family}/{name}")
            if text is rules:
                watched.add((family, name))
        op, state = labels.get("state", ("", ""))
        if op == "=" and kind:
            states = measured.get((family, kind), set())
            need(f"'{state}'" in states or any("'" not in s for s in states), f"{family}/{kind} never has the state {state}")
quiet = {("database", "deadlocks_total"), ("database", "size_bytes"), ("events", "outbox_waiting"), ("files", "waiting_scan"), ("verification", "reviews_open")}
for family, kind in sorted(set(measured) - watched - quiet):
    problems.append(f"no alert watches {family}/{kind}")

names = re.findall(r"- alert: (\w+)", rules)
need(len(names) == len(set(names)), "an alert has two definitions")
for name in names:
    need(f"#### {name}\n" in guide, f"{name} has no entry in docs/deployment/monitoring.md")
    need(f"docs/deployment/monitoring.md#{name.lower()}\n" in rules, f"{name} does not link to its entry")
for name in re.findall(r"^#### (\w+)$", guide, re.M):
    need(name in names, f"the guide explains {name}, which does not exist")

stack = (ROOT / "infrastructure/docker/staging/docker-compose.yml").read_text(encoding="utf-8")
prometheus = (HOME / "prometheus.yml").read_text(encoding="utf-8")
for name in re.findall(r"^  ([a-z-]+-(?:api|worker)|api-gateway):$", stack, re.M):
    port = 8081 if name.endswith("-worker") else 8080
    need(f"http://{name}:{port}/ready" in prometheus, f"{name} is not probed")
databases = {"property-operations", "owner", "business"}
databases |= {re.sub("-api$", "", n) for n in re.findall(r"^  ([a-z-]+-api):$", stack, re.M)}
need(f"(cf_observation_available)) < {len(databases)}'" in rules, f"DatabaseUnwatched does not expect {len(databases)} databases")

tools = {t: shutil.which(t) for t in ("promtool", "amtool")}
if "--tools" in sys.argv[1:]:
    for tool, found in tools.items():
        need(found, f"{tool} is not installed")
commands = []
if tools["promtool"]:
    extra = ROOT / "infrastructure/observability/professional-services.rules.yml"
    commands += [["promtool", "check", "rules", RULES, extra], ["promtool", "check", "config", "--syntax-only", HOME / "prometheus.yml"],
                 ["promtool", "test", "rules", HOME / "tests/platform.yml"]]
    commands += [["promtool", "promql", "--experimental", "format", q] for q in queries]
if tools["amtool"]:
    commands.append(["amtool", "check-config", HOME / "alertmanager.yml"])
for command in commands:
    done = subprocess.run([str(c) for c in command], capture_output=True, text=True)
    need(done.returncode == 0, f"{' '.join(str(c) for c in command[:4])}: {done.stdout}{done.stderr}".strip())

if problems:
    raise SystemExit("\n".join(problems))
print(f"{len(names)} alerts and {len(queries)} queries match the services; {len(commands)} tool checks passed")
