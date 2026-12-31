"""Origin files that changed when passwords and separate company sign-ins ended.

A person now signs in once, with a one-time code. Both port checks compare every
other retained file with its pinned source. Files listed here were rewritten or
removed for that decision and are covered by the origins' own tests instead.
"""

REWRITTEN = {
    "owner": {
        "internal/apidoc/apidoc.go", "internal/authz/authz.go", "internal/authz/authz_test.go", "internal/authz/rules.go",
        "internal/config/config.go", "internal/config/config_test.go", "internal/http/auth_handlers.go",
        "internal/http/me_handlers.go", "internal/repositories/db/accounts.sql.go", "internal/repositories/db/models.go",
        "internal/usecases/accounts.go", "internal/usecases/challenges.go", "internal/usecases/mfa.go",
        "internal/usecases/service.go", "tests/integration/harness_test.go", "tests/integration/mfa_test.go",
    },
    "business": {
        "internal/app/identity.go", "internal/auth/http.go", "internal/auth/runtime.go", "internal/auth/service.go", "internal/http/staff_invitations.go",
        "internal/repositories/db/auth.sql.go", "internal/repositories/db/models.go",
        "tests/integration/auth_test.go", "tests/integration/business_http_harness_test.go",
    },
}
REMOVED = {
    "owner": {"internal/usecases/password.go"},
    "business": {"internal/auth/mfa.go", "internal/auth/mfa_delivery.go", "internal/auth/password.go"},
}
ADDED = {
    "owner": {"internal/usecases/company_link.go", "migrations/00042_passwordless.sql",
              "internal/usecases/account_recovery.go", "migrations/00043_account_recovery.sql",
              "migrations/00044_account_changes.sql", "internal/usecases/verification_subjects.go", "migrations/00045_market_desk.sql",
              "internal/usecases/purchase.go", "internal/usecases/buildings.go", "codes.go",
              "checkout.go", "internal/usecases/customer_checkout.go", "internal/authz/standing_test.go", "internal/integrations/payment/customer_checkout.go",
              "internal/integrations/verification/attest.go", "migrations/00046_customer_collections.sql"},
    "business": {"internal/auth/factor.go", "migrations/00059_one_identity.sql",
                 "internal/http/platform_administration.go", "migrations/00060_platform_holds.sql", "tests/integration/platform_hold_test.go",
                 "internal/workers/verification_subjects.go", "migrations/00061_market_offers.sql", "internal/http/market_offers.go", "internal/http/market_offer_media.go", "internal/integrations/media/share.go",
                 "internal/http/market_desk.go", "internal/http/market_reviews.go", "internal/http/purchases.go", "internal/http/buildings.go", "tests/integration/market_desk_test.go",
                 "migrations/00062_stay_desk.sql", "internal/http/stay_desk.go", "internal/http/listing_place.go", "tests/integration/stay_desk_test.go",
                 "customer_bills.go", "internal/http/customer_bills.go", "internal/integrations/payment/customer_bill.go",
                 "internal/integrations/verification/attest.go", "migrations/00063_customer_collections.sql"},
}
