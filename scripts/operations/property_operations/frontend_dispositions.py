"""Plan owner integrations against current gateway boundaries without claiming coverage."""
import csv
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
INDEX = ROOT / "docs/implementation/property-operations-consolidation/screen-api-permission-index.csv"
SOURCE = "services/property-operations-service/origins/"
HANDOFF = "docs/implementation/property-operations-consolidation/frontend-handoff.md"
PROFESSIONAL = "docs/implementation/professional-services/FRONTEND_HANDOFF.md"
with INDEX.open(encoding="utf-8-sig", newline="") as stream:
    GROUPS = {(row["method"], row["legacy_path"]): row for row in csv.DictReader(stream)}

OTHER = "operation belonging exclusively to another actor"
RETIRED = "retired operation"
ALIAS = "compatibility alias"
BLOCKED = "blocked by an actual documented dependency"


def exclude(disposition, actor, permission, reason):
    return dict(disposition=disposition, actor=actor, permission=permission, integration_status="excluded",
                exclusion_reason=reason)


def required(actor, workspace, permission, journey, background=False):
    return dict(disposition="required background integration" if background else "required user-facing integration",
                actor=actor, workspace=workspace, permission=permission, journey=journey,
                integration_status="integration and test evidence required")


def classify(contract, method, path, operation, declared):
    step = " + step-up" if operation.get("x-step-up") is True else ""
    security = operation.get("security", [])
    feature = path.split("/", 4)[-1]
    description = operation.get("description", "")
    if contract == "api-gateway":
        return exclude(OTHER, "Platform operator", "Infrastructure probe",
                       f"{path} reports gateway process health, readiness or build metadata. See api-gateway.yaml for the operational probe contract.")
    if contract in {"business-operations", "professional-services"} and "/partner/v1/" in path:
        return exclude(OTHER, "Integration partner", str(security),
                       f"{contract}.yaml specifies a partner credential for {path}. No account bearer is accepted.")
    if contract == "professional-services" and feature.startswith("client-access/"):
        return exclude(OTHER, "Private-link client", "Client link token",
                       f"{PROFESSIONAL} assigns client-access to private-link clients. Signed-in owners use workspace routes.")
    if contract == "professional-services" and feature in {"protected-reports", "protected-reports/follow", "reports/verify"}:
        permission = {"protected-reports": "Anonymous submission", "protected-reports/follow": "Private report receipt",
                      "reports/verify": "Report reference and digest"}[feature]
        return required("Report holder or public reporter", "Public", permission, "Professional safety / " + feature)
    if contract == "individual-owner":
        if feature in {"auth/forgot-password", "auth/reset-password", "auth/password/reset", "auth/password/forgot", "me/password"}:
            return exclude(RETIRED, "Individual owner", "Unavailable", SOURCE+"owner/internal/http/router.go routes to passwordGone (410).")
        if feature.startswith("auth/oauth/"):
            return exclude(BLOCKED, "Individual owner", "No activated OAuth provider",
                           SOURCE+"owner/internal/http/auth_handlers.go returns an empty provider list or OAUTH_PROVIDER_UNAVAILABLE.")
        if feature in {"sessions", "sessions/{session_id}", "account/closure", "auth/mfa/enrol"}:
            return exclude(ALIAS, "Individual owner", "OwnerBearer", SOURCE+"owner/internal/http/router.go maps this to the same /me handler.")
        if feature in {"auth/login", "auth/register", "auth/otp/request", "auth/otp/verify", "auth/mfa/send", "auth/mfa/verify", "auth/refresh", "auth/logout", "auth/step-up", "auth/step-up/challenge"}:
            return exclude(ALIAS, "Individual owner", "Origin sign-in compatibility",
                           f"{HANDOFF} requires canonical account entry. The owner handler in owner/internal/http/router.go is for origin clients.")
    if contract == "business-operations":
        if feature in {"auth/login","auth/register","auth/password/change","auth/mfa","auth/mfa/enrol","auth/mfa/confirm","auth/mfa/challenge","auth/mfa/verify"}:
            return exclude(RETIRED, "Company member", "Unavailable", SOURCE+"business/internal/auth/http.go routes to moved (410 ONE_SIGN_IN).")
        if feature == "staff/invitations/accept":
            return exclude(ALIAS, "Invited employee", "Signed-in invitation recipient",
                           SOURCE+"business/internal/http/staff_invitations.go redirects the public flow to canonical /auth/invitations/accept (410).")
    if contract in {"individual-owner", "individual-owner-domain", "business-operations", "property-operations-professional-services"} and path.startswith(("/api/v1/business/", "/api/v1/owner/")):
        company = path.startswith("/api/v1/business/")
        who, area = ("Authorised company member", "Business") if company else ("Individual owner", "Personal")
        source = GROUPS.get((method, path), {})
        permission = operation.get("x-permission") or source.get("origin_authorization_review") or description
        canonical = "/api/v1/property-operations/" + ("business/" if company else "personal/") + feature
        # The canonical professional client API explicitly wraps both origins.
        # A coincidentally similar property path does not imply matching identifier semantics.
        if contract == "property-operations-professional-services" and (method, canonical) in declared:
            return dict(exclude(ALIAS, who, permission, f"Use {method} {canonical} with canonical property references per {HANDOFF} section 5."), workspace=area)
        return required(who, area, permission + step, source.get("screen_group", "Professional services") + " / " + feature)
    if contract in {"property-operations.v1", "property-operations-professional-services"}:
        if feature == "me/ownesto-id" or feature.partition("/")[0] in {"account-links", "link-requests"}:
            permission = "Canonical account session"
            if feature.endswith(("/approve", "/restore")):
                permission += " + recent identity confirmation"
            if feature.endswith("/approve"):
                permission += " + matching consent hash"
            return required("Property Operations account", "Account", permission, "Linked accounts / " + feature)
        if feature == "property-claims" or feature.startswith("property-claims/"):
            if method == "GET":
                permission = "Canonical account / " + ("current Marketplace acquisitions.read link" if feature.endswith("/candidates") else "own claims only")
                return required("Purchaser", "Account", permission, "Receive a purchase / " + feature)
            if feature.endswith("/withdraw"):
                return required("Claimant", "Account", "Own claim, current version and a state allowing withdrawal",
                                "Withdraw a purchase claim / " + feature)
            return required("Personal owner or company representative", "Verified purchase workspace",
                            "Canonical session, verified party and matching legal purchaser, current claim version for changes",
                            "Receive a purchase / " + feature)
        if feature.startswith("workspaces/{id}/sold-claims"):
            return required("Seller", "Verified selling workspace",
                            "Canonical session, WorkspaceScope and original seller account or organisation",
                            "Review buyer claims / " + feature)
        # holderSpeaks and mountHolderRelations in internal/app/customer_relations.go
        # resolve the property before checking a company member's grant.
        if feature.startswith(("workspaces/{id}/conversations", "workspaces/{id}/customer-reviews")):
            conversation = feature.startswith("workspaces/{id}/conversations")
            grant = ("support" if conversation else "reviews") + (":read" if method == "GET" else ":write")
            task = "Customer conversations" if conversation else "Customer reviews"
            return required("Property holder or authorised company member", "Verified holder workspace",
                            f"WorkspaceScope, holder of this property and company {grant} for that property when applicable",
                            task + " / " + feature)
        if feature.startswith("workspaces/{id}/works-permissions"):
            return required("Property holder", "Verified holder workspace",
                            "WorkspaceScope, matching holder account or organisation per mountWorksPermissions and projects.Holder",
                            "Tenant works permission / " + feature)
        if feature.startswith("workspaces/{id}/occupancy-changes"):
            return required("Property holder", "Verified holder workspace",
                            "WorkspaceScope, matching holder account or organisation per mountOccupancy and projects.Holder",
                            "Who lives in a rented place / " + feature)
        if feature.startswith(("auth/", "workspaces/")):
            return required("Property Operations account", "Account", "Canonical session and requested membership where applicable",
                            "Account access / " + feature, feature.endswith("/origins"))
        if "/" not in feature:
            raise ValueError(f"Review new canonical account route {method} {path}")
        company = feature.startswith("business/")
        who, area = ("Authorised company member", "Business") if company else ("Individual owner", "Personal")
        legacy = "/api/v1/" + ("business/" if company else "owner/") + feature.split("/",1)[1]
        source = GROUPS.get((method, legacy), {})
        permission = source.get("origin_authorization_review") or description
        return required(who, area, "Current workspace grant / " + permission, area + " / " + feature.split("/",1)[1])
    if contract in {"notifications", "media", "verification", "payments"}:
        context = {"notifications":"Notification settings", "media":"Document access", "verification":"Verification tracking", "payments":"Financial operations"}[contract]
        return required("Authorised record participant", "Authorised origin", description or "Signed actor and resource ownership",
                        context + " / " + feature, contract in {"notifications","media"})
    if contract == "marketplace" and not security:
        source = "services/marketplace-service/internal/market/customer_routes.go"
        if feature in {"account-appeals", "privacy/notices"}:
            purpose = "appeal a closed or restricted Marketplace account" if feature == "account-appeals" else "explain processing by Marketplace"
            return exclude(OTHER, "Marketplace customer", "Public Marketplace customer account route",
                           f"{source} assigns {path} to customer privacy to {purpose}. Property Operations accounts are independent.")
        if feature == "safety-shares/open":
            return required("Trusted visit recipient", "Public", "Visit token only, omit all account credentials",
                            "Marketplace visit safety / open shared visit")
        if feature in {"finance/products", "insurance/products", "partner-products/illustrations"}:
            return required("Public visitor", "Public", "Public partner information, omit all account credentials",
                            "Marketplace partner research / " + feature)
        if feature in {"trust-shares/open", "trust-shares/document", "references/open", "references/answer", "property-comparisons/shared"}:
            actor = "Invited referee" if feature.startswith("references/") else "Share recipient"
            return required(actor, "Public", "Recipient link only, no owner or company bearer",
                            "Marketplace shared information / " + feature)
        if feature == "areas/indicators" or feature.startswith("properties/"):
            return required("Public visitor", "Public", "Public discovery, omit account credentials",
                            "Marketplace property and area research / " + feature)
    if contract in {"marketplace", "property-manager", "professional-services"} and not security:
        if feature.startswith(("catalogue", "directory", "listings", "managers", "artisans", "professional-services/")):
            return required("Public visitor", "Public", "Public catalogue, omit all account credentials",
                            "Discovery / " + feature)
    return {}
