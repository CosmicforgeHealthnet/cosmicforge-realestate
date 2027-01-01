import { chromium, expect } from "@playwright/test";
const {
  PM_TEST_ORIGIN: origin,
  PM_TEST_OTP: delivery,
  PM_TEST_REP: rep,
  PM_TEST_STAFF: staff,
  PM_TEST_PROPERTY: property,
} = process.env;
for (const target of [origin, delivery])
  if (new URL(target).hostname !== "127.0.0.1")
    throw Error("Loopback fixture only");
const browser = await chromium.launch();
const seen = [];
let step = "sign in";
const btn = (page, name) => page.getByRole("button", { name, exact: true });
const click = (page, name) => btn(page, name).click();
async function action(page, op, name, confirm = false) {
  step = name;
  const done = page.waitForResponse((r) => r.url().endsWith("/session/" + op));
  await click(page, name);
  if (confirm)
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Confirm", exact: true })
      .click();
  const response = await done;
  expect(response.ok()).toBe(true);
}
const prior = new Map();
async function login(email, role) {
  const page = await browser.newPage({
    viewport: { width: 1366, height: 960 },
  });
  page.setDefaultTimeout(20000);
  page.on("response", (response) => {
    if (response.url().includes("/session/"))
      seen.push([response.url().split("/").pop(), response.status()]);
  });
  await page.goto(origin + "/manager/home");
  await page.getByLabel("Email or verified phone").fill(email);
  await click(page, "Send code");
  await page.getByLabel("Verification code").waitFor();
  let code = "";
  await expect
    .poll(
      async () => {
        code = await (await fetch(delivery + "/" + role)).text();
        return /^\d{6}$/.test(code);
      },
      { timeout: 60000 },
    )
    .toBe(true);
  prior.set(role, code);
  await page.getByLabel("Verification code").fill(code);
  await click(page, "Verify code");
  await action(page, "P270", "Skip tour");
  await expect(btn(page, "Skip tour")).toHaveCount(0);
  const choose = page.getByLabel("Workspace", { exact: true });
  await expect(choose.locator("option")).toHaveCount(2);
  await choose.selectOption({ index: 1 });
  await action(page, "P270", "Skip tour");
  await expect(btn(page, "Skip tour")).toHaveCount(0);
  return page;
}
const row = (page) =>
  page.getByText("Property · " + property.slice(-8).toUpperCase(), {
    exact: true,
  });
const chooseEmployee = async (select) => {
  const option = await select
    .locator("option")
    .filter({ hasText: staff })
    .getAttribute("value");
  if (!option) throw Error("employee not listed");
  await select.selectOption(option);
};
const title = "Check balcony lighting";
try {
  const lead = await login(rep, "representative");
  const inspector = await login(staff, "inspector");
  await expect(btn(inspector, "Team")).toHaveCount(0);
  await expect(btn(inspector, "Finance")).toHaveCount(0);
  step = "grant";
  await click(lead, "Team");
  await click(lead, "Property access");
  await lead.getByText("Confirm your identity for sensitive changes").click();
  await action(lead, "P040", "Request a security code");
  let nextCode = "";
  await expect
    .poll(
      async () => {
        nextCode = await (await fetch(delivery + "/representative")).text();
        return (
          /^\d{6}$/.test(nextCode) && prior.get("representative") !== nextCode
        );
      },
      { timeout: 60000 },
    )
    .toBe(true);
  await lead.getByLabel(/Code sent to/).fill(nextCode);
  await action(lead, "P041", "Verify security code");
  const section = lead
    .locator("section")
    .filter({ has: lead.getByRole("heading", { name: "Assign a property" }) })
    .last();
  await chooseEmployee(section.locator("select").first());
  await section.locator("select").nth(1).selectOption("INSPECTION_ONLY");
  await section
    .locator("summary")
    .filter({ hasText: property.slice(-8).toUpperCase() })
    .click();
  await section.getByLabel("Perform inspections").check();
  await action(lead, "P101", "Grant access", true);
  step = "checklist";
  await click(lead, "Work");
  await click(lead, "Manage checklists");
  await lead.getByText("New checklist", { exact: true }).click();
  await lead.getByLabel("Checklist name").fill("Evening check");
  await lead.getByLabel("What should be checked?").fill("Balcony light");
  await action(lead, "P115", "Create checklist", true);
  await btn(lead, "Manage checklists").waitFor();
  if (
    (await btn(lead, "Manage checklists").getAttribute("aria-expanded")) ===
    "false"
  )
    await click(lead, "Manage checklists");
  await lead.getByText("Evening check · v1", { exact: true }).click();
  await lead
    .getByLabel("What should be checked?")
    .filter({ visible: true })
    .fill("Light and timer");
  await action(lead, "P116", "Publish new version", true);
  await btn(lead, "Manage checklists").waitFor();
  if (
    (await btn(lead, "Manage checklists").getAttribute("aria-expanded")) ===
    "false"
  )
    await click(lead, "Manage checklists");
  await lead.getByText("Evening check · v2", { exact: true }).waitFor();
  step = "assigned portfolio";
  await click(inspector, "Portfolio");
  await row(inspector).waitFor();
  await click(lead, "Portfolio");
  await row(lead).click();
  await action(lead, "P168", "Refresh authority");
  step = "key receipt";
  await click(lead, "Key custody");
  const expand = async (p, name) =>
    p.locator("summary").filter({ hasText: name }).click();
  await expand(lead, "Record key received");
  const keyName = "Balcony access card";
  const label = lead.getByLabel("Key label");
  await label.fill(keyName);
  await label
    .locator("xpath=ancestor::form")
    .getByRole("combobox")
    .selectOption("ACCESS_CARD");
  await action(lead, "P121", "Record receipt", true);
  const recipient = async (note) => {
    await click(lead, "Key custody");
    await expand(lead, "Transfer custody");
    await expand(lead, staff);
    await lead
      .getByLabel("Details", { exact: true })
      .filter({ visible: true })
      .fill(note);
  };
  const draft = "Hand over the card during the morning shift";
  await recipient(draft);
  await action(lead, "P019", "Ask for transfer approval", true);
  await lead.getByText(draft, { exact: true }).click();
  await btn(lead, "Withdraw request")
    .locator("xpath=ancestor::form")
    .getByLabel("Reason")
    .fill("The visit has moved to the evening");
  await action(lead, "P021", "Withdraw request", true);
  await lead.getByText("Withdrawn", { exact: true }).first().waitFor();
  const handover = "Hand over the card for the evening inspection";
  await recipient(handover);
  await action(lead, "P019", "Ask for transfer approval", true);
  await lead.getByText(handover, { exact: true }).click();
  await btn(lead, "Check decision").waitFor();
  step = "separate owner decision";
  const outcome = await fetch(delivery + "/approve-key", {
    method: "POST",
    headers: { "X-Staff-Test": "owner" },
  });
  expect(outcome.status).toBe(204);
  await action(lead, "P020", "Check decision");
  await lead.getByRole("heading", { name: "Approved terms" }).waitFor();
  await action(lead, "P059", "Submit approved action", true);
  await lead.getByText(/Owner approval recorded/).waitFor();
  await click(lead, "Portfolio");
  await row(lead).click();
  await recipient("Card handed over at the reception desk");
  await action(lead, "P124", "Confirm physical transfer", true);
  await click(lead, "Key custody");
  await lead.getByText(keyName, { exact: true }).waitFor();
  await expect(btn(lead, "Record return")).toHaveCount(0);
  await row(inspector).click();
  await click(inspector, "Key custody");
  await inspector.getByText(keyName, { exact: true }).waitFor();
  await expand(inspector, "Return to owner");
  await inspector
    .getByLabel("Details", { exact: true })
    .filter({ visible: true })
    .fill("Card delivered to owner after site access");
  await action(inspector, "P123", "Record return", true);
  await click(inspector, "Key custody");
  await inspector.getByText("Returned", { exact: true }).waitFor();
  await click(lead, "Refresh");
  await click(lead, "Key custody");
  await lead.getByText("Returned", { exact: true }).waitFor();
  await lead.getByLabel("Task title").fill(title);
  await lead.getByLabel("Visit type").selectOption("INSPECTION");
  await lead
    .getByLabel("Inspection template")
    .selectOption({ label: "Evening check" });
  const next = new Date(Date.now() + 3600000);
  await lead
    .getByLabel("Starts in your local time")
    .fill(
      new Date(+next - next.getTimezoneOffset() * 60000)
        .toISOString()
        .slice(0, 16),
    );
  await action(lead, "P075", "Create task");
  await lead.getByText(title, { exact: true }).first().click();
  await lead.getByText("Assign work", { exact: true }).click();
  await chooseEmployee(lead.locator("select[name=member]:visible"));
  await action(lead, "P077", "Confirm assignment", true);
  step = "open workload before review";
  const getWork = async () => {
    const dashboard = lead.waitForResponse((r) =>
      r.url().endsWith("/session/P056"),
    );
    await click(lead, "Home");
    return (await (await dashboard).json()).data;
  };
  const totals = await getWork();
  step = "weekly schedule and day detail";
  const localDay = new Date(+next - next.getTimezoneOffset() * 60000)
    .toISOString()
    .slice(0, 10);
  expect(totals.calendar_days).toEqual({ [localDay]: 1 });
  expect(totals.calendar).toHaveLength(1);
  const event = totals.calendar[0];
  expect(event.title).toBe(title);
  expect(Date.parse(event.scheduled_start)).toBe(
    Math.floor(+next / 60000) * 60000,
  );
  await lead.getByLabel("Schedule view").selectOption("Week");
  const visitDay = lead.getByRole("button", { name: /1 scheduled$/ });
  await visitDay.waitFor();
  if (process.env.PM_REVIEW_DIR)
    await lead.screenshot({
      path: process.env.PM_REVIEW_DIR + "/pm-week-signed.png",
      fullPage: true,
      animations: "disabled",
    });
  const oneDay = lead.waitForResponse(
    (r) =>
      r.url().endsWith("/session/P056") &&
      Date.parse(r.request().postDataJSON().query.to) -
        Date.parse(r.request().postDataJSON().query.from) <
        26 * 3600000,
  );
  await visitDay.click();
  const dayData = (await (await oneDay).json()).data;
  expect(dayData.calendar.map((t) => t.task_id)).toEqual([event.task_id]);
  await expect(lead.getByLabel("Starting date")).toHaveValue(localDay);
  await expect(lead.getByLabel("Schedule view")).toHaveValue("Day");
  step = "open workload before review";
  const ids = Object.keys(totals.workload);
  expect(ids).toHaveLength(1);
  const assignee = ids[0];
  expect(totals.workload[assignee]).toBe(1);
  const name = totals.workload_labels[assignee];
  expect(name).toBeTruthy();
  const bar = lead.locator(".bars button").filter({ hasText: name });
  await bar.waitFor();
  if (process.env.PM_REVIEW_DIR) {
    await bar.scrollIntoViewIfNeeded();
    await lead.screenshot({
      path: process.env.PM_REVIEW_DIR + "/pm-open-work.png",
      fullPage: true,
    });
  }
  const drill = lead.waitForRequest(
    (r) =>
      r.url().endsWith("/session/P074") &&
      r.postDataJSON().query.open === "only",
  );
  await bar.click();
  expect((await drill).postDataJSON().query.assignee_id).toBe(assignee);
  await lead.getByRole("heading", { name: "Open assigned work" }).waitFor();
  await lead.getByText(title, { exact: true }).click();
  await click(inspector, "Work");
  await inspector.getByText(title, { exact: true }).first().click();
  await action(inspector, "P086", "Start work");
  await inspector
    .locator("summary")
    .filter({ hasText: "Report a blocker" })
    .click();
  await inspector
    .locator("input[name=reason]:visible")
    .fill("Waiting for the maintenance key");
  await action(inspector, "P078", "Block task");
  await action(inspector, "P088", "Resume work");
  await action(inspector, "P086", "Start work");
  await action(inspector, "P081", "Open inspection");
  step = "offline observation before supervisor action";
  await click(inspector, "Save for offline use");
  const local = inspector.getByRole("region", { name: "Offline visits" });
  await local.getByText(/Saved locally/).click();
  await inspector.context().setOffline(true);
  await local.getByLabel("Offline finding").selectOption("FAIL");
  await local
    .getByLabel("Field notes")
    .fill("Light was off before the supervisor checked the key");
  await local.getByText("Queue observation").click();
  await inspector.getByText("Choose a severity for a failed item.").waitFor();
  await local.getByLabel("Impact").selectOption("MEDIUM");
  await local.getByText("Queue observation").click();
  await expect(local.getByText(/Awaiting upload/)).toBeVisible();
  await click(lead, "Refresh");
  await lead.locator("summary").filter({ hasText: "Report a blocker" }).click();
  await lead
    .locator("input[name=reason]:visible")
    .fill("Need a replacement switch");
  await action(lead, "P078", "Block task");
  step = "reconnect against a changed version";
  const synced = inspector.waitForResponse((r) =>
    r.url().endsWith("/session/P147"),
  );
  await inspector.context().setOffline(false);
  const receipts = (await (await synced).json()).data.receipts;
  expect(receipts).toHaveLength(1);
  const receipt = receipts[0];
  expect(receipt.outcome).toBe("RECONCILIATION_REQUIRED");
  expect(receipt.reason_code).toBe("VERSION_STALE");
  expect(receipt.reconciliation_id).toBeTruthy();
  await expect(local.getByText(/Requires reconciliation/)).toBeVisible();
  const openIssues = async () => {
    const page = inspector.waitForResponse(
      (r) =>
        r.url().endsWith("/session/P235") &&
        !!r.request().postDataJSON().query.firm_id,
    );
    await click(inspector, "Inbox");
    return (await (await page).json()).data.items;
  };
  step = "verify current task before discarding";
  const issues = await openIssues();
  expect(issues).toHaveLength(1);
  expect(issues[0].id).toBe(receipt.reconciliation_id);
  expect(issues[0].operation).toBe("INSPECTION_RESPONSE");
  expect(issues[0].task_id).toBe(event.task_id);
  await inspector
    .getByText("Light was off before the supervisor checked the key", {
      exact: true,
    })
    .waitFor();
  await inspector
    .getByText(/Inspection response.*Version stale/i)
    .first()
    .click();
  await inspector.getByText("Blocked", { exact: true }).first().waitFor();
  await expect(
    inspector.getByText("Light was off before the supervisor checked the key", {
      exact: true,
    }),
  ).toHaveCount(0);
  await openIssues();
  const issue = inspector
    .locator("section[data-guide=P235] article")
    .filter({ hasText: receipt.reconciliation_id })
    .first();
  await issue
    .locator("summary")
    .filter({ hasText: "Resolve synchronisation issue" })
    .click();
  await issue.getByLabel("Outcome").selectOption("DISCARDED");
  await issue
    .getByLabel("Details")
    .fill("The supervisor paused this visit. A new measurement is needed.");
  if (process.env.PM_REVIEW_DIR)
    await issue.screenshot({
      path: process.env.PM_REVIEW_DIR + "/pm-reconcile.png",
    });
  const cleared = inspector.waitForResponse((r) =>
    r.url().endsWith("/session/P235"),
  );
  await action(inspector, "P236", "Record resolution", true);
  expect((await (await cleared).json()).data.items).toHaveLength(0);
  await click(inspector, "Work");
  if (!(await local.locator("details").getAttribute("open"))) {
    if (await local.locator("details:not([open])").count())
      await local.getByText(/Requires reconciliation/).click();
  }
  inspector.once("dialog", (d) => d.accept());
  await local.getByText("Remove local copy").click();
  await expect(local).toHaveCount(0);
  await inspector.getByText(title, { exact: true }).first().click();
  await action(inspector, "P088", "Resume work");
  await action(inspector, "P086", "Start work");
  expect(seen.filter(([id]) => id === "P147")).toHaveLength(1);
  await inspector
    .locator("summary")
    .filter({ hasText: "Light and timer" })
    .click();
  await inspector
    .getByRole("combobox", { name: "Result" })
    .selectOption("PASS");
  await inspector
    .getByRole("textbox", { name: "Notes", exact: true })
    .fill("Timer turns the light on at dusk.");
  await action(inspector, "P083", "Save observation");
  await action(inspector, "P082", "Finish inspection", true);
  await action(inspector, "P087", "Submit for review", true);
  await inspector
    .getByText("Evidence submitted", { exact: true })
    .first()
    .waitFor();
  await expect(btn(inspector, "Start review")).toHaveCount(0);
  await click(lead, "Refresh");
  await action(lead, "P085", "Start review");
  await lead.locator('select[name="decision"]').selectOption("REWORK");
  await lead
    .getByLabel("Review note")
    .fill("Include the timer setting in the report");
  await action(lead, "P084", "Record decision", true);
  await click(inspector, "Refresh");
  await inspector
    .getByRole("status")
    .filter({ hasText: "Include the timer setting" })
    .waitFor();
  await inspector
    .locator("summary")
    .filter({ hasText: "Light and timer" })
    .click();
  await inspector
    .getByRole("combobox", { name: "Result" })
    .selectOption("PASS");
  step = "update observation";
  const revision = inspector.getByRole("textbox", {
    name: "Notes",
    exact: true,
  });
  await expect(revision).toHaveValue("Timer turns the light on at dusk.");
  await revision.fill("Timer turns the light on at 18:30.");
  await action(inspector, "P083", "Save observation");
  await action(inspector, "P082", "Finish inspection", true);
  await action(inspector, "P086", "Start work");
  await action(inspector, "P087", "Submit for review", true);
  await click(lead, "Refresh");
  await action(lead, "P085", "Start review");
  await lead.locator("summary").filter({ hasText: "Light and timer" }).click();
  await lead.getByText(/Timer turns the light on at 18:30/).waitFor();
  await lead.locator('select[name="decision"]').selectOption("COMPLETE");
  await lead.getByLabel("Review note").fill("Checked the submitted checklist.");
  await action(lead, "P084", "Record decision", true);
  await lead.getByText("Completed", { exact: true }).first().waitFor();
  await click(inspector, "Refresh");
  await inspector.getByText("Completed", { exact: true }).first().waitFor();
  if (process.env.PM_REVIEW_DIR)
    await lead.screenshot({
      path: process.env.PM_REVIEW_DIR + "/pm-supervision.png",
      fullPage: true,
    });
  step = "closed workload";
  const closed = await getWork();
  expect(closed.workload).toEqual({});
  expect(closed.workload_labels).toEqual({});
  await lead.getByRole("heading", { name: "Open work by assignee" }).waitFor();
  await expect(bar).toHaveCount(0);
  step = "cancel duplicate work";
  await click(lead, "Portfolio");
  await row(lead).click();
  const extra = "Optional second visit";
  await lead.getByLabel("Task title").fill(extra);
  await lead.getByLabel("Visit type").selectOption("INSPECTION");
  await lead
    .getByLabel("Inspection template")
    .selectOption({ label: "Evening check" });
  await lead
    .getByLabel("Starts in your local time")
    .fill(
      new Date(+next + 3600000 - next.getTimezoneOffset() * 60000)
        .toISOString()
        .slice(0, 16),
    );
  await action(lead, "P075", "Create task");
  await lead.getByText(extra, { exact: true }).first().click();
  await lead.locator("summary").filter({ hasText: "Cancel task" }).click();
  await lead
    .locator('textarea[name="note"]:visible')
    .last()
    .fill("Already completed on the original visit");
  await action(lead, "P079", "Confirm cancellation", true);
  await lead.getByText("Cancelled", { exact: true }).first().waitFor();
  step = "access change";
  await click(lead, "Team");
  await click(lead, "Property access");
  await inspector.getByText("Completed", { exact: true }).first().waitFor();
  const refreshed = inspector.waitForResponse(
    (r) => r.url().endsWith("/session/P144"),
    { timeout: 32000 },
  );
  await action(lead, "P248", "Revoke assignment", true);
  await refreshed;
  await expect(inspector.getByText(title, { exact: true })).toHaveCount(0, {
    timeout: 35000,
  });
  await click(inspector, "Portfolio");
  await click(inspector, "Refresh");
  await expect(row(inspector)).toHaveCount(0);
  for (const page of [lead, inspector]) await click(page, "Sign out");
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  throw new Error(
    "Firm inspection failed at " +
      step +
      " " +
      error.name +
      " " +
      error.stack?.split("staff-browser.mjs:").pop()?.split(")")[0].slice(0, 8),
  );
} finally {
  await browser.close();
}
