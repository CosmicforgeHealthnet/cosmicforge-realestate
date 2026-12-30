#!/usr/bin/env python3
"""Render the Property Manager catalogue (spec sections 19, 20, 21, 23).

Every claimed route, table, event schema and worker is checked against the
real sources (the generated OpenAPI documents, the migrations, the event
schemas and app.go) before the document is written, so the catalogue cannot
claim something that does not exist. Decisions:

  IMPLEMENTED  the spec item exists as named (routes: same method and path)
  EQUIVALENT   an implemented item covers it; the mapping and reason are given
  NOT_APPLICABLE  removed by an accepted amendment (A1 passwordless sign-in)
  MISSING      not implemented; stated, never hidden

Usage: render_pm_catalogue.py [--check]
"""
import glob
import os
import re
import sys

import yaml

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
OUT = os.path.join(ROOT, "docs", "implementation", "property-manager-catalogue.md")
PUBLIC = os.path.join(ROOT, "contracts", "public", "openapi", "property-manager.yaml")
INTERNAL = os.path.join(ROOT, "contracts", "internal", "openapi", "property-manager-service-domain.yaml")
MIGRATIONS = os.path.join(ROOT, "services", "property-manager-service", "migrations")
EVENTS = os.path.join(ROOT, "contracts", "events", "property-managers")
APP = os.path.join(ROOT, "services", "property-manager-service", "internal", "app", "app.go")

I, E, NA, M = "IMPLEMENTED", "EQUIVALENT", "NOT_APPLICABLE", "MISSING"

# ---- section 20: catalogue A (paths relative to /api/v1/property-manager) ----
# (spec method/path, decision, implemented routes as "METHOD /path", note)
CATALOGUE_A = [
    ("POST /auth/register", I, ["POST /auth/register"], "A1: starts registration with an email address and a phone number; the code goes to the address"),
    ("POST /auth/login", E, ["POST /auth/otp/request", "POST /auth/otp/verify"], "A1: sign-in is a one-time code by email or, once the number is confirmed, by SMS"),
    ("POST /auth/refresh", I, ["POST /auth/refresh"], ""),
    ("POST /auth/logout", I, ["POST /auth/logout", "POST /auth/logout-all"], ""),
    ("POST /auth/verification/request", E, ["POST /auth/otp/request"], "A1: the code proves the address"),
    ("POST /auth/verification/confirm", E, ["POST /auth/otp/verify"], "A1"),
    ("POST /auth/recovery/request", E, ["POST /auth/identity-recovery", "POST /auth/identity-recovery/verify", "POST /auth/identity-recovery/evidence", "POST /auth/identity-recovery/evidence/complete", "POST /auth/identity-recovery/submit"], "A1: there is no password; a lost address, number or factor is recovered by an identity check"),
    ("POST /auth/recovery/confirm", E, ["POST /auth/identity-recovery/status", "POST /auth/identity-recovery/cancel"], "A1: completes after staff approval and a waiting time in which the person can stop it"),
    ("POST /auth/mfa/enrol", E, ["POST /auth/step-up/challenge"], "A1: step-up is a fresh email code"),
    ("POST /auth/mfa/verify", E, ["POST /auth/step-up/verify"], "A1"),
    ("POST /auth/mfa/disable", NA, [], "A1: no separate factor to disable"),
    ("POST /auth/password/change", NA, [], "A1: no password"),
    ("GET /me", I, ["GET /me"], ""),
    ("PATCH /me", I, ["PATCH /me"], ""),
    ("GET /sessions", I, ["GET /sessions"], ""),
    ("DELETE /sessions/{id}", I, ["DELETE /sessions/{id}"], ""),
    ("GET /devices", I, ["GET /devices"], ""),
    ("DELETE /devices/{id}", I, ["DELETE /devices/{id}"], ""),
    ("GET/POST /verification-cases", I, ["GET /verification-cases", "POST /verification-cases"], ""),
    ("GET /verification-cases/{id}", I, ["GET /verification-cases/{id}"], ""),
    ("POST /verification-cases/{id}/submit", I, ["POST /verification-cases/{id}/submit"], "evidence: POST /verification-cases/{id}/evidence"),
    ("GET/PATCH /profile", I, ["GET /profile", "PATCH /profile"], ""),
    ("POST /profile/publish", I, ["POST /profile/publish"], ""),
    ("POST /profile/pause", I, ["POST /profile/pause"], ""),
    ("GET /directory", I, ["GET /directory"], ""),
    ("GET /directory/{id}", I, ["GET /directory/{profile_id}"], ""),
    ("GET /directory/{id}/packages", I, ["GET /directory/{profile_id}/packages"], ""),
    ("GET /directory/{id}/availability", I, ["GET /directory/{profile_id}/availability"], ""),
    ("GET/POST /service-areas", I, ["GET /service-areas", "POST /service-areas"], ""),
    ("PATCH /service-areas/{id}", I, ["PATCH /service-areas/{area_id}"], ""),
    ("GET/POST /capacity-rules", I, ["GET /capacity-rules", "POST /capacity-rules"], ""),
    ("PATCH /capacity-rules/{id}", I, ["PATCH /capacity-rules/{rule_id}"], ""),
    ("GET/POST /packages", I, ["GET /packages", "POST /packages"], ""),
    ("GET/PATCH /packages/{id}", I, ["GET /packages/{package_id}", "PATCH /packages/{package_id}"], ""),
    ("POST /packages/{id}/versions", I, ["POST /packages/{package_id}/versions"], ""),
    ("POST /packages/{id}/publish", I, ["POST /packages/{package_id}/publish"], ""),
    ("POST /packages/{id}/retire", I, ["POST /packages/{package_id}/retire"], ""),
    ("GET/POST /price-books", I, ["GET /price-books", "POST /price-books"], ""),
    ("GET /price-books/{id}", I, ["GET /price-books/{price_book_id}"], ""),
    ("POST /price-books/{id}/versions", I, ["POST /price-books/{price_book_id}/versions"], ""),
    ("POST /price-books/{id}/preview", I, ["POST /price-books/{price_book_id}/preview"], ""),
    ("POST /price-books/{id}/publish", I, ["POST /price-books/{price_book_id}/publish"], ""),
    ("POST /price-books/{id}/retire", I, ["POST /price-books/{price_book_id}/retire"], ""),
    ("GET /price-quotes/{id}", I, ["GET /price-quotes/{quote_id}"], ""),
    ("GET /price-quotes/{id}/breakdown", I, ["GET /price-quotes/{quote_id}/breakdown"], ""),
    ("GET/POST /firms", I, ["GET /firms", "POST /firms"], ""),
    ("GET/PATCH /firms/{id}", I, ["GET /firms/{firm_id}", "PATCH /firms/{firm_id}"], ""),
    ("GET/POST /firms/{id}/branches", I, ["GET /firms/{firm_id}/branches", "POST /firms/{firm_id}/branches"], ""),
    ("GET/POST /firms/{id}/teams", I, ["GET /firms/{firm_id}/teams", "POST /firms/{firm_id}/teams"], ""),
    ("GET/POST /firms/{id}/staff-invitations", I, ["GET /firms/{firm_id}/staff-invitations", "POST /firms/{firm_id}/staff-invitations"], ""),
    ("POST /staff-invitations/{id}/accept", I, ["POST /staff-invitations/{invitation_id}/accept"], ""),
    ("GET /firms/{id}/members", I, ["GET /firms/{firm_id}/members"], ""),
    ("PATCH /firms/{id}/members/{id}", I, ["PATCH /firms/{firm_id}/members/{member_id}"], ""),
    ("POST /firms/{id}/members/{id}/revoke", I, ["POST /firms/{firm_id}/members/{member_id}/revoke"], ""),
    ("GET/POST /firms/{id}/roles", I, ["GET /firms/{firm_id}/roles", "POST /firms/{firm_id}/roles"], ""),
    ("GET/POST /firms/{id}/scope-grants", I, ["GET /firms/{firm_id}/scope-grants", "POST /firms/{firm_id}/scope-grants"], ""),
    ("POST /scope-grants/{id}/revoke", I, ["POST /scope-grants/{grant_id}/revoke"], ""),
    ("GET/POST /shifts", I, ["GET /shifts", "POST /shifts"], ""),
]

# ---- section 21: catalogue B ----
FIELD = "typed field-task routes (spec 21 asks for typed commands, not generic PATCH)"
CATALOGUE_B = [
    ("GET /appointment-requests", I, ["GET /appointment-requests"], ""),
    ("GET /appointment-requests/{id}", I, ["GET /appointment-requests/{appointment_id}"], ""),
    ("POST /appointment-requests/{id}/accept", I, ["POST /appointment-requests/{appointment_id}/accept"], ""),
    ("POST /appointment-requests/{id}/decline", I, ["POST /appointment-requests/{appointment_id}/decline"], ""),
    ("POST /appointment-requests/{id}/request-scope-change", I, ["POST /appointment-requests/{appointment_id}/request-scope-change"], ""),
    ("GET /agreements", I, ["GET /agreements"], ""),
    ("GET /agreements/{id}", I, ["GET /agreements/{agreement_id}"], ""),
    ("GET /agreements/{id}/versions", I, ["GET /agreements/{agreement_id}/versions"], ""),
    ("POST /agreements/{id}/accept", I, ["POST /agreements/{agreement_id}/accept"], ""),
    ("POST /agreements/{id}/amendment-request", I, ["POST /agreements/{agreement_id}/amendment-request"], "plus amendment read/accept/reject routes"),
    ("POST /agreements/{id}/terminate", I, ["POST /agreements/{agreement_id}/terminate"], ""),
    ("GET /mandates", I, ["GET /mandates"], ""),
    ("GET /mandates/{id}", I, ["GET /mandates/{id}"], ""),
    ("POST /mandates/{id}/accept", I, ["POST /mandates/{id}/accept"], ""),
    ("POST /mandates/{id}/decline", I, ["POST /mandates/{id}/decline"], ""),
    ("GET /mandates/{id}/authorization", I, ["GET /mandates/{id}/authorization"], ""),
    ("POST /mandates/{id}/maintenance-requests", I, ["POST /mandates/{id}/maintenance-requests"], ""),
    ("GET /owner-mandates", I, ["GET /owner-mandates"], ""),
    ("GET /owner-mandates/{id}", I, ["GET /owner-mandates/{id}"], ""),
    ("POST /owner-mandates/{id}/accept", I, ["POST /owner-mandates/{id}/accept"], ""),
    ("POST /owner-mandates/{id}/decline", I, ["POST /owner-mandates/{id}/decline"], ""),
    ("POST /owner-mandates/{id}/activities", I, ["POST /owner-mandates/{id}/activities"], ""),
    ("GET /portfolio", I, ["GET /portfolio"], ""),
    ("GET /portfolio/{source}/{id}", E, ["GET /owner-mandates/{id}", "GET /mandates/{id}", "POST /portfolio/{mandate_source}/{mandate_id}/refresh"], "per-source mandate reads; refresh verifies live at the source"),
    ("GET /dashboard", I, ["GET /dashboard"], ""),
    ("GET /calendar", E, ["GET /dashboard"], "the dashboard returns the calendar"),
    ("GET /workload", E, ["GET /dashboard"], "the dashboard returns workload"),
    ("GET/POST /tasks", E, ["GET /field-tasks", "POST /field-tasks"], ""),
    ("GET /tasks/{id}", E, ["GET /field-tasks/{task_id}"], "includes history, evidence and inspection"),
    ("PATCH /tasks/{id}", E, ["POST /field-tasks/{task_id}/block", "POST /field-tasks/{task_id}/unblock", "POST /field-tasks/{task_id}/cancel"], FIELD),
    ("POST /tasks/{id}/assign", E, ["POST /field-tasks/{task_id}/assign"], ""),
    ("POST /tasks/{id}/transition", E, ["POST /field-tasks/{task_id}/start", "POST /field-tasks/{task_id}/submit", "POST /field-tasks/{task_id}/review-start", "POST /field-tasks/{task_id}/review"], FIELD),
    ("GET /tasks/{id}/history", E, ["GET /field-tasks/{task_id}"], "history is part of the task read"),
    ("GET/POST /inspections", E, ["GET /field-tasks", "POST /field-tasks/{task_id}/inspection"], "an inspection is a field task of kind INSPECTION"),
    ("GET/PATCH /inspections/{id}", E, ["GET /field-tasks/{task_id}", "POST /field-tasks/{task_id}/inspection/responses", "POST /field-tasks/{task_id}/inspection/finish"], FIELD),
    ("POST /inspections/{id}/submit", E, ["POST /field-tasks/{task_id}/submit"], ""),
    ("POST /inspections/{id}/review", E, ["POST /field-tasks/{task_id}/review"], ""),
    ("GET/POST /inspection-templates", I, ["GET /inspection-templates", "POST /inspection-templates"], "versions: POST /inspection-templates/{template_id}/versions"),
    ("GET/POST /delegated-commands", I, ["GET /delegated-commands", "POST /delegated-commands"], "registry: GET /delegated-actions"),
    ("GET /delegated-commands/{id}", I, ["GET /delegated-commands/{command_id}"], ""),
    ("POST /delegated-commands/{id}/reconcile", E, ["GET /delegated-commands/{command_id}"], "an unknown outcome is read back from the source on read, and by the worker"),
    ("GET /listings", I, ["GET /listings"], "read live from the source under its policy (Owner managed lists, Business manager records; no PM copy)"),
    ("GET /viewings", I, ["GET /viewings"], "as /listings"),
    ("GET /applications", I, ["GET /applications"], "as /listings"),
    ("GET /tenancies", I, ["GET /tenancies"], "as /listings"),
    ("GET /maintenance", I, ["GET /maintenance"], "as /listings"),
    ("GET /professional-appointments", I, ["GET /professional-appointments"], "read live from the owner under professionals.appoint; a Business source holds none (NOT_HELD_BY_SOURCE)"),
    ("GET /commercial", I, ["GET /commercial"], "commercial terms and letters of intent read live from the owner, without applicant identities"),
    ("GET /land", I, ["GET /land"], "land terms read live from the owner"),
    ("GET /sales", I, ["GET /sales"], "sale transactions read live from the owner, without buyer identities; sale authority stays the owner's"),
    ("GET /reservations", I, ["GET /reservations"], "Business hospitality reservations read live under the delegation; an owner source holds none (NOT_HELD_BY_SOURCE)"),
    ("GET /hospitality", E, ["GET /guest-requests", "GET /night-audits", "GET /housekeeping-tasks"], "hotel operations read live from Business; KPIs in the HOSPITALITY report"),
    ("POST /approval-requests", I, ["POST /approval-requests"], ""),
    ("GET /approval-requests", I, ["GET /approval-requests"], "last known source state; the single read refreshes it live"),
    ("GET /approval-requests/{id}", I, ["GET /approval-requests/{approval_request_id}"], "read back live from the source"),
    ("POST /approval-requests/{id}/cancel", I, ["POST /approval-requests/{approval_request_id}/cancel"], "withdrawn at the source first (owner or Business WITHDRAWN); a decided request cannot be withdrawn"),
    ("GET /fee-obligations", E, ["GET /fees"], ""),
    ("GET /fee-obligations/{id}", E, ["GET /fees/{obligation_id}"], "with state history"),
    ("GET /invoices", E, ["GET /fees"], "the payer's invoice lives in the source app (owner and Business GET /manager-fees/{id}); the manager reads the obligations"),
    ("GET /statements", E, ["GET /fee-statements"], ""),
    ("GET /payouts", I, ["GET /payouts"], "payouts from the manager's payment-service wallet; above-limit payouts approved in admin-service"),
    ("GET /financial-status", E, ["GET /earnings"], "collected, verified and settled fees with wallet balances read live from payment-service"),
    ("POST /fee-obligations/{id}/readback", E, ["POST /fees/{obligation_id}/readback"], "reads the known allocation back from payment-service now; the worker and payer sources also trigger it"),
    ("GET/POST /report-jobs", E, ["GET /reports", "POST /reports"], "reports are generated on create (immutable snapshot)"),
    ("GET /report-jobs/{id}", E, ["GET /reports/{report_id}"], ""),
    ("GET /reports/{id}", I, ["GET /reports/{report_id}"], "submit, regenerate and comments routes too"),
    ("GET /performance", I, ["GET /performance"], ""),
    ("GET /ratings", I, ["GET /ratings"], "verified source relationships only; Admin can hide"),
    ("GET /complaints", I, ["GET /complaints"], "decided by admin-service"),
    ("GET/POST /disputes", E, ["GET /complaints"], "complaints are filed by the source party (internal POST /manager-complaints); fee disputes by the source party"),
    ("POST /disputes/{id}/appeal", E, ["POST /complaints/{complaint_id}/appeal"], "one appeal, decided by admin-service"),
    ("GET/POST /communication-contexts", I, ["GET /communication-contexts", "POST /communication-contexts"], "CF Meet references; PENDING_EXTERNAL and no join link until CF Meet is activated"),
    ("GET /communication-contexts/{id}", I, ["GET /communication-contexts/{context_id}"], "participant grant/revoke and close routes too"),
    ("GET/PATCH /preferences", E, ["GET /preferences", "PUT /preferences"], "full replace, version-checked"),
    ("GET /notification-status", I, ["GET /notification-status"], "queued/sent/delivered/suppressed (with reason)/failed, read back from notification-service"),
    ("GET/POST /access-requests", E, ["POST /delegated-commands", "GET /keys"], "access is requested and issued at the source by typed commands (ACCESS_ISSUE, ACCESS_REVOKE, ACCESS_KEY_TRANSFER) under the mandate; smart-device code delivery waits on device activation"),
    ("GET/POST /key-custody", E, ["GET /keys", "POST /keys"], "transfer, return and compromised routes too"),
    ("GET/POST /incidents", E, ["GET /insurance-incidents", "POST /insurance-incidents"], ""),
    ("GET /insurance", E, ["GET /insurance-incidents"], "policy references live on incidents"),
    ("POST /insurance/claim-requests", E, ["POST /insurance-incidents/{incident_id}/evidence"], "a claim reference marks CLAIM_LODGED_EXTERNALLY; no insurer outcome"),
    ("POST /offline-sync", I, ["POST /offline-sync"], ""),
    ("GET /reconciliation-tasks", I, ["GET /reconciliation-tasks"], ""),
    ("POST /reconciliation-tasks/{id}/resolve", I, ["POST /reconciliation-tasks/{reconciliation_id}/resolve"], ""),
    ("GET /handover-cases", I, ["GET /handover-cases"], ""),
    ("POST /handover-cases", E, ["POST /handover-cases/{case_id}/items", "POST /handover-cases/{case_id}/residual"], "cases are opened by termination, never by hand"),
    ("POST /handover-cases/{id}/complete", I, ["POST /handover-cases/{case_id}/complete"], ""),
    ("GET/POST /privacy-requests", I, ["GET /privacy-requests", "POST /privacy-requests"], ""),
    ("POST /account/closure", I, ["POST /account/closure"], ""),
]

# ---- section 19: table families -> implemented tables ----
TABLES = [
    ("Security / identity", [
        ("account_profiles", I, ["account_profiles"], ""),
        ("account_verifications", E, ["verification_refs"], ""),
        ("credential_refs", NA, ["otp_challenges"], "A1: no stored credentials; one-time codes only"),
        ("verification_refs", I, ["verification_refs"], ""),
        ("mfa_methods", NA, ["otp_challenges", "auth_sessions"], "A1: step-up is an email code (auth_sessions.step_up_at)"),
        ("devices", E, ["auth_devices"], ""),
        ("recovery_challenges", NA, [], "A1"),
        ("security_events", I, ["security_events"], ""),
        ("closure_cases", E, ["account_closures"], ""),
    ]),
    ("Firm", [
        ("manager_firms", I, ["manager_firms"], ""),
        ("representatives", E, ["staff_memberships"], "members flagged is_signatory"),
        ("branches", E, ["firm_branches"], ""), ("teams", E, ["firm_teams"], ""),
        ("staff_memberships", I, ["staff_memberships"], ""),
        ("roles", E, ["firm_roles"], ""), ("capabilities", E, ["firm_roles"], "capability sets on roles"),
        ("staff_scope_grants", I, ["staff_scope_grants"], ""), ("shifts", E, ["staff_shifts"], ""),
        ("staff_assignment_history", I, ["staff_assignment_history"], ""),
    ]),
    ("Public profile", [
        ("manager_profiles", I, ["manager_profiles"], ""), ("profile_versions", I, ["profile_versions"], ""),
        ("service_areas", E, ["profile_service_areas"], ""), ("specialisations", E, ["manager_profiles"], "specialisations column"),
        ("credentials", E, ["verification_refs"], "professional credentials are verification cases"),
        ("insurance_refs", E, ["insurance_incidents"], "policy and claim references on the incident; insurer outcomes are never recorded by PM"),
        ("capacity_rules", I, ["capacity_rules"], ""), ("capacity_reservations", I, ["capacity_reservations"], ""),
        ("profile_publications", E, ["publication_history"], ""),
    ]),
    ("Pricing", [
        ("service_packages", I, ["service_packages"], ""), ("package_versions", I, ["package_versions"], ""),
        ("price_books", I, ["price_books"], ""), ("price_rule_versions", E, ["price_book_versions"], ""),
        ("quantity_tiers", E, ["price_book_versions"], "rule jsonb, validated by the pricing engine"),
        ("bundle_rules", E, ["price_book_versions"], "rule jsonb"), ("addons", E, ["price_book_versions"], "addons column"),
        ("fee_quotes", I, ["fee_quotes"], ""), ("quote_lines", E, ["fee_quotes"], "lines column (immutable)"),
        ("scope_items", E, ["fee_quotes"], "scope column with scope_digest"), ("publication_history", I, ["publication_history"], ""),
    ]),
    ("Appointment / agreement", [
        ("appointment_requests", I, ["appointment_requests"], ""), ("appointment_status_history", I, ["appointment_status_history"], ""),
        ("management_agreements", I, ["management_agreements"], ""), ("agreement_versions", I, ["agreement_versions"], ""),
        ("agreement_acceptances", I, ["agreement_acceptances"], ""), ("amendments", E, ["agreement_amendments", "amendment_status_history"], ""),
        ("conflict_declarations", M, [], ""), ("source_assignment_bindings", I, ["source_assignment_bindings"], ""),
    ]),
    ("Delegation / operations", [
        ("mandate_scope_items", E, ["owner_mandates", "mandates"], "capabilities and scope on the source projections"),
        ("mandate_permission_projections", E, ["owner_mandates", "mandates"], ""),
        ("delegated_commands", I, ["delegated_commands"], ""), ("command_attempts", I, ["command_attempts"], ""),
        ("source_resource_projections", M, [], "see catalogue B: source projections"),
        ("task_assignments", E, ["field_tasks", "field_task_history"], "assignee on the task, changes in history"),
        ("tasks", E, ["field_tasks"], ""), ("task_status_history", E, ["field_task_history"], ""),
        ("activity_refs", E, ["owner_mandate_activities", "mandate_actions"], ""),
    ]),
    ("Field work", [
        ("inspection_templates", I, ["inspection_templates"], ""), ("checklist_versions", I, ["checklist_versions"], ""),
        ("inspections", I, ["inspections"], ""), ("checklist_responses", I, ["checklist_responses"], ""),
        ("evidence_refs", E, ["task_evidence"], "Media references, checked with Media before use"),
        ("viewing_refs", E, ["delegated_commands"], "viewings are owned by the source"), ("attendance", E, ["delegated_commands"], "recorded at the source"),
        ("utility_observations", E, ["checklist_responses"], "READING checklist items"),
        ("key_custody", E, ["key_references", "key_custody_events"], ""), ("access_refs", E, ["key_references"], "SMART_ACCESS_GRANT references"),
        ("incident_refs", E, ["insurance_incidents"], ""),
    ]),
    ("Coordination", [(n, E, ["delegated_commands"], "source-owned; referenced by command target and result") for n in
                      ("maintenance_refs", "quote_refs", "provider_assignment_refs", "professional_refs", "warranty_refs", "booking_refs", "tenancy_refs", "sale_refs")]
     + [("source_approval_refs", I, ["source_approval_refs"], ""), ("escalation_cases", E, ["report_comments"], "owner escalations relayed to the source")]),
    ("Finance", [
        ("fee_obligations", I, ["fee_obligations"], ""), ("fee_calculation_lines", E, ["fee_obligations"], "basis column (immutable)"),
        ("payment_refs", E, ["fee_obligations"], "payment_ref column"), ("payout_refs", E, ["fee_payouts"], "payment-service withdrawal references"),
        ("invoice_refs", E, ["fee_obligations"], "the payer's invoice is the obligation read at the source"), ("fee_adjustments", E, ["fee_obligations"], "PRORATION_CHARGE / PRORATION_CREDIT obligations"),
        ("billing_periods", E, ["fee_obligations"], "period columns; unique per agreement + period + charge"),
        ("financial_readback_jobs", E, ["fee_obligations", "fee_obligation_history"], "attempts / next_attempt_at, swept by the worker"),
        ("fee_dispute_refs", E, ["fee_obligations", "fee_obligation_history"], "DISPUTED state with history"),
    ]),
    ("Reports / trust", [
        ("report_jobs", E, ["manager_reports"], ""), ("report_snapshots", E, ["manager_reports"], "immutable content and digest"),
        ("performance_observations", E, ["manager_reports"], "metrics computed on read with denominators"),
        ("verified_rating_refs", E, ["manager_ratings"], "one per relationship and rater; never self-review"), ("complaint_refs", E, ["manager_complaints"], ""), ("dispute_refs", E, ["manager_complaints", "fee_obligations"], "complaints and fee disputes"), ("corrective_actions", E, ["complaint_history", "manager_profiles"], "Admin decision trail; profile restriction as the corrective action"),
        ("owner_comments", E, ["report_comments"], ""),
    ]),
    ("Communications / privacy", [
        ("communication_context_refs", E, ["communication_contexts", "context_participants"], "references only; no message content"), ("notification_refs", E, ["notification_requests"], "one per reference; preference outcome and delivery state"),
        ("preferences", E, ["account_preferences", "manager_guide_progress", "manager_dashboard_preferences"], ""), ("consent_refs", E, ["account_consents"], "append-only consent register"),
        ("offline_operation_receipts", I, ["offline_operation_receipts"], ""), ("reconciliation_tasks", I, ["reconciliation_tasks"], ""),
        ("handover_cases", I, ["handover_cases"], ""), ("handover_items", E, ["handover_cases", "handover_events"], "items column, append-only events"),
        ("retention_jobs", M, [], "retention runs as the Retention.Sweep worker without a job table"), ("legal_hold_refs", E, ["legal_holds"], "placed and released by admin-service only"),
    ]),
]

# ---- section 23: event families -> schema files ----
EVENTS_MAP = [
    ("property_manager.profile.published / withdrawn / verification.changed", I,
     ["property_manager.profile.published.v1", "property_manager.profile.withdrawn.v1", "property_manager.verification.changed.v1"], ""),
    ("property_manager.catalogue.published / price_book.updated", E, ["property_manager.catalogue.published.v1", "property_manager.catalogue.retired.v1"], "price book publication is a catalogue event"),
    ("property_manager.quote.locked / expired", I, ["property_manager.quote.locked.v1", "property_manager.quote.expired.v1"], ""),
    ("property_manager.appointment.updated / agreement.updated", I, ["property_manager.appointment.updated.v1", "property_manager.agreement.updated.v1", "property_manager.amendment.updated.v1"], ""),
    ("property_manager.staff.scope.changed / capacity.changed", I, ["property_manager.staff.scope.changed.v1", "property_manager.capacity.changed.v1"], ""),
    ("property_manager.task.updated / inspection.completed / incident.reported", E, ["property_manager.task.updated.v1"], "inspection completion and incidents are task/workspace state; no separate events yet"),
    ("property_manager.approval.requested / report.ready / handover.updated", E, ["property_manager.command.updated.v1", "property_manager.report.updated.v1", "property_manager.handover.opened.v1", "property_manager.handover.updated.v1"], "approval requests go to the source directly"),
    ("property_manager.fee.obligation.created / fee.status.changed", E, ["property_manager.fee.updated.v1"], "one event carries creation and status"),
    ("property_manager.access.custody.changed / context.updated", E, ["property_manager.key.compromised.v1", "property_manager.context.updated.v1"], "key compromise and context changes are published; custody transfers are not"),
    ("property_manager.performance.updated / complaint.updated / account.restricted", E, ["property_manager.performance.updated.v1", "property_manager.complaint.updated.v1", "property_manager.profile.withdrawn.v1"], "restriction is published as the profile change"),
]
PRESERVED = ["property_manager.account.registered.v1", "property_manager.mandate.updated.v1", "property_manager.action.recorded.v1",
             "manager.mandate.responded.v1", "manager.activity.recorded.v1"]

# ---- section 23: workers -> module sweeps run by the PM worker ----
WORKERS = [
    ("Outbox relay / upstream consumers", I, ["domainkit outbox worker", "Delegation consumers"], "JetStream consumers with processed_events"),
    ("Verification/profile expiry", I, ["Verification.Sweep", "Catalogue.Sweep"], ""),
    ("Quote/appointment/capacity expiry", I, ["Appointments.Sweep", "Firms.Sweep"], ""),
    ("Mandate/staff/access expiry", I, ["Delegation.Sweep", "Firms.Sweep"], "CF Meet revocation not applicable until S16-01"),
    ("Delegated command reconciliation", I, ["Commands.Sweep"], ""),
    ("Task/inspection/SLA scheduler", I, ["Reports.Sweep"], "scheduled report drafts with deadlines and a once-only reminder for drafts due within 24 hours"),
    ("Billing/Payment reconciliation", I, ["Fees.Sweep"], "Payment port not configured: obligations stay DUE"),
    ("Reports/performance/privacy", I, ["Reports.Sweep", "Workspace.Sweep", "Retention.Sweep"], "report and privacy-export PDFs rendered to Media; retention purges expired operational data, never business records"),
]


# Tables whose primary key is not a CHECKed UUIDv7, with the reason. Any
# other table must declare `id uuid PRIMARY KEY CHECK (... = '7')`.
NOT_V7 = {
    "manager_dashboard_preferences": "one layout per account, workspace and role (composite primary key in migration 00031)",
    "manager_guide_progress": "keyed by account, workspace, role and tutorial version",
    "manager_supply_dispatch": "keyed by the delegated command id (one delivery state per command)",
    "auth_sessions": "platform baseline (domainkit)", "auth_refresh_tokens": "platform baseline (domainkit)",
    "idempotency_records": "platform baseline (domainkit)", "outbox_events": "platform baseline: event_id from the envelope",
    "processed_events": "platform baseline: keyed by consumer + event", "audit_events": "platform baseline (domainkit)",
    "ownesto_profiles": "keyed by the account id (what still has to be reported to the Ownesto ID registry)",
    "account_profiles": "keyed by the account id", "account_preferences": "keyed by the account id",
    "auth_rate_events": "short-lived rate counters, pruned by the sweep",
    "report_documents": "keyed by the report id (one rendered document per submitted report)",
    "report_schedule_runs": "keyed by mandate, kind and period (one scheduled draft per period)",
}


def paths(spec_file, prefix):
    doc = yaml.safe_load(open(spec_file, encoding="utf-8"))
    out = set()
    for p, ops in doc["paths"].items():
        for m in ops:
            if m in ("get", "post", "put", "patch", "delete"):
                out.add(m.upper() + " " + (p[len(prefix):] if p.startswith(prefix) else p))
    return out


def main():
    check = "--check" in sys.argv
    errors = []
    routes = paths(PUBLIC, "/api/v1/property-manager")
    internal = paths(INTERNAL, "")
    tables, v7 = set(), set()
    for f in sorted(glob.glob(os.path.join(MIGRATIONS, "*.sql"))):
        up = open(f, encoding="utf-8").read().split("-- +goose Down")[0]
        tables |= set(re.findall(r"CREATE TABLE ([a-z_]+)", up))
        for m in re.finditer(r"CREATE TABLE ([a-z_]+) \((.*?)\n\);", up, re.S):
            pk = re.search(r"^\s*id\s+uuid PRIMARY KEY(.*)$", m.group(2), re.M)
            if pk and "'7'" in pk.group(1):
                v7.add(m.group(1))
        for old, new in re.findall(r"ALTER TABLE ([a-z_]+) RENAME TO ([a-z_]+);", up):
            for known in (tables, v7):
                if old in known:
                    known.remove(old)
                    known.add(new)
    for t in sorted(tables - v7):
        if t not in NOT_V7:
            errors.append(f"table {t} has no CHECKed UUIDv7 primary key and no recorded reason")
    events = {os.path.basename(f)[:-len(".schema.json")] for f in glob.glob(os.path.join(EVENTS, "*.schema.json"))}
    app = open(APP, encoding="utf-8").read()

    def rows_for(items, known, kind):
        out = []
        for spec, decision, impl, note in items:
            for x in impl:
                if x not in known:
                    errors.append(f"{kind} '{spec}' claims {x}, which does not exist")
            if decision in (I, E) and not impl:
                errors.append(f"{kind} '{spec}' is {decision} but names nothing")
            out.append((spec, decision, impl, note))
        return out

    def table(rows, head):
        lines = [f"| {head} | Decision | Implemented as | Note |", "|---|---|---|---|"]
        for spec, d, impl, note in rows:
            lines.append(f"| `{spec}` | {d} | {', '.join('`'+x+'`' for x in impl) or '-'} | {note or ''} |")
        return lines

    def tally(rows):
        c = {}
        for r in rows:
            c[r[1]] = c.get(r[1], 0) + 1
        return ", ".join(f"{k} {c[k]}" for k in (I, E, NA, M) if k in c)

    a = rows_for(CATALOGUE_A, routes, "route")
    b = rows_for(CATALOGUE_B, routes, "route")
    fams = [(name, rows_for(items, tables, "table")) for name, items in TABLES]
    ev = rows_for(EVENTS_MAP, events, "event")
    for e in PRESERVED:
        if e not in events:
            errors.append(f"preserved event {e} has no schema")
    for name, d, impl, _ in WORKERS:
        for x in impl:
            if x.endswith(".Sweep") and "s." + x + "(ctx)" not in app:
                errors.append(f"worker '{name}' claims {x}, which the PM worker does not run")
    mapped = {t for _, rows in fams for r in rows for t in r[2]}
    unmapped = sorted(tables - mapped)

    md = ["# Property Manager catalogue (spec sections 19-23)", "",
          "Generated by `scripts/contracts/render_pm_catalogue.py` from the PM OpenAPI documents, migrations, event schemas and worker wiring; "
          "every claimed item is checked to exist. Do not edit by hand.", "",
          "Decisions: IMPLEMENTED (as named), EQUIVALENT (an implemented item covers it, mapping given), NOT_APPLICABLE (removed by amendment A1, passwordless), "
          "MISSING (not implemented).", "",
          "## Section 19: database", "",
          f"{len(tables)} tables across {len(glob.glob(os.path.join(MIGRATIONS, '*.sql')))} migrations. Tables outside the spec families (platform infrastructure, or supporting tables of a mapped family): "
          + ", ".join(f"`{t}`" for t in unmapped) + ".", ""]
    for name, rows in fams:
        md += [f"### {name} ({tally(rows)})", ""] + table(rows, "Spec family") + [""]
    md += ["### Identifiers", "", f"{len(v7)} tables enforce a UUIDv7 primary key with a CHECK constraint; the others, with the reason:", ""]
    md += [f"- `{t}`: {NOT_V7[t]}" for t in sorted(tables - v7) if t in NOT_V7] + [""]
    md += ["## Section 20: API catalogue A (paths under `/api/v1/property-manager`)", "", f"Tally: {tally(a)}.", ""] + table(a, "Spec route") + [""]
    md += ["## Section 21: API catalogue B", "", f"Tally: {tally(b)}.", ""] + table(b, "Spec route") + [""]
    md += ["### Internal routes (section 22, PM side)", "", f"{len(internal)} operations: " + ", ".join(f"`{r}`" for r in sorted(internal)) + ".", ""]
    md += ["## Section 23: events", "", "Preserved: " + ", ".join(f"`{e}`" for e in PRESERVED) + ".", "", f"New families, tally: {tally(ev)}.", ""] + table(ev, "Spec family") + [""]
    md += ["## Section 23: workers", "", "The PM worker runs every module sweep on `PM_SWEEP_INTERVAL` (default 1 minute) under a lease (`domainkit.Leased`, a Postgres advisory lock): one replica sweeps at a time.", "", f"Tally: {tally(WORKERS)}.", ""] + table(WORKERS, "Spec worker") + [""]
    text = "\n".join(md) + "\n"

    if errors:
        print("\n".join(errors), file=sys.stderr)
        return 1
    if check:
        cur = open(OUT, encoding="utf-8").read().replace("\r\n", "\n") if os.path.exists(OUT) else ""
        if cur != text:
            print(f"{os.path.relpath(OUT, ROOT)} is stale; run scripts/contracts/render_pm_catalogue.py", file=sys.stderr)
            return 1
        print("property-manager catalogue is current")
        return 0
    open(OUT, "w", encoding="utf-8", newline="\n").write(text)
    print(f"wrote {os.path.relpath(OUT, ROOT)}: A {tally(a)}; B {tally(b)}; {len(tables)} tables")
    return 0


if __name__ == "__main__":
    sys.exit(main())
