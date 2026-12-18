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
    if suite not in ("platform", "provider"):
        raise ValueError("Unknown process suite")
    selector = re.compile(pattern)
    expected = set()
    for entry in inventory:
        name = entry.get("Output", "").strip()
        if re.fullmatch(r"(?:Test|Fuzz|Example)\w*", name):
            if bool(selector.match(name)) == (suite == "provider"):
                expected.add((entry["Package"], name))
    if not expected:
        raise ValueError("Empty process test selection")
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
    verify(sys.argv[1], sys.argv[2], records("test-inventory.jsonl"), records("test-results.jsonl"))
