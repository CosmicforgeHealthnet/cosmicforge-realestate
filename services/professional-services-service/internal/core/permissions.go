package core

import "slices"

// Firm roles. Joining a firm grants no role by itself; the invitation names
// the roles and the invitee accepts them.
const (
	RoleProprietor   = "PROPRIETOR"
	RoleLead         = "PRACTICE_LEAD"
	RolePractitioner = "PRACTITIONER"
	RoleTrainee      = "TRAINEE"
	RoleContractor   = "PRINCIPAL_CONTRACTOR"
	RoleInspector    = "INDEPENDENT_INSPECTOR"
	RoleFinanceMaker = "FINANCE_MAKER"
	RoleFinanceAppr  = "FINANCE_APPROVER"
	RoleScheduler    = "SCHEDULER"
	RoleSupport      = "CLIENT_SUPPORT"
	RoleRecords      = "RECORDS_ADMIN"
	RoleAssistant    = "ASSISTANT" // helper of a sole professional; not offered by firms
)

// RolePolicyVersion identifies the role matrix below; it is recorded on
// invitations so an old acceptance is traceable to the policy it was made under.
const RolePolicyVersion = 1

// Permissions is the complete vocabulary. Anything not listed is denied.
var Permissions = map[string]string{
	"workspace.view": "See the workspace, its members and its policy.", "firm.manage": "Change firm details, branches, departments and policy.",
	"firm.members.invite": "Invite staff.", "firm.members.manage": "Change roles, suspend or remove staff, transfer work.", "firm.verify": "Submit firm registration and signatory evidence.",
	"firm.succession": "Start or complete a change of firm representative.",
	"credential.view": "See credentials.", "credential.submit": "Submit own credentials for verification.",
	"offering.manage": "Create, publish and withdraw services and rate cards.",
	"client.view":     "See clients and leads.", "client.manage": "Create and change clients, leads and opportunities.",
	"engagement.view": "See assigned engagements.", "engagement.view_all": "See every engagement of the workspace.", "engagement.manage": "Create engagements, team and scope.",
	"engagement.quote": "Draft and issue quotes.", "conflict.declare": "Record conflict checks.", "mandate.accept": "Accept and terminate mandates for the workspace.",
	"calendar.view": "See bookings.", "calendar.manage": "Manage availability, bookings and visits.",
	"evidence.view": "Read shared assignment evidence.", "evidence.contribute": "Upload and request evidence.", "evidence.share": "Grant and revoke evidence access.", "evidence.hold": "Apply and release legal holds.",
	"report.view": "Read reports.", "report.draft": "Draft reports and case findings.", "report.review": "Review drafts.", "report.sign": "Sign own reports with a current credential.",
	"report.deliver": "Deliver signed reports.", "report.withdraw": "Withdraw a signed report.",
	"case.view": "Read specialist case files.", "case.edit": "Record specialist work.", "certification.issue": "Issue an independent certificate.",
	"project.view": "Read project workbenches.", "project.edit": "Maintain schedules, diaries, RFIs and risks.", "project.approve": "Approve baselines and change orders for the workspace.",
	"tender.view": "See tenders.", "tender.manage": "Publish and administer tenders.", "tender.bid": "Prepare and submit bids.", "tender.evaluate": "Score sealed bids.", "tender.award": "Award a tender.",
	"time.record": "Record own time and expenses.", "time.approve": "Approve time and expenses of others.",
	"finance.view": "Read invoices and statements.", "invoice.draft": "Prepare invoices and credit notes.", "invoice.issue": "Issue invoices.", "finance.approve": "Approve firm payments, expenses and external records.",
	"payout.manage":  "Choose the payout destination.",
	"review.respond": "Respond to and appeal reviews.", "complaint.manage": "Handle complaints and protected reports.",
	"communication.manage": "Open and revoke communication contexts.", "passport.publish": "Contribute records to a property passport.",
	"institution.manage": "Manage institutional clients, portfolios and API access.", "batch.run": "Import and run portfolio batches.",
	"learning.view": "See learning and CPD records.", "learning.manage": "Publish programmes and record completion.",
	"ai.manage": "Allow AI assistance and set its retention.", "ai.assist": "Request AI assistance.", "ai.review": "Accept or reject AI suggestions.",
	"subscription.manage": "Manage subscriptions.", "analytics.view": "Read workspace analytics.", "export.create": "Export workspace records.", "account.close": "Close the workspace.",
}

var rolePermissions = map[string][]string{
	RoleAssistant: {"workspace.view", "client.view", "client.manage", "engagement.view", "calendar.view", "calendar.manage", "evidence.view", "evidence.contribute", "report.view", "report.draft", "case.view", "case.edit", "project.view", "communication.manage", "time.record", "learning.view"},
	RoleLead: {"workspace.view", "credential.view", "firm.members.invite", "offering.manage", "client.view", "client.manage", "engagement.view", "engagement.view_all", "engagement.manage", "engagement.quote", "conflict.declare",
		"mandate.accept", "calendar.view", "calendar.manage", "evidence.view", "evidence.contribute", "evidence.share", "report.view", "report.draft", "report.review", "report.deliver", "case.view", "case.edit",
		"project.view", "project.edit", "project.approve", "tender.view", "tender.manage", "tender.bid", "tender.evaluate", "time.record", "time.approve", "review.respond", "complaint.manage", "communication.manage", "passport.publish",
		"institution.manage", "batch.run", "learning.view", "ai.assist", "ai.review", "analytics.view", "export.create"},
	RolePractitioner: {"workspace.view", "credential.view", "credential.submit", "client.view", "engagement.view", "engagement.quote", "conflict.declare", "calendar.view", "calendar.manage", "evidence.view", "evidence.contribute", "evidence.share",
		"report.view", "report.draft", "report.review", "report.sign", "report.deliver", "report.withdraw", "case.view", "case.edit", "certification.issue", "project.view", "project.edit", "tender.view", "tender.bid", "time.record",
		"communication.manage", "passport.publish", "learning.view", "ai.assist", "ai.review", "review.respond"},
	RoleTrainee:    {"workspace.view", "credential.view", "credential.submit", "engagement.view", "calendar.view", "evidence.view", "evidence.contribute", "report.view", "report.draft", "case.view", "case.edit", "project.view", "time.record", "learning.view"},
	RoleContractor: {"workspace.view", "credential.view", "credential.submit", "client.view", "engagement.view", "engagement.quote", "conflict.declare", "calendar.view", "calendar.manage", "evidence.view", "evidence.contribute", "report.view", "case.view", "project.view", "project.edit", "tender.view", "tender.bid", "time.record", "communication.manage", "learning.view"},
	RoleInspector: {"workspace.view", "credential.view", "credential.submit", "engagement.view", "conflict.declare", "calendar.view", "calendar.manage", "evidence.view", "evidence.contribute", "report.view", "report.draft", "report.review", "report.sign", "report.deliver", "report.withdraw",
		"case.view", "case.edit", "certification.issue", "project.view", "time.record", "learning.view"},
	RoleFinanceMaker: {"workspace.view", "client.view", "engagement.view", "engagement.view_all", "finance.view", "invoice.draft", "invoice.issue", "time.record", "learning.view"},
	RoleFinanceAppr:  {"workspace.view", "engagement.view", "engagement.view_all", "finance.view", "finance.approve", "time.approve", "payout.manage", "analytics.view", "time.record", "learning.view"},
	RoleScheduler:    {"workspace.view", "client.view", "engagement.view", "engagement.view_all", "calendar.view", "calendar.manage", "time.record", "learning.view"},
	RoleSupport:      {"workspace.view", "client.view", "client.manage", "calendar.view", "communication.manage", "time.record", "learning.view"},
	RoleRecords:      {"workspace.view", "engagement.view", "engagement.view_all", "evidence.hold", "report.view", "export.create", "time.record", "learning.view"},
}

// Roles lists the assignable firm roles.
func Roles() []string {
	out := []string{RoleProprietor}
	for r := range rolePermissions {
		if r != RoleAssistant {
			out = append(out, r)
		}
	}
	slices.Sort(out)
	return out
}

// RolePermissions returns the permissions of a role before firm policy.
func RolePermissions(role string) []string {
	if role != RoleProprietor {
		return slices.Clone(rolePermissions[role])
	}
	// The representative runs the firm. Signing still needs the person's own
	// current credential, and legal authority to act for the firm still needs
	// verified signatory evidence: neither follows from this role.
	out := make([]string, 0, len(Permissions))
	for p := range Permissions {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

func permissionsFor(kind string, roles, denied []string) map[string]bool {
	out := map[string]bool{}
	for _, r := range roles {
		for _, p := range RolePermissions(r) {
			out[p] = !slices.Contains(denied, p)
		}
	}
	if kind == "PERSONAL" {
		for p := range out {
			if len(p) > 5 && p[:5] == "firm." {
				delete(out, p)
			}
		}
	}
	return out
}
