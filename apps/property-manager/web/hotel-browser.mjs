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
  async function confirmed() {
    await page.getByRole("heading", { name: "Command receipt" }).waitFor();
    await expect(page.getByText("Committed", { exact: true })).toBeVisible();
  }
  await visit();
  await submit("P113", "Housekeeping");
  await expect(
    page.getByRole("heading", { name: "Housekeeping", exact: true }),
  ).toBeVisible();

  const interact = async (phase) => {
    step = phase;
    const r = await fetch(delivery + "/review", {
      method: "POST",
      headers: { "X-PM-Test": phase },
    });
    expect(r.status).toBe(phase === "checkout" ? 200 : 204);
    return r.text();
  };
  const open = async (name) => {
    step = name;
    await page.locator("summary").filter({ hasText: name }).click();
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
  const visible = (name) =>
    page.getByLabel(name, { exact: true }).filter({ visible: true });

  await click("Reservations");
  await open("Record guest request");
  step = "Select department";
  await page
    .getByRole("combobox", { name: "Department", exact: true })
    .selectOption("HOUSEKEEPING");
  step = "Describe guest request";
  await visible("Guest request").fill("Extra pillows requested by the guest");
  await submit("P059", "Record guest request", true);
  await confirmed();
  await interact("request");
  await visit();
  await click("Guest requests");
  await open("Update guest request");
  await page
    .getByRole("combobox", { name: "Next status", exact: true })
    .selectOption("RESOLVED");
  step = "Confirm service outcome";
  await visible("What did you do?").fill("Pillows delivered by housekeeping");
  await capture("hotel-service");
  await submit("P059", "Update guest request", true);
  await confirmed();
  await visit();
  await click("Guest requests");
  await expect(page.getByText("Resolved", { exact: true })).toBeVisible();
  await click("Reservations");
  await open("Recommend a folio correction");
  await visible("Recommendation for the front desk").fill(
    "Waive minibar charge because fridge was faulty on arrival",
  );
  step = "Enter the folio amount";
  await page.getByLabel(/Amount to review/).fill("20.00");
  const recommendation = await page
    .locator("summary")
    .filter({ hasText: "Recommend a folio correction" })
    .innerText();
  await submit("P059", recommendation, true);
  await confirmed();
  await expect(
    page.getByText(/Recommendation sent for organisation review/),
  ).toBeVisible();
  step = "Front desk checkout";
  const day = await interact("checkout");
  await visit();
  await click("Reservations");
  await page
    .getByRole("heading", { name: "Reservations", exact: true })
    .waitFor();
  await expect(
    page.locator("summary").filter({ hasText: "Record guest request" }),
  ).toHaveCount(0);
  await open("Confirm your identity for sensitive changes");
  step = "Request a security code";
  for (let attempt = 0; attempt < 3; attempt++) {
    const [response] = await Promise.all([
      page.waitForResponse((r) => r.url().endsWith("/session/P040")),
      click(step),
    ]);
    if (response.ok()) break;
    if (response.status() !== 429 || attempt === 2)
      throw Error("step-up failed");
    const delay = Number(response.headers()["retry-after"]) || 65;
    if (delay < 1 || delay > 180) throw Error("unexpected cooldown");
    await new Promise((resolve) => setTimeout(resolve, (delay + 1) * 1000));
  }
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
  await open("Validate a trading day");
  await visible("Hotel business date").fill(day);
  await submit("P059", "Validate a trading day", true);
  await confirmed();
  await visit();
  await click("Night audits");
  await page
    .getByRole("heading", { name: "Night audits", exact: true })
    .waitFor();
  await expect(page.getByText(/Ready|Exceptions/).first()).toBeVisible();
  await capture("hotel-audit");
  await click("Sign out");
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  console.error(
    (error.stack || "")
      .split("\n")
      .filter((x) => x.includes("hotel-browser.mjs:"))
      .map((x) => x.split("mjs:").pop().slice(0, 7)),
  );
  throw Error(
    "Hotel journey failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack?.split("hotel-browser.mjs:").pop()?.split(")")[0].slice(0, 8),
  );
} finally {
  await browser.close();
}
