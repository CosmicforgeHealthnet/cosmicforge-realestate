"""Apply only the reviewed manager changes to the retained Owner and Business sources.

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
REPAIR_REVIEW = "62c695af7794c1be5cdb7ba90e17c70d41af33ec"
STAY_REVIEW = "d9f04be74db8ec23c3d46c6eb2e34286faf318f7"
PAGED_RECORDS = "48649827e753c7b8c4a903cb00cd4a347dfae11b"
HOTEL_SERVICE = "230a7fe28036f266de63063862c43b94586d268b"
SURVEY_REVISION = "63acf086ac33edc1cd7b0084c41c0ed24510184c"
SCOPED_QUOTES = "3cfd2ad448b04d342fd200a7dbc00bbf1bfd2785"
OBLIGATION_VIEWS = "6113c2a13ee33e83d9cdf43456320c117549f0ea"
DEPARTURE = "7489b5646e4da5fe502ab5e2bd4d718a525b5f2c"
SCREENING = "46dd56fc4f010e31b48be8a08e5a576e09f9b145"
PUBLISH = "9d2ed3662ea663e849942240a8c4f74b2b604a87"
SALE_ADVICE = "13647c87bc386ff623fe8ffff61b62c7a2763175"
CONTROLS = "258536a9ca415e581235c206fbcc71350894389d"
BUDGETS = "16dc1cbfb9f5309f4f2612f981f16f3261d7183f"
PROFESSIONAL_PRINCIPAL = "1299d6b2021814cd25c03e4d802a05337d3a53d5"
ENDED_TERM = "177fcbc99c8af4ce0b53ad3ee2a0d4f89605c5ea"
LAND = "eadb17f0ab82a0c7a0971731049b3d4e5b850fb8"
CHANGES = {
    # Nobody signs an agreement whose term is over.
    "internal/usecases/manager_agreements.go": (ENDED_TERM,),
    "internal/http/professional_client.go": (PROFESSIONAL_PRINCIPAL,),
    "internal/usecases/professional_client.go": (PROFESSIONAL_PRINCIPAL,),
    # CapShortletBookings, seven projected fields and a 100-row maximum.
    "internal/http/routes_listing.go": (STAYS, BUDGETS, CONTROLS, SALE_ADVICE, DEPARTURE, PAGED_RECORDS),
    "internal/usecases/managed_lists.go": (STAYS, VISITS, BUDGETS, CONTROLS, SALE_ADVICE, DEPARTURE, REPAIR_REVIEW, PAGED_RECORDS, SURVEY_REVISION, OBLIGATION_VIEWS),
    # Manager-only access and policy projections, stale versions and redacted receipts.
    "tests/integration/shortlet_test.go": (CONTROLS,),
    "tests/integration/maintenance_payers_test.go": (CONTROLS,),
    # Manager advice cannot move sale stages or decide an offer.
    "tests/integration/sale_test.go": (SALE_ADVICE,),
    # Bind the reviewed provider, quote, amount, currency and mandate on assignment.
    "internal/usecases/field_records.go": (QUOTES, TARGETS, VISITS),
    "internal/usecases/manager_commands.go": (QUOTES, TARGETS, EXPIRY, BUDGETS, CONTROLS, SALE_ADVICE, PUBLISH, SCREENING, DEPARTURE, REPAIR_REVIEW, STAY_REVIEW),
    "tests/integration/manager_limits_test.go": (QUOTES,),
    # Sale visits require an open data room and a scoped, expiring grant.
    "internal/usecases/professionals.go": (VISITS,),
    "tests/integration/maintenance_test.go": (VISITS,),
    # Delegated budget visibility, exact amounts and expiry checks.
    "tests/integration/tenancy_test.go": (BUDGETS,),
    # Separate mandates cannot be used interchangeably on the same account.
    "tests/integration/delegated_commands_test.go": (TARGETS, EXPIRY, PUBLISH),
}


HOTEL = "bd17d39cbb67fb03420605ff73705479e042dfb0"
PROFESSIONAL_AGENCY = "a4e1ad0ca015d6aeb7a954ccae672565d80bcbe3"
BUSINESS_CHANGES = {
    # Activated land keeps its checked authority, as a property does.
    "internal/http/inventory_changes.go": (LAND,),
    "internal/http/operational_domains_hooks.go": (PROFESSIONAL_AGENCY,),
    "internal/http/professional_client.go": (PROFESSIONAL_PRINCIPAL, PROFESSIONAL_AGENCY),
    "internal/http/commercial_manager_commands.go": (SCREENING, DEPARTURE),
    "internal/http/commercial_manager_letting.go": (SCREENING,),
    "tests/integration/market_desk_test.go": (SCREENING, DEPARTURE, LAND),
    # Assignment options use active reservations and actionable inspected rooms.
    "internal/http/commercial_manager_records.go": (HOTEL, PAGED_RECORDS, HOTEL_SERVICE, SCOPED_QUOTES, OBLIGATION_VIEWS),
    "tests/integration/pms_test.go": (HOTEL,),
}


def apply(path, expected, origin="owner"):
    changes = {"owner": CHANGES, "business": BUSINESS_CHANGES}[origin]

    def blob(ref):
        name = f"{ref}:services/property-operations-service/origins/{origin}/{path}"
        return subprocess.check_output(["git", "cat-file", "blob", name], cwd=ROOT).replace(b"\r\n", b"\n")

    for commit in changes.get(path, ()):
        if expected != blob(commit + "^"):
            raise ValueError(f"review the preimage for {path} before applying {commit}")
        expected = blob(commit)
    return expected
