import { test, expect } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";
import { createServer, type Server } from "node:http";
import { createHash, randomUUID } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
let prefs = {
  revision: 0,
  days: 30,
  density: "COMFORTABLE",
  compare: false,
  sections: [
    "SCHEDULE",
    "MANDATES",
    "TASKS",
    "WORKLOAD",
    "PERFORMANCE",
    "EARNINGS",
  ],
};
let volume = 0;
let hotel = false;
let rentOnly = false;
let authorityReply = "OWNER";
let server: Server;
const user = randomUUID(),
  task = randomUUID(),
  mandate = randomUUID(),
  property = randomUUID();
const rental = randomUUID(),
  pumpId = randomUUID(),
  sku = randomUUID(),
  supplyApproval = randomUUID(),
  leaseApproval = randomUUID();
let denyAssignment = false;
const offlineKeys: string[] = [];
let renewal: Record<string, unknown> = {};
const offered = {
  id: randomUUID(),
  property_id: property,
  role_type: "RESIDENTIAL_MANAGER",
  version: 11,
  owner_status: "PROPOSED",
  can_respond: true,
  can_record_activity: false,
  starts_at: new Date().toISOString(),
  ends_at: new Date(Date.now() + 1e9).toISOString(),
  currency: "NGN",
  spend_limit_minor: 5000000,
  emergency_limit_minor: 15000000,
  emergency_rule: "NOTIFY",
  report_schedule: "MONTHLY",
  capabilities: ["listing.manage"],
};
let answered = 0;
const accessTag = {
  id: randomUUID(),
  mandate_id: mandate,
  mandate_source: "OWNER",
  property_id: property,
  kind: "ACCESS_CARD",
  label: "Reception card",
  state: "IN_CUSTODY",
  version: 7,
  custodian_id: user,
  created_at: new Date().toISOString(),
};
let returned = 0;
const template = {
  id: randomUUID(),
  version_id: randomUUID(),
  version_number: 1,
  owner_id: user,
  name: "Walkthrough",
  kind: "ROUTINE",
  items: [
    { key: "rain", type: "PASS_FAIL", label: "Guttering", required: true },
  ],
};
const topic = {
  id: randomUUID(),
  mandate_id: mandate,
  mandate_source: "OWNER",
  property_id: property,
  state: "PENDING_EXTERNAL",
  purpose: "MAINTENANCE",
  title: "Roof repairs",
  participants: [
    {
      id: randomUUID(),
      participant_ref: user,
      role: "MANAGER",
      granted_at: new Date().toISOString(),
    },
  ],
};
let basedOn = "";
const now = new Date().toISOString();
const account = {
  id: user,
  version: 4,
  display_name: "Ada Okafor",
  status: "ACTIVE",
  account_type: "INDEPENDENT_MANAGER",
  email: "ada@example.test",
  email_verified_at: now,
  timezone: "Africa/Lagos",
  locale: "en-NG",
};
let acceptKey = "",
  signed = "";
const agreement = {
  id: randomUUID(),
  source: "OWNER",
  state: "PENDING_SIGNATURES",
  version_number: 1,
  digest: "signed-fixture-v1",
  starts_on: "2027-01-01",
  ends_on: "2028-01-01",
  terms: {
    schema: "pm-management-agreement-v1",
    term: {
      months: 12,
      renewal: "BY_CONSENT",
      starts_on: "2027-01-01",
      ends_on: "2028-01-01",
    },
    service: { name: "Lettings support", property_category: "RESIDENTIAL" },
    parties: { source: "OWNER", manager: { owner_id: user } },
    scope: { items: [] },
    price: {
      currency: "NGN",
      interval: "MONTHLY",
      total_minor: 250099,
      tax_minor: 99,
      gross_minor: 250000,
      formula: "2 × 100000 + 50000 = 250000 NGN",
    },
    obligations: { manager: "Report monthly" },
    permissions: {},
    termination: { notice_days: 30 },
  },
};
const tasks = [
  "Check the roof at Palm Close",
  "Inspect the water meter",
  "Review a repaired entrance",
].map((title, i) => ({
  id: i ? randomUUID() : task,
  title,
  kind: i === 1 ? "METER_READING" : "INSPECTION",
  scheduled_start: new Date(Date.now() + i * 3600000).toISOString(),
  assignee_id: user,
  timezone: "Africa/Lagos",
  state: "ASSIGNED",
  priority: "NORMAL",
  version: 1,
  due_at: now,
}));
const fee = {
  id: randomUUID(),
  amount_minor: 110000,
  charge_type: "MANAGEMENT",
  due_on: "2027-01-01",
  state: "SETTLED",
  period_start: "2027-01-01",
  period_end: "2027-02-01",
  currency: "NGN",
  collection: {
    allocation_id: randomUUID(),
    line_id: randomUUID(),
    line_state: "WITHDRAWAL_RESERVED",
    paid_minor: 1400,
    released_minor: 90000,
    reserved_minor: 25000,
    net_minor: 100000,
    commission_minor: 10000,
    read_at: now,
  },
};
const destination = randomUUID(),
  keys: string[] = [];
const beneficiaryID = randomUUID(),
  payoutID = randomUUID();
let payoutBody: Record<string, unknown> = {};
let commands = 0;
const receipt = {
  property_id: property,
  firm_id: null,
  id: randomUUID(),
  mandate_id: mandate,
  actor_account_id: user,
  mandate_source: "OWNER",
  state: "UNKNOWN_PENDING_READBACK",
  action: "MAINTENANCE_CREATE",
  command_key: "",
  created_at: now,
};
const visitOrder = {
  source_command: {
    ...receipt,
    id: randomUUID(),
    action: "SUPPLY_SERVICE",
    state: "COMMITTED",
    digest: "a".repeat(64),
    payload: { amount_minor: 110000, currency: "NGN" },
  },
  dispatch_state: "ACCEPTED",
  provider: { id: randomUUID(), command_id: "", state: "ACCEPTED", version: 3 },
};
visitOrder.provider.command_id = visitOrder.source_command.id;
const feedbackRef = randomUUID();
let visitStage = "SUBMITTED",
  reviewSent: Record<string, unknown> | undefined;
const dashboard = {
  activity: Array.from({ length: 60 }, (_, i) => ({
    day: new Date(Date.UTC(2026, 0, i + 1)).toISOString().slice(0, 10),
    created: [4, 6, 7, 5, 8, 2, 4, 7, 3, 7, 5][i % 11],
    completed: [1, 3, 5, 6, 4, 3, 6, 2][i % 8],
  })),
  generated_at: now,
  mandates: { fresh: 3, stale: 1, total: 4, not_live: 0 },
  commands: { unknown_outcome: 1 },
  approvals: { pending: 2 },
  reconciliation: { open: 1 },
  tasks: { overdue: 0, by_state: { ASSIGNED: 3, COMPLETED: 7, REVIEW: 2 } },
  calendar: tasks.map((t) => ({ ...t, task_id: t.id })),
  workload: { [user]: 3, "01901234-abcd-7000-8000-0123456789ab": 2 },
  workload_labels: { "01901234-abcd-7000-8000-0123456789ab": "Ife Okoro" },
  unassigned_open: 1,
};
const offer = {
  id: randomUUID(),
  title: "Condition survey",
  provider_name: "Harbour Surveyors",
  service: "BUILDING_INSPECTION",
  jurisdictions: ["NG-LA"],
  fee_basis: "FIXED",
  currency: "NGN",
  fee_from_minor: 2250000,
  description: "Visual survey of the property and its services.",
  accepting: true,
  published_version: 1,
};
const enquiry = randomUUID(),
  engagement = randomUUID(),
  evidence = randomUUID(),
  mediaId = randomUUID();
let attached = false,
  scanned = false,
  uploadDigest = "",
  uploadSize = 0;

let professionalBody: Record<string, unknown> | undefined;
const report = {
  id: randomUUID(),
  mandate_id: mandate,
  property_id: property,
  kind: "MONTHLY",
  version: 1,
  state: "DRAFT",
  freshness: "FRESH",
  source_version: 3,
  created_at: now,
  summary: "Repairs reviewed",
  window_start: now,
  window_end: now,
  content: {
    tasks_by_kind_state: { "INSPECTION:COMPLETED": 2 },
    source_commands: {},
    inspections: [],
    approvals: [],
    not_held_by_pm_note: "Only recorded activity is shown.",
  },
  comments: [] as {
    body: string;
    author_id: string;
    created_at: string;
    kind: string;
    author_party: string;
  }[],
};
let drafted = false;
let guide,
  check = 0;
test.beforeAll(async () => {
  guide = {
    position: "welcome",
    version: 1,
    revision: 0,
    status: "ACTIVE",
    skipped: [],
    completed: [],
    modules: [],
    hints: true,
  };
  let pdfAttempts = 0;
  server = createServer(async (req, res) => {
    const path = req
      .url!.split("?")[0]
      .replace("/api/v1/property-manager/", "");
    let body = "";
    const chunks: Buffer[] = [];
    for await (const chunk of req) chunks.push(chunk);
    const bytes = Buffer.concat(chunks);
    body = bytes.toString("utf8");
    function send(data: unknown, status = 200) {
      res.writeHead(status, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ data }));
    }
    if (path === "/fixture-put") {
      res.setHeader("Access-Control-Allow-Origin", "*");
      res.setHeader("Access-Control-Allow-Methods", "PUT,OPTIONS");
      res.setHeader("Access-Control-Allow-Headers", "Content-Type");
      if (req.method === "PUT") {
        uploadSize = bytes.length;
        uploadDigest = createHash("sha256").update(bytes).digest("hex");
      }
      return send({});
    }
    if (path.startsWith("auth/identity-recovery")) {
      const expires_at = new Date(Date.now() + 300000).toISOString();
      const op = path.split("/").slice(2).join("/");
      if (!op)
        return send({
          challenge_id: randomUUID(),
          channel: "EMAIL",
          expires_at,
        });
      if (op === "verify")
        return send({
          recovery_token: "fixture-only-recovery-secret",
          expires_at,
          evidence_required: ["IDENTITY_DOCUMENT", "PHOTO_WITH_DOCUMENT"],
        });
      if (JSON.parse(body).recovery_token !== "fixture-only-recovery-secret")
        return send({}, 401);
      if (op === "evidence")
        return send({
          media_id: randomUUID(),
          upload: {
            url:
              "http://127.0.0.1:" +
              (Number(process.env.PM_TEST_PORT || 4312) + 1) +
              "/fixture-put",
            expires_at,
            method: "PUT",
          },
        });
      if (op === "evidence/complete" || op === "cancel") return send({}, 204);
      if (op === "submit") return send({ status: "IN_REVIEW" });
      if (op === "status")
        return send({ status: "APPROVED", ready_at: expires_at });
      return send({}, 404);
    }
    if (path === "auth/otp/request")
      return send(
        {
          challenge_id: randomUUID(),
          channel: "EMAIL",
          expires_at: now,
          resend_after_seconds: 30,
        },
        202,
      );
    if (path === "auth/otp/verify")
      return send({
        access_token: "fixture-access",
        refresh_token: "fixture-refresh",
        refresh_token_expires_at: new Date(Date.now() + 300000).toISOString(),
        access_token_expires_at: new Date(Date.now() + 200000).toISOString(),
      });
    if (req.headers.authorization !== "Bearer fixture-access")
      return send({}, 401);
    const ps = "professional-services/OWNER/" + mandate + "/";
    if (path === ps + "mandates")
      return send({
        items: [
          { id: engagement, service: "BUILDING_INSPECTION", state: "ACTIVE" },
        ],
      });
    if (path === ps + "mandates/" + engagement)
      return send({
        id: engagement,
        service: "BUILDING_INSPECTION",
        state: "ACTIVE",
      });
    if (path === ps + "mandates/" + engagement + "/evidence")
      return send({
        items: [
          {
            id: evidence,
            label: "Prior survey",
            requested_from: "CLIENT",
            state: attached ? "PROVIDED" : "REQUESTED",
            media_id: attached ? mediaId : null,
          },
        ],
      });
    if (path === ps + "files")
      return send({
        url:
          "http://127.0.0.1:" +
          (Number(process.env.PM_TEST_PORT || 4312) + 1) +
          "/fixture-put",
        media_id: mediaId,
        headers: {},
        method: "PUT",
      });
    if (path === ps + "files/" + mediaId + "/complete")
      return send(
        { media_id: mediaId, status: "PROCESSING" },
        uploadSize > 0 ? 200 : 409,
      );
    if (path === ps + "files/" + mediaId) {
      scanned = true;
      return send({ media_id: mediaId, status: "READY" });
    }
    if (path === ps + "evidence/" + evidence + "/file") {
      attached = scanned && JSON.parse(body).media_id === mediaId;
      return send(
        {
          id: evidence,
          mandate_id: engagement,
          media_id: mediaId,
          state: attached ? "PROVIDED" : "REQUESTED",
          sha256: uploadDigest,
          size_bytes: uploadSize,
        },
        attached ? 200 : 409,
      );
    }
    if (path === ps + "evidence/" + evidence + "/download")
      return send({
        method: "GET",
        url: "https://unauthorized.invalid/secret",
        sha256: "a".repeat(64),
        expires_at: new Date(Date.now() + 60000).toISOString(),
      });
    if (path === ps + "offerings") return send({ items: [offer] });
    if (path === ps + "offerings/" + offer.id) return send(offer);
    if (path === ps + "requests" && req.method === "POST") {
      professionalBody = JSON.parse(body);
      return send({ id: enquiry, state: "OPEN" });
    }
    if (path === ps + "requests/" + enquiry)
      return send({
        id: enquiry,
        state: "OPEN",
        purpose: professionalBody?.purpose,
        scope: professionalBody?.scope,
        messages: [],
        quotes: [],
      });
    if (path === "reports") {
      if (req.method === "GET")
        return send({ items: drafted ? [report] : [], has_more: false });
      const input = JSON.parse(body);
      if (
        input.mandate_id !== mandate ||
        input.mandate_source !== "OWNER" ||
        input.kind !== "MONTHLY"
      )
        return send({}, 400);
      drafted = true;
      return send(report, 201);
    }
    if (path === "reports/" + report.id) return send(report);
    if (
      path === "reports/" + report.id + "/regenerate" ||
      path === "reports/" + report.id + "/submit"
    ) {
      if (
        report.state !== "DRAFT" ||
        JSON.parse(body).version !== report.version
      )
        return send({}, 409);
      report.version++;
      if (path.endsWith("submit")) report.state = "SUBMITTED";
      else report.summary = "Current version";
      return send(report);
    }
    if (path === "reports/" + report.id + "/document") {
      res.writeHead(409, { "Content-Type": "application/json" });
      res.end(
        JSON.stringify({
          error: {
            code:
              pdfAttempts++ === 0 ? "DOCUMENT_NOT_READY" : "DOCUMENT_FAILED",
          },
        }),
      );
      return;
    }
    if (path === "reports/" + report.id + "/comments") {
      report.comments.push({
        body: JSON.parse(body).body,
        author_id: user,
        author_party: "MANAGER",
        kind: "REPLY",
        created_at: now,
      });
      return send(report, 201);
    }
    if (path === "fees") {
      const q = new URL(req.url!, "http://local").searchParams;
      if (q.get("offset") === "25")
        return send({
          items: [
            { ...fee, id: randomUUID(), charge_type: "PRORATION_CHARGE" },
          ],
          has_more: false,
        });
      return send({ items: [fee], has_more: q.get("limit") === "25" });
    }
    if (path === "fees/" + fee.id)
      return send({ obligation: fee, history: [] });
    if (path === "fees/" + fee.id + "/readback") return send(fee);
    if (path === "payout-beneficiary")
      return send({
        items: [
          {
            state: "PAYOUT_READY",
            currency: "NGN",
            id: beneficiaryID,
            payout_account_id: destination,
          },
        ],
      });
    if (path === "payouts") {
      const payout = {
        id: payoutID,
        version: 1,
        line_id: fee.collection.line_id,
        beneficiary_id: beneficiaryID,
        obligation_id: fee.id,
        amount_minor: 65000,
        currency: "NGN",
        state: "PENDING_APPROVAL",
        created_at: now,
      };
      if (req.method === "GET") {
        const q = new URL(req.url!, "http://local").searchParams;
        if (q.has("obligation_id"))
          return send({
            items:
              q.get("obligation_id") === fee.id && keys.length >= 2
                ? [payout]
                : [],
            has_more: false,
          });
        if (q.get("offset") === "25")
          return send({
            items: [
              { ...payout, state: "PAID" },
              {
                ...payout,
                id: "review-transfer",
                state: "PENDING_READBACK",
                reason_code: "PAYMENT_CONTEXT_MISMATCH",
              },
              { ...payout, id: "reversal", state: "REVERSED" },
            ],
            has_more: false,
          });
        return send({ items: [], has_more: q.get("limit") === "25" });
      }
      keys.push(String(req.headers["idempotency-key"]));
      payoutBody = JSON.parse(body);
      if (keys.length === 1) {
        res.destroy();
        return;
      }
      return send(payout, 201);
    }
    if (path === "performance") {
      const q = new URL(req.url!, "http://local").searchParams;
      const past = Date.parse(q.get("to")!) < Date.now() - 86400000;
      return send({
        period: { from: q.get("from"), to: q.get("to") },
        metrics: [
          {
            key: "inspection_completion",
            status: "MEASURED",
            unit: "ratio",
            value: past ? 0.25 : 0.75,
            numerator: past ? 1 : 3,
            denominator: 4,
            sample_size: 4,
            definition: "Accepted inspections due in the period",
            source: "Field tasks",
          },
          {
            key: "capacity",
            status: "MEASURED",
            unit: "ratio",
            value: 0.5,
            sample_size: 6,
            definition: "Reserved units",
            source: "Capacity rules",
          },
          {
            key: "satisfaction",
            status: "UNKNOWN",
            unit: "score",
            value: null,
            sample_size: 0,
            definition: "Verified ratings",
            source: "Published reviews",
          },
        ],
      });
    }
    if (path === "notification-status") {
      const args = new URL(req.url!, "http://fixture").searchParams;
      const failed = args.get("delivery_state") === "FAILED",
        older = args.get("cursor") === "second";
      return send({
        items: [
          {
            id: randomUUID(),
            template_key: older
              ? "manager.mandate_updated"
              : "manager.report_due",
            state: failed ? "FAILED" : older ? "SUPPRESSED" : "QUEUED",
            reason_code: failed
              ? "DELIVERY_FAILED"
              : older
                ? "CHANNEL_DISABLED"
                : "QUIET_HOURS",
            attempts: failed ? 1 : 0,
            created_at: now,
            updated_at: now,
            next_attempt_at: failed || older ? null : now,
            notification_id: null,
          },
        ],
        next_cursor: failed || older ? null : "second",
      });
    }
    if (path === "offline-sync") {
      const [item] = JSON.parse(body).operations;
      offlineKeys.push(item.client_op_id);
      if (offlineKeys.length === 1) {
        res.destroy();
        return;
      }
      return send({
        receipts: [
          {
            client_op_id: item.client_op_id,
            outcome: "RECONCILIATION_REQUIRED",
            reason_code: "VERSION_STALE",
            reconciliation_id: randomUUID(),
          },
        ],
      });
    }
    const route = "field-tasks/" + task;
    if (path === route && denyAssignment) {
      res.writeHead(403, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ error: { code: "FORBIDDEN" } }));
      return;
    }
    const t = tasks[0];
    if (path === route + "/start") {
      t.state = "IN_PROGRESS";
      t.version++;
      return send(t);
    }
    if (path === route + "/inspection") {
      t.inspection = {
        items: [
          {
            key: "roof",
            type: "PASS_FAIL",
            label: "Roof condition",
            required: true,
          },
        ],
        responses: [],
        location_consented: JSON.parse(body).location_consented,
        started_at: now,
      };
      return send(t, 201);
    }
    if (path === route + "/inspection/responses") {
      t.inspection.responses.push({ ...JSON.parse(body), recorded_at: now });
      return send(t);
    }
    if (path === route + "/inspection/finish") {
      t.inspection.finished_at = now;
      return send(t);
    }
    if (path === "owner-mandates") return send({ items: [offered] });
    if (path === "owner-mandates/" + offered.id)
      return send({ mandate: offered, activities: [] });
    if (path === "owner-mandates/" + offered.id + "/accept") {
      answered = JSON.parse(body).version;
      Object.assign(offered, {
        version: 12,
        can_respond: false,
        response: "ACCEPTED",
      });
      return send(offered);
    }
    if (path === "keys")
      return send({
        items: [
          accessTag,
          {
            ...accessTag,
            id: randomUUID(),
            property_id: randomUUID(),
            label: "Other apartment",
          },
        ],
      });
    if (path === "keys/" + accessTag.id + "/return") {
      returned = JSON.parse(body).version;
      Object.assign(accessTag, {
        version: 8,
        state: "RETURNED",
        custodian_id: null,
      });
      return send(accessTag);
    }
    if (path === "inspection-templates") return send({ items: [template] });
    if (path === "inspection-templates/" + template.id + "/versions") {
      basedOn = JSON.parse(body).base_version_id;
      Object.assign(template, {
        items: JSON.parse(body).items,
        version_id: randomUUID(),
        version_number: 2,
      });
      return send(template);
    }
    if (path === "communication-contexts") {
      const q = new URL(req.url!, "http://fixture").searchParams;
      if (q.get("limit") !== "20") return send({ items: [] });
      const older = q.get("cursor") === "page+2|abc";
      return send({
        items: [
          older ? topic : { ...topic, title: "Gate inspection" },
          { ...topic, property_id: "other", title: "Private meeting" },
        ],
        next_cursor: older ? null : "page+2|abc",
      });
    }
    if (path === "communication-contexts/" + topic.id) return send(topic);
    if (path === "commercial") {
      if (!req.url?.includes("section=BUDGETS"))
        return send({
          mandate_source: "OWNER",
          mandate_id: mandate,
          property_id: property,
          source: "individual-owner-service",
          page: { has_more: false, next_cursor: null },
          items: [
            {
              id: rental,
              record: "COMMERCIAL_TERMS",
              unit_id: null,
              version_no: 2,
              permitted_uses: ["Office", "Retail"],
              zoning_class: null,
              created_at: "2027-01-01T10:00:00Z",
              terms: {
                permitted_uses: ["Office", "Retail"],
                fit_out_allowed: false,
                subletting_allowed: false,
                signage_allowed: true,
                insurance_by: "OWNER",
                service_charge_by: "SHARED",
                repairs_by: "TENANT",
                obligations: [
                  {
                    code: "SAFETY",
                    description: "Inspect the fire doors",
                    first_due: "2027-03-01",
                    recurrence_months: 6,
                    responsible: "TENANT",
                  },
                ],
              },
            },
            {
              id: pumpId,
              record: "LETTER_OF_INTENT",
              unit_id: null,
              listing_id: sku,
              current_round: 3,
              respond_by: "2027-01-10T12:00:00Z",
              created_at: "2027-01-03T10:00:00Z",
              status: "COUNTERED",
            },
          ],
        });
      return send({
        mandate_source: "OWNER",
        mandate_id: mandate,
        property_id: property,
        items: [
          {
            id: rental,
            record: "SERVICE_CHARGE_BUDGET",
            total_expected_minor: 500000,
            version: 2,
            status: "APPROVED",
            currency: "NGN",
            period_start: "2027-01-01",
            period_end: "2027-12-31",
            categories: [{ category: "SECURITY", expected_minor: 500000 }],
          },
        ],
      });
    }
    if (path === "professional-appointments") {
      const visit = {
        id: rental,
        version: 2,
        status: "APPOINTED",
        access_granted: true,
        room_open: true,
        professional_label: "Field Surveyors",
        scope: "Title plan",
        shared_categories: ["SURVEY"],
        grant_expires_at: "2099-03-01T00:00:00Z",
      };
      return send({
        mandate_id: mandate,
        mandate_source: "OWNER",
        property_id: property,
        items: [
          visit,
          {
            ...visit,
            id: randomUUID(),
            access_granted: false,
            room_open: false,
            professional_label: "Closed case",
          },
        ],
      });
    }
    if (path === "maintenance" && req.url!.includes("cursor=older_repairs")) {
      const params = new URL(req.url!, "http://localhost").searchParams;
      if (
        params.get("mandate_id") !== mandate ||
        params.get("mandate_source") !== "OWNER" ||
        params.get("limit") !== "25"
      )
        return send({}, 403);
      return send({
        mandate_id: mandate,
        mandate_source: "OWNER",
        property_id: property,
        items: [
          {
            id: randomUUID(),
            title: "Restore damaged floor",
            status: "COMPLETED",
          },
        ],
        page: { has_more: false, next_cursor: null },
      });
    }
    if (path === "maintenance")
      return send({
        page: { has_more: true, next_cursor: "older_repairs" },
        mandate_id: mandate,
        mandate_source: "OWNER",
        property_id: property,
        items: [
          { id: rental, title: "Repair valve", status: "APPROVAL_PENDING" },
        ],
      });
    if (path === "maintenance-quotes") {
      const quote = {
        id: randomUUID(),
        provider_ref: randomUUID(),
        source: "ARTISAN_SERVICE",
        scope: "Replace valve",
        provider: "Pipe Pros",
        status: "SUBMITTED",
        currency: "NGN",
        amount_minor: 1500000,
        warranty_days: 7,
        expired: false,
      };
      return send({
        source: "owner",
        mandate_id: mandate,
        request_id: rental,
        quotes: [
          quote,
          {
            ...quote,
            id: randomUUID(),
            expired: true,
            provider: "Expired contractor",
          },
          {
            ...quote,
            id: randomUUID(),
            provider: "Self sourced",
            source: "OWNER_RECORDED",
          },
        ],
      });
    }
    if (path === "viewings")
      return send({
        mandate_id: mandate,
        mandate_source: "OWNER",
        property_id: property,
        items: [{ id: rental, status: "CONFIRMED" }],
      });
    if (hotel && path === "guest-requests")
      return send({
        mandate_id: mandate,
        mandate_source: "BUSINESS",
        property_id: property,
        items: [
          {
            id: rental,
            kind: "HOUSEKEEPING",
            state: "OPEN",
            request: "Please bring two pillows",
            version: 1,
            reservation_id: property,
          },
          {
            id: mandate,
            kind: "SERVICE",
            state: "RESOLVED",
            request: "Late breakfast delivered",
            version: 2,
            reservation_id: property,
          },
        ],
      });
    if (hotel && path === "night-audits")
      return send({
        mandate_id: mandate,
        mandate_source: "BUSINESS",
        property_id: property,
        items: [
          {
            id: rental,
            state: "READY",
            can_request_close: true,
            business_date: "2026-03-10",
            snapshot_digest: "a".repeat(64),
            exceptions: [],
          },
          {
            id: property,
            state: "READY",
            can_request_close: false,
            business_date: "2026-03-09",
            snapshot_digest: "b".repeat(64),
            exceptions: [],
          },
          {
            id: mandate,
            state: "EXCEPTIONS",
            can_request_close: false,
            business_date: "2026-03-08",
            snapshot_digest: "c".repeat(64),
            exceptions: [{ code: "OPEN_FOLIO", quantity: 1 }],
          },
        ],
      });
    if (hotel && path === "reservations") {
      const base = {
        mandate_source: "BUSINESS",
        mandate_id: mandate,
        property_id: property,
      };
      const room = {
        id: rental,
        room_id: rental,
        name: "Garden suite",
        room_code: "G01",
        record: "PHYSICAL_ROOM",
        version: 7,
        state: "VACANT_CLEAN",
      };
      if (req.url?.includes("room_view=ROOMS"))
        return send({
          ...base,
          items: [
            room,
            {
              ...room,
              id: randomUUID(),
              name: "Unavailable suite",
              state: "BLOCKED",
            },
          ],
        });
      if (req.url?.includes("room_view=OPTIONS")) {
        const option = {
          ...room,
          reservation_id: property,
          reservation_room_id: mandate,
          room_status_version: 7,
          reservation_version: 2,
          slot: 1,
          record: "ASSIGNMENT_OPTION",
        };
        return send({
          ...base,
          items: [
            option,
            { ...option, reservation_version: 1, name: "Stale option" },
            { ...option, state: "OCCUPIED", name: "Occupied option" },
          ],
        });
      }
      return send({
        ...base,
        items: [
          {
            id: property,
            state: "CONFIRMED",
            version: 2,
            active_stays: [{ stay_id: rental, room: "Studio" }],
            open_folios: [{ id: mandate, stay_id: rental, currency: "NGN" }],
          },
        ],
      });
    }
    if (path === "reservations")
      return send({
        mandate_id: mandate,
        mandate_source: "OWNER",
        property_id: property,
        items: [
          {
            id: rental,
            status: "CONFIRMED",
            version: 7,
            check_in: "2026-03-15",
            check_out: "2026-03-18",
            guests: 2,
          },
        ],
      });
    if (path === "tenancies")
      return send({
        mandate_id: mandate,
        mandate_source: "OWNER",
        property_id: property,
        items: [
          {
            id: rental,
            tenant_display_name: "Lease 402",
            status: "ACTIVE",
            currency: "NGN",
            rent_minor: 8500000,
            frequency: "MONTHLY",
            start_date: "2026-03-01",
          },
        ],
      });
    if (path === "approval-requests" && req.method === "POST") {
      renewal = JSON.parse(body);
      return send({
        ...renewal,
        id:
          renewal.action === "SUPPLY_PURCHASE" ? supplyApproval : leaseApproval,
        state: "PENDING",
      });
    }
    if (path === "approval-requests/" + leaseApproval)
      return send({ ...renewal, id: leaseApproval, state: "APPROVED" });
    if (
      path === "supply-offers" &&
      new URL(req.url!, "http://local").searchParams.get("cursor") === pumpId
    )
      return send({
        kind: "GOODS",
        source_version: 8,
        mandate_id: mandate,
        items: [],
      });
    if (path === "orders") return send({ items: [visitOrder] });
    const servicePath =
      "mandates/" +
      mandate +
      "/supply-commands/" +
      visitOrder.source_command.id;
    if (path === servicePath) return send(visitOrder);
    if (path === servicePath + "/feedback") {
      if (req.method === "POST") reviewSent = JSON.parse(body);
      return send({
        command_id: visitOrder.source_command.id,
        request_id:
          visitStage === "WRONG" ? randomUUID() : visitOrder.provider.id,
        source_digest: visitOrder.source_command.digest,
        booking_id: feedbackRef,
        version: 11,
        visit_state: visitStage,
        report_digest: "d".repeat(64),
        can_review: visitStage === "COMPLETED" && !reviewSent,
        items: reviewSent
          ? [
              {
                kind: "REVIEW",
                id: feedbackRef,
                state: "PENDING",
                created_at: now,
              },
            ]
          : [],
      });
    }
    if (path === "supply-offers")
      return send({
        next_cursor: pumpId,
        kind: "GOODS",
        source_version: 8,
        mandate_id: mandate,
        items: [
          {
            id: pumpId,
            version: 3,
            title: "Drain pump",
            unit: "PIECE",
            currency: "NGN",
            variants: [
              { id: sku, label: "Steel", price_minor: 85450, in_stock: true },
            ],
          },
        ],
      });
    if (path === "approval-requests/" + supplyApproval)
      return send({ ...renewal, id: supplyApproval, state: "APPROVED" });
    if (path === "sales") {
      const offers =
        new URL(req.url!, "http://local").searchParams.get("section") ===
        "OFFERS";
      const common = {
        id: randomUUID(),
        currency: "NGN",
        version: 5,
        created_at: now,
      };
      return send({
        mandate_source: "OWNER",
        mandate_id: mandate,
        property_id: property,
        items: offers
          ? [
              {
                ...common,
                record: "OFFER",
                sale_id: randomUUID(),
                offer_version: 7,
                status: "SUBMITTED",
                amount_minor: 85000000,
                condition_count: 2,
                financing: "CASH",
                expires_at: "2099-10-10T01:00:00Z",
              },
            ]
          : [{ ...common, record: "SALE", status: "DUE_DILIGENCE" }],
      });
    }
    if (path === "property-controls") {
      const control = new URL(req.url!, "http://local").searchParams.get(
        "control",
      );
      const items =
        control === "REQUEST"
          ? [
              { kind: "DEVICE", label: "North lobby", state: "LOCK" },
              {
                kind: "maintenance_job",
                label: "Emergency plumbing",
                state: "ASSIGNED",
              },
            ]
          : control === "POLICY"
            ? [
                {
                  kind: "POLICY",
                  label: "Property cover",
                  state: "ACTIVE",
                  currency: "NGN",
                  coverage_minor: 570000,
                },
              ]
            : [
                { kind: "GRANT", label: "Lobby pass", state: "REQUESTED" },
                { kind: "GRANT", label: "Side gate", state: "ISSUED" },
              ];
      return send({
        control,
        mandate_id: mandate,
        mandate_source: "OWNER",
        property_id: property,
        items: items.map((x) => ({ ...x, version: 4, id: randomUUID() })),
      });
    }
    if (rentOnly && path === "delegated-actions")
      return send({
        items: [],
        record_views: ["deposit-obligations", "rent-obligations"],
      });
    if (rentOnly && path === "rent-obligations")
      return send({
        mandate_id: mandate,
        mandate_source: "OWNER",
        property_id: property,
        items: [
          {
            id: randomUUID(),
            amount_minor: 5065,
            currency: "NGN",
            settled_minor: 0,
            refunded_minor: 0,
            kind: "RENT",
            status: "DUE",
            payment_readback: null,
          },
        ],
      });
    if (hotel && path === "delegated-actions")
      return send({
        items: [
          { action: "HOTEL_ROOM_STATUS", category: "HOTEL", approval: "NONE" },
          { action: "HOTEL_ROOM_ASSIGN", category: "HOTEL", approval: "NONE" },
          {
            action: "HOTEL_GUEST_REQUEST",
            category: "HOTEL",
            approval: "NONE",
          },
          {
            action: "HOTEL_FOLIO_RECOMMEND",
            category: "HOTEL",
            approval: "NONE",
          },
          {
            action: "HOTEL_NIGHT_AUDIT_ACTION",
            category: "HOTEL",
            approval: "ABOVE_LIMIT",
          },
        ],
      });
    if (path === "delegated-actions")
      return send({
        items: [
          {
            action: "SALE_OFFER",
            category: "SALE",
            approval: "ALWAYS",
            mfa: true,
          },
          { action: "SALE_CONDITION", category: "SALE", approval: "NONE" },
          {
            action: "SALE_HANDOVER",
            category: "SALE",
            approval: "ALWAYS",
            mfa: true,
          },
          {
            action: "ACCESS_ISSUE",
            category: "ACCESS",
            approval: "NONE",
          },
          {
            action: "ACCESS_REVOKE",
            category: "ACCESS",
            approval: "NONE",
            mfa: true,
          },
          {
            action: "INSURANCE_INCIDENT",
            category: "INSURANCE",
            approval: "NONE",
          },
          {
            action: "COMMERCIAL_SERVICE_CHARGE",
            category: "COMMERCIAL",
            approval: "ALWAYS",
          },
          {
            action: "PROFESSIONAL_DATA_ROOM_GRANT",
            category: "PROFESSIONAL",
            approval: "NONE",
            mfa: true,
          },
          {
            action: "PROFESSIONAL_DATA_ROOM_REVOKE",
            category: "PROFESSIONAL",
            approval: "NONE",
          },
          {
            action: "MAINTENANCE_APPROVE",
            category: "MAINTENANCE",
            approval: "ABOVE_LIMIT",
          },
          {
            action: "MAINTENANCE_ASSIGN",
            category: "MAINTENANCE",
            approval: "NONE",
          },
          {
            action: "SUPPLY_PURCHASE",
            category: "MAINTENANCE",
            approval: "ALWAYS",
          },
          {
            action: "SHORTLET_CHECK_IN",
            category: "SHORTLET",
            approval: "NONE",
          },
          {
            action: "VIEWING_CANCEL",
            category: "VIEWING",
            approval: "NONE",
          },
          {
            action: "VIEWING_RESCHEDULE",
            category: "VIEWING",
            approval: "NONE",
          },
          {
            action: "SHORTLET_CHECK_OUT",
            category: "SHORTLET",
            approval: "NONE",
          },
          {
            action: "SHORTLET_BOOKING_CHANGE",
            category: "SHORTLET",
            approval: "NONE",
          },
          {
            action: "TENANCY_RENEW",
            category: "TENANCY",
            approval: "ALWAYS",
          },
          {
            action: "MAINTENANCE_CREATE",
            category: "MAINTENANCE",
            approval: "NONE",
          },
        ],
      });
    if (path === "delegated-commands" && req.method === "POST") {
      commands++;
      receipt.command_key = String(req.headers["idempotency-key"]);
      res.destroy();
      return;
    }
    if (path === "delegated-commands") {
      const q = new URL(req.url!, "http://local").searchParams;
      if (
        q.get("view") === "SUMMARY" &&
        q.get("workspace") === "PERSONAL" &&
        q.get("outcome") === "UNCERTAIN"
      ) {
        if (q.get("offset") === "25")
          return send({
            items: [
              {
                ...receipt,
                id: randomUUID(),
                action: "LISTING_PAUSE",
                state: "SENT",
              },
            ],
            has_more: false,
          });
        return send({
          items: [
            {
              ...receipt,
              id: randomUUID(),
              state: "SENT",
              firm_id: randomUUID(),
              action: "ACCESS_KEY_TRANSFER",
            },
          ],
          has_more: true,
        });
      }
      return send({ items: commands ? [receipt] : [], has_more: false });
    }
    if (path === "delegated-commands/" + receipt.id) return send(receipt);
    if (path === "agreements") return send({ items: [agreement] });
    if (path === "agreements/" + agreement.id) return send(agreement);
    if (path === "agreements/" + agreement.id + "/accept") {
      acceptKey = String(req.headers["idempotency-key"] || "");
      signed = JSON.parse(body).digest;
      agreement.state = "SIGNED";
      return send(agreement);
    }
    if (path === "guide-progress" && req.method === "PUT") {
      guide = { ...JSON.parse(body), revision: ++check };
    }
    if (
      path === "portfolio/OWNER/" + mandate + "/refresh" &&
      req.method === "POST"
    ) {
      return send({
        mandate_source: authorityReply,
        mandate_id: mandate,
        verified: true,
        capability_allowed: true,
        source_state: "ACTIVE",
        verified_at: now,
      });
    }
    if (volume && path === "portfolio") {
      const params = new URL(req.url!, "http://local").searchParams,
        term = params.get("q") || "";
      const all = Array.from({ length: volume }, (_, n) => ({
        property_id:
          "01900000-0000-7000-9000-" + String(n + 1).padStart(12, "0"),
        mandate_id:
          "01900000-0000-7000-8000-" + String(n + 1).padStart(12, "0"),
        mandate_source: "OWNER",
        source_state: "ACTIVE",
        freshness: "FRESH",
        capabilities: [],
        open_tasks: 0,
        last_synced_at: now,
      })).filter(
        (row) =>
          row.property_id.includes(term) || row.mandate_id.includes(term),
      );
      const offset = Number(params.get("offset")),
        limit = Number(params.get("limit") || 500);
      return send({
        items: all.slice(offset, offset + limit),
        has_more: offset + limit < all.length,
        total: all.length,
      });
    }
    if (path === "dashboard-preferences") {
      if (req.method === "PUT")
        prefs = { ...JSON.parse(body), revision: prefs.revision + 1 };
      return send(prefs);
    }
    if (path === "dashboard") {
      const q = new URL(req.url!, "http://local").searchParams;
      const from = q.get("from") || "";
      if (from.startsWith("2032-05")) {
        const second = q.get("calendar_after") === "days|cursor";
        return send({
          ...dashboard,
          calendar_zone: q.get("calendar_zone"),
          calendar_next: second ? null : "days|cursor",
          calendar_days: { "2032-05-10": 19, "2032-05-11": 2 },
          calendar: Array.from({ length: second ? 1 : 20 }, (_, i) => ({
            ...dashboard.calendar[0],
            task_id: randomUUID(),
            title: second
              ? "Last scheduled visit"
              : "Scheduled visit " + (i + 1),
          })),
        });
      }
    }
    const replies = {
      me: account,
      "me/ownesto-id": {
        ownesto_id: "A2B3C4D5E6",
        status: "ASSIGNED",
        can_link: true,
      },
      "link-requests": [],
      memberships: { items: [] },
      firms: { items: [] },
      dashboard,
      portfolio: {
        items: [
          {
            mandate_id: mandate,
            property_id: property,
            mandate_source: hotel ? "BUSINESS" : "OWNER",
            source_state: "ACTIVE",
            capabilities: ["professionals.appoint"],
            freshness: "FRESH",
            source_version: 3,
            supply_version: 8,
            open_tasks: 3,
            last_synced_at: now,
          },
        ],
        total: 1,
      },
      "guide-progress": guide,
      "field-tasks": { items: tasks },
      ["field-tasks/" + task]: tasks[0],
      earnings: {
        fees: [{ currency: "NGN", state: "SETTLED", net_minor: 3000500 }],
      },

      "auth/logout": { revoked: true },
    };
    send(replies[path] || { items: [] });
  });
  await new Promise<void>((ok) =>
    server.listen(
      Number(process.env.PM_TEST_PORT || 4312) + 1,
      "127.0.0.1",
      ok,
    ),
  );
});
test.afterAll(async () => {
  server.closeAllConnections();
  await new Promise<void>((done) => server.close(() => done()));
});
test("OTP, guide, responsive dashboard, task readback and logout with gateway fixture", async ({
  page,
  browserName,
}) => {
  page.setDefaultTimeout(45000);
  const errors: string[] = [];
  page.on("pageerror", (e) =>
    errors.push(
      [
        e.name,
        e.message,
        e.stack?.slice(0, 320),
        page.url().split("?")[0],
      ].join(" "),
    ),
  );
  await page.goto("/manager/home");
  await page
    .getByRole("button", { name: "Lost access to your contact details?" })
    .click();
  await expect(
    page.getByRole("heading", { name: "Identity recovery" }),
  ).toBeVisible({ timeout: 18000 });
  await page
    .getByLabel("Previous email or phone")
    .fill("previous@example.test");
  await page.getByLabel("Contact you can access now").fill("new@example.test");
  await page.getByText("Request recovery code").click();
  await page.getByLabel("Verification code").fill("123456");
  const proof = page.waitForResponse((r) => r.url().endsWith("/session/P031"));
  await page.getByRole("button", { name: "Verify contact" }).click();
  expect(await (await proof).text()).not.toContain(
    "fixture-only-recovery-secret",
  );
  const recoveryPath = new URL("/session/P026", page.url());
  const stale = await page.request.post(recoveryPath.href, {
    headers: { Origin: recoveryPath.origin, "X-Ownesto": "manager" },
    data: { recoveryId: "stale-case", body: {} },
  });
  expect(stale.status()).toBe(409);
  expect((await stale.json()).error.code).toBe("RECOVERY_CHANGED");
  for (const kind of ["Identity document", "Photo with document"]) {
    await page.getByLabel(kind, { exact: true }).setInputFiles({
      name: "id.jpg",
      mimeType: "image/jpeg",
      buffer: Buffer.from("test image"),
    });
    await page
      .getByRole("button", {
        name: "Upload " + kind.toLowerCase(),
        exact: true,
      })
      .click();
    await expect(
      page.getByText(kind + " · Uploaded for scanning"),
    ).toBeVisible();
  }
  await page.getByLabel("Full name on document").fill("Ada Smith");
  await page.getByText("Submit for identity review", { exact: true }).click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Confirm", exact: true })
    .click();
  await expect(page.getByText("In review", { exact: true })).toBeVisible();
  await page.reload();
  await page.getByText("Lost access to your contact details?").click();
  await page.getByText("Check existing recovery").click();
  await expect(page.getByText(/Approved.*Ready after/)).toBeVisible();
  await page.getByText("Cancel my recovery", { exact: true }).click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Confirm", exact: true })
    .click();
  expect(await page.evaluate(() => document.cookie)).not.toContain("recovery");
  await page.getByLabel("Email or verified phone").fill(account.email);
  await page.getByText("Send code").click();
  await page.getByLabel("Verification code").fill("123456");
  await page.getByText("Verify code").click();
  await expect(page.getByRole("heading", { name: "Today, Ada" })).toBeVisible({
    timeout: 20000,
  });
  expect(await page.evaluate(() => document.cookie)).not.toContain("pm_local");
  expect(await page.evaluate(() => JSON.stringify(localStorage))).not.toContain(
    "fixture-",
  );
  const shot = (name: string) =>
    page.screenshot({
      path: "test-results/" + browserName + "-" + name + ".png",
      fullPage: page.viewportSize()!.width >= 1024,
    });
  await shot("guide");
  await page.getByText("Show me where", { exact: true }).click();
  await expect(page.getByLabel("Workspace", { exact: true })).toBeFocused();
  await expect(page.getByLabel("Workspace", { exact: true })).toHaveAttribute(
    "aria-describedby",
    "guide-instruction",
  );
  const hints = page.getByRole("checkbox", { name: "Highlight controls" });
  await hints.click();
  await expect(hints).not.toBeChecked();
  await expect(page.locator(".lesson-target")).toHaveCount(0);
  expect(guide.hints).toBe(false);
  await hints.click();
  await expect(hints).toBeChecked();
  await page.getByRole("button", { name: "Next", exact: true }).click();
  await page.getByText("Show me where", { exact: true }).click();
  await expect(page.locator('[data-guide="registration"]')).toBeFocused();
  await page.getByRole("button", { name: "Check my progress" }).click();
  await expect(page.getByText("Guide checklist · 1 verified")).toBeVisible();
  expect(guide.completed).toEqual(["registration"]);
  await page.getByRole("button", { name: "Back", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Welcome, Ada" }),
  ).toBeVisible();
  const helpButton = page.getByRole("button", {
    name: "Help centre",
    exact: true,
  });
  const help = page.getByRole("dialog", { name: "Help centre" });
  await helpButton.click();
  await help.getByRole("button", { name: "This page" }).click();
  await help.getByLabel("Search help").fill("unknown retry");
  await expect(help.getByRole("status")).toHaveText("0 topics");
  await help.getByRole("button", { name: "Clear filters" }).click();
  await help.getByRole("button", { name: "What's new" }).click();
  await help.getByLabel("Search help").fill("unknown retry");
  await expect(help.getByRole("status")).toHaveText("1 topic");
  await help.getByText("An action has no confirmed outcome").click();
  await shot("help-centre");
  await page.keyboard.press("Escape");
  await expect(help).toBeHidden();
  await expect(helpButton).toBeFocused();
  await helpButton.click();
  await help.getByLabel("Search help").fill("Link two Ownesto");
  await help.getByText("Link two Ownesto accounts").click();
  await help
    .getByRole("button", { name: /Open guide · Review your sign-in details/ })
    .click();
  await expect(
    page.getByRole("heading", { name: "Review your sign-in details" }),
  ).toBeVisible();
  expect(guide.completed).toEqual(["registration"]);
  await page.getByRole("button", { name: "Back", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Welcome, Ada" }),
  ).toBeVisible();
  await page.getByText("Skip tour").click();
  await expect(page.getByText("Skip tour")).toHaveCount(0);
  for (const width of [
    320, 360, 375, 390, 414, 430, 479, 480, 481, 600, 767, 768, 769, 820, 1023,
    1024, 1025, 1280, 1366, 1439, 1440, 1441, 1536, 1920, 2560,
  ]) {
    await page.setViewportSize({ width, height: width < 600 ? 820 : 1000 });
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
      String(width),
    ).toBeLessThanOrEqual(width);
    if ([390, 820, 1440].includes(width)) await shot(String(width));
  }
  await page.setViewportSize({ width: 1366, height: 900 });
  await page.getByLabel("Switch colour theme").click();
  await shot("dark");
  if (browserName === "chromium") {
    const result = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"])
      .analyze();
    expect(
      result.violations.map((v) => [v.id, v.nodes.map((n) => n.target)]),
    ).toEqual([]);
  }
  await page.getByLabel("Performance period").selectOption("7");
  await page.getByLabel("Compare previous period").check();
  const metrics = page
    .locator("summary")
    .filter({ hasText: "Inspection completion" });
  await expect(metrics).toContainText("75%");
  await expect(metrics).toContainText("Previous · 25%");
  await metrics.click();
  await expect(page.getByText("3 of 4", { exact: true })).toBeVisible();
  await expect(
    page.locator("summary").filter({ hasText: "Capacity · Now" }),
  ).not.toContainText("Previous");
  await expect(
    page.locator("summary").filter({ hasText: "Satisfaction" }),
  ).toContainText("Unavailable");
  await page.evaluate(() => window.scrollTo(0, 0));
  await shot("comparison");
  for (const [name, extra] of [
    ["Ife Okoro", { assignee_id: "01901234-abcd-7000-8000-0123456789ab" }],
    ["Unassigned", { assigned: "unassigned" }],
  ] as const) {
    const workloadRequest = page.waitForRequest(
      (r) =>
        r.url().endsWith("/session/P074") &&
        r.postDataJSON().query.open === "only",
    );
    await page.locator(".bars button").filter({ hasText: name }).click();
    expect((await workloadRequest).postDataJSON().query).toMatchObject({
      ...extra,
      open: "only",
      offset: 0,
    });
    await page.getByRole("button", { name: "Home", exact: true }).click();
  }
  await page.getByLabel("Starting date").fill("2032-05-10");
  await page.getByLabel("Schedule view").selectOption("Week");
  await expect(
    page.getByRole("button", { name: /19 scheduled$/ }),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: /2 scheduled$/ }),
  ).toBeVisible();
  const nextVisits = page.waitForRequest(
    (r) =>
      r.url().endsWith("/session/P056") &&
      !!r.postDataJSON().query.calendar_after,
  );
  await page.getByRole("button", { name: "Later visits" }).click();
  expect((await nextVisits).postDataJSON().query).toMatchObject({
    calendar_limit: 20,
    calendar_after: "days|cursor",
  });
  await expect(page.getByText("Last scheduled visit")).toBeVisible();
  await expect(page.getByText("Page 2 · 21 scheduled")).toBeVisible();
  await page.getByRole("button", { name: /2 scheduled$/ }).click();
  await expect(page.getByLabel("Starting date")).toHaveValue("2032-05-11");
  await expect(page.getByText("Page 1 · 21 scheduled")).toBeVisible();
  await page.getByLabel("Starting date").fill("");
  await page.getByLabel("Schedule view").selectOption("Agenda");
  await page.getByLabel("Task activity period").selectOption("7");
  const slider = page.getByRole("slider", {
    name: "Explore daily task counts",
  });
  await slider.press("ArrowLeft");
  const point = dashboard.activity[58];
  await expect(slider).toHaveAttribute(
    "aria-valuetext",
    new RegExp(point.created + " created, " + point.completed + " completed"),
  );
  await page.getByText("Daily counts and definitions").click();
  const activityRequest = page.waitForRequest(
    (r) =>
      r.url().endsWith("/session/P074") &&
      r.postDataJSON().query.activity === "COMPLETED",
  );
  await page
    .getByRole("button", {
      name: "Completed on " + point.day + ": " + point.completed,
    })
    .click();
  expect((await activityRequest).postDataJSON().query.activity_day).toBe(
    point.day,
  );
  await expect(
    page.getByRole("heading", { name: "Completed on " + point.day + " UTC" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Home", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Task activity" }),
  ).toBeVisible();
  await page.getByText(tasks[0].title).click();
  await expect(page.getByText("Start work")).toBeVisible();
  await shot("task");
  await page.getByText("Start work").click();
  if (browserName === "chromium") {
    await page.context().grantPermissions(["geolocation"]);
    await page
      .context()
      .setGeolocation({ latitude: 6.45, longitude: 3.39, accuracy: 50 });
    await page.getByText("Use my location once").click();
    await expect(page.getByText(/Location ready/)).toBeVisible();
    await page.getByText("Remove location").click();
    await expect(page.getByText(/Location ready/)).toHaveCount(0);
    await page.getByText("Use my location once").click();
    await expect(page.getByText(/Location ready/)).toBeVisible();
  }
  const opened = page.waitForRequest((r) => r.url().endsWith("/session/P081"));
  await page.getByRole("button", { name: /^Open inspection/ }).click();
  expect((await opened).postDataJSON().body).toEqual(
    browserName === "chromium"
      ? { location_consented: true, latitude: 6.45, longitude: 3.39 }
      : { location_consented: false },
  );
  await expect(page.getByText(/Roof condition/)).toBeVisible();
  await page.getByText("Save for offline use").click();
  const local = page.getByRole("region", { name: "Offline visits" });
  await local.getByText(/Saved locally/).click();
  await page.context().setOffline(true);
  await local.getByLabel("Offline finding").selectOption("OBSERVATION");
  await local.getByLabel("Field notes").fill("Check loose flashing");
  await local.getByText("Queue observation").click();
  await expect(local.getByText(/Awaiting upload/)).toBeVisible();
  expect(offlineKeys).toEqual([]);
  await page.context().setOffline(false);
  await expect.poll(() => offlineKeys.length).toBe(1);
  await local.getByText("Sync pending work").click();
  await expect(local.getByText(/Requires reconciliation/)).toBeVisible();
  expect(offlineKeys).toEqual([offlineKeys[0], offlineKeys[0]]);
  await expect(local.getByText(/Requires reconciliation.*\(1\)/)).toBeVisible();
  page.once("dialog", (d) => d.dismiss());
  await local.getByText("Remove local copy").click();
  await expect(local.getByText(/Requires reconciliation.*\(1\)/)).toBeVisible();
  page.once("dialog", (d) => d.accept());
  await local.getByText("Remove local copy").click();
  await expect(local).toHaveCount(0);
  await page.getByText("Save for offline use").click();
  await local.getByText(/Saved locally/).click();
  await page.context().setOffline(true);
  await local.getByLabel(/Visit photo/).setInputFiles({
    name: "visit.png",
    mimeType: "image/png",
    buffer: Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]),
  });
  await local
    .getByLabel("Photo taken at")
    .fill(
      new Date(Date.now() - 60000 - new Date().getTimezoneOffset() * 60000)
        .toISOString()
        .slice(0, 16),
    );
  await local.getByText("Queue photo").click();
  await expect(local.getByText(/Awaiting upload/)).toBeVisible();
  denyAssignment = true;
  try {
    await page.context().setOffline(false);
    await expect(
      local.getByText(/Visit unavailable.*Requires reconciliation/),
    ).toBeVisible();
    await expect(local.getByLabel(/Visit photo/)).toHaveCount(0);
    expect(offlineKeys).toHaveLength(2);
    await expect(
      page.getByText(/have access in this workspace/).first(),
    ).toBeVisible();
    await expect(page.getByText(/Roof condition/)).toHaveCount(0);
  } finally {
    denyAssignment = false;
  }
  page.once("dialog", (d) => d.accept());
  await local.getByText("Remove local copy").click();
  await expect(local).toHaveCount(0);
  // A new authorised read is required after access is restored.
  await page.getByRole("button", { name: "Refresh", exact: true }).click();
  await page.getByText(/Roof condition/).click();
  await expect(
    page.getByRole("button", { name: "Finish inspection" }),
  ).toHaveCount(0);
  await page.getByRole("combobox", { name: "Result" }).selectOption("FAIL");
  await page
    .getByLabel("Severity (required for failures)")
    .selectOption("HIGH");
  await page.getByLabel("Notes", { exact: true }).fill("Blocked gutter");
  await shot("checklist");
  await page.getByText("Save observation").click();
  await expect(
    page.getByText("1 of 1 recorded", { exact: false }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Finish inspection" }).click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Confirm" })
    .click();
  await expect(
    page.getByRole("button", { name: "Submit for review" }),
  ).toBeVisible();
  await shot("inspection");
  await page.getByRole("button", { name: "Work", exact: true }).click();
  await page.getByText("Manage checklists", { exact: true }).click();
  await page.locator("summary").filter({ hasText: "Walkthrough" }).click();
  const original = template.version_id;
  await page.getByRole("button", { name: "Add a question" }).last().click();
  await page.getByLabel("What should be checked?").last().fill("Roof drainage");
  await page.getByRole("button", { name: "Publish new version" }).click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Confirm" })
    .click();
  await expect(page.getByText("Walkthrough · v1")).toHaveCount(0);
  expect(basedOn).toBe(original);
  expect(template.items).toHaveLength(2);

  await page.getByRole("button", { name: "Appointments", exact: true }).click();
  await page
    .getByText("Owner · " + agreement.id.slice(-8).toUpperCase())
    .click();
  await expect(page.getByText("Lettings support")).toBeVisible();
  await expect(page.getByText(/Total NGN.2,500.99/)).toBeVisible();
  await expect(
    page.locator("p:visible").filter({
      hasText: /2 × NGN\s*1,000\.00 \+ NGN\s*500\.00 = NGN\s*2,500\.00/,
    }),
  ).toHaveCount(1);
  const accept = page.getByRole("button", { name: "Accept agreement" });
  await shot("agreement");
  await accept.click();
  await expect(page.getByRole("alert")).toContainText("confirmation box");
  expect(signed).toBe("");
  await page.getByRole("checkbox").check();
  await accept.click();
  await page.getByRole("dialog").getByText("Go back").click();
  await expect(page.getByRole("alert")).toContainText("confirmation box");
  expect(signed).toBe("");
  await accept.click();
  await page.getByRole("dialog").getByText("Confirm", { exact: true }).click();
  await expect(page.getByText("Signed", { exact: true })).toBeVisible();
  expect(signed).toBe(agreement.digest);
  expect(acceptKey).not.toBe("");
  await page.getByRole("button", { name: "Portfolio", exact: true }).click();
  await page.getByRole("button", { name: "Owner mandates" }).click();
  await page.getByText("Residential manager", { exact: true }).click();
  await expect(page.getByText(/Spending limit/)).toBeVisible();
  await page.getByRole("button", { name: "Accept mandate" }).click();
  await page.getByRole("dialog").getByText("Confirm", { exact: true }).click();
  await page.getByRole("button", { name: "Owner mandates" }).click();
  await page.getByText("Residential manager", { exact: true }).click();
  await expect(page.getByText(/Your response · Accepted/)).toBeVisible();
  expect(answered).toBe(11);
  await expect(
    page.getByRole("button", { name: "Accept mandate" }),
  ).toHaveCount(0);
  await page.getByRole("button", { name: "Owner mandates" }).click();
  await page
    .getByText("Property · " + property.slice(-8).toUpperCase())
    .click();
  await page.getByRole("button", { name: "Key custody" }).click();
  await expect(page.getByText("Reception card", { exact: true })).toBeVisible();
  await expect(page.getByText("Other apartment", { exact: true })).toHaveCount(
    0,
  );
  const back = page
    .locator("details")
    .filter({
      has: page.locator("summary").filter({ hasText: "Return to owner" }),
    })
    .last();
  await back.locator("summary").click();
  await back.getByLabel("Details").fill("Handed back at reception");
  await back.getByRole("button", { name: "Record return" }).click();
  await page.getByRole("dialog").getByText("Confirm", { exact: true }).click();
  await page.getByRole("button", { name: "Key custody" }).click();
  await expect(page.getByText("Returned", { exact: true })).toBeVisible();
  expect(returned).toBe(7);
  await expect(
    page.locator("summary").filter({ hasText: "Return to owner" }),
  ).toHaveCount(0);
  await page.getByText("CF Meet conversations", { exact: true }).click();
  await expect(
    page.getByText("Gate inspection", { exact: true }),
  ).toBeVisible();
  await expect(page.getByText("Private meeting", { exact: true })).toHaveCount(
    0,
  );
  await page.getByRole("button", { name: "Older conversations" }).click();
  await page.getByRole("button", { name: "Newer conversations" }).click();
  await page.getByRole("button", { name: "Older conversations" }).click();
  await page.getByText("Roof repairs", { exact: true }).click();
  await expect(page.getByText(/Joining is unavailable/)).toBeVisible();
  await expect(page.getByRole("button", { name: "Join" })).toHaveCount(0);
  await expect(page.getByText(/Manager · /).last()).toBeVisible();
  await page.getByText("CF Meet conversations", { exact: true }).click();
  const professional = page.locator(".professionals");
  await professional.getByRole("button", { name: "Find a service" }).click();
  await professional.getByText("Condition survey").click();
  await professional.getByLabel("Purpose").fill("Lease condition survey");
  await professional
    .getByLabel("Scope of work")
    .fill("Inspect water damage and document repairs");
  const ask = async () => {
    await professional.getByRole("button", { name: "Request a quote" }).click();
    await professional
      .getByRole("dialog")
      .getByRole("button", { name: "Confirm", exact: true })
      .click();
  };
  offer.published_version++;
  await ask();
  await expect(professional.getByRole("alert")).toContainText("record changed");
  expect(professionalBody).toBeUndefined();
  await professional.getByText("Back to find a service").click();
  await professional.getByText("Condition survey").click();
  await professional.getByLabel("Purpose").fill("Lease condition survey");
  await professional
    .getByLabel("Scope of work")
    .fill("Inspect water damage and document repairs");
  await ask();
  await expect(professional.getByText("Lease condition survey")).toBeVisible();
  expect(professionalBody?.offering_id).toBe(offer.id);
  for (const key of [
    "property_ref",
    "authority_reference",
    "origin_id",
    "party_role",
  ])
    expect(professionalBody).not.toHaveProperty(key);
  await shot("professional");
  await professional.getByRole("button", { name: "Engagements" }).click();
  await professional.getByText("Building inspection").click();
  await professional.getByLabel("Engagement details").selectOption("Data room");
  await professional.locator('input[type="file"]').setInputFiles({
    name: "survey.pdf",
    mimeType: "application/pdf",
    buffer: Buffer.from("%PDF-1.6 test file"),
  });
  await professional
    .getByLabel("Where did the document come from?")
    .fill("Owner's surveyor");
  const attachedDocument = page.waitForResponse((r) =>
    r.url().endsWith("/session/P197"),
  );
  await professional.getByRole("button", { name: "Attach document" }).click();
  await professional
    .getByRole("dialog")
    .getByRole("button", { name: "Confirm", exact: true })
    .click();
  expect((await attachedDocument).ok()).toBe(true);
  await expect(
    professional.getByText("Provided", { exact: true }),
  ).toBeVisible();
  expect(attached).toBe(true);
  expect(uploadSize).toBe(18);
  await professional.getByLabel("Purpose of access").fill("Review survey");
  const blocked = page.waitForResponse((r) =>
    r.url().endsWith("/session/P196"),
  );
  await professional.getByRole("button", { name: "Download securely" }).click();
  expect((await blocked).status()).toBe(502);
  await expect(professional.getByRole("alert")).toBeVisible();
  await professional
    .getByRole("button", { name: "Requests", exact: true })
    .click();
  await page
    .getByRole("button", { name: "Professional visits", exact: true })
    .click();
  await expect(
    page.getByText(/Current grant.*Survey.*2099-03-01/),
  ).toBeVisible();
  await expect(
    page.locator("summary").filter({ hasText: "Revoke document access" }),
  ).toHaveCount(1);
  await expect(
    page.locator("summary").filter({ hasText: "Grant document access" }),
  ).toHaveCount(0);
  await page
    .locator("summary")
    .filter({ hasText: "Replace document access" })
    .click();
  await page.getByLabel("Days of access").fill("5");
  await page.getByLabel("Share only this category").selectOption("TITLE");
  await page
    .getByRole("button", { name: "Replace document access", exact: true })
    .last()
    .click();
  await page.getByRole("dialog").getByText("Go back").click();
  expect(commands).toBe(0);
  await page.getByRole("button", { name: "Maintenance", exact: true }).click();
  await page.getByRole("button", { name: "Next page", exact: true }).click();
  await expect(
    page.getByText("Restore damaged floor", { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Next page", exact: true }),
  ).toBeDisabled();
  await page
    .getByRole("button", { name: "Previous page", exact: true })
    .click();
  await expect(page.getByText("Repair valve", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Compare quotes" }).click();
  await expect(
    page.locator("summary").filter({ hasText: "Approve quote from" }),
  ).toHaveCount(1);
  const grant = page.locator("summary").filter({ hasText: "Assign work to" });
  await expect(grant).toHaveCount(1);
  await expect(grant).toContainText("Pipe Pros");
  await grant.click();
  await grant.locator("..").getByLabel("Reason").fill("Emergency water damage");
  await page
    .getByRole("button", { name: /Assign work to Pipe Pros/ })
    .last()
    .click();
  await page.getByRole("dialog").getByText("Go back").click();
  expect(commands).toBe(0);
  await page
    .getByRole("button", { name: "Temporary access", exact: true })
    .click();
  await page
    .locator("summary")
    .filter({ hasText: "Ask the owner for access" })
    .click();
  await page.getByLabel("Access device").selectOption({ index: 1 });
  await page.getByLabel("Visit or occupancy").selectOption({ index: 1 });
  await page.getByLabel("Access starts").fill("2099-04-04T10:00");
  await page.getByLabel("Access ends").fill("2099-05-04T11:00");
  await page
    .getByRole("button", { name: "Ask the owner for access", exact: true })
    .last()
    .click();
  await page.getByRole("dialog").getByText("Confirm", { exact: true }).click();
  await expect(page.getByText(/Choose a window that fits/)).toBeVisible();
  expect(commands).toBe(0);
  await page
    .getByRole("button", { name: "Review access", exact: true })
    .click();
  await expect(
    page.getByLabel("Reason for revocation").first().locator("option"),
  ).toHaveCount(3);
  await expect(
    page.getByLabel("Reason for revocation").last().locator("option"),
  ).toHaveCount(4);
  await page
    .getByRole("button", { name: "Insurance claims", exact: true })
    .click();
  await page.locator("summary").filter({ hasText: "Record a claim" }).click();
  await expect(page.getByLabel("Amount claimed in NGN")).toBeVisible();
  await expect(page.getByLabel(/Incident evidence/)).toHaveAttribute(
    "required",
    "",
  );
  await page.getByRole("button", { name: "Buyer offers", exact: true }).click();
  await expect(page.getByText(/2 conditions/)).toBeVisible();
  await page
    .locator("summary")
    .filter({ hasText: "Recommend a counteroffer" })
    .click();
  await page.getByLabel("Counteroffer in NGN").fill("950000.00");
  await page
    .locator("details[open]")
    .filter({ hasText: "Counteroffer in NGN" })
    .last()
    .getByLabel("Summary for the owner")
    .fill("Consider the revised price");
  await page
    .locator("details[open]")
    .filter({ hasText: "Counteroffer in NGN" })
    .last()
    .getByRole("button", { name: "Request approval", exact: true })
    .click();
  await page.getByRole("dialog").getByText("Go back").click();
  await page.getByRole("button", { name: "Sales", exact: true }).click();
  await expect(
    page.locator("summary").filter({ hasText: "Recommend contracting" }),
  ).toHaveCount(1);
  await expect(
    page.locator("summary").filter({ hasText: "Recommend final handover" }),
  ).toHaveCount(0);
  expect(commands).toBe(0);
  await page.route(
    "**/session/P040",
    (route) =>
      route.fulfill({
        status: 429,
        headers: { "retry-after": "3" },
        json: { error: { code: "RATE_LIMITED" } },
      }),
    { times: 1 },
  );
  const identity = page
    .locator("summary")
    .filter({ hasText: "Confirm your identity for sensitive changes" })
    .first();
  await identity.click();
  const requestCode = page
    .getByRole("button", { name: "Request a security code", exact: true })
    .first();
  await requestCode.click();
  await expect(page.getByText(/Too many attempts. Try again at/)).toBeVisible();
  await expect(requestCode).toBeDisabled();
  await expect(requestCode).toBeEnabled({ timeout: 8000 });
  await identity.click();
  await page.getByRole("button", { name: "Viewings", exact: true }).click();
  await page.locator("summary").filter({ hasText: "Cancel viewing" }).click();
  await page
    .getByLabel("Reason for cancellation")
    .selectOption("OWNER_UNAVAILABLE");
  await page.locator("summary").filter({ hasText: "Reschedule visit" }).click();
  await page.getByLabel("New local start").fill("2099-04-04T10:00");
  await page
    .getByRole("button", { name: "Reschedule visit", exact: true })
    .click();
  await page.getByRole("dialog").getByText("Go back").click();
  expect(commands).toBe(0);
  await page.getByRole("button", { name: "Reservations", exact: true }).click();
  await expect(page.getByText(/Arrival 2026-03-15/)).toBeVisible();
  await expect(
    page.locator("summary").filter({ hasText: "Check guest in" }),
  ).toBeVisible();
  await expect(
    page.locator("summary").filter({ hasText: "Check guest out" }),
  ).toHaveCount(0);
  await page
    .locator("summary")
    .filter({ hasText: "Cancel reservation" })
    .click();
  await page
    .getByLabel("Reason for cancellation")
    .selectOption("SAFETY_CONCERN");
  await expect(page.getByText(/Cancellation releases/)).toBeVisible();
  await page.getByRole("button", { name: "Commercial", exact: true }).click();
  await expect(page.getByText("Office, Retail", { exact: true })).toBeVisible();
  await expect(
    page.getByText("Fit-out allowed", { exact: true }).locator(".."),
  ).toContainText("No");
  await expect(
    page.getByText("Service charges paid by", { exact: true }).locator(".."),
  ).toContainText("Shared");
  await expect(
    page.getByText("Inspect the fire doors", { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByText("Tenant · First due 2027-03-01 · Every 6 months", {
      exact: true,
    }),
  ).toBeVisible();
  await expect(
    page.getByText("Negotiation round", { exact: true }).locator(".."),
  ).toContainText("3");
  await page
    .getByRole("button", { name: "Service charges", exact: true })
    .click();
  await page
    .locator("summary")
    .filter({ hasText: "Request a billed item" })
    .click();
  await page.getByLabel("Budget category").selectOption("SECURITY");
  await page.getByLabel("Billed amount").fill("112.34");
  await page.getByLabel("Charge description").fill("Security invoice");
  await page.getByLabel("Date incurred").fill("2027-02-01");
  await page
    .getByLabel("Summary for the owner")
    .fill("Review security for February");
  await page
    .getByRole("button", { name: "Request approval", exact: true })
    .click();
  await page.getByRole("dialog").getByText("Go back").click();
  expect(commands).toBe(0);
  await page.getByRole("button", { name: "Tenancies", exact: true }).click();
  await page
    .locator("summary")
    .getByText("Propose renewal", { exact: true })
    .or(page.locator("summary").filter({ hasText: "Propose renewal" }))
    .first()
    .click();
  await page.getByLabel("Rent per payment cycle").fill("95400.01");
  await page.getByLabel("Length in months").fill("12");
  await page
    .getByLabel("Terms and reasons")
    .fill("Annual lease renewal with repairs included");
  await page
    .getByLabel("Summary for the owner")
    .fill("Please review the annual renewal");
  await page
    .getByRole("button", { name: "Request approval", exact: true })
    .click();
  await page.getByRole("dialog").getByText("Confirm", { exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Approved terms" }),
  ).toBeVisible();
  expect(renewal).toMatchObject({
    action: "TENANCY_RENEW",
    mandate_id: mandate,
    mandate_source: "OWNER",
    amount_minor: 9540001,
    currency: "NGN",
    payload: { tenancy_id: rental, rent_minor: 9540001, term_months: 12 },
  });
  await page.getByRole("button", { name: "Submit approved action" }).click();
  await page.keyboard.press("Escape");
  expect(commands).toBe(0);
  await shot("renewal");
  await page.getByRole("button", { name: "Tenancies", exact: true }).click();
  const materials = page.getByRole("button", {
    name: "Materials",
    exact: true,
  });
  await materials.click();
  await page.getByLabel("Region code", { exact: true }).fill("NG-LA");
  await page.getByRole("button", { name: "Search materials" }).click();
  await page.getByRole("button", { name: "More offers" }).click();
  await expect(
    page.getByRole("button", { name: "Previous offers" }),
  ).toBeVisible();
  await expect(page.getByText("Drain pump", { exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "Previous offers" }).click();
  await page.locator("summary").filter({ hasText: "Request purchase" }).click();
  await page.getByLabel("Quantity", { exact: true }).fill("2");
  await page.getByLabel("Tax quoted by supplier in NGN").fill("54.23");
  await page
    .getByLabel("Approval and dispatch deadline")
    .fill(new Date(Date.now() + 172800000).toISOString().slice(0, 16));
  await page
    .getByLabel("Summary for the owner")
    .fill("Pump replacement for drainage");
  const supplied = page.waitForResponse(
    (r) =>
      r.url().endsWith("/session/P020") &&
      r.request().postDataJSON().path.approval_request_id === supplyApproval,
  );
  await page
    .getByRole("button", { name: "Request approval", exact: true })
    .click();
  await page.getByRole("dialog").getByText("Confirm", { exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Approved terms" }),
  ).toBeVisible();
  expect((await supplied).ok()).toBe(true);
  expect(renewal).toMatchObject({
    action: "SUPPLY_PURCHASE",
    amount_minor: 176323,
    currency: "NGN",
    payload: {
      listing_id: pumpId,
      listing_version: 3,
      source_version: 8,
      variant_id: sku,
      quantity: "2",
      goods_tax_minor: 5423,
    },
  });
  expect(commands).toBe(0);
  await materials.click();
  await page
    .locator("summary")
    .getByText("Request maintenance")
    .or(page.locator("summary").filter({ hasText: "Request maintenance" }))
    .first()
    .click();
  await page.getByLabel("Issue", { exact: true }).fill("Kitchen leak");
  await page.getByLabel("Describe the problem").fill("Water under sink");
  const submitRequest = async () => {
    await page
      .getByRole("button", { name: "Request maintenance", exact: true })
      .click();
    await page
      .getByRole("dialog")
      .getByText("Confirm", { exact: true })
      .click();
  };
  await submitRequest();
  await expect(page.getByRole("alert")).toBeVisible();
  expect(commands).toBe(1);
  await submitRequest();
  await expect(page.getByText(/Do not send it again/)).toBeVisible();
  expect(commands).toBe(1);
  await shot("pending");
  receipt.state = "COMMITTED";
  await page.getByText("Check progress").click();
  await expect(page.getByText("Committed", { exact: true })).toBeVisible();
  await page.getByText("Return to inbox").click();
  const updates = page.locator('[data-guide="P146"]');
  await updates.getByText(/Report due · Queued/).click();
  await expect(updates.getByText("Paused during quiet hours.")).toBeVisible();
  await updates.getByText("Older emails").click();
  await updates.getByText(/Management authority changed/).click();
  await expect(
    updates.getByText("Email is off in your preferences."),
  ).toBeVisible();
  await page
    .getByRole("combobox", { name: "Delivery status", exact: true })
    .selectOption("FAILED");
  await updates.getByText(/Report due · Failed/).click();
  await expect(
    updates.getByText("The email service reported a delivery failure."),
  ).toBeVisible();
  await expect(updates.getByText("Older emails")).toHaveCount(0);
  await page.getByLabel("Action status").selectOption("UNCERTAIN");
  await page.getByText("No matching actions in this workspace.").waitFor();
  await page.getByRole("button", { name: "Older actions" }).click();
  await expect(page.getByText("Listing pause", { exact: true })).toBeVisible();
  await expect(
    page.getByText("Checking outcome", { exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Newer actions" }).click();
  await expect(
    page.getByText("No matching actions in this workspace."),
  ).toBeVisible();
  await page.getByRole("button", { name: "Reports", exact: true }).click();
  await page.getByLabel("Filter by property").selectOption(mandate);
  await page.getByLabel("Period start").fill("2026-03-01T10:00");
  await page.getByLabel("Period end").fill("2026-03-31T10:00");
  await page.getByRole("button", { name: "Generate draft" }).click();
  await expect(page.getByText("Inspection · Completed")).toBeVisible();
  await page.getByRole("button", { name: "Regenerate snapshot" }).click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Confirm", exact: true })
    .click();
  await expect(page.getByText("Current version")).toBeVisible();
  await page.getByLabel(/I have reviewed this version/).check();
  await page.getByRole("button", { name: "Submit report" }).click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Confirm", exact: true })
    .click();
  await page
    .getByLabel("Comment", { exact: true })
    .fill("Inspection follow-up");
  await page.getByRole("button", { name: "Post reply" }).click();
  await expect(
    page.getByText("Inspection follow-up", { exact: true }),
  ).toBeVisible();
  expect(report.version).toBe(3);
  await shot("report");
  await page.getByText("Download PDF", { exact: true }).click();
  await expect(page.getByRole("alert")).toContainText("being prepared");
  await page.getByText("Download PDF", { exact: true }).click();
  await expect(page.getByRole("alert")).toContainText("could not be prepared");
  await expect(
    page.getByText("Report reference · " + report.id, { exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Finance", exact: true }).click();
  await page.getByRole("button", { name: "Older fees" }).click();
  await expect(page.getByText(/Proration charge · Due/)).toBeVisible();
  await page.getByRole("button", { name: "Newer fees" }).click();
  await page.getByRole("button", { name: "Payouts", exact: true }).click();
  await page.getByRole("button", { name: "Older payouts" }).click();
  await expect(page.getByText("Paid", { exact: true })).toBeVisible();
  await expect(
    page.getByText(/Payment confirmed by the payment service/),
  ).toBeVisible();
  await expect(
    page.getByText(/Do not submit again. Reference review-transfer/),
  ).toBeVisible();
  await expect(
    page.getByText(/Payment reversed.*Reference reversal/),
  ).toBeVisible();
  await page.getByRole("button", { name: "Newer payouts" }).click();
  await page.getByRole("button", { name: "Fees", exact: true }).click();
  await page.getByText(/Management · Due/).click();
  const requestPayout = async () => {
    await page
      .getByRole("button", { name: /Request payout of .*650[.]00/ })
      .click();
    await page
      .getByRole("dialog")
      .getByText("Confirm", { exact: true })
      .click();
  };
  await requestPayout();
  await expect(page.getByRole("alert")).toBeVisible();
  expect(keys.length).toBe(1);
  await requestPayout();
  await expect(
    page.getByText("Pending approval", { exact: true }),
  ).toBeVisible();
  expect(keys.length).toBe(2);
  expect(keys[0]).toBe(keys[1]);
  expect(keys[0]).not.toBe("undefined");
  expect(payoutBody).toMatchObject({
    expected_line_id: fee.collection.line_id,
    expected_currency: "NGN",
    expected_amount_minor: 65000,
    expected_payout_account_id: destination,
  });
  await shot("finance");
  await page.getByRole("button", { name: "Home", exact: true }).click();
  await page.getByText("Customise dashboard", { exact: true }).click();
  await page.getByLabel("Move Mandate health up").click();
  await page.getByLabel("Display density").selectOption("COMPACT");
  await page.getByLabel("Open work by assignee", { exact: true }).uncheck();
  const unchanged: string[] = [];
  const onDashboardRead = (r: { url(): string }) => {
    if (/\/session\/P0(56|68)$/.test(r.url())) unchanged.push(r.url());
  };
  page.on("request", onDashboardRead);
  await page.getByText("Save dashboard", { exact: true }).click();
  await expect(
    page.getByText("Dashboard saved for this workspace."),
  ).toBeVisible();
  await expect(page.locator(".grid.dense section h2").first()).toHaveText(
    "Mandate health",
  );
  page.off("request", onDashboardRead);
  expect(unchanged).toEqual([]);
  await page.reload();
  await expect(page.locator(".grid.dense section h2").first()).toHaveText(
    "Mandate health",
  );
  await expect(
    page.getByRole("heading", { name: "Open work by assignee" }),
  ).toHaveCount(0);
  await shot("custom-dashboard");
  const sibling = await page.context().newPage();
  await sibling.goto("/manager/home");
  await expect(
    sibling.getByText("Customise dashboard", { exact: true }),
  ).toBeVisible();
  await page.bringToFront();
  await expect(
    page.getByText("Customise dashboard", { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "Net earnings" }),
  ).toBeVisible();
  await page.context().setOffline(true);
  await page.getByText("Sign out", { exact: true }).click();
  for (const tab of [page, sibling]) {
    await expect(tab.getByText(/Workspace locked/)).toBeVisible();
    await expect(
      tab.getByText("Customise dashboard", { exact: true }),
    ).toHaveCount(0);
  }
  const ended = page
    .context()
    .waitForEvent("response", (r) => r.url().endsWith("/session/P032"));
  await page.context().setOffline(false);
  expect((await ended).ok()).toBe(true);
  await expect(sibling.getByText("Welcome back")).toBeVisible();
  await sibling.close();
  await page.reload();
  await expect(page.getByText("Welcome back")).toBeVisible();
  expect(errors).toEqual([]);
});

test("searches all visible property references and paginates large portfolios", async ({
  page,
  browserName,
  browser,
}) => {
  const measure = browserName === "chromium" && process.env.PM_MEASURE === "1";
  const samples: Record<string, number | string>[] = [];
  const observed: Record<string, number> = {};
  if (measure) {
    const lib = readFileSync(
      "node_modules/web-vitals/dist/web-vitals.iife.js",
      "utf8",
    );
    await page.addInitScript({
      content:
        lib +
        "\n" +
        `
      for(const name of ["LCP","INP","CLS"]) webVitals["on"+name](metric=>{
        console.debug("PM_METRIC "+metric.name+" "+metric.value)
      },{reportAllChanges:true});
    `,
    });
    page.on("console", (msg) => {
      const [tag, name, value] = msg.text().split(" ");
      if (tag === "PM_METRIC") observed[name] = Number(value);
    });
  }
  guide = { ...guide, status: "DEFERRED" };
  await page.setViewportSize({ width: 1366, height: 900 });
  await page.goto("/manager/home");
  await page.getByLabel("Email or verified phone").fill(account.email);
  await page.getByText("Send code").click();
  await page.getByLabel("Verification code").fill("123456");
  await page.getByText("Verify code").click();
  await expect(page.getByRole("heading", { name: "Today, Ada" })).toBeVisible();
  for (const size of [100, 1000]) {
    volume = size;
    for (let i = 0; i < (measure ? 5 : 1); i++) {
      await page.goto("about:blank");
      for (const key in observed) delete observed[key];
      const start = Date.now();
      await page.goto("/manager/portfolio");
      await expect(
        page.getByText(size + " mandates · Page 1", { exact: true }),
      ).toBeVisible();
      const elapsed = Date.now() - start;
      await page
        .getByRole("button", { name: "Next page", exact: true })
        .click();
      await expect(
        page.getByText(size + " mandates · Page 2", { exact: true }),
      ).toBeVisible();
      await page
        .getByLabel("Property or mandate reference")
        .fill(String(size).padStart(12, "0"));
      await page.getByRole("button", { name: "Search", exact: true }).click();
      await expect(
        page.getByText(/1 mandate · Page 1 · Matching/),
      ).toBeVisible();
      await expect(
        page.getByRole("button", { name: "Next page", exact: true }),
      ).toHaveCount(0);
      await page.getByRole("button", { name: "Clear search" }).click();
      await expect(
        page.getByText(size + " mandates · Page 1", { exact: true }),
      ).toBeVisible();
      if (measure) {
        await page.goto("about:blank");
        await expect.poll(() => Object.keys(observed).length).toBe(3);
        samples.push({ size, run: i + 1, visibleMs: elapsed, ...observed });
        writeFileSync(
          "test-results/portfolio-metrics.json",
          JSON.stringify(
            {
              browser: browser.version(),
              viewport: page.viewportSize(),
              samples,
            },
            null,
            2,
          ) + "\n",
        );
      }
    }
  }
  volume = 0;
});

test(
  "hotel readiness and compatible assignment slots",
  { tag: "@rooms" },
  async ({ page }) => {
    const initial = commands;
    hotel = true;
    volume = 0;
    guide = { ...guide, status: "DEFERRED" };
    try {
      await page.goto("/manager/home");
      await page.getByLabel("Email or verified phone").fill(account.email);
      await page.getByText("Send code").click();
      await page.getByLabel("Verification code").fill("123456");
      await page.getByText("Verify code").click();
      await page
        .getByRole("button", { name: "Portfolio", exact: true })
        .click();
      await page
        .getByText("Property · " + property.slice(-8).toUpperCase())
        .click();
      await page
        .getByRole("button", { name: "Room status", exact: true })
        .click();
      const status = page
        .locator("summary")
        .filter({ hasText: "Change room status" });
      await expect(status).toHaveCount(1);
      await status.click();
      await page.getByLabel("New status").selectOption("INSPECTED");
      await page
        .getByLabel("Inspection or maintenance note")
        .fill("Linen checked");
      await page
        .getByRole("button", { name: "Change room status", exact: true })
        .last()
        .click();
      await page.getByRole("dialog").getByText("Go back").click();
      await page
        .getByRole("button", { name: "Reservations", exact: true })
        .click();
      await page.getByRole("button", { name: "Find a room" }).click();
      const assign = page
        .locator("summary")
        .filter({ hasText: "Assign Garden suite" });
      await assign.click();
      await expect(page.getByText(/Stale option|Occupied option/)).toHaveCount(
        0,
      );
      await assign
        .locator("..")
        .getByLabel("Reason")
        .fill("Allocate the garden suite");
      await page
        .getByRole("button", { name: /Assign Garden suite/ })
        .last()
        .click();
      await page.getByRole("dialog").getByText("Go back").click();
      await expect(
        page
          .getByText("Recommend a folio correction · Studio", { exact: true })
          .first(),
      ).toBeVisible();
      await page
        .getByRole("button", { name: "Guest requests", exact: true })
        .click();
      await expect(page.getByText("Please bring two pillows")).toBeVisible();
      const change = page
        .locator("summary")
        .filter({ hasText: "Update guest request" });
      await expect(change).toHaveCount(1);
      await change.click();
      await page.getByLabel("Next status").selectOption("RESOLVED");
      await page.getByLabel("What did you do?").fill("Delivered fresh pillows");
      await page
        .getByRole("button", { name: "Night audits", exact: true })
        .click();
      const close = page
        .locator("summary")
        .filter({ hasText: "Close validated day" });
      await expect(close).toHaveCount(1);
      await close.click();
      await expect(
        close
          .locator("..")
          .getByRole("button", { name: "Request approval", exact: true }),
      ).toBeVisible();
      await expect(page.getByText(/resolve these exceptions/)).toBeVisible();
      expect(commands).toBe(initial);
    } finally {
      hotel = false;
    }
  },
);

test("rent-only scope can read the source without access to commands", async ({
  page,
}) => {
  rentOnly = true;
  const before = commands;
  const saved = guide;
  guide = { ...guide, status: "DEFERRED" };
  try {
    await page.goto("/manager/home");
    await page.getByLabel("Email or verified phone").fill(account.email);
    await page.getByText("Send code").click();
    await page.getByLabel("Verification code").fill("123456");
    await page.getByText("Verify code").click();
    const button = (name: string) =>
      page.getByRole("button", { name, exact: true });
    await button("Portfolio").click();
    await page
      .getByText("Property · " + property.slice(-8).toUpperCase())
      .click();
    await button("Rent").click();
    await expect(button("Deposits")).toBeVisible();
    await expect(button("Tenancies")).toHaveCount(0);
    await expect(button("Maintenance")).toHaveCount(0);
    const panel = page.locator("[data-guide=P237]");
    await expect(panel.getByText("No payment update yet")).toBeVisible();
    await expect(panel.getByText(/NGN.*50.65/)).toBeVisible();
    await expect(
      panel.getByRole("button", { name: /move|charge|waive/i }),
    ).toHaveCount(0);
    expect(commands).toBe(before);
    authorityReply = "BUSINESS";
    await button("Refresh authority").click();
    await expect(
      page.getByText(/We couldn’t confirm your authority/),
    ).toBeVisible();
    await expect(button("Rent")).toHaveCount(0);
    await expect(panel).toHaveCount(0);
    authorityReply = "OWNER";
    await button("Refresh authority").click();
    await expect(button("Rent")).toBeVisible();
    expect(commands).toBe(before);
  } finally {
    authorityReply = "OWNER";
    rentOnly = false;
    guide = saved;
  }
});

test("booking feedback follows the visit and the matching supplier receipt", async ({
  page,
}) => {
  const saved = guide;
  guide = { ...guide, status: "DEFERRED" };
  reviewSent = undefined;
  try {
    await page.setViewportSize({ width: 360, height: 800 });
    await page.goto("/manager/home");
    await page.getByLabel("Email or verified phone").fill(account.email);
    await page.getByText("Send code").click();
    await page.getByLabel("Verification code").fill("123456");
    await page.getByText("Verify code").click();
    const button = (name: string) =>
      page.getByRole("button", { name, exact: true });
    await button("Portfolio").click();
    await page
      .getByText("Property · " + property.slice(-8).toUpperCase())
      .click();

    await button("Orders").click();
    const card = page.locator("[data-guide=P140]");
    const review = card.getByText("Review completed work", { exact: true });
    for (const stage of ["WRONG", "SUBMITTED", "COMPLETED"]) {
      visitStage = stage;
      await page
        .locator("[data-guide=P148]")
        .getByRole("button")
        .filter({ hasText: /Supply service/i })
        .click();
      if (stage === "WRONG")
        await expect(card.getByRole("alert")).toBeVisible();
      else
        await expect(
          card.getByText("Report an issue", { exact: true }),
        ).toBeVisible();
      if (stage === "COMPLETED") break;
      await expect(review).toHaveCount(0);
      await button("Back to orders").click();
    }
    await review.click();
    await card.getByLabel("Quality out of five").fill("4");
    await card
      .getByLabel("What happened?")
      .filter({ visible: true })
      .fill("Pipe joints are secure after the repair.");
    await card.getByRole("checkbox").check();
    await button("Submit review").click();
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Confirm", exact: true })
      .click();
    await expect(card.getByText("Pending", { exact: true })).toBeVisible();
    await expect(review).toHaveCount(0);
    await expect(card.getByText("Appeal decision")).toHaveCount(0);
    expect(reviewSent).toEqual({
      kind: "REVIEW",
      independent: true,
      version: 11,
      report_digest: "d".repeat(64),
      detail: "Pipe joints are secure after the repair.",
      dimensions: { quality: 4 },
    });
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(360);
  } finally {
    guide = saved;
    visitStage = "SUBMITTED";
    reviewSent = undefined;
  }
});

test("personal settings reject a different account and inconsistent save receipts", async ({
  page,
}) => {
  guide = { ...guide, status: "DEFERRED" };
  await page.goto("/manager/home");
  await page.getByLabel("Email or verified phone").fill(account.email);
  await page.getByText("Send code").click();
  await page.getByLabel("Verification code").fill("123456");
  await page.getByText("Verify code").click();
  await page.getByRole("button", { name: "Account", exact: true }).click();
  await page.getByText("Personal settings", { exact: true }).click();
  const field = page.getByLabel("Display name", { exact: true });
  await field.fill("Ada Field");
  const save = page.getByRole("button", {
    name: "Save personal settings",
    exact: true,
  });
  const keys = new Set<string>();
  for (const name of ["id", "version", "display_name", "timezone", "locale"]) {
    await page.route(
      "**/session/P143",
      async (route) => {
        const args = route.request().postDataJSON();
        keys.add(args.key);
        await route.fulfill({
          json: {
            data: {
              ...account,
              ...args.body,
              version: 5,
              [name]: name === "version" ? 4 : "other",
            },
          },
        });
      },
      { times: 1 },
    );
    const result = page.waitForResponse((r) =>
      r.url().endsWith("/session/P143"),
    );
    await save.click();
    await result;
    await expect(save.locator("..").getByRole("alert")).toContainText(
      name === "id" ? "access" : "record changed",
    );
    await expect(field).toHaveValue("Ada Field");
  }
  expect(keys.size).toBe(1);
  expect([...keys][0]).toBeTruthy();
});
