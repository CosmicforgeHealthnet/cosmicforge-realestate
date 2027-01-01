package market

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type fileID = ids.ID

// files checks the documents that a request names before anything is stored.
func files[In any](s *Service, of func(In) []fileID) func(ctx context.Context, c *Call, in In, key string) (None, error) {
	return func(ctx context.Context, c *Call, in In, _ string) (None, error) {
		return None{}, s.checkFiles(ctx, c, of(in))
	}
}

func (s *Service) customerRoutes() []Route {
	const deals, home, people, proof, cases, bills, privacy = "Transactions", "Dashboard", "Groups", "Trust passport", "Cases", "Utilities", "Privacy and account"
	return []Route{
		get("/home", home, "The start page. A section that cannot be read is named in unavailable; the others are still shown", s.home),
		get("/tasks", home, "What waits for me, the most urgent first", s.tasks),
		get("/calendar", home, "Viewings, stays, leases, payments, visits and deadlines", s.calendar, q("from", "First day, default today"), q("to", "Day after the last, default 62 days later")),
		get("/activity", home, "What happened, newest first", s.activity, page...),
		get("/documents", home, "My documents and the records that hold agreements", s.papers, q("kind", "TRUST, APPLICATION, CASE, UTILITY or AGREEMENT")),
		route("GET", "/documents/{media_id}/link", home, "A link of a few minutes to a document of mine", nil, typeOf[anything](), s.openPaper),

		get("/transactions", deals, "Everything I have with owners and companies", s.listRecords, append(page, q("family", "One of "+familyNames()), q("state", "OPEN or CLOSED"))...),
		get("/transactions/{id}", deals, "One matter with its current details, its timeline and what I can do", s.readRecord),
		get("/transactions/{id}/access", deals, "How to get into an agreed viewing", s.viewingAccess),
		remote(s, "POST", "/transactions/{id}/actions", deals, "Answer, sign, withdraw or whatever next_actions names. The other side checks the state again", s.act, s.acted),
		remote(s, "POST", "/inquiries", deals, "Ask an owner about a place", s.inquire, sent[InquiryInput]("INQUIRE"), created),
		remote(s, "POST", "/viewings", deals, "Ask for a visit in person or by video", s.requestViewing, sent[ViewingInput]("REQUEST_VIEWING"), created),
		remote(s, "POST", "/purchase-offers", deals, "Offer a price for a home, a building or land", s.offerPrice, sent[PurchaseOfferInput]("MAKE_OFFER"), created),
		remote(s, "POST", "/letters-of-intent", deals, "Propose terms for commercial space or a land lease", s.proposeTerms, sent[IntentInput]("PROPOSE_TERMS"), created),
		remote(s, "POST", "/joint-ventures", deals, "Offer to develop land together with the company, where its offer says accepts_joint_venture. An interest only: no price and no contract", s.proposeVenture, sent[JointVentureInput]("PROPOSE_JOINT_VENTURE"), created),
		remote(s, "POST", "/reservations", deals, "Hold one unit of a development for a few days", s.reserveUnit, sent[ReservationInput]("RESERVE"), created),
		get("/applications", deals, "My rental applications, drafts too", s.listApplications),
		command(s, "POST", "/applications", deals, "Start a rental application. Nobody sees a draft", s.saveApplication, created),
		get("/applications/{id}", deals, "An application, what is missing and what the other side checks", s.readApplication),
		command(s, "PATCH", "/applications/{id}", deals, "Change a draft", s.changeApplication),
		command(s, "DELETE", "/applications/{id}", deals, "Discard a draft", s.discardApplication),
		remote(s, "POST", "/applications/{id}/submit", deals, "Send the application. The place is read again first", s.submitApplication, s.submitted),

		get("/groups", people, "Households, families, companies, joint buyers and travel groups I am in", s.listCircles),
		command(s, "POST", "/groups", people, "Start a group", s.createCircle, created),
		get("/groups/{id}", people, "The people, their permissions and what is shared", s.readCircle),
		command(s, "DELETE", "/groups/{id}", people, "Close a group", s.closeCircle),
		command(s, "POST", "/groups/{id}/invitations", people, "Invite a person: co-applicant, co-tenant, roommate, guarantor, joint buyer, representative or companion", s.invite, created),
		command(s, "POST", "/group-invitations/preview", people, "Read an invitation before deciding", s.previewInvitation, keyless),
		command(s, "POST", "/group-invitations/answer", people, "Accept or decline an invitation", s.answerInvitation),
		command(s, "PATCH", "/groups/{id}/members/{member_id}", people, "Change what a person may do, or end their part", s.changeMember),
		command(s, "POST", "/groups/{id}/records", people, "Show one of my matters to the group, or stop it", s.shareRecord),
		get("/groups/{id}/handovers", people, "The company's deals that passed from one colleague to another, or wait for an answer", s.handovers),
		command(s, "POST", "/groups/{id}/handovers", people, "Hand a deal of the company to a colleague who may sign. Nothing changes before they agree", s.proposeHandover, created),
		command(s, "POST", "/groups/{id}/handovers/{handover_id}/answer", people, "Take a deal over, or not. After that I act, sign and pay in it, and my colleague can only read it", s.answerHandover),
		get("/groups/{id}/messages", people, "The conversation of the group since I joined", s.messages, q("cursor", "The next_cursor of the previous page")),
		command(s, "POST", "/groups/{id}/messages", people, "Write to the group, or leave a notice", s.say, created),
		get("/groups/{id}/expenses", people, "Shared costs and who bears what", s.expenses),
		command(s, "POST", "/groups/{id}/expenses", people, "Split a cost, or correct an earlier one", s.addExpense, created),
		command(s, "POST", "/groups/{id}/expenses/{expense_id}/settlements", people, "Note that a part was paid between members", s.settle),

		get("/trust-passport", proof, "What I can show about myself, what stands behind it and to whom I show it", s.trustPassport),
		remote(s, "POST", "/trust-passport/items", proof, "Add employment, income, a guarantor, a reference or another proof", files(s, func(in TrustInput) []fileID { return in.Media }), s.addTrust, created),
		remote(s, "PATCH", "/trust-passport/items/{id}", proof, "Change an item. A changed item loses its confirmation", files(s, func(in TrustInput) []fileID { return in.Media }), s.changeTrust),
		command(s, "DELETE", "/trust-passport/items/{id}", proof, "Remove an item from every share", s.removeTrust),
		remote(s, "POST", "/trust-passport/checks", proof, "Ask the Verification service to check my identity or my company", s.openCheck, s.keepCheck, accepted),
		command(s, "POST", "/trust-passport/items/{id}/referee", proof, "Make a link by which somebody confirms an item", s.askReferee, created),
		remote(s, "POST", "/trust-passport/items/{id}/challenge", proof, "Correct an item, challenge an answer or appeal a check", files(s, func(in ChallengeInput) []fileID { return in.Evidence }), s.challengeTrust, created),
		command(s, "POST", "/trust-passport/shares", proof, "Show chosen items to one recipient until a date", s.shareTrust, created),
		command(s, "DELETE", "/trust-passport/shares/{share_id}", proof, "End a share at once", s.revokeTrustShare),
		get("/trust-passport/shares/{share_id}/reads", proof, "Who opened a share and when", s.trustReads),
		route("POST", "/trust-shares/open", proof, "Open what a customer shared", typeOf[SharedInput](), typeOf[SharedPassport](), s.sharedPassport, everyone, keyless),
		route("POST", "/trust-shares/document", proof, "A link of a few minutes to one shared document. Pictures carry a mark with the time and the reference of this opening", typeOf[SharedInput](), typeOf[FileLink](), s.sharedDocument, everyone, keyless),
		route("POST", "/references/open", proof, "Read what a customer asks a referee to confirm", typeOf[TokenInput](), typeOf[RefereeAsk](), s.readRefereeAsk, everyone, keyless),
		route("POST", "/references/answer", proof, "Confirm or decline as a referee. The link works once", typeOf[RefereeAnswer](), typeOf[anything](), s.answerReferee, everyone, keyless),

		get("/cases", cases, "My reports, disputes and requests", s.listCases, q("area", "SAFETY, FRAUD, DISPUTE, UTILITY, TRUST, PRIVACY or ACCOUNT")),
		remote(s, "POST", "/protection-requests", cases, "Report danger, fraud or a dispute, with evidence", s.reportFirst, s.report, created),
		get("/cases/{id}", cases, "A case, its history and what to do meanwhile", s.readCase),
		remote(s, "POST", "/cases/{id}/actions", cases, "Add evidence, answer, withdraw or appeal", files(s, func(in CaseAnswer) []fileID { return in.Evidence }), s.answerCase),

		get("/utilities", bills, "Meters and services of my places", s.utilities),
		command(s, "POST", "/utilities", bills, "Add a meter or a service of a lease or property", s.addUtility, created),
		get("/utilities/{id}", bills, "Readings, bills, arrears and interruptions", s.readUtility),
		command(s, "DELETE", "/utilities/{id}", bills, "Close a meter. Its history stays", s.closeUtility),
		remote(s, "POST", "/utilities/{id}/readings", bills, "Record a move-in, periodic or move-out reading with a photograph", s.readingFile, s.addReading, created),
		remote(s, "POST", "/utilities/{id}/bills", bills, "Record a bill or an interruption notice", s.billFile, s.addBill, created),
		remote(s, "POST", "/utility-bills/{id}/payments", bills, "Note what I paid to the supplier, with the receipt", s.billReceipt, s.billPaid),
		remote(s, "POST", "/utility-bills/{id}/dispute", bills, "Challenge a bill, for example an estimate", s.disputeFiles, s.disputeBill, created),

		get("/privacy/notices", privacy, "Which information is used, why, by whom and for how long", s.privacyNotices, everyone),
		get("/privacy/consents", privacy, "What I agreed to", s.consents),
		command(s, "DELETE", "/privacy/consents/{id}", privacy, "Withdraw an agreement. A share that rests on it ends", s.withdrawConsent),
		get("/privacy/export", privacy, "My information in a form that other software reads", s.export),
		command(s, "POST", "/privacy-requests", privacy, "Ask for access, correction, portability or deletion, object, or report a privacy incident", s.privacyRequest, created),
		get("/account-closure-requests", privacy, "What stands between me and closing the account", s.readClosure),
		remote(s, "POST", "/account-closure-requests", privacy, "Close the account after 30 days. Open obligations come first", s.closureReady, s.requestClosure, accepted, stepUp),
		command(s, "DELETE", "/account-closure-requests", privacy, "Keep the account after all", s.cancelClosure),
		route("POST", "/account-appeals", privacy, "Ask for a review of a restricted or closed account, without signing in. The answer is always the same", typeOf[AppealInput](), typeOf[anything](), s.appealAccount, everyone, keyless, accepted),

		get("/marketplace/cases", cases, "The open cases, the most urgent first", s.caseQueue, internal, q("state", "One state; empty means everything that waits for staff"), q("area", "One area"), q("limit", "Page size (1-100)")),
		get("/marketplace/cases/{id}", cases, "A case with internal notes", s.readStaffCase, internal),
		command(s, "POST", "/marketplace/cases/{id}/work", cases, "Take, note, ask, decide or close. Somebody else decides an appeal", s.workCase, internal),
	}
}
