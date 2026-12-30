package http

import (
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/manager"
	"net/http"
	"time"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/pagination"
)

const (
	tagDelegation   = "Delegation"
	tagListings     = "Listings"
	tagPricing      = "Pricing"
	tagAvailability = "Availability"
)

// agreementPre carries the property-manager-service readback from the
// pre-transaction phase of an agreement acceptance.
type agreementPre struct {
	g manager.Agreement
	a manager.Appointment
}

func delegationRoutes() []Route {
	return []Route{
		Get("/managers/search", "searchManagers", tagDelegation, "Search verified managers and their published prices (property-manager-service)",
			func(c *Call) (usecases.PMView, error) { return c.S.SearchManagers(c.Ctx, c.Subj, c.R.URL.Query()) }).
			Describe("Results come from property-manager-service: only verified managers' published, public-safe profiles and offers. Prices shown are the managers' published prices; no negotiation.").
			Q(Param{Name: "region_code"}, Param{Name: "service_code"}, Param{Name: "property_category"}, Param{Name: "language"}, Param{Name: "emergency"},
				Param{Name: "currency"}, Param{Name: "max_from_price_minor"}, Param{Name: "capacity_available"}, Param{Name: "cursor"}, Param{Name: "limit"}).Errs(503),
		Get("/managers/{manager_profile_id}", "getManager", tagDelegation, "One manager's published profile, badges and current offers",
			func(c *Call) (usecases.PMView, error) {
				return c.S.GetManager(c.Ctx, c.Subj, c.ID("manager_profile_id"))
			}).Errs(404, 503),
		CommandPre("POST", "/manager-quotes", "createManagerQuote", tagDelegation, "Lock a quote on a manager's published price for one of my properties", http.StatusCreated,
			func(c *Call, in *usecases.ManagerQuoteInput) (usecases.PMView, error) {
				return c.S.QuoteManager(c.Ctx, c.Subj, *in, c.DownstreamKey("manager-quote"))
			},
			func(c *Call, _ *usecases.ManagerQuoteInput, q usecases.PMView) (usecases.PMView, error) {
				return q, nil
			}).
			Describe("Requires manager.assign on the property. The owner service attests the property's canonical units, category and ISO region; property-manager-service prices them exactly from the published price book (never substituted).").
			Errs(409, 422, 503),
		Get("/manager-quotes/{manager_quote_id}", "getManagerQuote", tagDelegation, "One of my manager quotes",
			func(c *Call) (usecases.PMView, error) {
				return c.S.GetManagerQuote(c.Ctx, c.Subj, c.ID("manager_quote_id"))
			}).Errs(404, 503),
		CommandPre("POST", "/manager-appointments", "createManagerAppointment", tagDelegation, "Request the manager at the locked quoted price", http.StatusCreated,
			func(c *Call, in *usecases.ManagerAppointmentInput) (usecases.PMView, error) {
				return c.S.RequestManagerAppointment(c.Ctx, c.Subj, *in, c.DownstreamKey("manager-appointment"))
			},
			func(c *Call, _ *usecases.ManagerAppointmentInput, a usecases.PMView) (usecases.PMView, error) {
				return a, nil
			}).
			Describe("The owner consents to the quoted price; the manager accepts or declines (never counter-offers).").Errs(409, 503),
		Get("/manager-appointments/{manager_appointment_id}", "getManagerAppointment", tagDelegation, "One of my manager appointments",
			func(c *Call) (usecases.PMView, error) {
				return c.S.GetManagerAppointment(c.Ctx, c.Subj, c.ID("manager_appointment_id"))
			}).Errs(404, 503),
		CommandPre("POST", "/manager-appointments/{manager_appointment_id}/cancel", "cancelManagerAppointment", tagDelegation, "Cancel an appointment before it is active", http.StatusOK,
			func(c *Call, in *usecases.CancelInput) (usecases.PMView, error) {
				return c.S.CancelManagerAppointment(c.Ctx, c.Subj, c.ID("manager_appointment_id"), *in, c.DownstreamKey("manager-cancel"))
			},
			func(c *Call, _ *usecases.CancelInput, a usecases.PMView) (usecases.PMView, error) { return a, nil }).Errs(409, 503),
		Get("/properties/{property_id}/manager-reports", "listManagerReports", tagDelegation, "Reports my manager submitted on a property",
			func(c *Call) (usecases.PMView, error) {
				return c.S.ListManagerReports(c.Ctx, c.Subj, c.ID("property_id"))
			}).Errs(503),
		Get("/properties/{property_id}/manager-reports/{report_id}", "getManagerReport", tagDelegation, "One submitted manager report (content, digest, evidence references)",
			func(c *Call) (usecases.PMView, error) {
				return c.S.GetManagerReport(c.Ctx, c.Subj, c.ID("property_id"), c.ID("report_id"))
			}).Errs(404, 503),
		Get("/properties/{property_id}/manager-reports/{report_id}/document", "getManagerReportDocument", tagDelegation, "Short-lived download URL of a submitted manager report's rendered PDF (409 while it renders)",
			func(c *Call) (usecases.PMView, error) {
				return c.S.ManagerReportDocument(c.Ctx, c.Subj, c.ID("property_id"), c.ID("report_id"))
			}).Errs(404, 409, 503),
		Command("POST", "/properties/{property_id}/manager-reports/{report_id}/comments", "commentManagerReport", tagDelegation, "Comment on, acknowledge or escalate a manager report", http.StatusCreated,
			func(c *Call, in *usecases.ReportCommentInput) (usecases.PMView, error) {
				return c.S.CommentManagerReport(c.Ctx, c.Subj, c.ID("property_id"), c.ID("report_id"), *in, c.DownstreamKey("manager-report-comment"))
			}).Errs(404, 503),
		Command("POST", "/manager-assignments/{assignment_id}/rating", "rateManager", tagDelegation, "Rate the manager of one of my assignments (verified relationship, once)", http.StatusCreated,
			func(c *Call, in *usecases.ManagerRatingInput) (usecases.PMView, error) {
				return c.S.RateManager(c.Ctx, c.Subj, c.ID("assignment_id"), *in, c.DownstreamKey("manager-rating"))
			}).Errs(404, 409, 412, 422, 503),
		Command("POST", "/manager-assignments/{assignment_id}/complaints", "complainAboutManager", tagDelegation, "Complain about the manager of one of my assignments (admin-service decides)", http.StatusCreated,
			func(c *Call, in *usecases.ManagerComplaintInput) (usecases.PMView, error) {
				return c.S.ComplainAboutManager(c.Ctx, c.Subj, c.ID("assignment_id"), *in, c.DownstreamKey("manager-complaint"))
			}).Errs(404, 412, 422, 503),
		Get("/manager-agreements/{manager_agreement_id}/fees", "listManagerFees", tagDelegation, "The fees of one of my manager agreements (amounts from the accepted agreement version)",
			func(c *Call) (usecases.PMView, error) {
				return c.S.ListManagerFees(c.Ctx, c.Subj, c.ID("manager_agreement_id"))
			}).Errs(404, 503),
		Get("/manager-fees/{obligation_id}", "getManagerFee", tagDelegation, "My invoice for one manager fee and my payments of it",
			func(c *Call) (usecases.PMView, error) {
				return c.S.GetManagerFee(c.Ctx, c.Subj, c.ID("obligation_id"))
			}).Errs(404, 503),
		Command("POST", "/manager-fees/{obligation_id}/checkout", "checkoutManagerFee", tagDelegation, "Pay a manager fee: payment-service collection on a quote locked for my wallet (provider checkout)", http.StatusOK,
			func(c *Call, in *usecases.ManagerFeeCheckoutInput) (usecases.ManagerFeePaymentView, error) {
				return c.S.CheckoutManagerFee(c.Ctx, c.Subj, c.ID("obligation_id"), *in)
			}).Describe("Settlement is read back from payment-service; the manager is paid only after the collection is verified, allocated and released.").Errs(404, 409, 412, 503),
		Command("POST", "/manager-fees/{obligation_id}/service-decision", "decideManagerServiceFee", tagDelegation, "Approve or reject an additional service fee my manager requested", http.StatusOK,
			func(c *Call, in *usecases.ManagerFeeDecisionInput) (usecases.PMView, error) {
				return c.S.DecideManagerServiceFee(c.Ctx, c.Subj, c.ID("obligation_id"), *in, c.DownstreamKey("manager-fee-decision"))
			}).Errs(404, 409, 503),
		Command("POST", "/manager-fees/{obligation_id}/dispute", "disputeManagerFee", tagDelegation, "Dispute one manager fee (only that fee is held)", http.StatusOK,
			func(c *Call, in *usecases.ManagerFeeDisputeInput) (usecases.PMView, error) {
				return c.S.DisputeManagerFee(c.Ctx, c.Subj, c.ID("obligation_id"), *in, c.DownstreamKey("manager-fee-dispute"))
			}).Errs(404, 409, 503),
		Get("/manager-agreements/{manager_agreement_id}/verified-revenue", "managerAgreementVerifiedRevenue", tagInternal, "Payment-verified revenue of an agreement's properties for a percentage fee basis",
			func(c *Call) (map[string]any, error) {
				from, err := time.Parse(time.DateOnly, c.Query("from"))
				if err != nil {
					return nil, apperrors.InvalidRequest("from must be a date.")
				}
				to, err := time.Parse(time.DateOnly, c.Query("to"))
				if err != nil {
					return nil, apperrors.InvalidRequest("to must be a date.")
				}
				return c.S.VerifiedRevenue(c.Ctx, c.Subj, c.ID("manager_agreement_id"), c.Query("basis"), from, to)
			}).Internal().Errs(403, 404),
		Get("/manager-assignments/{assignment_id}/hospitality-kpis", "managerAssignmentHospitalityKPIs", tagInternal, "Short-let KPIs of a manager's own assigned property for a window inside the assignment",
			func(c *Call) (map[string]any, error) {
				from, err := time.Parse(time.DateOnly, c.Query("from"))
				if err != nil {
					return nil, apperrors.InvalidRequest("from must be a date.")
				}
				to, err := time.Parse(time.DateOnly, c.Query("to"))
				if err != nil {
					return nil, apperrors.InvalidRequest("to must be a date.")
				}
				return c.S.ManagerHospitalityKPIs(c.Ctx, c.Subj, c.ID("assignment_id"), from, to)
			}).Internal().Errs(403, 404),
		Get("/manager-agreements/{manager_agreement_id}", "getManagerAgreement", tagDelegation, "One of my manager agreements (terms, digest, acceptances)",
			func(c *Call) (usecases.PMView, error) {
				return c.S.GetManagerAgreement(c.Ctx, c.Subj, c.ID("manager_agreement_id"))
			}).Errs(404, 503),
		CommandPre("POST", "/manager-agreements/{manager_agreement_id}/accept", "acceptManagerAgreement", tagDelegation, "Accept the exact agreement version", http.StatusOK,
			func(c *Call, in *usecases.AgreementAcceptInput) (agreementPre, error) {
				g, a, err := c.S.AcceptManagerAgreementPre(c.Ctx, c.Subj, c.ID("manager_agreement_id"), *in, c.DownstreamKey("manager-agreement"))
				return agreementPre{g: g, a: a}, err
			},
			func(c *Call, _ *usecases.AgreementAcceptInput, p agreementPre) (usecases.AcceptedAgreement, error) {
				return c.S.AcceptManagerAgreementTx(c.Ctx, c.Subj, p.g, p.a)
			}).
			Describe("Requires manager.assign and co-owner consent (MANAGER_ASSIGNMENT, target = agreement). In-app acceptance of the digest, not a qualified electronic signature. "+
				"When both parties have accepted, the canonical manager assignment is created (ACCEPTED, ACTIVE once started) and bound back to the agreement.").Errs(409, 503),
		CommandPre("POST", "/manager-agreements/{manager_agreement_id}/amend", "amendManagerAgreement", tagDelegation, "Propose an amendment: units, add-on coverage, term or price book", http.StatusCreated,
			func(c *Call, in *usecases.ManagerAmendmentInput) (manager.Amendment, error) {
				return c.S.ProposeManagerAmendmentPre(c.Ctx, c.Subj, c.ID("manager_agreement_id"), *in, c.DownstreamKey("manager-amend"))
			},
			func(c *Call, _ *usecases.ManagerAmendmentInput, x manager.Amendment) (usecases.PMView, error) {
				return c.S.TrackManagerAmendment(c.Ctx, c.Subj, x)
			}).
			Describe("Requires manager.assign on the property. The owner service attests the new scope; property-manager-service prices it on an amendment quote with the effective date and disclosed proration. "+
				"Nothing changes until both parties accept the exact proposed version; then this service applies it to the assignment and the new version takes effect.").Errs(409, 422, 503),
		Get("/manager-agreements/{manager_agreement_id}/amendments/{manager_amendment_id}", "getManagerAmendment", tagDelegation, "One amendment of my manager agreement (quote, proposed terms, proration, acceptances)",
			func(c *Call) (usecases.PMView, error) {
				return c.S.GetManagerAmendment(c.Ctx, c.Subj, c.ID("manager_agreement_id"), c.ID("manager_amendment_id"))
			}).Errs(404, 503),
		CommandPre("POST", "/manager-agreements/{manager_agreement_id}/amendments/{manager_amendment_id}/accept", "acceptManagerAmendment", tagDelegation, "Accept the exact proposed agreement version", http.StatusOK,
			func(c *Call, in *usecases.AmendmentAcceptInput) (manager.Amendment, error) {
				return c.S.AcceptManagerAmendmentPre(c.Ctx, c.Subj, c.ID("manager_agreement_id"), c.ID("manager_amendment_id"), *in, c.DownstreamKey("manager-amend-accept"))
			},
			func(c *Call, _ *usecases.AmendmentAcceptInput, x manager.Amendment) (usecases.PMView, error) {
				return c.S.TrackManagerAmendment(c.Ctx, c.Subj, x)
			}).
			Describe("Requires manager.assign and co-owner consent (MANAGER_ASSIGNMENT, target = amendment). Works for amendments proposed by either party.").Errs(409, 503),
		CommandPre("POST", "/manager-agreements/{manager_agreement_id}/amendments/{manager_amendment_id}/reject", "rejectManagerAmendment", tagDelegation, "Reject a proposed amendment", http.StatusOK,
			func(c *Call, in *usecases.TerminationInput) (usecases.PMView, error) {
				return c.S.RejectManagerAmendment(c.Ctx, c.Subj, c.ID("manager_agreement_id"), c.ID("manager_amendment_id"), *in, c.DownstreamKey("manager-amend-reject"))
			},
			func(c *Call, _ *usecases.TerminationInput, x usecases.PMView) (usecases.PMView, error) { return x, nil }).Errs(409, 503),
		CommandPre("POST", "/manager-agreements/{manager_agreement_id}/terminate", "terminateManagerAgreement", tagDelegation, "End a manager agreement", http.StatusOK,
			func(c *Call, in *usecases.TerminationInput) (manager.Agreement, error) {
				return c.S.TerminateManagerAgreementPre(c.Ctx, c.Subj, c.ID("manager_agreement_id"), *in)
			},
			func(c *Call, in *usecases.TerminationInput, g manager.Agreement) (usecases.TerminatedAgreement, error) {
				return c.S.TerminateManagerAgreementTx(c.Ctx, c.Subj, g, *in)
			}).
			Describe("Requires manager.assign. The assignments made under the agreement are revoked at once (the manager's access ends now); property-manager-service records the termination "+
				"(retried until recorded) and opens the handover of keys, documents, open tasks and balances.").Errs(409, 503),
		Get("/manager-approval-requests", "listManagerApprovalRequests", tagDelegation, "Approval requests from managers on a property",
			func(c *Call) ([]usecases.ManagerApprovalView, error) {
				pid, err := c.QueryID("property_id")
				if err != nil {
					return nil, err
				}
				return c.S.ListManagerApprovalRequests(c.Ctx, c.Subj, pid)
			}).Q(Param{Name: "property_id", Required: true}),
		Command("POST", "/manager-approval-requests/{approval_request_id}/decision", "decideManagerApprovalRequest", tagDelegation, "Approve or reject a manager's approval request", http.StatusOK,
			func(c *Call, in *usecases.ApprovalDecisionInput) (usecases.ManagerApprovalView, error) {
				return c.S.DecideManagerApprovalRequest(c.Ctx, c.Subj, c.ID("approval_request_id"), *in)
			}).Describe("Requires manager.assign on the property; approving needs co-owner consent (MANAGER_ASSIGNMENT, target = approval request) when the property has other principals. " +
			"The approval covers exactly the action and payload digest the manager asked for, for one command.").Errs(409),
		List("/manager-proposals", "listManagerProposals", tagDelegation, "List a property's management proposals",
			func(c *Call, _ Page) (pagination.Response[usecases.ProposalView], error) {
				pid, err := c.QueryID("property_id")
				if err != nil {
					return pagination.Response[usecases.ProposalView]{}, err
				}
				return slice(c.S.ListProposals(c.Ctx, c.Subj, pid))
			}).Q(Param{Name: "property_id", Required: true}),
		Command("POST", "/manager-proposals", "createManagerProposal", tagDelegation, "Propose a management mandate to a manager", http.StatusCreated,
			func(c *Call, in *usecases.ProposalInput) (usecases.ProposalView, error) {
				return c.S.CreateProposal(c.Ctx, c.Subj, *in)
			}).
			Describe("Capabilities are an explicit subset of the role's capability matrix; payout and ownership authorities are never delegable.").
			Capture("manager_proposal_id", "data.id"),
		Command("POST", "/manager-proposals/{manager_proposal_id}/withdraw", "withdrawManagerProposal", tagDelegation, "Withdraw an open proposal", http.StatusOK,
			func(c *Call, _ *Empty) (usecases.ProposalView, error) {
				return c.S.WithdrawProposal(c.Ctx, c.Subj, c.ID("manager_proposal_id"))
			}).Errs(409),
		List("/manager-assignments", "listManagerAssignments", tagDelegation, "List manager assignments across my properties",
			func(c *Call, p Page) (pagination.Response[usecases.AssignmentView], error) {
				return c.S.ListAssignments(c.Ctx, c.Subj, c.Query("status"), p.Cursor, p.Limit)
			}).Q(Param{Name: "status", Enum: []string{"PROPOSED", "ACCEPTED", "ACTIVE", "SUSPENDED", "EXPIRING", "REVOKED", "EXPIRED", "TERMINATED"}}),
		Command("POST", "/manager-assignments", "createManagerAssignment", tagDelegation, "Create an assignment from a proposal", http.StatusCreated,
			func(c *Call, in *usecases.AssignmentInput) (usecases.AssignmentView, error) {
				return c.S.CreateAssignment(c.Ctx, c.Subj, *in)
			}).Describe("Requires co-owner consent (MANAGER_ASSIGNMENT, target = proposal) when the property has other principals. "+
			"The assignment is PROPOSED until property-manager-service records the manager's acceptance.").
			Capture("manager_assignment_id", "data.id").Errs(409, 422),
		Get("/manager-assignments/{manager_assignment_id}", "getManagerAssignment", tagDelegation, "Get an assignment with its permission history",
			func(c *Call) (usecases.AssignmentView, error) {
				return c.S.GetAssignment(c.Ctx, c.Subj, c.ID("manager_assignment_id"))
			}),
		Update("PATCH", "/manager-assignments/{manager_assignment_id}", "updateManagerAssignment", tagDelegation, "Change capabilities, limits or term (If-Match)", false,
			func(c *Call, in *usecases.AssignmentPatch) (usecases.AssignmentView, error) {
				return c.S.UpdateAssignment(c.Ctx, c.Subj, c.ID("manager_assignment_id"), c.Version, *in)
			}).Describe("Capability/limit changes append a new immutable permission version; widening needs co-owner consent.").Errs(422),
		Command("POST", "/manager-assignments/{manager_assignment_id}/suspend", "suspendManagerAssignment", tagDelegation, "Suspend an assignment", http.StatusOK,
			func(c *Call, in *usecases.ReasonCodeInput) (usecases.AssignmentView, error) {
				return c.S.ChangeAssignmentStatus(c.Ctx, c.Subj, c.ID("manager_assignment_id"), "suspend", *in)
			}),
		Command("POST", "/manager-assignments/{manager_assignment_id}/resume", "resumeManagerAssignment", tagDelegation, "Resume a suspended assignment", http.StatusOK,
			func(c *Call, in *usecases.ReasonCodeInput) (usecases.AssignmentView, error) {
				return c.S.ChangeAssignmentStatus(c.Ctx, c.Subj, c.ID("manager_assignment_id"), "resume", *in)
			}),
		Command("POST", "/manager-assignments/{manager_assignment_id}/revoke", "revokeManagerAssignment", tagDelegation, "Revoke an assignment (immediate)", http.StatusOK,
			func(c *Call, in *usecases.ReasonCodeInput) (usecases.AssignmentView, error) {
				return c.S.ChangeAssignmentStatus(c.Ctx, c.Subj, c.ID("manager_assignment_id"), "revoke", *in)
			}).Describe("Revocation blocks every delegated capability check at once and emits manager.assignment.revoked.v1."),
		List("/manager-assignments/{manager_assignment_id}/activity", "listManagerActivity", tagDelegation, "Manager activity on the assignment",
			func(c *Call, p Page) (pagination.Response[usecases.ActivityView], error) {
				return c.S.ListActivity(c.Ctx, c.Subj, c.ID("manager_assignment_id"), p.Cursor, p.Limit)
			}),
	}
}

var listingFilters = []Param{{Name: "property_id"}, {Name: "status", Enum: []string{"DRAFT", "READY_FOR_REVIEW", "PUBLISHED", "PAUSED", "WITHDRAWN", "ARCHIVED"}},
	{Name: "transaction_type", Enum: []string{"RENT_LONG_TERM", "SALE", "SHORT_LET", "COMMERCIAL_LEASE", "LAND_LEASE"}}}

func listingRoutes() []Route {
	lid := func(c *Call) ids.ID { return c.ID("listing_id") }
	return []Route{
		List("/listings", "listListings", tagListings, "List listings across my properties",
			func(c *Call, p Page) (pagination.Response[usecases.ListingView], error) {
				pid, err := c.QueryID("property_id")
				if err != nil {
					return pagination.Response[usecases.ListingView]{}, err
				}
				return c.S.ListListings(c.Ctx, c.Subj, pid, c.Query("status"), c.Query("transaction_type"), p.Cursor, p.Limit)
			}).Q(listingFilters...),
		Command("POST", "/listings", "createListing", tagListings, "Create a DRAFT listing", http.StatusCreated,
			func(c *Call, in *usecases.CreateListingInput) (usecases.ListingView, error) {
				return c.S.CreateListing(c.Ctx, c.Subj, *in)
			}).
			Capture("listing_id", "data.id").Capture("listing_version", "data.version").Errs(422),
		Get("/listings/{listing_id}", "getListing", tagListings, "Get a listing",
			func(c *Call) (usecases.ListingView, error) { return c.S.GetListing(c.Ctx, c.Subj, lid(c)) }),
		Update("PATCH", "/listings/{listing_id}", "updateListing", tagListings, "Edit a listing (If-Match)", false,
			func(c *Call, in *usecases.UpdateListingInput) (usecases.ListingView, error) {
				return c.S.UpdateListing(c.Ctx, c.Subj, lid(c), c.Version, *in)
			}).Describe("Editing a published listing must keep it publishable; the edit is emitted as a new immutable version (listing.updated.v1).").Errs(422),
		Query("/listings/{listing_id}/preview", "previewListing", tagListings, "Preview the customer view and the publication checklist",
			func(c *Call, _ *Empty) (usecases.PreviewView, error) {
				return c.S.PreviewListing(c.Ctx, c.Subj, lid(c))
			}),
		CommandPre("POST", "/listings/{listing_id}/publish", "publishListing", tagListings, "Publish (or resume) a listing", http.StatusOK,
			func(c *Call, _ *Empty) (struct{}, error) {
				return struct{}{}, c.S.RefreshListingProof(c.Ctx, c.Subj, lid(c))
			},
			func(c *Call, _ *Empty, _ struct{}) (usecases.ListingView, error) {
				return c.S.PublishListing(c.Ctx, c.Subj, lid(c))
			}).
			Describe("Validates property status, verified ownership authority, identity verification (policy), co-owner consent (LISTING_PUBLISH), "+
				"listing details, ready photos, full price disclosure and availability. 422 LISTING_NOT_PUBLISHABLE lists every unmet requirement.").Errs(409, 422),
		Command("POST", "/listings/{listing_id}/pause", "pauseListing", tagListings, "Pause a published listing", http.StatusOK,
			func(c *Call, in *usecases.ListingReasonInput) (usecases.ListingView, error) {
				return c.S.PauseListing(c.Ctx, c.Subj, lid(c), *in)
			}).Errs(409),
		Command("POST", "/listings/{listing_id}/withdraw", "withdrawListing", tagListings, "Withdraw a listing from the market", http.StatusOK,
			func(c *Call, in *usecases.ListingReasonInput) (usecases.ListingView, error) {
				return c.S.WithdrawListing(c.Ctx, c.Subj, lid(c), *in)
			}).Errs(409),
		Command("POST", "/listings/{listing_id}/archive", "archiveListing", tagListings, "Archive a listing", http.StatusOK,
			func(c *Call, in *usecases.ListingReasonInput) (usecases.ListingView, error) {
				return c.S.ArchiveListing(c.Ctx, c.Subj, lid(c), *in)
			}).Errs(409),
		Command("POST", "/listings/{listing_id}/copy", "copyListing", tagListings, "Copy a listing into a new draft", http.StatusCreated,
			func(c *Call, in *usecases.CopyListingInput) (usecases.ListingView, error) {
				return c.S.CopyListing(c.Ctx, c.Subj, lid(c), *in)
			}).Capture("copied_listing_id", "data.id"),
		List("/listings/{listing_id}/versions", "listListingVersions", tagListings, "Immutable published versions",
			func(c *Call, _ Page) (pagination.Response[usecases.ListingVersionView], error) {
				return slice(c.S.ListingVersions(c.Ctx, c.Subj, lid(c)))
			}),
		Get("/listings/{listing_id}/pricing", "getListingPricing", tagPricing, "Active price model",
			func(c *Call) (usecases.ScheduleView, error) { return c.S.GetPricing(c.Ctx, c.Subj, lid(c)) }),
		Update("PUT", "/listings/{listing_id}/pricing", "putListingPricing", tagPricing, "Set the price model (new immutable version; If-Match \"0\" first)", true,
			func(c *Call, in *usecases.PricingInput) (usecases.ScheduleView, error) {
				return c.S.PutPricing(c.Ctx, c.Subj, lid(c), c.Version, *in)
			}).Describe("Every mandatory fee must be disclosed with a configured category; platform fees cannot be owner-defined. " +
			"A price change on a published listing needs co-owner consent (PRICE_CHANGE) and republishes.").Errs(422),
		List("/listings/{listing_id}/price-history", "listPriceHistory", tagPricing, "All pricing versions",
			func(c *Call, _ Page) (pagination.Response[usecases.PricingView], error) {
				return slice(c.S.PriceHistory(c.Ctx, c.Subj, lid(c)))
			}),
		Query("/listings/{listing_id}/cost-preview", "previewListingCost", tagPricing, "All-in cost for a scenario (shared calculator)",
			func(c *Call, in *usecases.CostPreviewInput) (usecases.CostPreviewView, error) {
				return c.S.CostPreview(c.Ctx, c.Subj, lid(c), *in)
			}).Errs(422),
		Get("/listings/{listing_id}/availability", "getListingAvailability", tagAvailability, "Listing availability",
			func(c *Call) (usecases.AvailabilityView, error) { return c.S.GetAvailability(c.Ctx, c.Subj, lid(c)) }),
		Update("PUT", "/listings/{listing_id}/availability", "putListingAvailability", tagAvailability, "Set availability (If-Match on the availability version)", false,
			func(c *Call, in *usecases.AvailabilityInput) (usecases.AvailabilityView, error) {
				return c.S.PutAvailability(c.Ctx, c.Subj, lid(c), c.Version, *in)
			}).Describe("Counts as a freshness confirmation. OFF_MARKET, OCCUPIED or SOLD pause a published listing."),
		Command("POST", "/listings/{listing_id}/confirm-availability", "confirmListingAvailability", tagAvailability, "Confirm the listing is still available", http.StatusOK,
			func(c *Call, in *usecases.ConfirmAvailabilityInput) (usecases.ListingView, error) {
				return c.S.ConfirmAvailability(c.Ctx, c.Subj, lid(c), *in)
			}).Describe("Resolves the freshness check, schedules the next one and resumes a listing paused only for missed freshness.").Errs(409),
	}
}

func listingInternalRoutes() []Route {
	return []Route{
		Get("/listings/{listing_id}", "internalGetListing", tagInternal, "Authoritative listing read-back (marketplace)",
			func(c *Call) (usecases.InternalListingView, error) {
				return c.S.InternalGetListing(c.Ctx, c.Subj, c.ID("listing_id"))
			}).Internal().
			Describe("Callers: marketplace-service, admin-service. Used before high-value actions and for projection recovery. Never-published listings answer 404."),
		Query("/listings/{listing_id}/cost-preview", "internalListingCostPreview", tagInternal, "Customer-facing all-in cost of a published listing",
			func(c *Call, in *usecases.CostPreviewInput) (usecases.CostPreviewView, error) {
				return c.S.InternalCostPreview(c.Ctx, c.Subj, c.ID("listing_id"), *in)
			}).Internal(),
		Command("POST", "/listings/{listing_id}/reports", "internalReportListing", tagInternal, "Route a marketplace listing report to the owner domain", http.StatusOK,
			func(c *Call, in *usecases.ListingReportInput) (usecases.ReportView, error) {
				return c.S.InternalReportListing(c.Ctx, c.Subj, c.ID("listing_id"), *in)
			}).Internal(),
		Command("POST", "/listings/{listing_id}/moderation", "moderateListing", tagAdmin, "Admin moderation of a listing", http.StatusOK,
			func(c *Call, in *usecases.ModerationInput) (usecases.ListingView, error) {
				return c.S.ModerateListing(c.Ctx, c.Subj, c.ID("listing_id"), *in)
			}).Internal().Errs(409),
		// property-manager-service / business-operations-service (manager actor).
		Get("/manager-assignments/{manager_assignment_id}", "managerGetAssignment", tagInternal, "Manager reads its own mandate",
			func(c *Call) (usecases.AssignmentView, error) {
				return c.S.ManagerGetAssignment(c.Ctx, c.Subj, c.ID("manager_assignment_id"))
			}).Internal(),
		Command("POST", "/manager-assignments/{manager_assignment_id}/respond", "managerRespondAssignment", tagInternal, "Manager accepts or declines a proposed assignment", http.StatusOK,
			func(c *Call, in *usecases.ManagerResponseInput) (usecases.AssignmentView, error) {
				return c.S.ManagerRespond(c.Ctx, c.Subj, c.ID("manager_assignment_id"), *in)
			}).Internal().Errs(409),
		Command("POST", "/manager-assignments/{manager_assignment_id}/activity", "managerRecordActivity", tagInternal, "Record manager activity", http.StatusCreated,
			func(c *Call, in *usecases.ActivityInput) (usecases.ActivityView, error) {
				return c.S.ManagerRecordActivity(c.Ctx, c.Subj, c.ID("manager_assignment_id"), *in)
			}).Internal().Errs(409),
		Command("POST", "/delegated-commands", "receiveDelegatedCommand", tagInternal, "Typed delegated command from property-manager-service (PM-05)", http.StatusCreated,
			func(c *Call, in *usecases.DelegatedCommandInput) (usecases.CommandReceipt, error) {
				return c.S.ReceiveDelegatedCommand(c.Ctx, c.Subj, *in)
			}).Internal().
			Describe("Caller: property-manager-service delegating the manager named on the assignment. Re-authorized here against the live assignment (state, term, property), "+
				"its current permission version and capability, an APPROVED owner approval for the exact digest when the action needs one, and the owner policy of the domain handler, "+
				"in the transaction that applies it. One receipt per command id (a resend replays it). Unimplemented actions: 422 ACTION_NOT_SUPPORTED_BY_SOURCE.").Errs(403, 404, 409, 422),
		Get("/delegated-commands/{command_id}", "getDelegatedCommand", tagInternal, "Readback of a delegated command's receipt",
			func(c *Call) (usecases.CommandReceipt, error) {
				return c.S.GetDelegatedCommand(c.Ctx, c.Subj, c.ID("command_id"))
			}).Internal().Errs(404),
		Get("/manager-authorizations/{manager_assignment_id}", "managerAuthorization", tagInternal, "Live capability decision for a manager assignment (advisory; commands are re-checked)",
			func(c *Call) (usecases.ManagerAuthorizationView, error) {
				pid, err := c.QueryID("property_id")
				if err != nil {
					return usecases.ManagerAuthorizationView{}, err
				}
				return c.S.ManagerAuthorization(c.Ctx, c.Subj, c.ID("manager_assignment_id"), pid, c.Query("capability"))
			}).Internal().Q(Param{Name: "property_id", Required: true}, Param{Name: "capability", Required: true}).Errs(404),
		Command("POST", "/manager-approval-requests", "createManagerApprovalRequest", tagInternal, "A manager asks the owner to approve one exact action", http.StatusCreated,
			func(c *Call, in *usecases.ManagerApprovalRequestInput) (usecases.ManagerApprovalView, error) {
				return c.S.CreateManagerApprovalRequest(c.Ctx, c.Subj, *in)
			}).Internal().Describe("Bound to the action digest (and amount). Only the owner side decides it; a command can cite it once APPROVED, once.").Errs(403, 404, 409),
		Command("POST", "/manager-approval-requests/{approval_request_id}/withdraw", "withdrawManagerApprovalRequest", tagInternal, "The manager withdraws its own pending approval request", http.StatusOK,
			func(c *Call, in *usecases.WithdrawInput) (usecases.ManagerApprovalView, error) {
				return c.S.WithdrawManagerApprovalRequest(c.Ctx, c.Subj, c.ID("approval_request_id"), *in)
			}).Internal().Describe("Idempotent; a decided or used request cannot be withdrawn (409).").Errs(404, 409),
		Get("/manager-approval-requests/{approval_request_id}", "getManagerApprovalRequest", tagInternal, "The manager's readback of an approval request",
			func(c *Call) (usecases.ManagerApprovalView, error) {
				return c.S.GetManagerApprovalRequest(c.Ctx, c.Subj, c.ID("approval_request_id"))
			}).Internal().Errs(404),
		Get("/managed/properties/{property_id}", "managerGetProperty", tagInternal, "Delegated manager reads a property (property.view)",
			func(c *Call) (usecases.PropertyView, error) {
				return c.S.GetProperty(c.Ctx, c.Subj, c.ID("property_id"))
			}).Internal(),
		List("/managed/properties/{property_id}/listings", "managerListListings", tagInternal, "Delegated manager lists a property's listings (listing.manage)",
			func(c *Call, p Page) (pagination.Response[usecases.ListingView], error) {
				return c.S.ManagerListListings(c.Ctx, c.Subj, c.ID("property_id"), c.Query("status"), p.Cursor, p.Limit)
			}).Internal(),
		List("/managed/properties/{property_id}/viewings", "managerListViewings", tagInternal, "Delegated manager lists a property's viewings (viewings.manage)",
			func(c *Call, p Page) (pagination.Response[usecases.ViewingView], error) {
				lid, err := listingParam(c)
				if err != nil {
					return pagination.Response[usecases.ViewingView]{}, err
				}
				return c.S.ManagerListViewings(c.Ctx, c.Subj, c.ID("property_id"), lid, c.Query("status"), p.Cursor, p.Limit)
			}).Internal(),
		List("/managed/properties/{property_id}/applications", "managerListApplications", tagInternal, "Delegated manager lists a property's applications (applications.review)",
			func(c *Call, p Page) (pagination.Response[usecases.ApplicationView], error) {
				lid, err := listingParam(c)
				if err != nil {
					return pagination.Response[usecases.ApplicationView]{}, err
				}
				return c.S.ManagerListApplications(c.Ctx, c.Subj, c.ID("property_id"), lid, c.Query("status"), p.Cursor, p.Limit)
			}).Internal(),
		List("/managed/properties/{property_id}/maintenance", "managerListMaintenance", tagInternal, "Delegated manager lists a property's maintenance requests (maintenance.request)",
			func(c *Call, p Page) (pagination.Response[usecases.MaintenanceView], error) {
				return c.S.ManagerListMaintenance(c.Ctx, c.Subj, c.ID("property_id"), c.Query("status"), p.Cursor, p.Limit)
			}).Internal(),
		List("/managed/properties/{property_id}/tenancies", "managerListTenancies", tagInternal, "Delegated manager lists a property's tenancies (tenancy.manage)",
			func(c *Call, p Page) (pagination.Response[usecases.ManagedTenancyView], error) {
				return c.S.ManagerListTenancies(c.Ctx, c.Subj, c.ID("property_id"), c.Query("status"), p.Cursor, p.Limit)
			}).Internal(),
		List("/managed/properties/{property_id}/rent-obligations", "managerListRentObligations", tagInternal, "Delegated manager lists a property's rent obligations with their payment readback (rent.view)",
			func(c *Call, p Page) (pagination.Response[usecases.ObligationView], error) {
				return c.S.ManagerListObligations(c.Ctx, c.Subj, c.ID("property_id"), "rent", c.Query("status"), p.Cursor, p.Limit)
			}).Internal(),
		List("/managed/properties/{property_id}/deposit-obligations", "managerListDepositObligations", tagInternal, "Delegated manager lists a property's deposits with their payment readback (rent.view)",
			func(c *Call, p Page) (pagination.Response[usecases.ObligationView], error) {
				return c.S.ManagerListObligations(c.Ctx, c.Subj, c.ID("property_id"), "deposit", c.Query("status"), p.Cursor, p.Limit)
			}).Internal(),
		List("/managed/properties/{property_id}/professional-appointments", "managerListProfessionalAppointments", tagInternal, "Delegated manager lists a property's professional appointments (professionals.appoint)",
			func(c *Call, p Page) (pagination.Response[json.RawMessage], error) {
				return c.S.ManagerListRecords(c.Ctx, c.Subj, c.ID("property_id"), "professional-appointments", p.Cursor, p.Limit)
			}).Internal(),
		List("/managed/properties/{property_id}/commercial", "managerListCommercialRecords", tagInternal, "Delegated manager lists a property's commercial terms and letters of intent, without applicant identities (property.view)",
			func(c *Call, p Page) (pagination.Response[json.RawMessage], error) {
				if c.Query("section") == "BUDGETS" {
					return c.S.ManagerListRecords(c.Ctx, c.Subj, c.ID("property_id"), "service-charge-budgets", p.Cursor, p.Limit)
				}
				return c.S.ManagerListRecords(c.Ctx, c.Subj, c.ID("property_id"), "commercial", p.Cursor, p.Limit)
			}).Internal(),
		List("/managed/properties/{property_id}/land", "managerListLandRecords", tagInternal, "Delegated manager lists a property's land terms (property.view)",
			func(c *Call, p Page) (pagination.Response[json.RawMessage], error) {
				return c.S.ManagerListRecords(c.Ctx, c.Subj, c.ID("property_id"), "land", p.Cursor, p.Limit)
			}).Internal(),
		Get("/managed/properties/{property_id}/controls", "managerPropertyControls", tagInternal, "Live access request, revocation or owner-recorded insurance choices for this delegated property.",
			func(c *Call) ([]json.RawMessage, error) {
				return c.S.ManagerControls(c.Ctx, c.Subj, c.ID("property_id"), c.Query("control"))
			}).Internal(),
		List("/managed/properties/{property_id}/reservations", "managerListReservations", tagInternal, "Read stays without guest identity or payment details (shortlet.bookings)",
			func(c *Call, p Page) (pagination.Response[json.RawMessage], error) {
				return c.S.ManagerListRecords(c.Ctx, c.Subj, c.ID("property_id"), "reservations", p.Cursor, p.Limit)
			}).Internal(),
		List("/managed/properties/{property_id}/sales", "managerListSales", tagInternal, "Delegated manager lists a property's sale transactions, without buyer identities; sale authority stays the owner's (property.view)",
			func(c *Call, p Page) (pagination.Response[json.RawMessage], error) {
				if c.Query("section") == "OFFERS" {
					return c.S.ManagerListRecords(c.Ctx, c.Subj, c.ID("property_id"), "sale-offers", p.Cursor, p.Limit)
				}
				return c.S.ManagerListRecords(c.Ctx, c.Subj, c.ID("property_id"), "sales", p.Cursor, p.Limit)
			}).Internal(),
		Get("/managed/listings/{listing_id}", "managerGetListing", tagInternal, "Delegated manager reads a listing (listing.manage)",
			func(c *Call) (usecases.ListingView, error) { return c.S.GetListing(c.Ctx, c.Subj, c.ID("listing_id")) }).Internal(),
		Command("POST", "/managed/listings/{listing_id}/confirm-availability", "managerConfirmAvailability", tagInternal, "Delegated manager confirms availability (availability.manage)", http.StatusOK,
			func(c *Call, in *usecases.ConfirmAvailabilityInput) (usecases.ListingView, error) {
				return c.S.ConfirmAvailability(c.Ctx, c.Subj, c.ID("listing_id"), *in)
			}).Internal(),
		Command("POST", "/managed/listings/{listing_id}/pause", "managerPauseListing", tagInternal, "Delegated manager pauses a listing (listing.pause)", http.StatusOK,
			func(c *Call, in *usecases.ListingReasonInput) (usecases.ListingView, error) {
				return c.S.PauseListing(c.Ctx, c.Subj, c.ID("listing_id"), *in)
			}).Internal(),
	}
}
