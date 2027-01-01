import { readFile } from "node:fs/promises";
import { chromium, expect } from "@playwright/test";
const {
  PM_TEST_ORIGIN: origin,
  PM_TEST_OTP: delivery,
  PM_TEST_EMAIL: email,
  PM_TEST_PROPERTY: property,
} = process.env;
for (const target of [origin, delivery])
  if (new URL(target).hostname !== "127.0.0.1")
    throw Error("Loopback fixture only");

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1366, height: 960 } });
page.setDefaultTimeout(30000);
const seen = [];
let step = "sign in";
page.on("response", (response) => {
  if (response.url().includes("/session/"))
    seen.push([response.url().split("/").pop(), response.status()]);
});
const button = (name) => page.getByRole("button", { name, exact: true });
const click = (name) => button(name).click();
const confirm = async (name) => {
  await click(name);
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Confirm", exact: true })
    .click();
};
async function submit(op, name, review = false) {
  step = name;
  const done = page.waitForResponse((r) => r.url().endsWith("/session/" + op));
  if (review) await confirm(name);
  else await click(name);
  const r = await done;
  if (!r.ok()) throw Error(op);
}
try {
  await page.goto(origin + "/manager/home");
  await page.getByLabel("Email or verified phone").fill(email);
  await click("Send code");
  await page.getByLabel("Verification code").waitFor();
  let code = "";
  await expect
    .poll(
      async () => {
        code = await (await fetch(delivery + "/otp")).text();
        return /^\d{6}$/.test(code);
      },
      { timeout: 45000 },
    )
    .toBe(true);
  await page.getByLabel("Verification code").fill(code);
  await click("Verify code");
  await click("Skip tour");
  await expect(button("Skip tour")).toHaveCount(0);
  const propertyRow = page.getByText(
    "Property · " + property.slice(-8).toUpperCase(),
    { exact: true },
  );
  async function visit() {
    await click("Portfolio");
    await propertyRow.click();
    await page.getByRole("heading", { name: "Manage this property" }).waitFor();
  }
  await visit();

  const interact = async (phase) => {
    step = phase;
    const r = await fetch(delivery + "/review", {
      method: "POST",
      headers: { "X-PM-Test": phase },
    });
    expect(r.status).toBe(204);
    return r.text();
  };
  async function capture(name) {
    await page.evaluate(() => window.scrollTo({ top: 0, behavior: "instant" }));
    await expect.poll(() => page.evaluate(() => scrollY)).toBe(0);
    if (process.env.PM_REVIEW_DIR)
      await page.screenshot({
        path: process.env.PM_REVIEW_DIR + "/pm-" + name + ".png",
        fullPage: true,
      });
  }

  const area = page.locator("section.professionals");
  const localClick = (name) =>
    area.getByRole("button", { name, exact: true }).click();
  const purpose = "Review the registered title";
  step = "Find a professional service";
  await localClick("Find a service");
  await area.getByText("Careful TITLE_SEARCH", { exact: true }).click();
  await area.getByLabel("Purpose").fill(purpose);
  await area
    .getByLabel("Scope of work")
    .fill("Check the registered title and identify any recorded charges");
  await area.getByLabel("Deliverables, one per line").fill("Signed report");
  await area.getByLabel("Treat as confidential").check();
  const outputs = area.getByLabel("Deliverables, one per line");
  await outputs.fill("X".repeat(201));
  expect(await outputs.evaluate((t) => t.checkValidity())).toBe(false);
  await outputs.fill("Signed report");
  await submit("P220", "Request a quote", true);
  await area.getByText(purpose, { exact: true }).waitFor();
  await interact("disclose");
  step = "professional disclosure";
  await localClick("Requests");
  await area.getByText(purpose, { exact: true }).click();
  await area.getByText("We reviewed the title for a previous owner.").waitFor();
  await area.getByText("Confirm your identity for sensitive changes").click();
  await submit("P040", "Request a security code");
  await expect
    .poll(
      async () => {
        const v = await (await fetch(delivery + "/otp")).text();
        if (!/^\d{6}$/.test(v) || v === code) return false;
        await area.getByLabel(/Code sent to/).fill(v);
        return true;
      },
      { timeout: 45000 },
    )
    .toBe(true);
  await submit("P041", "Verify security code");
  await area.getByText(/Last confirmed until/).waitFor();
  await area.getByLabel(/I have reviewed these conflicts/).check();
  await area.getByLabel("Full name", { exact: true }).fill("Ama at Coastline");
  await submit("P223", "Waive disclosed conflict", true);
  await area.getByText("Waived", { exact: true }).waitFor();
  await interact("quote");
  step = "Read the professional quote";
  await localClick("Requests");
  await area.getByText(purpose, { exact: true }).click();
  await area.getByText("The agreed work", { exact: true }).waitFor();
  await expect(area.getByText(/I searched my records/)).toBeVisible();
  await expect(area.getByRole("button", { name: "Accept quote" })).toHaveCount(
    0,
  );
  await area
    .getByLabel("Message", { exact: true })
    .fill(
      "Please confirm whether the registry search covers previous charges.",
    );
  await submit("P224", "Send message");
  await expect(
    area
      .getByText(
        "Please confirm whether the registry search covers previous charges.",
        { exact: true },
      )
      .first(),
  ).toBeVisible();
  await expect(area.getByText("Confidential request")).toBeVisible();
  await expect(area.getByText(/property principal must/)).toBeVisible();
  await expect(area.getByLabel("Message", { exact: true })).toHaveAttribute(
    "minlength",
    "2",
  );
  await area.getByText("Conversation permissions").click();
  const consent = area
    .locator("details")
    .filter({ hasText: "Conversation permissions" })
    .last();
  await consent.locator("input[name=messages]").check();
  await submit("P191", "Open conversation", true);
  await expect(consent.locator("input[name=messages]")).toBeChecked();
  await consent.locator("input[name=voice]").check();
  const check = page.waitForResponse((r) => r.url().endsWith("/session/P192"));
  await submit("P193", "Update consent");
  const readback = (await (await check).json()).data;
  if (
    !readback.consent.voice ||
    !readback.consent.messages ||
    readback.consent.video
  )
    throw Error("consent mismatch");
  await submit("P194", "Leave conversation", true);
  await expect(button("Open conversation")).toBeVisible();
  await area.getByText("Conversation permissions").click();
  await area.getByText("Scope, expenses and cancellation").click();
  await capture("professional-quote");
  await expect(
    area.getByLabel("Reason", { exact: true }).first(),
  ).toHaveAttribute("maxlength", "500");
  await area
    .getByLabel("Reason", { exact: true })
    .first()
    .fill("The property owner chose a different scope");
  await submit("P213", "Decline quote", true);
  await area.getByText("Declined", { exact: true }).first().waitFor();
  for (const [name, op] of [
    ["Visits", "P184"],
    ["Engagements", "P203"],
    ["Reports", "P214"],
    ["Complaints", "P188"],
    ["Timeline", "P226"],
  ]) {
    step = "review " + name;
    const pending = page.waitForResponse((r) =>
      r.url().endsWith("/session/" + op),
    );
    await localClick(name);
    const res = await pending;
    if (!res.ok()) throw Error(op);
    const body = (await res.json()).data;
    if (op !== "P226" && body.items?.length !== 0)
      throw Error("unexpected private work");
    if (op === "P226")
      await area.getByRole("heading", { name: "Engagement history" }).waitFor();
  }
  step = "withdraw a new request";
  await localClick("Find a service");
  await area.getByText("Careful TITLE_SEARCH", { exact: true }).click();
  await area.getByLabel("Purpose").fill("Check a second title entry");
  await area
    .getByLabel("Scope of work")
    .fill("Compare the registered charges with the second title entry");
  await area.getByLabel("Deliverables, one per line").fill("Signed report");
  await submit("P220", "Request a quote", true);
  await area.getByText("Check a second title entry", { exact: true }).waitFor();
  await area.locator("summary").filter({ hasText: "Withdraw request" }).click();
  await area
    .getByLabel("Reason", { exact: true })
    .last()
    .fill("Principal withdrew the request for a second search");
  await submit("P225", "Withdraw request", true);
  await area.getByText("Withdrawn", { exact: true }).first().waitFor();
  step = "Request a principal decision";
  await localClick("Find a service");
  await area.getByText("Careful TITLE_SEARCH", { exact: true }).click();
  const finalPurpose = "Search the final title entry";
  await area.getByLabel("Purpose").fill(finalPurpose);
  await area
    .getByLabel("Scope of work")
    .fill("Compare the registered charges with the final title entry");
  await area.getByLabel("Deliverables, one per line").fill("Signed report");
  await submit("P220", "Request a quote", true);
  await area.getByText(finalPurpose, { exact: true }).waitFor();
  await interact("appoint");
  step = "Confirm appointment without granting entry";
  await localClick("Visits");
  await area.getByText("Review title search", { exact: true }).waitFor();
  await submit("P185", "Confirm visit", true);
  await area.getByText("Confirmed", { exact: true }).waitFor();
  step = "Review signed engagement";
  await localClick("Engagements");
  await area.getByText(/^Title search$/i).click();
  await area.getByText(finalPurpose, { exact: true }).waitFor();
  await area.getByText("Expense limit", { exact: true }).waitFor();
  await capture("professional-active");
  const section = async (name, op) => {
    step = name;
    const pending = page.waitForResponse((r) =>
      r.url().endsWith("/session/" + op),
    );
    await area.getByLabel("Engagement details").selectOption(name);
    const res = await pending;
    if (!res.ok()) throw Error(op);
    return (await res.json()).data;
  };
  await section("Approvals", "P205");
  await section("Escalations", "P207");
  await section("Data room", "P208");
  const survey = Buffer.concat([
    Buffer.from("%PDF-1.6\n% Survey from the title office\n"),
    Buffer.alloc(9 * 1024 * 1024, 32),
    Buffer.from("\n%%EOF\n"),
  ]);
  await area.locator('input[type="file"]').setInputFiles({
    name: "survey.pdf",
    mimeType: "application/pdf",
    buffer: survey,
  });
  await area
    .getByLabel("Where did the document come from?")
    .fill("Signed property survey from the title office");
  await submit("P197", "Attach document", true);
  await area.getByText("Provided", { exact: true }).waitFor();
  expect(seen.some(([op, status]) => op === "P201" && status === 200)).toBe(
    true,
  );
  await capture("professional-evidence");
  await area
    .getByLabel("Purpose of access")
    .fill("Compare against the official title record");
  const downloaded = page.waitForEvent("download");
  await submit("P196", "Download securely");
  const file = await downloaded;
  expect((await readFile(await file.path())).equals(survey)).toBe(true);
  await file.delete();
  await section("Questions", "P210");
  await area
    .getByLabel("Your answer")
    .fill("Yes, compare this with the registered title.");
  await submit("P212", "Reply");
  await area
    .getByLabel("New question")
    .fill("Are any charges still outstanding?");
  await submit("P211", "Ask the professional");
  await area
    .getByText("Are any charges still outstanding?", { exact: true })
    .waitFor();
  await interact("deliver");
  const bills = await section("Invoices", "P209");
  expect(bills.items).toHaveLength(1);
  await area.getByText(bills.items[0].number, { exact: true }).click();
  await area.getByRole("heading", { name: "Charges" }).waitFor();
  await area.getByRole("button").filter({ hasText: "Full amount" }).click();
  await area.getByText("Dispute charge", { exact: true }).waitFor();
  await area
    .getByLabel("Reason for this decision")
    .fill("The invoice needs a breakdown for the principal.");
  await submit("P187", "Dispute charge", true);
  await area.getByText("Withdraw dispute", { exact: true }).waitFor();
  await capture("professional-invoice");
  step = "Question service delay";
  await area.getByLabel("Engagement details").selectOption("Raise a complaint");
  await area.getByRole("combobox", { name: "Category" }).selectOption("DELAY");
  const complaint =
    "We have not received a copy of the proposed visit schedule.";
  await area.getByLabel("What happened?", { exact: true }).fill(complaint);
  await area
    .getByLabel("What would resolve the issue?")
    .fill("Please confirm the date in writing");
  await area.getByRole("checkbox", { name: /Original survey/ }).check();
  await area.getByText("1 of 30 selected").waitFor();
  await submit("P206", "Submit complaint", true);
  await interact("answer");
  await localClick("Complaints");
  await area.getByText(complaint, { exact: true }).waitFor();
  await area.getByText("1 supporting document", { exact: true }).waitFor();
  await area.locator("select[name=decision]").selectOption("ESCALATE");
  await area
    .getByLabel("Reason", { exact: true })
    .fill("We need an independent review of the delay.");
  await submit("P190", "Submit decision", true);
  await area.getByText("Escalated", { exact: true }).waitFor();
  await interact("dismiss");
  await localClick("Reports");
  await localClick("Complaints");
  await area.getByText("Dismissed", { exact: true }).waitFor();
  await area.getByLabel("Basis").selectOption("NEW_EVIDENCE");
  await area
    .getByLabel("Appeal statement")
    .fill("The delivery receipt shows the notice went to the previous client.");
  await submit("P189", "Appeal dismissal", true);
  await area.getByText("Appeal", { exact: true }).waitFor();
  await expect(button("Appeal dismissal")).toHaveCount(0);
  await interact("appeal");
  await localClick("Visits");
  await localClick("Complaints");
  await expect(area.getByText("Upheld", { exact: true })).toHaveCount(2);
  await expect(button("Appeal dismissal")).toHaveCount(0);
  await capture("professional-appeal");
  step = "Principal's report";
  await localClick("Reports");
  await area.getByText("Report on the property", { exact: true }).click();
  await area.getByText("Two tiles are missing.", { exact: true }).waitFor();
  await area.getByText("Attachment 1", { exact: true }).click();
  await area
    .getByLabel("Purpose of access")
    .fill("Check the signed report appendix");
  const appendix = page.waitForEvent("download");
  await submit("P217", "Download securely");
  const copy = await appendix;
  expect((await readFile(await copy.path())).equals(survey)).toBe(true);
  await copy.delete();
  await capture("professional-report");
  await area
    .getByLabel("Question or correction")
    .fill("Does this report include the last registered charge?");
  await submit("P218", "Query report");
  await area.getByLabel("I have read this revision.").check();
  await submit("P216", "Acknowledge report", true);
  await area.getByText(/Receipt acknowledged/).waitFor();
  await interact("safety");
  await localClick("Engagements");
  await area.getByText(/^Building inspection$/i).click();
  await section("Escalations", "P207");
  await area.getByText("Live wire", { exact: true }).waitFor();
  await submit("P195", "Acknowledge escalation", true);
  await area.getByText("Acknowledged", { exact: true }).waitFor();
  await expect(button("Acknowledge escalation")).toHaveCount(0);
  await area.getByText("Receipt confirmed. The issue is still open.").waitFor();
  await capture("professional-safety");
  await click("Sign out");
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  console.error(
    (error.stack || "")
      .split("\n")
      .filter((x) => x.includes("professional-browser.mjs:"))
      .map((x) => x.split("mjs:").pop().slice(0, 7)),
  );
  throw Error(
    "Professional journey failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack
        ?.split("professional-browser.mjs:")
        .pop()
        ?.split(")")[0]
        .slice(0, 8),
  );
} finally {
  await browser.close();
}
