"""Finds Go tests and the source each one runs, helpers of its package included."""
import collections
import functools
import pathlib
import re
import subprocess

ROOT = pathlib.Path(__file__).resolve().parents[2]
DECLARED = re.compile(r"^func (?:\(\w+ \*?\w+(?:\[\w+\])?\) )?(\w+)(?:\[[^\]\n]*\])?\((?:[^\n]*\}$|.*?^\}$)", re.M | re.S)


@functools.cache
def _functions():
    """directory -> name -> [(file, line, source)]"""
    out = collections.defaultdict(lambda: collections.defaultdict(list))
    files = subprocess.check_output(["git", "-C", str(ROOT), "ls-files", "-co", "--exclude-standard", "*_test.go"], text=True).split()
    for name in sorted(files):
        text = (ROOT / name).read_text()
        for m in DECLARED.finditer(text):
            out[str(pathlib.Path(name).parent)][m[1]].append((name, text.count("\n", 0, m.start()) + 1, m[0]))
    return out


def places(test):
    """Every place that declares the test."""
    return [f for names in _functions().values() for f in names.get(test, [])]


@functools.cache
def source(test):
    """The source of the test and of every helper it reaches."""
    text = []
    for names in _functions().values():
        if test not in names:
            continue
        seen, todo = set(), [test]
        while todo:
            name = todo.pop()
            if name in seen:
                continue
            seen.add(name)
            for _, _, body in names[name]:
                text.append(body)
                todo += [w for w in set(re.findall(r"\w+(?=\()", body)) if w in names and not w.startswith("Test")]
    return "\n".join(text)
