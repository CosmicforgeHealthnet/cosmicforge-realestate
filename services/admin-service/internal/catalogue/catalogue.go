// Package catalogue is the one list of what platform administration can see
// and do. Routes, permission checks, the API contract and any later connection
// to a central administration are all built from it, so nothing can be reached
// that is not written down here.
//
// Every record belongs to the service that keeps it. An entry names that
// service's own documented endpoint; admin-service never touches its data.
package catalogue

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Actions on records.
const (
	Read = "READ"
	Act  = "ACTION"
)

// Capability is one administrative operation.
type Capability struct {
	// ID is stable: it is stored with every decision and used by integrations.
	ID         string `json:"id"`
	Module     string `json:"module"`
	Title      string `json:"title"`
	Kind       string `json:"kind"`
	Permission string `json:"permission"`
	// Service owns the record; Target is its endpoint. A path parameter of
	// Path fills the parameter of the same name in Target.
	Service platform.Service `json:"service"`
	Method  string           `json:"method"`
	Path    string           `json:"path"`
	Target  string           `json:"target"`
	// TwoPeople marks a money movement that a second person has to approve:
	// the call proposes it and an approver, never the proposer, lets it run.
	TwoPeople bool `json:"two_people"`
	// NoBody marks an action whose endpoint takes no body.
	NoBody bool `json:"no_body"`
}

// View is one read-only list a service offers through shared/go/oversight.
type View struct {
	Service    platform.Service `json:"service"`
	Name       string           `json:"name"`
	Module     string           `json:"module"`
	Permission string           `json:"permission"`
}

const (
	owners       = platform.IndividualOwnerService
	companies    = platform.BusinessOperationsService
	property     = platform.PropertyOperationsService
	marketplace  = platform.MarketplaceService
	providers    = platform.ArtisanService
	managers     = platform.PropertyManagerService
	professional = platform.ProfessionalServicesService
	payments     = platform.PaymentService
	verification = platform.VerificationService
	media        = platform.MediaDocumentService
	notices      = platform.NotificationService
)

// Services are the programs that keep records. Owners and companies are parts
// of property operations: their actions name them, their lists are one set.
var Services = []platform.Service{property, marketplace, providers, managers, professional, payments, verification, media, notices}

func read(id, title, permission string, service platform.Service, path, target string) Capability {
	return Capability{ID: id, Title: title, Kind: Read, Permission: permission, Service: service, Method: http.MethodGet, Path: path, Target: target}
}

func post(id, title, permission string, service platform.Service, path, target string) Capability {
	return Capability{ID: id, Title: title, Kind: Act, Permission: permission, Service: service, Method: http.MethodPost, Path: path, Target: target}
}

func put(c Capability) Capability    { c.Method = http.MethodPut; return c }
func two(c Capability) Capability    { c.TwoPeople = true; return c }
func noBody(c Capability) Capability { c.NoBody = true; return c }

const (
	owner     = "/internal/v1/owner"
	upkeep    = owner + "/admin"
	company   = "/internal/v1/business-supply/platform/organisations/{id}"
	pay       = "/internal/v1"
	passports = "/internal/v1/property-operations/passports"
	desk      = "/internal/v1/marketplace"
	accounts  = "/internal/v1/account-administration/{id}/decisions"
)

// All is every operation besides the lists.
var All = prepare([]Capability{
	// Individual owners.
	read("owners.account.view", "An owner's account and its history", "owners.read", owners, "/owners/{id}", owner+"/accounts/{id}"),
	post("owners.account.restrict", "Restrict an owner's account", "owners.enforce", owners, "/owners/{id}/restrict", owner+"/accounts/{id}/restrict"),
	post("owners.account.suspend", "Suspend an owner's account and end its sessions", "owners.enforce", owners, "/owners/{id}/suspend", owner+"/accounts/{id}/suspend"),
	post("owners.account.reinstate", "Reinstate an owner's account", "owners.enforce", owners, "/owners/{id}/reinstate", owner+"/accounts/{id}/reinstate"),
	post("owners.sessions.revoke", "Sign an owner out everywhere", "owners.enforce", owners, "/owners/{id}/sessions/revoke", owner+"/accounts/{id}/sessions/revoke"),
	read("owners.assistance.view", "Assistance an owner has agreed to", "owners.assist", owners, "/owners/{id}/assistance", upkeep+"/accounts/{id}/assistance"),
	post("owners.assistance.record", "Record assistance given to an owner", "owners.assist", owners, "/owners/{id}/assisted-activities", upkeep+"/accounts/{id}/assisted-activities"),
	post("owners.assistance.property", "Draft a property for an owner who asked for help", "owners.assist", owners, "/owners/{id}/assisted-properties", upkeep+"/accounts/{id}/assisted-properties"),

	// Companies.
	post("companies.decide", "Restrict, suspend or release a company", "companies.enforce", companies, "/companies/{id}/decisions", company+"/decisions"),

	// Properties and listings.
	post("properties.restrict", "Restrict an owner's property", "properties.enforce", owners, "/properties/{id}/restrict", owner+"/properties/{id}/restrict"),
	post("properties.release", "Lift the restriction of an owner's property", "properties.enforce", owners, "/properties/{id}/lift-restriction", owner+"/properties/{id}/lift-restriction"),
	post("listings.owner.decide", "Pause, withdraw or release an owner's listing", "listings.moderate", owners, "/listings/owners/{id}/decisions", owner+"/listings/{id}/moderation"),
	post("listings.company.decide", "Pause, withdraw or release a company's listing", "listings.moderate", companies, "/companies/{id}/listings/{listing_id}/decisions", company+"/listings/{listing_id}/decisions"),

	// Verification.
	read("verification.queue", "Verifications that need a person", "verification.read", verification, "/verifications/reviews", "/internal/v1/manual-reviews"),
	noBody(post("verification.assign", "Take a verification for review", "verification.decide", verification, "/verifications/{id}/assign", "/internal/v1/verifications/{id}/manual-review/assign")),
	post("verification.reassign", "Take over a review that another administrator holds", "verification.decide", verification, "/verifications/{id}/reassign", "/internal/v1/verifications/{id}/manual-review/reassign"),
	post("verification.decide", "Decide a verification", "verification.decide", verification, "/verifications/{id}/decision", "/internal/v1/verifications/{id}/manual-review/decision"),
	post("verification.expire", "End a verification that is no longer true", "verification.decide", verification, "/verifications/{id}/expire", "/internal/v1/verifications/{id}/expire"),
	read("properties.reviews.list", "Properties that wait for a legal review", "verification.read", property, "/property-reviews", passports+"/legal-reviews"),
	read("properties.reviews.read", "One legal review with its documents and matches", "verification.read", property, "/property-reviews/{id}", passports+"/legal-reviews/{id}"),
	post("properties.reviews.decide", "Decide the legal review of a property", "verification.decide", property, "/property-reviews/{id}/decision", passports+"/legal-reviews/{id}/decision"),
	read("properties.cases.list", "Doubts about properties: reports and findings", "fraud.read", property, "/property-cases", passports+"/cases"),
	read("properties.cases.read", "One case about a property", "fraud.read", property, "/property-cases/{id}", passports+"/cases/{id}"),
	post("properties.cases.decide", "Hold a property, clear or confirm a doubt, or release the hold", "verification.decide", property, "/property-cases/{id}/decision", passports+"/cases/{id}/decision"),
	read("properties.purchases.list", "Purchases whose documents wait for a review", "verification.read", property, "/property-purchases", passports+"/purchases"),
	read("properties.purchases.read", "One purchase with its buyers, documents and claims", "verification.read", property, "/property-purchases/{id}", passports+"/purchases/{id}"),
	post("properties.purchases.decide", "Decide the documents of a purchase, or hold it", "verification.decide", property, "/property-purchases/{id}/decision", passports+"/purchases/{id}/decision"),
	read("properties.claims.list", "Buyers who ask for the property they bought", "verification.read", property, "/property-claims", passports+"/claims"),
	read("properties.claims.read", "One claim with its purchase", "verification.read", property, "/property-claims/{id}", passports+"/claims/{id}"),
	post("properties.claims.decide", "Give a bought property to its buyer, refuse, or ask for evidence", "verification.decide", property, "/property-claims/{id}/decision", passports+"/claims/{id}/decision"),
	read("properties.place_reviews.list", "Reviews that an owner or a company challenged, and appeals", "disputes.read", property, "/place-reviews", passports+"/reviews"),
	post("properties.place_reviews.decide", "Keep or remove a challenged review. Another person decides the appeal", "disputes.decide", property, "/place-reviews/{id}/decision", passports+"/reviews/{id}/decision"),
	post("links.decide", "Clear or end a link between accounts that was reported or held", "verification.decide", verification, "/account-links/{id}/decision", "/internal/v1/ownesto/reviews/{id}/decision"),
	noBody(post("links.message.retry", "Send a message about a linked account again", "verification.decide", verification, "/account-links/messages/{id}/retry", "/internal/v1/ownesto/alerts/{id}/retry")),

	// Documents and evidence.
	read("documents.view", "A document's record", "documents.read", media, "/documents/{id}", "/internal/v1/media/{id}"),
	post("documents.open", "A short-lived link to a document", "documents.open", media, "/documents/{id}/link", "/internal/v1/media/{id}/download-url"),
	put(post("documents.access", "Change who may open a document", "documents.manage", media, "/documents/{id}/access", "/internal/v1/media/{id}/access-policy")),
	post("documents.hold", "Keep a document for a case, or end that", "documents.manage", media, "/documents/{id}/holds", "/internal/v1/media/{id}/case-holds"),
	post("documents.delete", "Delete a document whose retention allows it", "documents.manage", media, "/documents/{id}/deletion", "/internal/v1/media/{id}/deletion"),

	// Property managers.
	post("managers.account.decide", "Suspend, reinstate or sign out a property manager", "managers.enforce", managers, "/managers/accounts/{id}/decisions", accounts),
	read("managers.complaints.queue", "Complaints about managers that need a decision", "managers.read", managers, "/managers/complaints", "/internal/v1/admin/manager-complaints"),
	post("managers.complaints.decide", "Decide a complaint about a manager", "disputes.decide", managers, "/managers/complaints/{id}/decision", "/internal/v1/admin/manager-complaints/{id}/decision"),
	post("managers.complaints.appeal", "Decide the appeal of a complaint", "disputes.decide", managers, "/managers/complaints/{id}/appeal-decision", "/internal/v1/admin/manager-complaints/{id}/appeal-decision"),
	post("managers.ratings.hide", "Hide a rating that breaks the rules", "listings.moderate", managers, "/managers/ratings/{id}/hide", "/internal/v1/admin/manager-ratings/{id}/hide"),
	post("managers.privacy.decide", "Decide a manager's privacy request", "privacy.decide", managers, "/managers/privacy-requests/{id}/decision", "/internal/v1/admin/privacy-requests/{id}/decision"),
	post("managers.fees.remedy", "Waive, hold or release a disputed fee", "disputes.decide", managers, "/managers/fees/{id}/remedy", "/internal/v1/fee-obligations/{id}/remedy"),
	read("managers.payouts.queue", "Manager payouts waiting for a decision", "payments.read", managers, "/managers/payouts", "/internal/v1/fee-payouts"),
	post("managers.holds.place", "Keep a manager's records for a legal matter", "privacy.decide", managers, "/managers/legal-holds", "/internal/v1/legal-holds"),
	post("managers.holds.release", "End a legal hold", "privacy.decide", managers, "/managers/legal-holds/{id}/release", "/internal/v1/legal-holds/{id}/release"),

	// Marketplace customers, providers and professionals.
	post("marketplace.account.decide", "Suspend, reinstate or sign out a customer", "marketplace.enforce", marketplace, "/marketplace/accounts/{id}/decisions", accounts),
	read("marketplace.cases.queue", "Customer reports, disputes and requests, urgent first", "disputes.read", marketplace, "/marketplace/cases", desk+"/cases"),
	read("marketplace.cases.view", "One customer case with internal notes", "disputes.read", marketplace, "/marketplace/cases/{id}", desk+"/cases/{id}"),
	post("marketplace.cases.work", "Take, note, ask, decide or close a customer case", "disputes.decide", marketplace, "/marketplace/cases/{id}/work", desk+"/cases/{id}/work"),
	read("marketplace.areas.list", "The recorded facts about areas", "marketplace.read", marketplace, "/marketplace/area-indicators", desk+"/area-indicators"),
	post("marketplace.areas.record", "Record a sourced fact about an area", "listings.moderate", marketplace, "/marketplace/area-indicators", desk+"/area-indicators"),
	post("marketplace.areas.withdraw", "Withdraw a fact about an area", "listings.moderate", marketplace, "/marketplace/area-indicators/{id}/withdraw", desk+"/area-indicators/{id}/withdraw"),
	read("marketplace.partners.list", "Finance and insurance partners with their licences", "marketplace.read", marketplace, "/marketplace/partners", desk+"/partners"),
	post("marketplace.partners.record", "Record a partner whose licence was checked", "marketplace.enforce", marketplace, "/marketplace/partners", desk+"/partners"),
	post("marketplace.partners.decide", "Suspend a partner or bring it back", "marketplace.enforce", marketplace, "/marketplace/partners/{id}/state", desk+"/partners/{id}/state"),
	post("marketplace.partners.publish", "Publish the terms of a finance or insurance product", "marketplace.enforce", marketplace, "/marketplace/partner-products", desk+"/partner-products"),
	post("marketplace.partners.withdraw", "Withdraw a finance or insurance product", "marketplace.enforce", marketplace, "/marketplace/partner-products/{id}/withdraw", desk+"/partner-products/{id}/withdraw"),
	post("marketplace.rewards.start", "Start a reward programme with its terms", "marketplace.enforce", marketplace, "/marketplace/reward-programmes", desk+"/rewards/programmes"),
	read("marketplace.rewards.referrals", "Referrals, to find abuse", "fraud.read", marketplace, "/marketplace/referrals", desk+"/rewards/referrals"),
	post("marketplace.rewards.reverse", "Take a fraudulent referral back with what it earned", "marketplace.enforce", marketplace, "/marketplace/referrals/{id}/reverse", desk+"/rewards/referrals/{id}/reverse"),
	read("marketplace.rewards.uses", "Benefits that wait for a decision", "marketplace.read", marketplace, "/marketplace/reward-uses", desk+"/rewards/uses"),
	post("marketplace.rewards.decide", "Give a benefit, or refuse it and return the points", "marketplace.enforce", marketplace, "/marketplace/reward-uses/{id}/decision", desk+"/rewards/uses/{id}/decision"),
	post("providers.account.decide", "Suspend, reinstate or sign out a vendor or artisan", "providers.enforce", providers, "/providers/accounts/{id}/decisions", accounts),
	post("professionals.account.decide", "Suspend, reinstate or sign out a professional", "professionals.enforce", professional, "/professionals/accounts/{id}/decisions", accounts),

	// Disputes between owners and the people they deal with.
	read("disputes.queue", "Owner disputes, urgent first", "disputes.read", owners, "/disputes", upkeep+"/disputes"),
	read("disputes.view", "A dispute with its evidence", "disputes.read", owners, "/disputes/{id}", upkeep+"/disputes/{id}"),
	post("disputes.decide", "Review, resolve or reject a dispute", "disputes.decide", owners, "/disputes/{id}/status", upkeep+"/disputes/{id}/status"),
	post("disputes.damage", "Decide a disputed damage claim", "disputes.decide", owners, "/disputes/damage-claims/{id}/resolution", upkeep+"/damage-claims/{id}/resolution"),
	post("disputes.maintenance", "Decide a disputed maintenance job", "disputes.decide", owners, "/disputes/maintenance/{id}/resolution", upkeep+"/maintenance/{id}/resolution"),
	post("disputes.deposit", "Decide a disputed deposit", "disputes.decide", owners, "/disputes/deposits/{id}/resolution", upkeep+"/tenancies/{id}/deposit/resolution"),

	// Privacy.
	read("privacy.queue", "Owners' privacy requests by due date", "privacy.read", owners, "/privacy-requests", upkeep+"/privacy-requests"),
	post("privacy.decide", "Decide an owner's privacy request", "privacy.decide", owners, "/privacy-requests/{id}/decision", upkeep+"/privacy-requests/{id}/decision"),

	// Money. What Payment requires two people for is proposed here and runs
	// only when another person approves it. Payments, wallets and payouts are read
	// from the record lists; where a wallet is paid out is set by the service of
	// its owner.
	read("payments.refund.view", "A refund", "payments.read", payments, "/payments/refunds/{id}", pay+"/refunds/{id}"),
	two(post("payments.refund.create", "Refund a payer", "payments.operate", payments, "/payments/refunds", pay+"/refunds")),
	noBody(post("payments.refund.submit", "Send an approved refund to the provider", "payments.operate", payments, "/payments/refunds/{id}/submit", pay+"/refunds/{id}/submit")),
	noBody(post("payments.refund.check", "Ask the provider about a refund again", "payments.reconcile", payments, "/payments/refunds/{id}/check", pay+"/refunds/{id}/resolve")),
	two(post("payments.refund.cancel", "Cancel a refund that was not sent", "payments.operate", payments, "/payments/refunds/{id}/cancel", pay+"/refunds/{id}/cancel")),
	two(post("payments.reversal.create", "Record that a collection was reversed", "payments.operate", payments, "/payments/reversals", pay+"/collection-reversals")),
	read("payments.payout.view", "A payout", "payments.read", payments, "/payments/payouts/{id}", pay+"/withdrawals/{id}"),
	noBody(post("payments.payout.check", "Ask the provider about a payout again", "payments.reconcile", payments, "/payments/payouts/{id}/check", pay+"/withdrawals/{id}/resolve")),
	two(post("payments.destination.revoke", "Stop payouts to a destination", "payments.operate", payments, "/payments/payout-destinations/{id}/revoke", pay+"/payout-destination-versions/{id}/revoke")),
	read("payments.case.view", "A financial case", "payments.read", payments, "/payments/cases/{id}", pay+"/financial-cases/{id}"),
	read("payments.case.facts", "What is recorded about a financial case", "payments.read", payments, "/payments/cases/{id}/facts", pay+"/financial-cases/{id}/facts"),
	post("payments.case.open", "Open a financial case", "payments.operate", payments, "/payments/cases", pay+"/financial-cases"),
	post("payments.case.fact", "Record a review of a financial case", "payments.operate", payments, "/payments/cases/facts", pay+"/financial-case-facts"),
	two(post("payments.case.decide", "Decide a financial case", "payments.operate", payments, "/payments/cases/decisions", pay+"/financial-case-decisions")),
	two(post("payments.case.override", "Allow a late review of a financial case", "payments.operate", payments, "/payments/cases/overrides", pay+"/financial-case-overrides")),
	two(put(post("payments.wallet.state", "Restrict, close or reopen a wallet", "payments.operate", payments, "/payments/wallets/{id}/state", pay+"/wallets/{id}/state"))),
	two(put(post("payments.identity.state", "Restrict, close or reopen a financial identity", "payments.operate", payments, "/payments/identities/{id}/state", pay+"/financial-identities/{id}/state"))),
	two(post("payments.transfers.policy", "Set the limits of wallet transfers", "payments.operate", payments, "/payments/transfer-policies", pay+"/wallet-transfer-policies")),
	two(post("payments.capability.evidence", "Record evidence that a money service may be used", "payments.operate", payments, "/payments/capability-evidence", pay+"/financial-capability-evidence")),

	// Reconciliation.
	post("payments.reconcile.run", "Compare the books with a provider", "payments.reconcile", payments, "/payments/reconciliation-runs", pay+"/reconciliation-runs"),
	noBody(post("payments.reconcile.provider", "Read a provider account again", "payments.reconcile", payments, "/payments/provider-accounts/{id}/reconcile", pay+"/provider-accounts/{id}/reconcile")),
	post("payments.reconcile.settlement", "Read one provider settlement", "payments.reconcile", payments, "/payments/provider-accounts/{id}/settlements", pay+"/provider-accounts/{id}/settlements"),
	two(post("payments.reconcile.resolve", "Close a reconciliation finding", "payments.reconcile", payments, "/payments/reconciliation-resolutions", pay+"/reconciliation-resolutions")),
	two(post("payments.reconcile.credit", "Assign money that arrived without a payer", "payments.reconcile", payments, "/payments/unmatched-credits/{id}/resolve", pay+"/unmatched-dva-credits/{id}/resolve")),
	read("payments.reconcile.coverage", "Whether held money is covered", "payments.read", payments, "/payments/pools/{id}/coverage", pay+"/custody-pools/{id}/coverage"),
	post("payments.reconcile.message", "Process a provider message again", "payments.reconcile", payments, "/payments/provider-inbox/{id}/replay", pay+"/provider-inbox/{id}/replay"),
	post("payments.reconcile.readback", "Ask the provider for an outcome again", "payments.reconcile", payments, "/payments/provider-readbacks/{id}/replay", pay+"/readback-jobs/{id}/replay"),
	read("payments.metrics", "Totals of the payment service", "payments.read", payments, "/payments/metrics", pay+"/financial-metrics"),
	read("operations.owner.issues", "Owner events and references that need attention", "operations.read", owners, "/operations/owner-events", upkeep+"/reconciliation"),
	post("operations.owner.decide", "Decide an owner event that could not be processed", "operations.repair", owners, "/operations/owner-events/{id}/decision", upkeep+"/reconciliation/events/{id}/decision"),

	// Messages.
	read("notifications.view", "A message and its deliveries", "notifications.read", notices, "/notifications/{id}", "/internal/v1/notifications/{id}"),
	post("notifications.retry", "Send a failed message again", "notifications.manage", notices, "/notifications/deliveries/{id}/retry", "/internal/v1/notifications/deliveries/{id}/retry"),
	read("notifications.templates.view", "The versions of a message text", "notifications.read", notices, "/notifications/templates/{template_key}", "/internal/v1/notifications/templates/{template_key}"),
	post("notifications.templates.create", "Publish a new version of a message text", "notifications.manage", notices, "/notifications/templates", "/internal/v1/notifications/templates"),
	post("notifications.templates.retire", "Withdraw a version of a message text", "notifications.manage", notices, "/notifications/templates/{id}/retire", "/internal/v1/notifications/templates/{id}/retire"),

	// Platform configuration. Fees and commissions are the financial policies
	// and professional plans, which keep their own author and approver.
	read("policies.jurisdictions.list", "Legal rules by jurisdiction", "policies.read", owners, "/policies/jurisdictions", upkeep+"/jurisdiction-policies"),
	post("policies.jurisdictions.draft", "Draft the legal rules of a jurisdiction", "policies.manage", owners, "/policies/jurisdictions", upkeep+"/jurisdiction-policies"),
	post("policies.jurisdictions.approve", "Put legal rules into force", "policies.manage", owners, "/policies/jurisdictions/{id}/approval", upkeep+"/jurisdiction-policies/{id}/approval"),
	noBody(post("policies.jurisdictions.retire", "Retire legal rules", "policies.manage", owners, "/policies/jurisdictions/{id}/retire", upkeep+"/jurisdiction-policies/{id}/retire")),
	read("policies.agreements.list", "Agreement templates", "policies.read", owners, "/policies/agreement-templates", upkeep+"/agreement-templates"),
	post("policies.agreements.create", "Publish an agreement template", "policies.manage", owners, "/policies/agreement-templates", upkeep+"/agreement-templates"),
	noBody(post("policies.agreements.retire", "Retire an agreement template", "policies.manage", owners, "/policies/agreement-templates/{id}/retire", upkeep+"/agreement-templates/{id}/retire")),
	read("policies.notices.list", "Notice templates", "policies.read", owners, "/policies/notice-templates", upkeep+"/notice-templates"),
	post("policies.notices.create", "Publish a notice template", "policies.manage", owners, "/policies/notice-templates", upkeep+"/notice-templates"),
	noBody(post("policies.notices.retire", "Retire a notice template", "policies.manage", owners, "/policies/notice-templates/{id}/retire", upkeep+"/notice-templates/{id}/retire")),
	read("policies.publication.list", "What a property must prove before it is published", "policies.read", property, "/policies/publication", passports+"/policies"),
	post("policies.publication.set", "Set what a property must prove before it is published", "policies.manage", property, "/policies/publication", passports+"/policies"),
})

// views maps the lists of a service to a module.
var views = map[platform.Service]map[string]string{
	property: {
		"owners":          "people workspaces workspace-members owners owner-status-history",
		"properties":      "portfolio owner-properties purchases property-claims",
		"listings":        "owner-listings owner-listing-reports",
		"verification":    "account-recoveries legal-reviews ownership-claims ownership-documents ownership-transfers",
		"bookings":        "owner-tenancies owner-applications owner-stays owner-sales owner-maintenance access-passes shared-deal-files",
		"payments":        "owner-customer-payments",
		"managers":        "owner-managers",
		"projects":        "owner-projects owner-supply-orders customer-projects customer-project-contracts works-permissions occupancy-changes customer-conversations",
		"disputes":        "owner-disputes place-reviews deal-remedies",
		"companies":       "companies company-changes",
		"workforce":       "company-staff company-invitations",
		"verification.co": "company-verifications",
		"properties.co":   "company-properties",
		"listings.co":     "company-listings",
		"bookings.co":     "company-reservations company-work-orders",
		"payments.co":     "company-customer-payments",
		"projects.co":     "company-projects company-supply-orders construction-milestones construction-certificates",
		"disputes.co":     "company-disputes",
		"fraud":           "property-cases company-risk-cases company-risk-signals company-emergency-access company-security-events",
		"audit":           "audit-events owner-audit-events company-audit-events",
		"operations":      "event-deliveries owner-event-deliveries company-event-deliveries",
	},
	marketplace: {
		"marketplace":  "accounts marketplace-connections marketplace-checkouts marketplace-orders marketplace-transactions marketplace-closures marketplace-partner-requests marketplace-reward-entries area-indicators manager-offers",
		"verification": "account-recoveries",
		"listings":     "marketplace-listings marketplace-properties listing-reports stay-reviews",
		"disputes":     "marketplace-cases",
		"audit":        "audit-events", "operations": "event-deliveries",
	},
	providers: {
		"providers":    "accounts provider-workspaces provider-staff provider-roles provider-products provider-restrictions provider-insurance-claims provider-recalls",
		"verification": "account-recoveries provider-verifications",
		"bookings":     "provider-orders provider-shipments provider-rentals artisan-requests artisan-bookings company-work-requests",
		"projects":     "project-supply project-supplier-invoices",
		"disputes":     "provider-order-disputes provider-refund-requests",
		"fraud":        "provider-incidents",
		"audit":        "audit-events", "operations": "event-deliveries provider-event-failures",
	},
	managers: {
		"managers":     "accounts manager-firms manager-staff manager-profiles manager-mandates management-agreements manager-tasks",
		"verification": "account-recoveries manager-verifications",
		"payments":     "manager-fees manager-payouts",
		"disputes":     "manager-complaints",
		"privacy":      "manager-privacy-requests",
		"fraud":        "manager-incidents",
		"audit":        "audit-events", "operations": "event-deliveries",
	},
	professional: {
		"professionals": "accounts professional-profiles professional-firms professional-firm-people professional-mandates professional-restrictions professional-escalations",
		"verification":  "account-recoveries professional-credentials",
		"bookings":      "professional-requests professional-bookings",
		"projects":      "professional-tenders professional-bids professional-reports construction-tenders construction-contracts",
		"payments":      "professional-invoices professional-refunds",
		"audit":         "audit-events", "operations": "event-deliveries",
	},
	payments: {
		"payments":   "payment-intents refunds payouts reversals financial-cases wallets financial-identities wallet-transfers unmatched-credits reconciliation-exceptions reconciliation-findings provider-inbox provider-readbacks opened-payment-pages financial-policies provider-accounts",
		"audit":      "financial-audit",
		"operations": "event-deliveries",
	},
	verification: {"verification": "verifications verification-decisions verification-evidence verification-attempts ownesto-accounts ownesto-links ownesto-link-requests ownesto-alerts", "audit": "audit-events", "operations": "event-deliveries"},
	media:        {"documents": "documents document-access document-downloads deletion-requests", "audit": "audit-events", "operations": "event-deliveries"},
	notices:      {"notifications": "notifications notification-deliveries notification-templates", "audit": "audit-events", "operations": "event-deliveries"},
}

// Views is every list, sorted by service and name.
var Views = lists()

func lists() (out []View) {
	for service, modules := range views {
		for module, names := range modules {
			module, _, _ = strings.Cut(module, ".")
			for _, name := range strings.Fields(names) {
				out = append(out, View{Service: service, Name: name, Module: module, Permission: module + ".read"})
			}
		}
	}
	slices.SortFunc(out, func(a, b View) int {
		return strings.Compare(string(a.Service)+"/"+a.Name, string(b.Service)+"/"+b.Name)
	})
	return out
}

// Own are operations of admin-service itself, listed so that one document
// describes all of administration.
var Own = []Capability{
	{ID: "staff.list", Module: "staff", Title: "Administration staff", Kind: Read, Permission: "staff.read", Method: "GET", Path: "/staff"},
	{ID: "staff.view", Module: "staff", Title: "One member of staff and what they may do", Kind: Read, Permission: "staff.read", Method: "GET", Path: "/staff/{id}"},
	{ID: "staff.suspend", Module: "staff", Title: "Suspend a member of staff", Kind: Act, Permission: "staff.manage", Method: "POST", Path: "/staff/{id}/suspend"},
	{ID: "staff.reinstate", Module: "staff", Title: "Reinstate a member of staff", Kind: Act, Permission: "staff.manage", Method: "POST", Path: "/staff/{id}/reinstate"},
	{ID: "staff.sign_out", Module: "staff", Title: "Sign a member of staff out everywhere", Kind: Act, Permission: "staff.manage", Method: "POST", Path: "/staff/{id}/sign-out"},
	{ID: "staff.reset_factor", Module: "staff", Title: "Remove a lost second factor", Kind: Act, Permission: "staff.manage", Method: "POST", Path: "/staff/{id}/second-factor/reset"},
	{ID: "staff.permission", Module: "staff", Title: "Allow or refuse one permission", Kind: Act, Permission: "staff.manage", Method: "POST", Path: "/staff/{id}/permissions"},
	{ID: "staff.central_identity", Module: "staff", Title: "Link a member of staff to their Centralized Admin identity", Kind: Act, Permission: "staff.manage", Method: "POST", Path: "/staff/{id}/central-identity"},
	{ID: "investigations.list", Module: "fraud", Title: "Investigations", Kind: Read, Permission: "fraud.read", Method: "GET", Path: "/investigations"},
	{ID: "investigations.view", Module: "fraud", Title: "An investigation and its history", Kind: Read, Permission: "fraud.read", Method: "GET", Path: "/investigations/{id}"},
	{ID: "investigations.open", Module: "fraud", Title: "Open an investigation", Kind: Act, Permission: "fraud.investigate", Method: "POST", Path: "/investigations"},
	{ID: "investigations.record", Module: "fraud", Title: "Add to an investigation", Kind: Act, Permission: "fraud.investigate", Method: "POST", Path: "/investigations/{id}/entries"},
	{ID: "investigations.conclude", Module: "fraud", Title: "Conclude an investigation", Kind: Act, Permission: "fraud.investigate", Method: "POST", Path: "/investigations/{id}/conclusion"},
	{ID: "operations.proposals", Module: "payments", Title: "Money operations waiting for a second person", Kind: Read, Permission: "payments.read", Method: "GET", Path: "/money-operations"},
	{ID: "operations.proposal", Module: "payments", Title: "A proposed money operation", Kind: Read, Permission: "payments.read", Method: "GET", Path: "/money-operations/{id}"},
	{ID: "operations.approve", Module: "payments", Title: "Approve a money operation and run it", Kind: Act, Permission: "payments.approve", Method: "POST", Path: "/money-operations/{id}/approve"},
	{ID: "operations.reject", Module: "payments", Title: "Reject a money operation", Kind: Act, Permission: "payments.approve", Method: "POST", Path: "/money-operations/{id}/reject"},
	{ID: "audit.search", Module: "audit", Title: "What administration did", Kind: Read, Permission: "audit.read", Method: "GET", Path: "/audit-events"},
	{ID: "operations.health", Module: "operations", Title: "Whether every service is ready", Kind: Read, Permission: "operations.read", Method: "GET", Path: "/platform/health"},
}

// Roles are bundles of permissions. The first four keep exactly the powers
// they had; their governance routes check the role itself.
var Roles = map[string][]string{
	"REVIEWER":                nil,
	"SUPERVISOR":              {"staff.read", "staff.manage"},
	"FINANCE_POLICY_AUTHOR":   nil,
	"FINANCE_POLICY_APPROVER": nil,

	"SUPPORT":              {"owners.read", "owners.assist", "companies.read", "properties.read", "listings.read", "managers.read", "providers.read", "professionals.read", "marketplace.read", "bookings.read", "projects.read", "disputes.read", "notifications.read", "notifications.manage"},
	"VERIFICATION_OFFICER": {"verification.read", "verification.decide", "documents.read", "documents.open", "owners.read", "companies.read", "workforce.read", "properties.read", "providers.read", "managers.read", "professionals.read"},
	"MODERATOR":            {"listings.read", "listings.moderate", "properties.read", "properties.enforce", "owners.read", "companies.read", "marketplace.read", "providers.read", "managers.read", "professionals.read", "disputes.read", "disputes.decide", "documents.read", "documents.open", "bookings.read", "projects.read"},
	"FINANCE_OPERATOR":     {"payments.read", "payments.operate", "payments.approve", "payments.reconcile", "bookings.read", "projects.read", "disputes.read"},
	"FRAUD_ANALYST":        {"fraud.read", "fraud.investigate", "owners.read", "owners.enforce", "companies.read", "companies.enforce", "workforce.read", "properties.read", "properties.enforce", "listings.read", "listings.moderate", "marketplace.read", "marketplace.enforce", "providers.read", "providers.enforce", "managers.read", "managers.enforce", "professionals.read", "professionals.enforce", "payments.read", "verification.read", "documents.read", "documents.open", "bookings.read", "projects.read", "audit.read"},
	"COMPLIANCE_AUDITOR":   {"audit.read", "operations.read", "owners.read", "companies.read", "workforce.read", "properties.read", "listings.read", "verification.read", "documents.read", "managers.read", "providers.read", "professionals.read", "marketplace.read", "bookings.read", "projects.read", "payments.read", "disputes.read", "fraud.read", "privacy.read", "policies.read", "notifications.read", "staff.read"},
	"PLATFORM_ADMIN":       Permissions,
}

// Permissions is every permission, sorted.
var Permissions = permissions()

func permissions() []string {
	seen := map[string]bool{}
	for _, c := range append(slices.Clone(All), Own...) {
		seen[c.Permission] = true
	}
	for _, v := range Views {
		seen[v.Permission] = true
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

func prepare(in []Capability) []Capability {
	seen := map[string]bool{}
	for i, c := range in {
		in[i].Module, _, _ = strings.Cut(c.Permission, ".")
		if seen[c.ID] || seen[c.Method+c.Path] {
			panic("catalogue: declared twice: " + c.ID)
		}
		seen[c.ID], seen[c.Method+c.Path] = true, true
	}
	return in
}

// Find returns the operation with id.
func Find(id string) (Capability, bool) {
	for _, c := range All {
		if c.ID == id {
			return c, true
		}
	}
	return Capability{}, false
}

// FindView returns the list a service offers under name.
func FindView(service, name string) (View, bool) {
	for _, v := range Views {
		if string(v.Service) == service && v.Name == name {
			return v, true
		}
	}
	return View{}, false
}

// Document is the catalogue as JSON, for the contracts.
func Document() ([]byte, error) {
	b, err := json.MarshalIndent(map[string]any{
		"service": platform.AdminService, "prefix": "/api/v1/admin", "operations": All, "own": Own, "views": Views, "roles": Roles, "permissions": Permissions,
	}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("catalogue: %w", err)
	}
	return append(b, '\n'), nil
}
