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

  const interact = async (phase) => {
    step = phase;
    const r = await fetch(delivery + "/review", {
      method: "POST",
      headers: { "X-PM-Test": phase },
    });
    expect(r.status).toBe(204);
    return r.text();
  };
  const open = async (name) => {
    step = name;
    await page.locator("summary").filter({ hasText: name }).click();
  };

  async function commit(name, phase) {
    await submit("P059", name, true);
    await confirmed();
    if (phase) await interact(phase);
    await visit();
    await click("Maintenance");
  }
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
  await click("Artisans");
  await visible("Trade").fill("Plumbing");
  await visible("Region code").fill("NG-LA");
  await submit("P022", "Search artisans");
  await expect(
    page.getByText("Courtyard Plumbing", { exact: true }),
  ).toBeVisible();
  await expect(page.getByText(/Call-out fee.*4,500/)).toBeVisible();
  await submit("P232", "Compare matches");
  await expect(
    page.getByText("Courtyard Plumbing", { exact: true }),
  ).toHaveCount(2);
  await expect(page.getByText(/serves NG-LA/)).toBeVisible();
  await expect(page.getByText(/Suggestions only/)).toBeVisible();
  await capture("regional-plumbing");
  await click("Artisans");
  await open("Request maintenance");
  await visible("Issue").fill("Leaking kitchen pipe");
  await visible("Describe the problem").fill("Water under the sink");
  await page
    .getByRole("combobox", { name: "Trade", exact: true })
    .selectOption("PLUMBING");
  await page
    .getByRole("combobox", { name: "Priority", exact: true })
    .selectOption("HIGH");
  await commit("Request maintenance", "triage");
  await open("Request quotes");
  await commit("Request quotes", "bid");
  step = "Compare quotes";
  await click(step);
  await expect(
    page.getByText("Replace trap and seal", { exact: true }),
  ).toBeVisible();
  const approval = page
    .locator("summary")
    .filter({ hasText: "Approve quote from" });
  await approval.waitFor();
  const name = (await approval.innerText()).trim();
  await approval.click();
  await visible("Reason").fill("Scope and warranty match the requested repair");
  await capture("artisan-quote");
  await commit(name, "perform");
  await expect(
    page.getByText("Evidence files · 1", { exact: true }),
  ).toBeVisible();
  await open("Request rework");
  await visible("Reason").fill("Still dripping at the joint");
  await commit("Request rework", "resubmit");
  await open("Accept work and request payment");
  await commit("Accept work and request payment");
  step = "Confirm source completion";
  await expect(
    page.getByText("Completed", { exact: true }).first(),
  ).toBeVisible();
  await expect(
    page.getByText("Workmanship warranty", { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByText("Rework requests · 1", { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByText("Payment has not been confirmed.", { exact: true }),
  ).toBeVisible();
  await capture("artisan-completed");
  await interact("settle");
  await visit();
  await click("Maintenance");
  step = "Check platform settlement";
  await page.getByText("Workmanship warranty", { exact: true }).waitFor();
  await capture("artisan-settled");
  await expect(
    page.getByText(/Payment · Succeeded · NGN\s*15,000[.]00 recorded/i),
  ).toBeVisible();
  await click("Sign out");
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  console.error(
    (error.stack || "")
      .split("\n")
      .filter((x) => x.includes("artisan-browser.mjs:"))
      .map((x) => x.split("mjs:").pop().slice(0, 7)),
  );
  throw Error(
    "Maintenance journey failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack
        ?.split("artisan-browser.mjs:")
        .pop()
        ?.split(")")[0]
        .slice(0, 8),
  );
} finally {
  await browser.close();
}
