// Package usecases implements artisan-service: the owning service for
// artisan provider work. Business Operations owns work orders, approvals and
// verification; the artisan owns acceptance, execution, evidence and the
// workmanship warranty. Every outcome is reported to Business through its
// signed partner contract before it is committed locally, so the two never
// disagree about an accepted action (a failed Business call commits nothing;
// a retried command replays the stored result).
package usecases

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Role held by artisan accounts.
const Role = "ARTISAN"

// Consumer is the durable Business event consumer name.
const Consumer = "artisan-service-business-work"

type svc struct {
	rt         *domainkit.Runtime
	insurer    Insurer
	advisory   AdvisoryRanker
	carrier    CarrierPort
	carrierKey []byte
	meet       meetingClient
	// verify is the Verification Service client (trade credentials); nil
	// fails verification closed.
	verify       *httpx.Client
	payment      *httpx.Client
	admin        *httpx.Client
	mail         *httpx.Client
	alerts       *httpx.Client
	professional *httpx.Client
	otpKey       []byte
}

// New composes the artisan service.
func New(rt *domainkit.Runtime) domainkit.App {
	return NewWithInsurer(rt, nil)
}

// NewWithInsurer permits an explicitly supplied authority. No insurer is
// activated through deployment defaults or by public requests.
func NewWithInsurer(rt *domainkit.Runtime, authority Insurer) domainkit.App {
	return newWithAuthorities(rt, authority, nil)
}

func newWithAuthorities(rt *domainkit.Runtime, authority Insurer, ranker AdvisoryRanker) domainkit.App {
	s := &svc{rt: rt, insurer: authority, advisory: ranker}
	if rt.Cfg.Loader == nil {
		return s.app()
	}
	if url := rt.Cfg.Loader.String("VERIFICATION_SERVICE_URL", ""); url != "" && rt.Cfg.Identity.Signer != nil {
		if c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(platform.VerificationService), Tokens: rt.Cfg.Identity.Signer, Timeout: 8 * time.Second, MaxAttempts: 3}); err == nil {
			s.verify = c
		}
	}
	if url := rt.Cfg.Loader.String("ADMIN_SERVICE_URL", ""); url != "" && rt.Cfg.Identity.Signer != nil {
		s.admin, _ = httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(platform.AdminService), Tokens: rt.Cfg.Identity.Signer, Timeout: 8 * time.Second, MaxAttempts: 3})
	}
	if url := rt.Cfg.Loader.String("PAYMENT_SERVICE_URL", ""); url != "" && rt.Cfg.Identity.Signer != nil {
		s.payment, _ = httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(platform.PaymentService), Tokens: rt.Cfg.Identity.Signer, Timeout: 8 * time.Second, MaxAttempts: 1})
	}
	if carrierFactory != nil {
		s.carrier, s.carrierKey = carrierFactory(rt)
	}
	s.configureEmailAccess()
	return s.app()
}

// NewWithVerification composes the service with an explicit Verification
// client (tests point it at a Verification double or a real process).
func NewWithVerification(rt *domainkit.Runtime, verify *httpx.Client) domainkit.App {
	s := &svc{rt: rt, verify: verify}
	return s.app()
}

func (s *svc) app() domainkit.App {
	rt := s.rt
	rt.EventPolicy = deliveryPolicy(rt)
	if rt.Idem != nil {
		rt.Idem.OnCommand = s.recordCommand
	}
	s.meet = loadMeeting(rt.Cfg.Loader)
	if rt.Cfg.Loader != nil && rt.Cfg.Identity.Signer != nil {
		if url := rt.Cfg.Loader.String("PROFESSIONAL_SERVICES_SERVICE_URL", ""); url != "" {
			s.professional, _ = httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(platform.ProfessionalServicesService), Tokens: rt.Cfg.Identity.Signer, Timeout: 15 * time.Second, MaxAttempts: 1})
		}
		if url := rt.Cfg.Loader.String("NOTIFICATION_SERVICE_URL", ""); url != "" {
			s.alerts, _ = httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(platform.NotificationService), Tokens: rt.Cfg.Identity.Signer, Timeout: 4 * time.Second, MaxAttempts: 1})
		}
	}
	if rt.Accounts != nil {
		rt.Accounts.DefaultRoles = []string{Role}
		if rt.Cfg.Loader != nil {
			rt.Accounts.SelfRegistration = rt.Cfg.Loader.Bool("ARTISAN_LEGACY_SELF_REGISTRATION", true)
		}
	}
	return domainkit.App{
		ActorAlias:      platform.VendorArtisanAPIPrefix,
		ActorMiddleware: s.requireActiveProviderSession,
		AccountView:     s.providerAccountView,
		Public: func(r chi.Router) {
			r.Post("/auth/recovery", s.mailboxRequest("RECOVERY"))
			r.Post("/auth/recovery/verify", s.mailboxVerify("RECOVERY"))
			r.Post("/auth/otp/request", s.requestEmailCode)
			r.Post("/auth/otp/verify", s.verifyEmailCode)
		},
		Actor: func(r chi.Router) {
			r.Get("/auth/sessions", s.listProviderSessions)
			r.Delete("/auth/sessions/{id}", s.revokeProviderSession)
			r.Post("/auth/logout-all", s.revokeAllProviderSessions)
			r.Post("/auth/email-change", s.mailboxRequest("EMAIL_CHANGE"))
			r.Post("/auth/email-change/verify", s.mailboxVerify("EMAIL_CHANGE"))
			r.Post("/auth/step-up/request", s.requestProviderStepUp)
			r.Post("/auth/step-up/verify", s.verifyProviderStepUp)
			r.Get("/onboarding/{id}/requirements", s.onboardingRequirements)
			r.Get("/onboarding/options", s.getOnboardingOptions)
			r.Get("/categories", s.categories)
			r.Get("/categories/{id}/children", s.categories)
			r.Get("/categories/{id}/schema", s.categorySchema)
			r.Post("/categories/{id}/validate", s.categorySchema)
			r.Post("/communications/contexts", s.openCommunication)
			r.Get("/communications/contexts", s.communicationHistory)
			r.Post("/communications/contexts/{id}/consent", s.communicationConsent)
			r.Get("/communications/contexts/{id}", s.getCommunication)
			r.Post("/communications/contexts/{id}/participants/revoke", s.leaveCommunication)
			r.Get("/units", s.units)
			r.Get("/brands", s.catalogueLabels("brands"))
			r.Get("/collections", s.catalogueLabels("collections"))
			r.Get("/category-requests", s.categoryQueue(false))
			r.Post("/category-requests", s.suggestCategory)
			r.Post("/storefronts", s.saveProfile)
			r.Get("/storefronts/{id}", s.previewProfile)
			r.Post("/storefronts/{id}/submit", s.changeProfile("submit"))
			r.Post("/storefronts/{id}/publish", s.changeProfile("publish"))
			r.Post("/storefronts/{id}/pause", s.changeProfile("pause"))
			r.Post("/storefronts/{id}/archive", s.changeProfile("archive"))
			r.Get("/vendor/product-revisions", s.productRevisions)
			r.Get("/vendor/products", s.listProducts)
			r.Post("/vendor/products", s.saveProduct)
			r.Post("/workspaces/{id}/service-uploads", s.startProductUpload)
			r.Post("/workspaces/{id}/service-uploads/{media_id}/complete", s.productUpload)
			r.Get("/workspaces/{id}/service-uploads/{media_id}", s.productUpload)
			r.Post("/workspaces/{id}/product-uploads", s.startProductUpload)
			r.Post("/workspaces/{id}/product-uploads/{media_id}/complete", s.productUpload)
			r.Get("/workspaces/{id}/product-uploads/{media_id}", s.productUpload)
			r.Post("/vendor/product-imports", s.previewImport)
			r.Post("/vendor/product-imports/{id}/commit", s.commitImport)
			r.Get("/vendor/products/{id}", s.getProduct)
			r.Patch("/vendor/products/{id}", s.saveProduct)
			r.Get("/vendor/products/{id}/schema", s.productSchema)
			r.Get("/vendor/products/{id}/links", s.productLinks(false))
			r.Put("/vendor/products/{id}/links", s.setProductLinks)
			r.Post("/vendor/products/{id}/variants", s.appendVariants)
			r.Post("/vendor/products/{id}/submit", s.productTransition("submit"))
			r.Post("/vendor/products/{id}/publish", s.productTransition("publish"))
			r.Post("/vendor/products/{id}/pause", s.productTransition("pause"))
			r.Post("/vendor/products/{id}/archive", s.productTransition("archive"))
			r.Post("/vendor/products/{id}/prices", s.setPrices)
			r.Get("/dashboard", s.dashboard(""))
			r.Put("/dashboard/preferences", s.dashboardPreference)
			r.Get("/vendor/analytics", s.dashboard("VENDOR"))
			r.Get("/artisan/analytics", s.dashboard("ARTISAN"))
			r.Get("/combined/analytics", s.dashboard("ALL"))
			r.Get("/combined/alerts", s.dashboard("ALL"))
			r.Post("/reports/exports", s.requestReport)
			r.Get("/reports/exports/{id}", s.readReport)
			r.Post("/analytics/recommendations", s.recommendations)
			r.Get("/combined/packages", s.mixedPackages(false))
			r.Post("/combined/packages", s.createMixedPackage)
			r.Post("/combined/packages/{id}/partnership", s.packageDecision)
			r.Get("/combined/installation-earnings", s.installationQueue)
			r.Post("/combined/transactions/{id}/installation-earnings", s.installationEarnings)
			r.Post("/combined/packages/{id}/budget", s.approvePackageBudget)
			r.Post("/combined/packages/{id}/publish", s.publishMixedPackage)
			r.Get("/combined/transactions/{id}", s.mixedTransaction(false))
			r.Get("/finance/delivery-payments/{id}", s.deliveryPayment)
			r.Post("/finance/delivery-payments/{id}", s.deliveryPayment)
			r.Get("/finance/delivery-payments", s.freightInbox)
			r.Get("/finance/invoices", s.commercialReport("invoices"))
			r.Post("/finance/invoices", s.draftInvoice)
			r.Get("/finance/invoices/{id}", s.invoiceByID)
			r.Get("/finance/contracts/{id}/invoices", s.contractInvoices)
			r.Post("/finance/invoices/{id}/refresh", s.refreshInvoice)
			r.Post("/finance/invoices/{id}/issue", s.invoiceAction(false))
			r.Post("/finance/invoices/{id}/credit-note", s.invoiceAction(true))
			r.Get("/finance/expenses", s.commercialReport("expenses"))
			r.Post("/finance/expenses", s.expense)
			r.Get("/finance/earnings", s.commercialReport("earnings"))
			r.Get("/finance/statements", s.commercialReport("statements"))
			r.Get("/finance/reconciliation", s.commercialReport("reconciliation"))
			r.Post("/finance/statement-exports", s.requestStatement)
			r.Get("/finance/statement-exports/{id}", s.readStatement)
			r.Get("/finance/wallet-readback", s.walletReadback)
			r.Get("/finance/payment-outcomes", s.paymentOutcome)
			r.Post("/finance/payout-requests", s.payoutRequest)
			r.Get("/finance/fee-preview", s.feePreview)
			r.Get("/finance/commercial-features", s.commercialFeatures)
			r.Get("/vendor/price-books", s.listPriceBooks)
			r.Get("/vendor/price-books/{id}", s.priceBookRevision)
			r.Get("/vendor/coupons", s.listCoupons)
			r.Post("/vendor/coupons", s.issueCoupon)
			r.Post("/vendor/coupons/{id}/retire", s.retireCoupon)
			r.Get("/vendor/promotions", s.listPromotions)
			r.Post("/vendor/promotions", s.newPromotion)
			r.Post("/vendor/promotions/{id}/withdraw", s.withdrawPromotion)
			r.Post("/vendor/quotes/preview", s.previewPrice)
			r.Get("/vendor/quotes/{id}", s.getPricePreview)
			r.Get("/privacy/preferences", s.readPreferences)
			r.Post("/privacy/preferences", s.privacyPreferences)
			r.Post("/privacy/requests", s.requestPrivacy(""))
			r.Get("/privacy/requests/{id}", s.readPrivacy)
			r.Get("/privacy/requests/{id}/rental-custody", s.rentalCustody)
			r.Get("/privacy/requests/{id}/records", s.privacyRecords)
			r.Get("/privacy/requests/{id}/export", s.privacyExport)
			r.Get("/privacy/requests/{id}/document", s.privacyDocument)
			r.Post("/workspaces/{id}/closure-requests", s.requestPrivacy("CLOSE"))
			r.Post("/privacy/requests/{id}/complete", s.completeClosure)
			r.Get("/privacy/handovers", s.handoverList)
			r.Post("/privacy/requests/{id}/handovers", s.proposeHandover)
			r.Post("/privacy/handovers/{id}/decide", s.decideHandover)
			r.Get("/insurance/policies", s.ownCover)
			r.Post("/insurance/policies", s.registerCover)
			r.Get("/artisan/jobs/{id}/access-instructions", s.jobAccess)
			r.Post("/artisan/jobs/{id}/triage-evidence", s.triageEvidence)
			r.Get("/artisan/jobs/{id}/field-status", s.fieldStatus)
			r.Post("/artisan/jobs/{id}/safety-check", s.safetyAction("check"))
			r.Post("/artisan/jobs/{id}/stop-work", s.safetyAction("stop"))
			r.Post("/artisan/jobs/{id}/clear-stop", s.safetyAction("clear"))
			r.Post("/artisan/jobs/{id}/offline-grants", s.issueFieldGrant)
			r.Post("/artisan/jobs/{id}/offline-context", s.fieldContext)
			r.Post("/artisan/jobs/{id}/offline-revoke", s.revokeFieldDevice)
			r.Post("/artisan/jobs/{id}/offline-sync", s.syncField)
			r.Post("/artisan/jobs/{id}/offline-review", s.fieldReview)
			r.Post("/artisan/jobs/{id}/incidents", s.reportCase(false, true, true))
			r.Get("/complaints", s.ownReports(false))
			r.Post("/complaints", s.reportCase(false, false, false))
			r.Post("/incidents", s.reportCase(false, true, false))
			r.Post("/insurance/claims", s.openClaim(false))
			r.Get("/insurance/claims/{id}", s.readClaim(false))
			r.Post("/insurance/claims/{id}/evidence", s.claimAction(false, "EVIDENCE"))
			r.Post("/insurance/claims/{id}/refer", s.claimAction(false, "REFER"))
			r.Post("/insurance/claims/{id}/record-outcome", s.claimAction(false, "OUTCOME"))
			r.Post("/insurance/claims/{id}/work-response", s.claimWorkResponse(false))
			r.Get("/reviews", s.ownFeedback(true))
			r.Get("/quality/metrics", s.qualityMetrics)
			r.Post("/vendor/reviews/{id}/respond", s.feedbackReply("VENDOR"))
			r.Post("/artisan/reviews/{id}/respond", s.feedbackReply("ARTISAN"))
			r.Post("/reviews/{id}/challenge", s.feedbackReply("PROVIDER"))
			r.Get("/reviews/{id}/remediations", s.remediation)
			r.Post("/reviews/{id}/remediations", s.remediation)
			r.Get("/vendor/equipment", s.listEquipment)
			r.Post("/vendor/equipment", s.registerEquipment)
			r.Post("/vendor/equipment/{id}/inspections", s.inspectEquipment("inspections"))
			r.Post("/vendor/equipment/{id}/maintenance", s.inspectEquipment("maintenance"))
			r.Get("/vendor/rentals", s.listRentals(true))
			r.Post("/vendor/rentals/{id}/earnings", s.rentalAction("earnings", true))
			r.Post("/vendor/rentals/{id}/continuations", s.rentalContinuation)
			r.Post("/vendor/rentals/{id}/extend", s.rentalAction("extend", true))
			r.Post("/vendor/rentals/{id}/offer-replacement", s.rentalReplacement(true))
			r.Post("/vendor/rentals/{id}/dispatch", s.rentalAction("dispatch", true))
			r.Post("/vendor/rentals/{id}/handover", s.rentalAction("handover", true))
			r.Post("/vendor/rentals/{id}/report-damage", s.rentalAction("report-damage", true))
			r.Post("/vendor/rentals/{id}/decide-early-return", s.rentalAction("decide-early-return", true))
			r.Post("/vendor/rentals/{id}/return", s.rentalAction("return", true))
			r.Post("/vendor/rentals/{id}/inspect", s.rentalAction("inspect", true))
			r.Post("/vendor/rentals/{id}/close", s.rentalAction("close", true))
			r.Post("/vendor/orders/{id}/shipments", s.manageShipment("pick"))
			r.Post("/vendor/pick-lists", s.shipmentCommand("pick", true))
			r.Post("/vendor/packings", s.shipmentCommand("pack", true))
			r.Post("/vendor/returns/{id}/request-refund", s.requestGoodsRefund)
			r.Get("/vendor/customers", s.contactList(vendorRole))
			r.Post("/vendor/customers", s.newContact(vendorRole))
			r.Get("/vendor/customers/{id}", s.readContact(vendorRole, false))
			r.Patch("/vendor/customers/{id}", s.contactAction(vendorRole, "correct"))
			r.Post("/vendor/customers/{id}/notes", s.contactAction(vendorRole, "note"))
			r.Post("/vendor/customers/{id}/consent", s.contactAction(vendorRole, "consent"))
			r.Post("/vendor/customers/{id}/export-request", s.contactAction(vendorRole, "export"))
			r.Get("/vendor/customers/exports/{id}", s.readContact(vendorRole, true))
			r.Post("/vendor/customers/{id}/erase", s.contactAction(vendorRole, "erase"))
			r.Get("/artisan/customers", s.contactList(Role))
			r.Post("/artisan/customers", s.newContact(Role))
			r.Get("/artisan/customers/{id}", s.readContact(Role, false))
			r.Patch("/artisan/customers/{id}", s.contactAction(Role, "correct"))
			r.Post("/artisan/customers/{id}/notes", s.contactAction(Role, "note"))
			r.Post("/artisan/customers/{id}/consent", s.contactAction(Role, "consent"))
			r.Post("/artisan/customers/{id}/export-request", s.contactAction(Role, "export"))
			r.Get("/artisan/customers/exports/{id}", s.readContact(Role, true))
			r.Post("/artisan/customers/{id}/erase", s.contactAction(Role, "erase"))
			r.Post("/vendor/customers/{id}/receipts", s.contactAction(vendorRole, "receipt"))
			r.Patch("/vendor/suppliers/{id}", s.supplierPrivacy("correct"))
			r.Post("/vendor/suppliers/{id}/erase", s.supplierPrivacy("erase"))
			r.Post("/vendor/suppliers/{id}/export-request", s.supplierPrivacy("export"))
			r.Get("/vendor/suppliers/exports/{id}", s.supplierExport)
			r.Get("/vendor/suppliers/{id}/prices", s.supplierPrices)
			r.Post("/vendor/suppliers/{id}/prices", s.supplierPrice)
			r.Get("/vendor/suppliers/{id}/disputes", s.supplierDisputes)
			r.Post("/vendor/suppliers/{id}/disputes", s.supplierDispute)
			r.Get("/vendor/suppliers", s.supplierList)
			r.Post("/vendor/suppliers", s.newSupplier)
			r.Get("/vendor/suppliers/{id}/performance", s.supplierPerformance)
			r.Get("/conflicts/declarations", s.myConflictDeclarations)
			r.Post("/conflicts/declarations", s.declareConflict(false))
			r.Get("/vendor/project-supply", s.siteInvites)
			r.Post("/vendor/project-supply/{id}/bids", s.submitSiteBid)
			r.Post("/vendor/project-supply/{id}/dispatch", s.dispatchSiteOrder)
			r.Post("/vendor/project-supply/{id}/invoices", s.issueSiteInvoice)
			r.Get("/vendor/procurement/supplier-performance", s.supplierPerformance)
			r.Get("/vendor/procurement/supply-agreements", s.supplyList)
			r.Post("/vendor/procurement/supply-agreements", s.proposeSupply)
			r.Post("/vendor/procurement/supply-agreements/{id}/decide", s.decideSupply)
			r.Get("/vendor/procurement/suppliers", s.supplierList)
			r.Post("/vendor/procurement/suppliers", s.newSupplier)
			r.Get("/vendor/procurement/rfqs", s.rfqList)
			r.Post("/vendor/procurement/rfqs", s.newRFQ)
			r.Post("/vendor/procurement/rfqs/{id}/cancel", s.cancelRFQ)
			r.Get("/vendor/procurement/rfqs/{id}/bids", s.bidList)
			r.Post("/vendor/procurement/rfqs/{id}/bids", s.supplyBid(false))
			r.Post("/vendor/procurement/rfqs/{id}/clarifications", s.bidNote(false))
			r.Post("/vendor/procurement/rfqs/{id}/withdraw", s.bidNote(true))
			r.Post("/vendor/procurement/rfqs/{id}/awards", s.awardSupply)
			r.Get("/vendor/procurement/purchase-orders", s.purchaseList)
			r.Post("/vendor/procurement/purchase-orders", s.supplyBid(true))
			r.Post("/vendor/procurement/purchase-orders/{id}/changes", s.changePurchase(false))
			r.Post("/vendor/procurement/purchase-orders/{id}/changes/decide", s.changePurchase(true))
			r.Post("/vendor/procurement/purchase-orders/{id}/reorder", s.reorderPurchase)
			r.Post("/vendor/procurement/purchase-orders/{id}/dispatch", s.dispatchPurchase)
			r.Post("/vendor/procurement/purchase-orders/{id}/receive", s.purchaseAction("receive"))
			r.Post("/vendor/procurement/purchase-orders/{id}/return", s.purchaseAction("return"))
			r.Post("/vendor/procurement/purchase-orders/{id}/match-invoice", s.purchaseAction("match"))
			r.Post("/vendor/procurement/purchase-orders/{id}/invoice-requests", s.purchaseInvoice(false))
			r.Post("/vendor/procurement/purchase-orders/{id}/invoice-requests/cancel", s.purchaseInvoice(true))
			r.Post("/vendor/procurement/purchase-orders/{id}/cancel", s.purchaseAction("cancel"))
			r.Post("/vendor/products/{id}/recall", s.reportRecall)
			r.Get("/artisan/slots", s.workerCalendar)
			r.Post("/memberships/{id}/qualifications", s.qualifyWorker)
			r.Post("/memberships/{id}/shifts", s.offerShift)
			r.Get("/memberships/{id}/shifts", s.teamCalendar(false))
			r.Get("/memberships/{id}/performance", s.fieldPerformance)
			r.Get("/workspaces/{id}/shifts", s.teamCalendar(true))
			r.Post("/artisan/shifts/{id}/withdraw", s.withdrawShift)
			r.Get("/artisan/workforce/leave", s.workerLeave)
			r.Post("/artisan/workforce/leave", s.workerLeave)
			r.Post("/artisan/workforce/leave/{id}/cancel", s.cancelWorkerLeave)
			r.Post("/artisan/bookings/{id}/assign-crew", s.setCrew)
			r.Get("/artisan/manpower/offers", s.readOfferings)
			r.Post("/artisan/manpower/offers", s.saveOffering)
			r.Post("/artisan/manpower/requests/{id}/accept", s.clarifyJob(false, "INVITATION_ACCEPTED"))
			r.Post("/artisan/manpower/requests/{id}/quote", s.respondJob("quotes"))
			r.Get("/artisan/workforce/availability", s.workforceAvailability)
			r.Get("/artisan/workforce/alerts", s.workforceAlerts)
			r.Post("/artisan/jobs/{id}/assign-crew", s.setCrew)
			r.Post("/artisan/jobs/{id}/replace-worker", s.setCrew)
			r.Post("/artisan/jobs/{id}/timesheets", s.submitTimesheet)
			r.Post("/artisan/assignments/{id}/arrive", s.teamAttendance(true))
			r.Post("/artisan/assignments/{id}/depart", s.teamAttendance(false))
			r.Post("/artisan/assignments/{id}/timesheets", s.submitTimesheet)
			r.Post("/artisan/timesheets/{id}/review", s.reviewTimesheet)
			r.Get("/artisan/timesheets/{id}/payment", s.crewPayment)
			r.Post("/artisan/timesheets/{id}/payment", s.crewPayment)
			r.Get("/artisan/timesheets", s.timesheets)
			r.Get("/notifications/status", s.alertStatus)
			r.Get("/notification-status", s.noticeStatus)
			r.Post("/notifications/{id}/retry", s.retryNotice)
			r.Get("/notifications/preferences", s.noticePreferences)
			r.Put("/notifications/preferences", s.noticePreferences)
			r.Get("/workspaces/{id}/branches", s.workforceUnits("BRANCH"))
			r.Post("/workspaces/{id}/branches", s.workforceUnits("BRANCH"))
			r.Get("/workspaces/{id}/departments", s.workforceUnits("DEPARTMENT"))
			r.Post("/workspaces/{id}/departments", s.workforceUnits("DEPARTMENT"))
			r.Get("/workspaces/{id}/teams", s.workforceUnits("TEAM"))
			r.Post("/workspaces/{id}/teams", s.workforceUnits("TEAM"))
			r.Patch("/staff-units/{id}", s.changeStaffUnit(false))
			r.Post("/staff-units/{id}/retire", s.changeStaffUnit(true))
			r.Get("/workspaces/{id}/employees", s.employees)
			r.Put("/memberships/{id}/team", s.placeEmployee)
			r.Get("/workspaces/{id}/memberships", s.staffList(true))
			r.Post("/workspaces/{id}/invitations", s.inviteStaff)
			r.Get("/employees/custody", s.staffAssets)
			r.Post("/employees/{id}/custody", s.issueCustody)
			r.Post("/custody/{id}/receive", s.resolveCustody(true))
			r.Post("/custody/{id}/recover", s.resolveCustody(false))
			r.Get("/employees/handovers", s.staffExits)
			r.Post("/employees/{id}/handover", s.finishHandover)
			r.Get("/workspaces/{id}/approval-rules", s.stockRules)
			r.Post("/workspaces/{id}/approval-rules", s.changeStockRule)
			r.Get("/vendor/inventory/counterchecks", s.assignedCounts)
			r.Post("/vendor/inventory/counterchecks", s.verifyStockCount)
			r.Get("/workspaces/{id}/staff-roles", s.staffTemplates)
			r.Post("/workspaces/{id}/staff-roles", s.createStaffTemplate)
			r.Post("/staff-roles/{id}/retire", s.retireStaffTemplate)
			r.Get("/memberships", s.staffList(false))
			r.Get("/memberships/{id}", s.staffOverview)
			r.Post("/invitations/{id}/accept", s.staffDecision("accept"))
			r.Post("/invitations/{id}/decline", s.staffDecision("decline"))
			r.Post("/memberships/{id}/revoke", s.staffDecision("revoke"))
			r.Get("/artisan/trade-mappings", s.tradeMappings)
			r.Get("/artisan/emergency/availability", s.readDispatch)
			r.Put("/artisan/emergency/availability", s.setDispatch)
			r.Get("/artisan/jobs/{id}/source", s.jobOrigin)
			r.Get("/artisan/job-requests", s.listJobRequests(true))
			r.Post("/artisan/job-requests/{id}/interest", s.clarifyJob(false, "INTEREST"))
			r.Post("/artisan/job-requests/{id}/accept-invitation", s.clarifyJob(false, "INVITATION_ACCEPTED"))
			r.Post("/artisan/job-requests/{id}/clarify", s.clarifyJob(false, "CLARIFY"))
			r.Get("/artisan/job-requests/{id}/clarifications", s.readJobClarifications(false))
			r.Post("/artisan/job-requests/{id}/assess", s.respondJob("assess"))
			r.Post("/artisan/job-requests/{id}/decline", s.respondJob("decline"))
			r.Post("/artisan/job-requests/{id}/quotes", s.respondJob("quotes"))
			r.Post("/artisan/job-requests/{id}/withdraw", s.respondJob("withdraw"))
			r.Get("/artisan/bookings/{id}/payment", s.bookingPayment(true))
			r.Post("/artisan/bookings/{id}/earnings", s.bookingEarnings)
			r.Get("/artisan/calendar", s.serviceCalendar)
			r.Post("/artisan/calendar/route-suggestions", s.suggestServiceRoute)
			r.Post("/artisan/jobs/{id}/delay", s.reportDelay)
			r.Post("/artisan/jobs/{id}/check-out", s.visitAction("submit", false))
			r.Post("/artisan/bookings/{id}/visit/report-arrival", s.reportArrival)
			r.Post("/artisan/bookings/{id}/visit/check-in", s.visitAction("check-in", false))
			r.Post("/artisan/bookings/{id}/visit/access-denied", s.visitAction("access-denied", false))
			r.Post("/artisan/bookings/{id}/visit/start", s.visitAction("start", false))
			r.Post("/artisan/jobs/{id}/progress", s.visitAction("progress", false))
			r.Post("/artisan/bookings/{id}/visit/pause", s.visitAction("pause", false))
			r.Post("/artisan/bookings/{id}/visit/resume", s.visitAction("resume", false))
			r.Post("/artisan/bookings/{id}/visit/submit", s.visitAction("submit", false))
			r.Get("/artisan/assets/{id}/service-history", s.assetHistory)
			r.Post("/artisan/jobs/{id}/asset-record", s.recordAsset)
			r.Get("/artisan/warranties", s.artisanWarranties)
			r.Get("/artisan/service-warranties", s.serviceWarranties(false))
			r.Post("/artisan/jobs/{id}/service-warranties", s.offerWarranty)
			r.Post("/artisan/service-warranties/{id}/extend", s.extendWarranty)
			r.Post("/artisan/claims/{id}/revisit", s.workmanshipRevisit)
			r.Post("/artisan/claims/{id}/diagnose", s.decideClaim("inspect", true))
			r.Post("/artisan/claims/{id}/resolve", s.decideClaim("resolve", true))
			r.Post("/artisan/claims/{id}/reject", s.decideClaim("reject", true))
			r.Post("/artisan/bookings/{id}/visit/propose-return", s.visitAction("propose-return", false))
			r.Post("/artisan/bookings/{id}/visit/propose-change", s.visitAction("propose-change", false))
			r.Post("/artisan/bookings/{id}/visit/withdraw-change", s.visitAction("withdraw-change", false))
			r.Post("/artisan/occurrences/{id}/reschedule", s.visitAction("propose-reschedule", false))
			r.Post("/artisan/contracts/quote", s.quoteContract)
			r.Get("/artisan/contracts", s.contracts(true))
			r.Get("/artisan/contracts/{id}/occurrences", s.contracts(true))
			r.Get("/artisan/bookings", s.listBookings(true))
			r.Post("/artisan/services/{id}/slots", s.addServiceSlot)
			r.Post("/artisan/slots/{id}/close", s.closeServiceSlot)
			r.Get("/artisan/services", s.readOfferings)
			r.Post("/artisan/services", s.saveOffering)
			r.Get("/artisan/services/{id}", s.readOfferings)
			r.Get("/artisan/services/{id}/schema", s.readOfferings)
			r.Patch("/artisan/services/{id}", s.saveOffering)
			r.Post("/artisan/services/{id}/submit", s.transitionOffering("submit"))
			r.Post("/artisan/services/{id}/publish", s.transitionOffering("publish"))
			r.Post("/artisan/services/{id}/pause", s.transitionOffering("pause"))
			r.Get("/vendor/goods-schedules", s.sellerGoodsSchedules)
			r.Get("/vendor/goods-schedules/{id}", s.readGoodsSchedule(false))
			r.Post("/vendor/goods-schedules/{id}/offer", s.proposeGoodsSchedule)
			r.Get("/vendor/warranties", s.productWarranties)
			r.Post("/vendor/warranties/{id}/extensions", s.offerExtension)
			r.Get("/vendor/procurement/purchase-orders/{id}/warranty-extensions", s.supplierExtensions)
			r.Post("/vendor/warranty-extensions/{id}/respond", s.signExtension(true))
			r.Post("/vendor/claims/{id}/inspect", s.decideProductClaim("inspect"))
			r.Post("/vendor/claims/{id}/visits", s.warrantyVisit)
			r.Post("/vendor/claims/{id}/resolve", s.decideProductClaim("resolve"))
			r.Post("/vendor/claims/{id}/reject", s.decideProductClaim("reject"))
			r.Get("/vendor/returns", s.fulfilmentQueue(true))
			r.Get("/vendor/returns/{id}", s.readReturn)
			r.Get("/vendor/returns/{id}/collection", s.returnCollection)
			r.Post("/vendor/returns/{id}/supplier-claim", s.supplierReturnClaim)
			r.Get("/vendor/procurement/purchase-orders/{id}/return-claims", s.supplierReturnClaims)
			r.Post("/vendor/supplier-claims/{id}/respond", s.respondSupplierClaim)
			r.Post("/vendor/returns/{id}/replace", s.offerReplacement)
			r.Post("/vendor/returns/{id}/authorize", s.handleReturn("authorize"))
			r.Post("/vendor/returns/{id}/receive", s.handleReturn("receive"))
			r.Post("/vendor/returns/{id}/inspect", s.handleReturn("inspect"))
			r.Get("/vendor/shipments", s.fulfilmentQueue(false))
			r.Get("/vendor/shipments/{id}", s.packingSlip)
			r.Post("/vendor/delivery-routes", s.createDeliveryRoute)
			r.Get("/vendor/delivery-routes/{id}", s.deliveryRoute)
			r.Post("/vendor/shipments/{id}/quote", s.transportAction("quote"))
			r.Post("/vendor/shipments/{id}/book", s.transportAction("book"))
			r.Post("/vendor/shipments/{id}/dispatch", s.transportAction("dispatch"))
			r.Get("/vendor/shipments/{id}/delivery-instructions", s.deliveryInstructions)
			r.Post("/vendor/shipments/{id}/delivered", s.transportAction("delivered"))
			r.Post("/vendor/shipments/{id}/fail", s.transportAction("fail"))
			r.Post("/vendor/shipments/{id}/cancel-delivery", s.transportAction("cancel_transport"))
			r.Post("/vendor/shipments/{id}/pack", s.manageShipment("pack"))
			r.Post("/vendor/shipments/{id}/cancel", s.manageShipment("cancel"))
			r.Post("/vendor/shipments/{id}/record-proof", s.manageShipment("record-proof"))
			r.Get("/vendor/managed-supply", s.managedRequests)
			r.Post("/vendor/managed-supply/{id}/claim", s.sellerSupplyClaim)
			r.Post("/vendor/managed-supply/{id}/invoice", s.issueSupplyInvoice)
			r.Post("/vendor/managed-supply/{id}/dispatch", s.dispatchSupply)
			r.Get("/vendor/orders", s.sellerOrders)
			r.Get("/vendor/orders/{id}", s.sellerOrders)
			r.Post("/vendor/orders/{id}/earnings", s.authorizeEarnings)
			r.Post("/vendor/orders/{id}/confirm", s.decideOrder(false))
			r.Get("/vendor/orders/{id}/notes", s.orderNotes)
			r.Post("/vendor/orders/{id}/notes", s.orderNotes)
			r.Post("/vendor/orders/{id}/line-cancellations", s.decideLineCancellation)
			r.Post("/vendor/orders/{id}/cancel", s.decideOrder(true))
			r.Get("/vendor/pickup-windows", s.pickupWindows)
			r.Get("/vendor/custom-orders", s.factoryOrders(false))
			r.Get("/vendor/custom-orders/{id}", s.factoryDetail(false))
			r.Post("/vendor/custom-orders", s.createFactoryOrder(false))
			r.Post("/vendor/custom-orders/{id}/specifications", s.changeFactoryOrder("specifications", false))
			r.Post("/vendor/custom-orders/{id}/variations", s.changeFactoryOrder("variations", false))
			r.Post("/vendor/custom-orders/{id}/changes", s.changeFactoryOrder("changes", false))
			r.Post("/vendor/custom-orders/{id}/quote", s.changeFactoryOrder("quote", false))
			r.Post("/vendor/custom-orders/{id}/earnings", s.changeFactoryOrder("earnings", false))
			r.Post("/vendor/custom-orders/{id}/dispatch", s.changeFactoryOrder("dispatch", false))
			r.Post("/vendor/custom-orders/{id}/return-refund", s.changeFactoryOrder("return-refund", false))
			r.Post("/vendor/custom-orders/{id}/remedy", s.changeFactoryOrder("remedy", false))
			r.Post("/vendor/custom-orders/{id}/cancel", s.changeFactoryOrder("cancel", false))
			r.Post("/vendor/production-orders", s.changeFactoryOrder("plan", false))
			r.Get("/vendor/production-orders/{id}", s.factoryDetail(false))
			r.Post("/vendor/production-orders/{id}/consume", s.changeFactoryOrder("consume", false))
			r.Post("/vendor/production-orders/{id}/steps", s.changeFactoryOrder("steps", false))
			r.Post("/vendor/production-orders/{id}/quality-check", s.changeFactoryOrder("quality-check", false))
			r.Post("/vendor/production-orders/{id}/complete", s.changeFactoryOrder("complete", false))
			r.Post("/vendor/pickup-windows", s.createPickupWindow)
			r.Post("/vendor/pickup-windows/{id}/close", s.closePickupWindow)
			r.Get("/vendor/pos/registers", s.registers)
			r.Post("/vendor/pos/registers", s.newRegister)
			r.Post("/vendor/pos/registers/{id}/supervisors", s.posSupervisor)
			r.Post("/vendor/pos/approve-cart", s.approveCart)
			r.Get("/vendor/pos/registers/{id}/stock", s.posSKU)
			r.Post("/vendor/pos/shifts", s.openTill)
			r.Post("/vendor/pos/electronic", s.createCharge)
			r.Get("/vendor/pos/electronic/{id}", s.readCharge(false))
			r.Post("/vendor/pos/electronic/{id}/earnings", s.chargeEarnings)
			r.Post("/vendor/pos/sales", s.posSale(false))
			r.Post("/vendor/pos/sync", s.posSale(true))
			r.Get("/vendor/pos/receipts/{id}", s.readPOS)
			r.Get("/vendor/pos/shifts/{id}/receipts", s.tillReceipts)
			r.Post("/vendor/pos/shifts/{id}/close", s.settleTill(false))
			r.Post("/vendor/pos/shifts/{id}/approve-variance", s.settleTill(true))
			r.Post("/vendor/pos/sales/{id}/void", s.adjustReceipt("VOID"))
			r.Post("/vendor/pos/sales/{id}/return", s.adjustReceipt("RETURN"))
			r.Post("/vendor/pos/sales/{id}/dismiss", s.adjustReceipt("DISMISS"))
			r.Get("/vendor/warehouses", s.vendorStockList)
			r.Get("/vendor/transfers", s.listTransfers)
			r.Post("/vendor/transfers", s.warehouseTransfer("request"))
			r.Post("/vendor/transfers/{id}/dispatch", s.warehouseTransfer("dispatch"))
			r.Post("/vendor/transfers/{id}/resolve", s.warehouseTransfer("resolve"))
			r.Post("/vendor/transfers/{id}/cancel", s.warehouseTransfer("cancel"))
			r.Post("/vendor/transfers/{id}/receive", s.warehouseTransfer("receive"))
			r.Post("/vendor/warehouses", s.createWarehouse)
			r.Patch("/vendor/warehouses/{id}", s.changeWarehouse(false))
			r.Post("/vendor/warehouses/{id}/close", s.changeWarehouse(true))
			r.Get("/vendor/warehouses/{id}/bins", s.listBins)
			r.Post("/vendor/warehouses/{id}/bins", s.binCommand("create"))
			r.Post("/vendor/warehouses/{id}/bins/retire", s.binCommand("retire"))
			r.Post("/vendor/warehouses/{id}/putaway", s.binCommand("putaway"))
			r.Get("/vendor/inventory", s.vendorStockList)
			r.Get("/workspaces/{id}/inventory-valuations", s.stockValuations)
			r.Post("/workspaces/{id}/inventory-valuations", s.stockValuations)
			r.Get("/vendor/inventory/valuations/{id}/lines", s.stockValuationLines)
			r.Get("/vendor/inventory/alerts", s.stockAlerts)
			r.Get("/vendor/inventory/replenishment", s.replenishment)
			r.Post("/vendor/inventory/replenishment", s.setReplenishment)
			r.Get("/vendor/inventory/{id}/reconciliation", s.reconcileLot)
			r.Post("/vendor/inventory/receive", s.receiveStock)
			r.Post("/vendor/receipts", s.receiveStock)
			r.Get("/vendor/receipts/{id}", s.warehouseRecord(receiptDetail))
			r.Get("/vendor/warehouses/{id}/operations", s.warehouseRecord(warehouseOperations))
			r.Post("/vendor/pickups/{id}/handover", s.manageShipment("record-proof"))
			r.Get("/vendor/inventory/counting-lots", s.countingLots)
			r.Get("/vendor/inventory/counts", s.stockCounts)
			r.Post("/vendor/inventory/counts", s.submitCount)
			r.Post("/vendor/inventory/adjust", s.decideCount)
			r.Get("/vendor/inventory/conditions", s.conditionHistory)
			r.Post("/vendor/inventory/conditions", s.isolateStock)
			r.Post("/vendor/inventory/conditions/{id}/clear", s.clearCondition)
			r.Post("/vendor/inventory/reserve", s.reserveStock)
			r.Post("/vendor/reservations/{id}/release", s.releaseStock)
			r.Get("/onboarding", s.listOnboarding)
			r.Post("/onboarding", s.startOnboarding)
			r.Get("/onboarding/{id}", s.getOnboarding)
			r.Put("/onboarding/{id}/role-details/{role}", s.saveOnboardingRole)
			r.Post("/onboarding/{id}/submit", s.submitOnboarding)
			r.Post("/roles/applications", s.startAdditionalRole)
			r.Post("/workspaces", s.createBusinessWorkspace)
			r.Get("/workspaces/{id}/onboarding", s.getWorkspaceOnboarding)
			r.Get("/workspaces/{id}", s.getProviderWorkspace)
			r.Patch("/workspaces/{id}", s.saveProviderWorkspace)
			r.Post("/workspaces/{id}/select", s.selectProviderWorkspace)
			r.Post("/workspaces/{id}/verification-cases", s.openWorkspaceVerification)
			r.Get("/workspaces/{id}/verification-cases", s.listWorkspaceVerifications)
			r.Post("/workspaces/{id}/verification-uploads", s.initiateWorkspaceVerificationUpload)
			r.Get("/workspaces/{id}/verification-uploads/{media_id}", s.getWorkspaceVerificationUpload)
			r.Post("/workspaces/{id}/verification-uploads/{media_id}/complete", s.completeWorkspaceVerificationUpload)
			r.Get("/verification-cases/{id}", s.getWorkspaceVerification)
			r.Post("/verification-cases/{id}/reapply", s.replaceEvidence)
			r.Post("/verification-cases/{id}/renew", s.renewEvidence)
			r.Post("/verification-cases/{id}/registration-correction", s.correctRegistration)
			r.Post("/verification-cases/{id}/representatives", s.changeRepresentatives)
			r.Post("/verification-cases/{id}/appeal", s.proofAppeal)
			r.Get("/verification-cases/{id}/appeal", s.proofAppeal)
			r.Post("/verification-cases/{id}/submit", s.submitWorkspaceVerification)
			r.Post("/verification-cases/{id}/refresh", s.refreshWorkspaceVerification)
			r.Post("/verification-cases/{id}/eligibility-review", s.reviewEligibility)
			r.Get("/workspaces/{id}/roles", s.workspaceRoles)
			r.Get("/capabilities", s.capabilities)
			r.Post("/roles/{id}/categories", s.expandRole)
			r.Post("/roles/{id}/pause", s.changeRole("pause"))
			r.Post("/roles/{id}/renew", s.changeRole("renew"))
			r.Post("/roles/{id}/withdraw", s.requestPrivacy("WITHDRAW"))
			r.Group(func(r chi.Router) {
				r.Use(domainkit.RequireRole(Role))
				r.Get("/profile", s.getProfile)
				r.Put("/profile", s.putProfile)
				r.Post("/profile/verification", s.startVerification)
				r.Post("/profile/verification/refresh", s.refreshVerification)
				r.Get("/work-requests", s.listWork)
				r.Get("/work-requests/{id}", s.getWork)
				r.Get("/work-requests/{id}/payment", s.businessPayment)
				r.Post("/work-requests/{id}/accept", s.action("ACCEPT"))
				r.Post("/work-requests/{id}/decline", s.action("DECLINE"))
				r.Post("/work-requests/{id}/arrive", s.action("ARRIVE"))
				r.Post("/work-requests/{id}/complete", s.action("COMPLETE"))
				r.Post("/work-requests/{id}/evidence", s.addEvidence)
				r.Get("/quote-requests", s.listQuotes)
				r.Post("/quote-requests/{id}/submit", s.submitQuote)
				r.Get("/warranties", s.listWarranties)
				r.Get("/owner-work-requests", s.listOwnerWork)
				r.Get("/owner-work-requests/{id}", s.getOwnerWork)
				r.Get("/owner-work-requests/{id}/payment", s.getOwnerWorkPayment)
				r.Post("/owner-work-requests/{id}/quotes", s.submitOwnerQuote)
				r.Post("/owner-work-requests/{id}/job-events", s.recordOwnerJobEvent)
			})
		},
		InternalCallers: []platform.Service{platform.ProfessionalServicesService, platform.BusinessOperationsService, platform.AdminService, platform.PropertyManagerService, platform.IndividualOwnerService, platform.MarketplaceService},
		Internal: func(r chi.Router) {
			r.Get("/vendor-artisan/project-supply/contracts/{id}/progress", onlyCallers(s.projectProgress, platform.ProfessionalServicesService))
			r.Get("/vendor-artisan/project-supply/contracts/{id}/completion", onlyCallers(s.projectCompletion, platform.ProfessionalServicesService))
			r.Post("/vendor-artisan/project-supply/evidence", onlyCallers(s.projectPhoto, platform.ProfessionalServicesService, platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Post("/vendor-artisan/project-supply/seal", onlyCallers(s.sealProjectSchedule, platform.ProfessionalServicesService))
			r.Post("/vendor-artisan/project-supply/requests", onlyCallers(s.requestProject(false), platform.ProfessionalServicesService))
			r.Post("/vendor-artisan/artisan/work-packages/requests", onlyCallers(s.requestProject(true), platform.ProfessionalServicesService))
			r.Get("/vendor-artisan/project-supply/{id}", onlyCallers(s.readSupply, platform.ProfessionalServicesService))
			r.Post("/vendor-artisan/project-supply/{id}/declarations", onlyCallers(s.declareConflict(true), platform.ProfessionalServicesService))
			r.Post("/vendor-artisan/project-supply/{id}/awards", onlyCallers(s.awardSiteOrder, platform.ProfessionalServicesService))
			r.Post("/vendor-artisan/project-supply/{id}/receipts", onlyCallers(s.siteEntry(true), platform.ProfessionalServicesService))
			r.Post("/vendor-artisan/project-supply/{id}/usage", onlyCallers(s.siteEntry(false), platform.ProfessionalServicesService))
			r.Post("/vendor-artisan/project-supply/{id}/match-invoice", onlyCallers(s.matchSiteInvoice, platform.ProfessionalServicesService))
			r.Post("/vendor-artisan/project-supply/{id}/accept", onlyCallers(s.decideJob("accept"), platform.ProfessionalServicesService))
			r.Post("/vendor-artisan/project-supply/{id}/cancel", onlyCallers(s.decideJob("cancel"), platform.ProfessionalServicesService))
			r.Post("/vendor-artisan/project-supply/{id}/visit/authorize", onlyCallers(s.visitAction("authorize", true), platform.ProfessionalServicesService))
			r.Post("/vendor-artisan/project-supply/{id}/visit/revoke", onlyCallers(s.visitAction("revoke", true), platform.ProfessionalServicesService))
			r.Post("/vendor-artisan/project-supply/{id}/visit/accept", onlyCallers(s.visitAction("accept", true), platform.ProfessionalServicesService))
			r.Post("/vendor-artisan/project-supply/{id}/visit/rework", onlyCallers(s.visitAction("rework", true), platform.ProfessionalServicesService))

			r.Get("/vendor-artisan/commands/{id}", onlyCallers(s.recoveryRead(true), platform.AdminService))
			r.Get("/vendor-artisan/worker-observations", onlyCallers(s.workerObservations, platform.AdminService))
			r.Get("/vendor-artisan/reconciliation/{id}", onlyCallers(s.recoveryRead(false), platform.AdminService))
			r.Post("/vendor-artisan/reconciliation/{id}/replay", onlyCallers(s.recoverEvent, platform.AdminService))
			r.Get("/vendor-artisan/managed-supply/wholesale", onlyCallers(s.managedWholesale, platform.BusinessOperationsService))
			r.Get("/vendor-artisan/managed-supply/products", onlyCallers(s.publicProducts, platform.PropertyManagerService, platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Get("/vendor-artisan/managed-supply/services", onlyCallers(s.publicServices, platform.PropertyManagerService, platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Get("/vendor-artisan/managed-supply/equipment", onlyCallers(s.managedEquipment, platform.PropertyManagerService, platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Get("/vendor-artisan/managed-supply/vendors", onlyCallers(s.managedVendors, platform.PropertyManagerService, platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Post("/vendor-artisan/procurement/requests", onlyCallers(s.publishBusinessRFQ, platform.BusinessOperationsService, platform.IndividualOwnerService))
			r.Get("/vendor-artisan/procurement/requests/{id}", onlyCallers(s.readBusinessRFQ, platform.BusinessOperationsService, platform.IndividualOwnerService))
			r.Post("/vendor-artisan/procurement/awards", onlyCallers(s.businessAward, platform.BusinessOperationsService, platform.IndividualOwnerService))
			r.Post("/vendor-artisan/managed-supply", onlyCallers(s.managedDispatch, platform.PropertyManagerService, platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Get("/vendor-artisan/managed-supply/{id}/status", onlyCallers(s.sourceSupplyStatus, platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Post("/vendor-artisan/managed-supply/{id}/decision", onlyCallers(s.sourceSupplyDecision, platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Post("/vendor-artisan/managed-supply/{id}/accept", onlyCallers(s.decideJob("accept"), platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Get("/vendor-artisan/managed-supply/{id}/visit", onlyCallers(s.managedVisitStatus, platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Get("/vendor-artisan/managed-supply/{id}/manager-feedback", onlyCallers(s.managerFeedback, platform.PropertyManagerService))
			r.Post("/vendor-artisan/managed-supply/{id}/manager-feedback", onlyCallers(s.managerFeedback, platform.PropertyManagerService))
			r.Get("/vendor-artisan/managed-supply/{id}/visit/feedback", onlyCallers(s.managedFeedback, platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Post("/vendor-artisan/managed-supply/{id}/visit/feedback", onlyCallers(s.managedFeedback, platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Post("/vendor-artisan/managed-supply/{id}/visit/evidence", onlyCallers(s.managedVisitPhoto, platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Post("/vendor-artisan/managed-supply/{id}/visit/authorize", onlyCallers(s.visitAction("authorize", true), platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Post("/vendor-artisan/managed-supply/{id}/visit/revoke", onlyCallers(s.visitAction("revoke", true), platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Post("/vendor-artisan/managed-supply/{id}/visit/no-show", onlyCallers(s.visitAction("no-show", true), platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Post("/vendor-artisan/managed-supply/{id}/visit/accept", onlyCallers(s.visitAction("accept", true), platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Post("/vendor-artisan/managed-supply/{id}/visit/rework", onlyCallers(s.visitAction("rework", true), platform.IndividualOwnerService, platform.BusinessOperationsService))
			r.Get("/vendor-artisan/managed-supply/{id}", onlyCallers(s.managedState, platform.PropertyManagerService))
			r.Get("/artisans/search", s.internalSearch)
			r.Get("/vendor-artisan/artisans", onlyCallers(s.marketplaceArtisanSearch, platform.MarketplaceService))
			r.Get("/vendor-artisan/services/{id}/price-preview", onlyCallers(s.servicePreview, platform.MarketplaceService))
			r.Get("/vendor-artisan/services/{id}/slots", onlyCallers(s.serviceAvailability, platform.MarketplaceService))
			r.Get("/vendor-artisan/job-requests", onlyCallers(s.listJobRequests(false), platform.MarketplaceService))
			r.Post("/vendor-artisan/job-requests", onlyCallers(s.requestJob, platform.MarketplaceService))
			r.Get("/vendor-artisan/job-requests/{id}/clarifications", onlyCallers(s.readJobClarifications(true), platform.MarketplaceService))
			r.Post("/vendor-artisan/job-requests/{id}/clarify", onlyCallers(s.clarifyJob(true, "CLARIFY"), platform.MarketplaceService))
			r.Post("/vendor-artisan/job-requests/{id}/accept", onlyCallers(s.decideJob("accept"), platform.MarketplaceService))
			r.Post("/vendor-artisan/job-requests/{id}/cancel", onlyCallers(s.decideJob("cancel"), platform.MarketplaceService))
			r.Get("/vendor-artisan/pos-charges/{id}", onlyCallers(s.readCharge(true), platform.MarketplaceService))
			r.Post("/vendor-artisan/pos-charges/{id}", onlyCallers(s.acceptCharge, platform.MarketplaceService))
			r.Get("/vendor-artisan/bookings/{id}/payment", onlyCallers(s.bookingPayment(false), platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/{id}/payment", onlyCallers(s.authorizeBookingPayment, platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/{id}/visit/authorize", onlyCallers(s.visitAction("authorize", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/{id}/visit/revoke", onlyCallers(s.visitAction("revoke", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/{id}/visit/no-show", onlyCallers(s.visitAction("no-show", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/{id}/visit/accept", onlyCallers(s.visitAction("accept", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/{id}/visit/rework", onlyCallers(s.visitAction("rework", true), platform.MarketplaceService))
			r.Get("/vendor-artisan/service-warranties", onlyCallers(s.serviceWarranties(true), platform.MarketplaceService))
			r.Post("/vendor-artisan/service-warranties/{id}/actions", onlyCallers(s.buyerWarranty, platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/{id}/claims", onlyCallers(s.workmanshipClaim, platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/{id}/visit/accept-return", onlyCallers(s.visitAction("accept-return", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/{id}/visit/decline-return", onlyCallers(s.visitAction("decline-return", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/{id}/visit/approve-change", onlyCallers(s.visitAction("approve-change", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/{id}/visit/raise-cap", onlyCallers(s.visitAction("raise-cap", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/{id}/visit/decline-change", onlyCallers(s.visitAction("decline-change", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/{id}/evidence", onlyCallers(s.visitEvidence, platform.MarketplaceService))
			r.Get("/vendor-artisan/contracts/{id}/quote", onlyCallers(s.readContractQuote, platform.MarketplaceService))
			r.Post("/vendor-artisan/occurrences/{id}/reschedule", onlyCallers(s.visitAction("accept-reschedule", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/occurrences/{id}/decline-reschedule", onlyCallers(s.visitAction("decline-reschedule", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/occurrences/{id}/report-missed", onlyCallers(s.visitAction("report-missed", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/contracts/{id}/accept", onlyCallers(s.buyerBooking("contract-accept"), platform.MarketplaceService))
			r.Post("/vendor-artisan/contracts/{id}/terminate", onlyCallers(s.manageContract("terminate"), platform.MarketplaceService))
			r.Get("/vendor-artisan/contracts", onlyCallers(s.contracts(false), platform.MarketplaceService))
			r.Get("/vendor-artisan/contracts/{id}/occurrences", onlyCallers(s.contracts(false), platform.MarketplaceService))
			r.Post("/vendor-artisan/contracts/{id}/pause", onlyCallers(s.manageContract("pause"), platform.MarketplaceService))
			r.Post("/vendor-artisan/contracts/{id}/resume", onlyCallers(s.manageContract("resume"), platform.MarketplaceService))
			r.Post("/vendor-artisan/contracts/{id}/renew", onlyCallers(s.manageContract("renew"), platform.MarketplaceService))
			r.Get("/vendor-artisan/bookings", onlyCallers(s.listBookings(false), platform.MarketplaceService))
			r.Post("/vendor-artisan/restriction-notices/{id}", onlyCallers(s.restrictionRecipients, platform.MarketplaceService))
			r.Get("/vendor-artisan/booking-activity/{id}", onlyCallers(s.appointmentAlert, platform.MarketplaceService))
			r.Get("/vendor-artisan/products/{id}/reviews", onlyCallers(s.listingReviews("VENDOR"), platform.MarketplaceService))
			r.Get("/vendor-artisan/services/{id}/reviews", onlyCallers(s.listingReviews("ARTISAN"), platform.MarketplaceService))
			r.Get("/vendor-artisan/risk/alerts", onlyCallers(s.riskAlerts, platform.MarketplaceService))
			r.Post("/vendor-artisan/admin/listings/{id}/document", onlyCallers(s.moderationEvidence, platform.AdminService))
			r.Get("/vendor-artisan/admin/roles/{id}/oversight", onlyCallers(s.providerOversight, platform.AdminService))
			r.Post("/vendor-artisan/admin/decisions", onlyCallers(s.adminDecision, platform.AdminService))
			r.Get("/vendor-artisan/resident-visits/{id}", onlyCallers(s.residentVisits, platform.MarketplaceService))
			r.Post("/vendor-artisan/resident-visits/{id}", onlyCallers(s.residentVisits, platform.MarketplaceService))
			r.Get("/vendor-artisan/complaints", onlyCallers(s.ownReports(true), platform.MarketplaceService))
			r.Post("/vendor-artisan/complaints", onlyCallers(s.reportCase(true, false, false), platform.MarketplaceService))
			r.Post("/vendor-artisan/incidents", onlyCallers(s.reportCase(true, true, false), platform.MarketplaceService))
			r.Post("/vendor-artisan/insurance/claims", onlyCallers(s.openClaim(true), platform.MarketplaceService))
			r.Get("/vendor-artisan/insurance/claims/{id}", onlyCallers(s.readClaim(true), platform.MarketplaceService))
			r.Post("/vendor-artisan/insurance/claims/{id}/evidence", onlyCallers(s.claimAction(true, "EVIDENCE"), platform.MarketplaceService))
			r.Post("/vendor-artisan/insurance/claims/{id}/refer", onlyCallers(s.claimAction(true, "REFER"), platform.MarketplaceService))
			r.Post("/vendor-artisan/insurance/claims/{id}/record-outcome", onlyCallers(s.claimAction(true, "OUTCOME"), platform.MarketplaceService))
			r.Get("/vendor-artisan/insurance/claims/{id}/notice", onlyCallers(s.claimNotice, platform.MarketplaceService))
			r.Post("/vendor-artisan/insurance/claims/{id}/work-response", onlyCallers(s.claimWorkResponse(true), platform.MarketplaceService))
			r.Get("/vendor-artisan/reviews", onlyCallers(s.ownFeedback(false), platform.MarketplaceService))
			r.Post("/vendor-artisan/reviews", onlyCallers(s.submitFeedback(false), platform.MarketplaceService))
			r.Post("/vendor-artisan/reviews/{id}/challenge", onlyCallers(s.feedbackReply("BUYER"), platform.MarketplaceService))
			r.Post("/vendor-artisan/risk/report", onlyCallers(s.submitFeedback(true), platform.MarketplaceService))
			r.Get("/vendor-artisan/customer-rfqs", onlyCallers(s.customerRFQHistory, platform.MarketplaceService))
			r.Post("/vendor-artisan/customer-rfqs", onlyCallers(s.customerRFQ, platform.MarketplaceService))
			r.Get("/vendor-artisan/customer-rfqs/{id}", onlyCallers(s.readCustomerRFQ, platform.MarketplaceService))
			r.Post("/vendor-artisan/customer-rfqs/{id}/cancel", onlyCallers(s.cancelCustomerRFQ, platform.MarketplaceService))
			r.Get("/vendor-artisan/rental-catalogue", onlyCallers(s.publicRentals, platform.MarketplaceService))
			r.Get("/vendor-artisan/equipment", onlyCallers(s.rentalCatalogue, platform.MarketplaceService))
			r.Get("/vendor-artisan/rentals", onlyCallers(s.listRentals(false), platform.MarketplaceService))
			r.Get("/vendor-artisan/rentals/{id}", onlyCallers(s.rentalRead, platform.MarketplaceService))
			r.Post("/vendor-artisan/rentals/{id}/authorize", onlyCallers(s.rentalAction("authorize", false), platform.MarketplaceService))
			r.Post("/vendor-artisan/rentals/quote", onlyCallers(s.quoteRental, platform.MarketplaceService))
			r.Post("/vendor-artisan/rentals/{id}/reserve", onlyCallers(s.rentalAction("reserve", false), platform.MarketplaceService))
			r.Post("/vendor-artisan/rentals/{id}/cancel", onlyCallers(s.rentalAction("cancel", false), platform.MarketplaceService))
			r.Post("/vendor-artisan/rentals/{id}/confirm", onlyCallers(s.rentalAction("confirm", false), platform.MarketplaceService))
			r.Post("/vendor-artisan/rentals/{id}/approve-extension", onlyCallers(s.rentalAction("approve-extension", false), platform.MarketplaceService))
			r.Post("/vendor-artisan/rentals/{id}/accept-replacement", onlyCallers(s.rentalReplacement(false), platform.MarketplaceService))
			r.Post("/vendor-artisan/rentals/{id}/receive", onlyCallers(s.rentalAction("receive", false), platform.MarketplaceService))
			r.Post("/vendor-artisan/rentals/{id}/request-early-return", onlyCallers(s.rentalAction("request-early-return", false), platform.MarketplaceService))
			r.Post("/vendor-artisan/rentals/{id}/breakdown", onlyCallers(s.rentalAction("breakdown", false), platform.MarketplaceService))
			r.Post("/vendor-artisan/rentals/{id}/accept-damage", onlyCallers(s.rentalAction("accept-damage", false), platform.MarketplaceService))
			r.Post("/vendor-artisan/rentals/{id}/dispute", onlyCallers(s.rentalAction("dispute", false), platform.MarketplaceService))
			r.Post("/vendor-artisan/rentals/{id}/remedy", onlyCallers(s.rentalAction("remedy", false), platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/hold", onlyCallers(s.buyerBooking("hold"), platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/{id}/accept", onlyCallers(s.buyerBooking("accept"), platform.MarketplaceService))
			r.Post("/vendor-artisan/bookings/{id}/cancel", onlyCallers(s.buyerBooking("cancel"), platform.MarketplaceService))
			r.Get("/vendor-artisan/services", onlyCallers(s.publicServices, platform.MarketplaceService))
			r.Get("/vendor-artisan/services/{id}", onlyCallers(s.publicServices, platform.MarketplaceService))
			r.Get("/vendor-artisan/storefronts", onlyCallers(s.profileDirectory, platform.MarketplaceService))
			r.Get("/vendor-artisan/storefronts/{id}", onlyCallers(s.profileDirectory, platform.MarketplaceService))
			r.Get("/vendor-artisan/storefronts/{id}/image", onlyCallers(s.profileImage, platform.MarketplaceService))
			r.Get("/vendor-artisan/categories", onlyCallers(s.directoryCategories, platform.MarketplaceService))
			r.Get("/vendor-artisan/products", onlyCallers(s.publicProducts, platform.MarketplaceService))
			r.Get("/vendor-artisan/custom-orders", onlyCallers(s.factoryOrders(true), platform.MarketplaceService))
			r.Get("/vendor-artisan/custom-orders/{id}", onlyCallers(s.factoryDetail(true), platform.MarketplaceService))
			r.Post("/vendor-artisan/custom-orders", onlyCallers(s.createFactoryOrder(true), platform.MarketplaceService))
			r.Post("/vendor-artisan/custom-orders/{id}/decide-variation", onlyCallers(s.changeFactoryOrder("decide-variation", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/custom-orders/{id}/approve-design", onlyCallers(s.changeFactoryOrder("approve-design", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/custom-orders/{id}/accept", onlyCallers(s.changeFactoryOrder("accept", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/custom-orders/{id}/inspect", onlyCallers(s.changeFactoryOrder("inspect", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/custom-orders/{id}/defects", onlyCallers(s.changeFactoryOrder("defects", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/custom-orders/{id}/authorize-balance", onlyCallers(s.changeFactoryOrder("authorize-balance", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/custom-orders/{id}/authorize-deposit", onlyCallers(s.changeFactoryOrder("authorize-deposit", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/custom-orders/{id}/receive", onlyCallers(s.changeFactoryOrder("receive", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/custom-orders/{id}/installation", onlyCallers(s.changeFactoryOrder("installation", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/custom-orders/{id}/claim", onlyCallers(s.changeFactoryOrder("claim", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/custom-orders/{id}/return", onlyCallers(s.changeFactoryOrder("return", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/custom-orders/{id}/dispute", onlyCallers(s.changeFactoryOrder("dispute", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/custom-orders/{id}/resolve", onlyCallers(s.changeFactoryOrder("resolve", true), platform.MarketplaceService))
			r.Post("/vendor-artisan/custom-orders/{id}/cancel", onlyCallers(s.changeFactoryOrder("cancel", true), platform.MarketplaceService))
			r.Get("/vendor-artisan/combined/packages", onlyCallers(s.mixedPackages(true), platform.MarketplaceService))
			r.Post("/vendor-artisan/combined/transactions/{id}/installation-review", onlyCallers(s.installationReview, platform.MarketplaceService))
			r.Get("/vendor-artisan/combined/transactions/{id}", onlyCallers(s.mixedTransaction(true), platform.MarketplaceService))
			r.Post("/vendor-artisan/combined/checkout", onlyCallers(s.mixedQuote, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/quotes", onlyCallers(s.commerceQuote, platform.MarketplaceService))
			r.Get("/vendor-artisan/commerce/commitments/{id}/pickup", onlyCallers(s.readPickup, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/commitments/pickup", onlyCallers(s.reservePickup, platform.MarketplaceService))
			r.Get("/vendor-artisan/commerce/order-preferences/{id}", onlyCallers(s.customerPreference, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/order-preferences/{id}", onlyCallers(s.customerPreference, platform.MarketplaceService))
			r.Get("/vendor-artisan/commerce/commitments/{id}/orders", onlyCallers(s.readOrderGroup, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/commitments/authorize", onlyCallers(s.authorizeGoods, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/replacements", onlyCallers(s.collectReplacement, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/order-disputes", onlyCallers(s.orderDispute, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/line-cancellations", onlyCallers(s.requestLineCancellation, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/warranty-extensions", onlyCallers(s.signExtension(false), platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/warranty-handover", onlyCallers(s.acceptWarrantyHandover, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/goods-schedules", onlyCallers(s.requestGoodsSchedule, platform.MarketplaceService))
			r.Get("/vendor-artisan/commerce/goods-schedules/{id}", onlyCallers(s.readGoodsSchedule(true), platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/goods-schedules/actions", onlyCallers(s.actGoodsSchedule, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/warranty-invitations", onlyCallers(s.inviteWarrantyHolder, platform.MarketplaceService))
			r.Get("/vendor-artisan/commerce/product-warranties/{id}", onlyCallers(s.holderWarranty, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/warranty-transfers", onlyCallers(s.transferWarranty, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/warranty-visits", onlyCallers(s.chooseWarrantyVisit, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/claims", onlyCallers(s.buyerProductClaim, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/returns", onlyCallers(s.requestReturn, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/commitments/delivery", onlyCallers(s.requestDelivery, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/commitments/delegate", onlyCallers(s.authorizePickup, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/commitments/delegate-inspection", onlyCallers(s.inspectAsDelegate, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/commitments/inspection", onlyCallers(s.inspectPickup, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/commitments/orders", onlyCallers(s.submitOrders, platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/commitments/hold", onlyCallers(s.changeCommitment(false), platform.MarketplaceService))
			r.Post("/vendor-artisan/commerce/commitments/cancel", onlyCallers(s.changeCommitment(true), platform.MarketplaceService))
			r.Get("/vendor-artisan/commerce/commitments/{id}", onlyCallers(s.readCommitment, platform.MarketplaceService))
			r.Get("/vendor-artisan/products/{id}/image", onlyCallers(s.productImage, platform.MarketplaceService))
			r.Get("/vendor-artisan/products/{id}", onlyCallers(s.publicProducts, platform.MarketplaceService))
			r.Get("/vendor-artisan/product-recalls/{id}/notice", onlyCallers(s.recallNotice, platform.MarketplaceService))
			r.Get("/vendor-artisan/products/{id}/related", onlyCallers(s.productLinks(true), platform.MarketplaceService))
			r.Post("/vendor-artisan/communications/contexts", communicationBuyer(s.openCommunication))
			r.Get("/vendor-artisan/communications/contexts", communicationBuyer(s.communicationHistory))
			r.Post("/vendor-artisan/communications/contexts/{id}/consent", communicationBuyer(s.communicationConsent))
			r.Get("/vendor-artisan/communications/contexts/{id}", communicationBuyer(s.getCommunication))
			r.Post("/vendor-artisan/communications/contexts/{id}/participants/revoke", communicationBuyer(s.leaveCommunication))
			r.Get("/vendor-artisan/taxonomy/requests", onlyCallers(s.categoryQueue(true), platform.AdminService))
			r.Post("/vendor-artisan/taxonomy/validate", onlyCallers(s.checkPublication, platform.AdminService))
			r.Post("/vendor-artisan/taxonomy/commands", onlyCallers(s.applyPublication, platform.AdminService))
			r.Get("/vendor-artisan/taxonomy/{id}/effective-policy", onlyCallers(s.effectivePolicy, platform.AdminService, platform.MarketplaceService))
			r.Get("/work-requests/by-assignment/{id}", onlyCallers(s.internalWork, platform.BusinessOperationsService, platform.AdminService))
			r.Post("/accounts/{id}/status", onlyCallers(s.internalAccountStatus, platform.BusinessOperationsService, platform.AdminService))
		},
		Consumers: func(ctx context.Context, conn *jetstream.Conn) error {
			rt.ConsumeFrom(ctx, conn, "verification", platform.VerificationService, VerificationConsumer, verificationSignals, VerificationHandler())
			rt.ConsumeFrom(ctx, conn, "media", platform.MediaDocumentService, MediaConsumer, mediaSignals, MediaHandler())
			rt.ConsumeFrom(ctx, conn, "admin", platform.AdminService, FinancialPolicyConsumer, []string{FinancialPolicyEvent}, FinancialPolicyHandler)
			for subject, durable := range paymentSignals {
				rt.ConsumeFrom(ctx, conn, "finance", platform.PaymentService, durable, []string{subject}, PaymentHandler)
			}
			rt.ConsumeBusiness(ctx, conn, Consumer, []string{"maintenance.assignment.updated.v1", "maintenance.quote.updated.v1"}, s.onBusiness)
			rt.ConsumeFrom(ctx, conn, "owner", platform.IndividualOwnerService, OwnerConsumer, OwnerEvents, OwnerHandler(rt))
			return nil
		},
		Sweep:      s.sweepProvider,
		SweepEvery: 15 * time.Second,
	}
}

// WorkRequest is the artisan's projection of a Business provider assignment.
type WorkRequest struct {
	ID                   ids.ID    `json:"id"`
	BusinessAssignmentID ids.ID    `json:"business_assignment_id"`
	OrganisationID       ids.ID    `json:"organisation_id"`
	PropertyID           ids.ID    `json:"property_id"`
	WorkOrderID          ids.ID    `json:"work_order_id"`
	Kind                 string    `json:"kind"`
	ReworkOf             *ids.ID   `json:"rework_of"`
	Title                string    `json:"title"`
	ScopeOfWork          string    `json:"scope_of_work"`
	State                string    `json:"state"`
	BusinessState        string    `json:"business_state"`
	WarrantyDays         *int      `json:"warranty_days"`
	Version              int64     `json:"version"`
	CreatedAt            time.Time `json:"created_at"`
}

const workColumns = `id,business_assignment_id,organisation_id,property_id,work_order_id,kind,rework_of,title,scope_of_work,state,business_state,warranty_days,version,created_at`

func scanWork(row pgx.Row) (WorkRequest, error) {
	var w WorkRequest
	err := row.Scan(&w.ID, &w.BusinessAssignmentID, &w.OrganisationID, &w.PropertyID, &w.WorkOrderID, &w.Kind, &w.ReworkOf, &w.Title, &w.ScopeOfWork, &w.State, &w.BusinessState, &w.WarrantyDays, &w.Version, &w.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return w, apperrors.NotFound("WORK_REQUEST_NOT_FOUND", "Work request not found.")
	}
	return w, err
}

func pathID(r *http.Request) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		return ids.Nil, apperrors.InvalidRequest("A canonical identifier is required.")
	}
	return id, nil
}

func (s *svc) ownedWork(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id ids.ID, lock bool) (WorkRequest, error) {
	query := `SELECT ` + workColumns + ` FROM work_requests WHERE id=$1 AND artisan_account_id=$2`
	if lock {
		query += ` FOR UPDATE`
	}
	return scanWork(q.QueryRow(ctx, query, id, domainkit.ActorID(ctx)))
}

func (s *svc) listWork(w http.ResponseWriter, r *http.Request) {
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT `+workColumns+` FROM work_requests WHERE artisan_account_id=$1 AND ($2='' OR state=$2) ORDER BY created_at DESC LIMIT 200`, domainkit.ActorID(r.Context()), r.URL.Query().Get("state"))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []WorkRequest{}
	for rows.Next() {
		wr, err := scanWork(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, wr)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

func (s *svc) getWork(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err == nil {
		var wr WorkRequest
		if wr, err = s.ownedWork(r.Context(), s.rt.Pool, id, false); err == nil {
			ev, _ := s.evidence(r.Context(), wr.ID)
			domainkit.Data(w, http.StatusOK, map[string]any{"work_request": wr, "evidence": ev})
			return
		}
	}
	domainkit.Fail(w, r, err)
}

// Evidence is an artisan Media evidence reference.
type Evidence struct {
	ID             ids.ID    `json:"id"`
	Stage          string    `json:"stage"`
	MediaReference ids.ID    `json:"media_reference"`
	Note           string    `json:"note"`
	CreatedAt      time.Time `json:"created_at"`
}

func (s *svc) evidence(ctx context.Context, id ids.ID) ([]Evidence, error) {
	rows, err := s.rt.Pool.Query(ctx, `SELECT id,stage,media_reference,note,created_at FROM work_evidence WHERE work_request_id=$1 ORDER BY created_at,id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Evidence{}
	for rows.Next() {
		var e Evidence
		if err = rows.Scan(&e.ID, &e.Stage, &e.MediaReference, &e.Note, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *svc) evidenceRefs(ctx context.Context, id ids.ID, stage string) ([]ids.ID, error) {
	rows, err := s.rt.Pool.Query(ctx, `SELECT media_reference FROM work_evidence WHERE work_request_id=$1 AND stage=$2 ORDER BY created_at,id`, id, stage)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ids.ID
	for rows.Next() {
		var m ids.ID
		if err = rows.Scan(&m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

type evidenceInput struct {
	Stage          string `json:"stage"`
	MediaReference ids.ID `json:"media_reference"`
	Note           string `json:"note"`
}

func (s *svc) addEvidence(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in evidenceInput
	pre := func(ctx context.Context) error {
		if !slices.Contains([]string{"BEFORE", "DURING", "AFTER"}, in.Stage) || in.MediaReference.ValidateV7() != nil || len(in.Note) > 500 {
			return apperrors.InvalidRequest("A stage and a Media evidence reference are required.")
		}
		if _, err := s.ownedWork(ctx, s.rt.Pool, id, false); err != nil {
			return err
		}
		return s.workMedia(ctx, in.Stage, in.MediaReference)
	}
	s.rt.CommandWithPre(w, r, "work.evidence", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		wr, err := s.ownedWork(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if wr.State != "ACCEPTED" && wr.State != "ON_SITE" {
			return domainkit.Change{}, apperrors.Conflict("WORK_NOT_ACTIVE", "Evidence is added to accepted or on-site work.")
		}
		eid := ids.New()
		if tag, insertErr := tx.Exec(ctx, `INSERT INTO work_evidence(id,work_request_id,stage,media_reference,note,created_by) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT (work_request_id,media_reference) DO NOTHING`, eid, wr.ID, in.Stage, in.MediaReference, in.Note, domainkit.ActorID(ctx)); insertErr != nil {
			return domainkit.Change{}, insertErr
		} else if tag.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.Conflict("EVIDENCE_EXISTS", "The file is already attached to this assignment.")
		}
		return domainkit.Change{Status: http.StatusCreated, Body: Evidence{ID: eid, Stage: in.Stage, MediaReference: in.MediaReference, Note: in.Note},
			Audit: &audit.Event{Action: "work_request.evidence_added", TargetType: "work_request", TargetID: wr.ID, Metadata: map[string]any{"stage": in.Stage, "media_reference": in.MediaReference}}}, nil
	})
}

type actionInput struct {
	Version      int64  `json:"version"`
	WarrantyDays int    `json:"warranty_days"`
	Reason       string `json:"reason"`
}

var actions = map[string]struct {
	from     []string
	to       string
	business string
}{
	"ACCEPT":   {[]string{"OFFERED"}, "ACCEPTED", "RECORD_ACCEPTANCE"},
	"DECLINE":  {[]string{"OFFERED"}, "DECLINED", "RECORD_DECLINE"},
	"ARRIVE":   {[]string{"ACCEPTED"}, "ON_SITE", "RECORD_ARRIVAL"},
	"COMPLETE": {[]string{"ON_SITE"}, "COMPLETED", "RECORD_COMPLETION"},
}

// action reports the outcome to Business first (authoritative work order
// record), then commits the local state, audit and event atomically.
func (s *svc) action(name string) http.HandlerFunc {
	a := actions[name]
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in actionInput
		var wr WorkRequest
		var report workReport
		var ack assignmentReceipt
		var stageRefs []ids.ID
		pre := func(ctx context.Context) error {
			var err error
			if wr, err = s.ownedWork(ctx, s.rt.Pool, id, false); err != nil {
				return err
			}
			if !slices.Contains(a.from, wr.State) {
				return apperrors.Conflict("INVALID_TRANSITION", name+" is not allowed from "+wr.State+".")
			}
			reason := strings.TrimSpace(in.Reason)
			if len(reason) < 5 {
				reason = "Artisan " + strings.ToLower(name) + " via artisan-service"
			}
			body := map[string]any{"action": a.business, "reason": reason}
			switch name {
			case "ACCEPT":
				body["external_reference"] = "artisan-work-request:" + wr.ID.String()
			case "ARRIVE", "COMPLETE":
				stage := map[string]string{"ARRIVE": "BEFORE", "COMPLETE": "AFTER"}[name]
				if stageRefs, err = s.evidenceRefs(ctx, wr.ID, stage); err != nil {
					return err
				}
				if len(stageRefs) == 0 {
					return apperrors.InvalidRequest(name + " requires " + stage + " evidence.")
				}
				body["evidence_refs"] = stageRefs
				if name == "COMPLETE" {
					if in.WarrantyDays < 0 || in.WarrantyDays > 3650 {
						return apperrors.InvalidRequest("warranty_days must be 0-3650.")
					}
					attrs := map[string]any{"warranty_days": in.WarrantyDays}
					if in.WarrantyDays > 0 {
						attrs["warranty_reference"] = "artisan-warranty:" + wr.ID.String()
					}
					body["attributes"] = attrs
				}
			}
			if name != "COMPLETE" && in.WarrantyDays != 0 {
				return apperrors.InvalidRequest("Only completion includes warranty days.")
			}
			report, err = s.freezeWorkReport(ctx, wr, name, in, stageRefs)
			if err != nil {
				return err
			}
			ack, err = s.sendWorkReport(ctx, wr, report, body)
			return err
		}
		s.rt.CommandWithPre(w, r, "work."+strings.ToLower(name), &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			return s.applyWorkReport(ctx, tx, report, ack)
		})
	}
}

// QuoteRequest is the artisan's projection of a Business vendor quote.
type QuoteRequest struct {
	ID              ids.ID  `json:"id"`
	BusinessQuoteID ids.ID  `json:"business_quote_id"`
	OrganisationID  ids.ID  `json:"organisation_id"`
	WorkOrderID     ids.ID  `json:"work_order_id"`
	Title           string  `json:"title"`
	ScopeOfWork     string  `json:"scope_of_work"`
	State           string  `json:"state"`
	AmountMinor     *int64  `json:"amount_minor"`
	Currency        *string `json:"currency"`
	Version         int64   `json:"version"`
}

func (s *svc) listQuotes(w http.ResponseWriter, r *http.Request) {
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT id,business_quote_id,organisation_id,work_order_id,title,scope_of_work,state,amount_minor,currency,version FROM quote_requests WHERE artisan_account_id=$1 ORDER BY created_at DESC LIMIT 200`, domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []QuoteRequest{}
	for rows.Next() {
		var q QuoteRequest
		if err = rows.Scan(&q.ID, &q.BusinessQuoteID, &q.OrganisationID, &q.WorkOrderID, &q.Title, &q.ScopeOfWork, &q.State, &q.AmountMinor, &q.Currency, &q.Version); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, q)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

type quoteInput struct {
	AmountMinor  int64    `json:"amount_minor"`
	Currency     string   `json:"currency"`
	EvidenceRefs []ids.ID `json:"evidence_refs"`
	Reason       string   `json:"reason"`
}

func (s *svc) submitQuote(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in quoteInput
	var q QuoteRequest
	var property ids.ID
	pre := func(ctx context.Context) error {
		if in.AmountMinor < 1 || len(in.Currency) != 3 || strings.ToUpper(in.Currency) != in.Currency || len(in.EvidenceRefs) == 0 {
			return apperrors.InvalidRequest("A positive amount, currency and the quote document evidence are required.")
		}
		err := s.rt.Pool.QueryRow(ctx, `SELECT id,business_quote_id,organisation_id,work_order_id,title,state,version,property_id FROM quote_requests WHERE id=$1 AND artisan_account_id=$2`, id, domainkit.ActorID(ctx)).Scan(&q.ID, &q.BusinessQuoteID, &q.OrganisationID, &q.WorkOrderID, &q.Title, &q.State, &q.Version, &property)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.NotFound("QUOTE_REQUEST_NOT_FOUND", "Quote request not found.")
		}
		if err != nil {
			return err
		}
		if q.State != "REQUESTED" {
			return apperrors.Conflict("INVALID_TRANSITION", "The quote request is not open.")
		}
		if len(in.EvidenceRefs) > 8 {
			return apperrors.InvalidRequest("Choose at most eight quote attachments.")
		}
		for i, media := range in.EvidenceRefs {
			if media.ValidateV7() != nil || slices.Contains(in.EvidenceRefs[:i], media) {
				return apperrors.InvalidRequest("Choose distinct quote files.")
			}
			if err = s.workMedia(ctx, "DURING", media); err != nil {
				return err
			}
		}
		// The source can return an earlier RECORD_QUOTE on replay. A lost
		// reply leaves this request open for the same stable source key.
		actor := domainkit.ActorID(ctx)
		ref := "artisan-quote:" + q.ID.String()
		body := map[string]any{"account_id": actor, "action": "RECORD_QUOTE", "amount_minor": in.AmountMinor, "currency": in.Currency, "external_reference": ref, "evidence_refs": in.EvidenceRefs, "reason": "Artisan quote submitted via artisan-service"}
		var ack assignmentReceipt
		if err = s.rt.CallBusiness(ctx, q.OrganisationID, http.MethodPost, "/partner-records/vendor_quote/"+q.BusinessQuoteID.String()+"/transitions", ref, body, &ack); err != nil {
			return err
		}
		rec := ack.Record
		if ack.Domain != "vendor_quote" || rec.ID != q.BusinessQuoteID || rec.ParentID == nil || *rec.ParentID != q.WorkOrderID || rec.PropertyID == nil || *rec.PropertyID != property ||
			rec.CounterpartyReference != s.rt.PartnerReference(actor) || rec.ExternalReference != ref || rec.State != "RECEIVED" || rec.LastAction != "RECORD_QUOTE" || rec.Version < 1 ||
			rec.Attributes.Service != string(platform.ArtisanService) || rec.Attributes.Account != actor ||
			rec.AmountMinor == nil || *rec.AmountMinor != in.AmountMinor || rec.Currency == nil || *rec.Currency != in.Currency ||
			len(rec.Evidence) < len(in.EvidenceRefs) || !slices.Equal(rec.Evidence[len(rec.Evidence)-len(in.EvidenceRefs):], in.EvidenceRefs) {
			return apperrors.Unavailable("Business has not confirmed the exact quote.")
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "quote.submit", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		tag, err := tx.Exec(ctx, `UPDATE quote_requests SET state='SUBMITTED',amount_minor=$2,currency=$3,version=version+1,updated_at=now() WHERE id=$1 AND state='REQUESTED'`, q.ID, in.AmountMinor, in.Currency)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() == 0 {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The quote request changed concurrently.")
		}
		q.State, q.Version, q.AmountMinor, q.Currency = "SUBMITTED", q.Version+1, &in.AmountMinor, &in.Currency
		ev, err := s.rt.Event(ctx, "artisan.quote.updated.v1", "quote_request", q.ID, map[string]any{"quote_request_id": q.ID, "business_quote_id": q.BusinessQuoteID, "organisation_id": q.OrganisationID, "state": q.State, "amount_minor": in.AmountMinor, "currency": in.Currency})
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: q, Audit: &audit.Event{Action: "quote_request.submitted", TargetType: "quote_request", TargetID: q.ID, Changes: map[string]any{"amount_minor": in.AmountMinor, "currency": in.Currency}}, Events: []events.Envelope{ev}}, nil
	})
}

// Warranty is the artisan's workmanship warranty reference.
type Warranty struct {
	ID            ids.ID    `json:"id"`
	WorkRequestID ids.ID    `json:"work_request_id"`
	Reference     string    `json:"reference"`
	Days          int       `json:"days"`
	StartsAt      time.Time `json:"starts_at"`
	ExpiresAt     time.Time `json:"expires_at"`
	State         string    `json:"state"`
}

func (s *svc) listWarranties(w http.ResponseWriter, r *http.Request) {
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT id,work_request_id,reference,days,starts_at,expires_at,state FROM warranties WHERE artisan_account_id=$1 ORDER BY created_at DESC LIMIT 200`, domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Warranty{}
	for rows.Next() {
		var x Warranty
		if err = rows.Scan(&x.ID, &x.WorkRequestID, &x.Reference, &x.Days, &x.StartsAt, &x.ExpiresAt, &x.State); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, x)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

// onBusiness projects Business provider assignments and quote requests that
// name an artisan account of this service.
func (s *svc) onBusiness(ctx context.Context, tx pgx.Tx, e events.Envelope, b domainkit.BusinessEvent) error {
	account, ok := s.rt.AccountFromReference(b.Snapshot.CounterpartyReference)
	if !ok || b.PropertyID == nil || b.Snapshot.ParentID == nil {
		return nil
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM domain_accounts WHERE id=$1)`, account).Scan(&exists); err != nil || !exists {
		return err
	}
	scope, _ := b.Snapshot.Attributes["scope_of_work"].(string)
	switch b.Snapshot.Domain {
	case "provider_assignment":
		if b.Operation == "CREATED" {
			kind := "STANDARD"
			var reworkOf *ids.ID
			if raw, supplied := b.Snapshot.Attributes["rework_of"]; supplied {
				ref, _ := raw.(string)
				assignment, e := ids.ParseV7(ref)
				if e != nil {
					return nil
				}
				var prior ids.ID
				var sameScope, completed bool
				e = tx.QueryRow(ctx, `SELECT id,organisation_id=$2 AND property_id=$3 AND work_order_id=$4 AND artisan_account_id=$5 AND kind='STANDARD',state='COMPLETED'
                  FROM work_requests WHERE business_assignment_id=$1`, assignment, b.OrganisationID, *b.PropertyID, *b.Snapshot.ParentID, account).Scan(&prior, &sameScope, &completed)
				if errors.Is(e, pgx.ErrNoRows) || e == nil && sameScope && !completed {
					// The original completion can still be awaiting signed
					// readback. Retry instead of creating a second paid job.
					return errors.New("original provider assignment is not complete")
				}
				if e != nil {
					return e
				}
				if !sameScope {
					return nil
				}
				kind, reworkOf = "REWORK", &prior
			}
			id := ids.New()
			tag, err := tx.Exec(ctx, `INSERT INTO work_requests(id,business_assignment_id,organisation_id,property_id,work_order_id,artisan_account_id,kind,rework_of,title,scope_of_work,state,business_state,business_version) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'OFFERED',$11,$12) ON CONFLICT (business_assignment_id) DO NOTHING`,
				id, b.TargetID, b.OrganisationID, *b.PropertyID, *b.Snapshot.ParentID, account, kind, reworkOf, truncate(b.Snapshot.Title, 200), truncate(scope, 2000), b.State, b.Version)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			return s.emit(ctx, tx, "artisan.work_request.updated.v1", "work_request", id, map[string]any{"work_request_id": id, "business_assignment_id": b.TargetID, "organisation_id": b.OrganisationID, "state": "OFFERED", "action": "OFFERED"})
		}
		// Business cancellation ends local work that has not completed.
		if b.State == "CANCELLED" {
			var id ids.ID
			var state string
			var version int64
			if err := tx.QueryRow(ctx, `SELECT id,state,version FROM work_requests WHERE business_assignment_id=$1 FOR UPDATE`, b.TargetID).Scan(&id, &state, &version); err != nil {
				return nil
			}
			if slices.Contains([]string{"OFFERED", "ACCEPTED", "ON_SITE"}, state) {
				if _, err := domainkit.Move(ctx, tx, "work_requests", id, version, []string{state}, "CANCELLED"); err != nil {
					return err
				}
			}
		}
		_, err := tx.Exec(ctx, `UPDATE work_requests SET business_state=$2,business_version=$3,version=version+1,updated_at=now() WHERE business_assignment_id=$1 AND business_version<$3`, b.TargetID, b.State, b.Version)
		return err
	case "vendor_quote":
		if b.Operation == "CREATED" {
			_, err := tx.Exec(ctx, `INSERT INTO quote_requests(id,business_quote_id,organisation_id,property_id,work_order_id,artisan_account_id,title,scope_of_work,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'REQUESTED') ON CONFLICT (business_quote_id) DO NOTHING`,
				ids.New(), b.TargetID, b.OrganisationID, *b.PropertyID, *b.Snapshot.ParentID, account, truncate(b.Snapshot.Title, 200), truncate(scope, 2000))
			return err
		}
		to := map[string]string{"ACCEPTED": "ACCEPTED", "REJECTED": "REJECTED", "WITHDRAWN": "WITHDRAWN"}[b.State]
		if to == "" {
			return nil
		}
		var id ids.ID
		var state string
		var version int64
		if err := tx.QueryRow(ctx, `SELECT id,state,version FROM quote_requests WHERE business_quote_id=$1 FOR UPDATE`, b.TargetID).Scan(&id, &state, &version); err != nil || state == to {
			return nil
		}
		if _, err := domainkit.Move(ctx, tx, "quote_requests", id, version, []string{"REQUESTED", "SUBMITTED"}, to); err != nil {
			var ae *apperrors.Error
			if errors.As(err, &ae) {
				return nil
			}
			return err
		}
		return s.emit(ctx, tx, "artisan.quote.updated.v1", "quote_request", id, map[string]any{"quote_request_id": id, "business_quote_id": b.TargetID, "organisation_id": b.OrganisationID, "state": to})
	}
	return nil
}

func (s *svc) emit(ctx context.Context, tx pgx.Tx, eventType, aggregate string, id ids.ID, payload map[string]any) error {
	ev, err := s.rt.Event(ctx, eventType, aggregate, id, payload)
	if err != nil {
		return err
	}
	return s.rt.Outbox.Add(ctx, tx, ev)
}

func (s *svc) internalWork(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err == nil {
		var wr WorkRequest
		if wr, err = scanWork(s.rt.Pool.QueryRow(r.Context(), `SELECT `+workColumns+` FROM work_requests WHERE business_assignment_id=$1`, id)); err == nil {
			domainkit.Data(w, http.StatusOK, wr)
			return
		}
	}
	domainkit.Fail(w, r, err)
}

type statusInput struct {
	Case         ids.ID `json:"case_id"`
	Restriction  ids.ID `json:"restriction_id"`
	Organisation ids.ID `json:"organisation_id"`
	Status       string `json:"status"`
	Reason       string `json:"reason"`
}

// internalAccountStatus lets Admin suspend or reinstate an artisan account
// (sessions are revoked on suspension).
func (s *svc) internalAccountStatus(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in statusInput
	s.rt.Command(w, r, "accounts.status", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if len(strings.TrimSpace(in.Reason)) < 5 {
			return domainkit.Change{}, apperrors.InvalidRequest("A reason is required.")
		}
		op, err := s.accountDecision(ctx, tx, id, in)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: map[string]any{"account_id": id, "status": in.Status}, Audit: &audit.Event{Action: op, TargetType: "account", TargetID: id, Changes: map[string]any{"status": in.Status}, Metadata: map[string]any{"reason": in.Reason, "case_id": in.Case, "restriction_id": in.Restriction, "organisation_id": in.Organisation}}}, nil
	})
}

// sweep expires lapsed warranties.
func (s *svc) sweep(ctx context.Context) error {
	if _, err := s.rt.Pool.Exec(ctx, `UPDATE warranties SET state='EXPIRED',version=version+1,updated_at=now()
 WHERE id IN (SELECT id FROM warranties WHERE state='ACTIVE' AND expires_at<=now()
 ORDER BY expires_at,id LIMIT 100 FOR UPDATE SKIP LOCKED)`); err != nil {
		return err
	}
	return errors.Join(s.expireCredentials(ctx), s.reconcileWorkReports(ctx))
}

func truncate(v string, n int) string {
	if len(v) > n {
		return v[:n]
	}
	return v
}

// BusinessHandler exposes the Business event projection (worker and tests).
func BusinessHandler(rt *domainkit.Runtime) domainkit.BusinessHandler {
	return (&svc{rt: rt}).onBusiness
}

// Sweep exposes the periodic sweep (worker and tests).
func Sweep(rt *domainkit.Runtime) func(context.Context) error { return (&svc{rt: rt}).sweep }

// onlyCallers narrows an internal route to some of the internal callers.
func onlyCallers(next http.HandlerFunc, allowed ...platform.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := domainkit.RequireCaller(r.Context(), allowed...); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		next(w, r)
	}
}
