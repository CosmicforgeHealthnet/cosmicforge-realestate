"""Match Go's full process test inventory with the selected runner's results."""
import collections
import json
from pathlib import Path
import re
import sys


def records(path):
    with Path(path).open(encoding="utf-8-sig") as src:
        for line in src:
            yield json.loads(line)


def verify(suite, pattern, inventory, results):
    if suite not in ("platform", "provider", "professional", "manager", "ownesto", "candidate"):
        raise ValueError("Unknown process suite")
    names = set(pattern.split("|")) if suite == "candidate" else None
    selector = re.compile(pattern)
    expected = set()
    for entry in inventory:
        name = entry.get("Output", "").strip()
        if re.fullmatch(r"(?:Test|Fuzz|Example)\w*", name):
            selected = name in names if names is not None else bool(selector.match(name)) == (suite != "platform")
            if selected:
                expected.add((entry["Package"], name))
    if not expected:
        raise ValueError("Empty process test selection")
    if names is not None and {name for _, name in expected} != names:
        raise ValueError("A named Property Operations process test is missing from inventory")
    passed = collections.Counter()
    for entry in results:
        name = entry.get("Test")
        action = entry["Action"]
        if action in ("skip", "fail") and name:
            raise ValueError(f"{action} in {entry['Package']}/{name}")
        if action == "pass" and name and "/" not in name:
            passed[entry["Package"], name] += 1
    if passed != collections.Counter(expected):
        missing = sorted(expected - passed.keys())
        extra = sorted(k for k, count in passed.items() if count != 1 or k not in expected)
        raise ValueError(f"Missing process tests {missing}, unexpected or repeated {extra}")
    print(f"{suite} passed {len(expected)} distinct top-level tests")


if __name__ == "__main__":
    suite, selection = sys.argv[1:3]
    output = "property-operations-candidate.jsonl" if suite == "candidate" else "test-results.jsonl"
    verify(suite, selection, records("test-inventory.jsonl"), records(output))
