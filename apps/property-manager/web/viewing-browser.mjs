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
page.setDefaultTimeout(18000);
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
  async function confirmed() {
    await page.getByRole("heading", { name: "Command receipt" }).waitFor();
    await expect(page.getByText("Committed", { exact: true })).toBeVisible();
  }
  await visit();

  const interact = async (phase) => {
    step = phase;
    const r = await fetch(delivery + "/review", {
      method: "POST",
      headers: { "X-PM-Test": phase },
    });
    expect(r.status).toBe(phase === "admission" ? 200 : 204);
    return r.text();
  };
  const open = async (name) => {
    step = name;
    await page.locator("summary").filter({ hasText: name }).click();
  };
  async function change(tab, name, fill) {
    await click(tab);
    await open(name);
    if (fill) await fill();
    await submit("P059", name, true);
    await confirmed();
  }
  await change("Viewings", "Confirm viewing");
  const visitor = await interact("admission");
  await visit();
  await change("Viewings", "Check in visitor", () =>
    page.getByLabel("Visitor code").fill(visitor),
  );
  await visit();
  await change("Viewings", "Record completed visit");
  await interact("apply");
  await visit();
  await change("Applications", "Start review");
  await visit();
  await change("Applications", "Record a recommendation", async () => {
    await page
      .getByRole("combobox", { name: "Screening criterion" })
      .selectOption("MAX_OCCUPANTS");
    await page
      .getByRole("combobox", { name: "Outcome", exact: true })
      .selectOption("MET");
  });
  await visit();
  await click("Applications");
  await open("Recommend a decision");
  const decision = page
    .locator("details")
    .filter({ has: page.getByText("Recommend a decision", { exact: true }) })
    .last();
  await decision
    .getByRole("combobox", { name: "Decision", exact: true })
    .selectOption("APPROVED");
  await decision
    .getByLabel("Summary for the owner")
    .fill("Approve after review of the occupancy limit");
  await submit("P019", "Request approval", true);
  await button("Check decision").waitFor();
  await interact("approve");
  await click("Check decision");
  await page.getByRole("heading", { name: "Approved terms" }).waitFor();
  await open("Confirm your identity for sensitive changes");
  await submit("P040", "Request a security code");
  let fresh = "";
  await expect
    .poll(
      async () => {
        fresh = await (await fetch(delivery + "/otp")).text();
        return /^\d{6}$/.test(fresh) && fresh !== code;
      },
      { timeout: 45000 },
    )
    .toBe(true);
  await page.getByLabel("Code sent to").fill(fresh);
  await submit("P041", "Verify security code");
  await submit("P059", "Submit approved action", true);
  await confirmed();
  await visit();
  await click("Applications");
  const reviewed = page
    .locator("article")
    .filter({ hasText: "Review history" })
    .last();
  await expect(reviewed.getByText("Approved", { exact: true })).toBeVisible();
  await expect(reviewed.locator("summary")).toHaveCount(0);
  await page.keyboard.press("Control+Home");
  if (process.env.PM_REVIEW_DIR)
    await page.screenshot({
      path: process.env.PM_REVIEW_DIR + "/pm-applications.png",
      fullPage: true,
    });
  await click("Sign out");
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  console.error(
    (error.stack || "")
      .split("\n")
      .filter((x) => x.includes("viewing-browser.mjs:"))
      .map((x) => x.split("mjs:").pop().slice(0, 7)),
  );
  throw Error(
    "Viewing journey failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack
        ?.split("viewing-browser.mjs:")
        .pop()
        ?.split(")")[0]
        .slice(0, 8),
  );
} finally {
  await browser.close();
}
