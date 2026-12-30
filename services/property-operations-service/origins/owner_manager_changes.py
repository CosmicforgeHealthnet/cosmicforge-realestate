"""Apply only the reviewed manager changes to the retained Owner source.

The preimage must still agree byte for byte with the previous port transforms.
The postimage comes from immutable staging history, never from the working tree.
"""
from pathlib import Path
import subprocess

ROOT = Path(__file__).resolve().parents[3]
STAYS = "cc7d04d935a7f468e59209ed2a7accb6bcb20630"
QUOTES = "2190fa395490440a60d54af29e10e7ec3ea091ae"
TARGETS = "87093147257b9e4df8388c3cfdbf5233061a0d30"
VISITS = "d587980c81e6265ced1436c0a9a050cf7652ed46"
EXPIRY = "bec4556991e1fa6fc44a3114d9bad3e9293f55d8"
CHANGES = {
    # CapShortletBookings, seven projected fields and a 100-row maximum.
    "internal/http/routes_listing.go": (STAYS,),
    "internal/usecases/managed_lists.go": (STAYS, VISITS),
    # Bind the reviewed provider, quote, amount, currency and mandate on assignment.
    "internal/usecases/field_records.go": (QUOTES, TARGETS, VISITS),
    "internal/usecases/manager_commands.go": (QUOTES, TARGETS, EXPIRY),
    "tests/integration/manager_limits_test.go": (QUOTES,),
    # Sale visits require an open data room and a scoped, expiring grant.
    "internal/usecases/professionals.go": (VISITS,),
    "tests/integration/maintenance_test.go": (VISITS,),
    # Separate mandates cannot be used interchangeably on the same account.
    "tests/integration/delegated_commands_test.go": (TARGETS, EXPIRY),
}


def apply(path, expected):
    def blob(ref):
        name = f"{ref}:services/property-operations-service/origins/owner/{path}"
        return subprocess.check_output(["git", "cat-file", "blob", name], cwd=ROOT).replace(b"\r\n", b"\n")

    for commit in CHANGES.get(path, ()):
        if expected != blob(commit + "^"):
            raise ValueError(f"review the preimage for {path} before applying {commit}")
        expected = blob(commit)
    return expected
