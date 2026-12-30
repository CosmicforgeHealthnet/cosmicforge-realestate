"""Apply only the reviewed manager changes to the retained Owner source.

The preimage must still agree byte for byte with the previous port transforms.
The postimage comes from immutable staging history, never from the working tree.
"""
from pathlib import Path
import subprocess

ROOT = Path(__file__).resolve().parents[3]
STAYS = "cc7d04d935a7f468e59209ed2a7accb6bcb20630"
QUOTES = "2190fa395490440a60d54af29e10e7ec3ea091ae"
CHANGES = {
    # CapShortletBookings, seven projected fields and a 100-row maximum.
    "internal/http/routes_listing.go": STAYS,
    "internal/usecases/managed_lists.go": STAYS,
    # Bind the reviewed provider, quote, amount, currency and mandate on assignment.
    "internal/usecases/field_records.go": QUOTES,
    "internal/usecases/manager_commands.go": QUOTES,
    "tests/integration/manager_limits_test.go": QUOTES,
}


def apply(path, expected):
    commit = CHANGES.get(path)
    if not commit:
        return expected

    def blob(ref):
        name = f"{ref}:services/property-operations-service/origins/owner/{path}"
        return subprocess.check_output(["git", "cat-file", "blob", name], cwd=ROOT).replace(b"\r\n", b"\n")

    if expected != blob(commit + "^"):
        raise ValueError(f"review the preimage for {path} before applying {commit}")
    return blob(commit)
