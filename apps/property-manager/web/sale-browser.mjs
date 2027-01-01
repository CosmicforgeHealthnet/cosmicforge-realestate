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
    expect(r.status).toBe(204);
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

  const request = async (phase, summary, verify = false) => {
    await page
      .getByLabel("Summary for the owner")
      .filter({ visible: true })
      .fill(summary);
    await submit("P019", "Request approval", true);
    await button("Check decision").waitFor();
    await interact(phase);
    await click("Check decision");
    await page.getByRole("heading", { name: "Approved terms" }).waitFor();
    if (verify) {
      await open("Confirm your identity for sensitive changes");
      // The setup session sent the agreement for signature. Respect its
      // account-wide OTP cooldown in the independently authenticated browser.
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
    }
    await submit("P059", "Submit approved action", true);
    await recorded();
  };

  async function recorded() {
    await confirmed();
    await page.getByText(/The recommendation was recorded/).waitFor();
  }
  await submit("P125", "Land");
  for (const field of [
    "HORTICULTURE, STORAGE",
    "Ground lease",
    "North road only",
    "Remove temporary sheds at expiry",
    "Install perimeter drainage",
    "Within 12 months",
  ]) {
    await expect(page.getByText(field, { exact: true })).toBeVisible();
  }
  await expect(
    page.locator("dl > div").filter({ hasText: "Sublease allowed" }),
  ).toContainText("No");
  await capture("land-terms");
  await submit("P045", "Commercial");
  await page
    .getByRole("heading", { name: "Commercial", exact: true })
    .waitFor();
  await click("Buyer offers");
  await expect(page.getByText(/90,000,000/).first()).toBeVisible();
  await open("Recommend accepting");
  await request(
    "review-offer",
    "Recommend acceptance of the buyer offer",
    true,
  );
  await interact("accept");
  await visit();
  await click("Sales");
  await open("Recommend due diligence");
  await submit("P059", "Recommend due diligence", true);
  await recorded();
  await interact("diligence");
  await visit();
  await click("Sales");
  await open("Recommend final handover");
  await request("review-handover", "Recommend handover after all owner checks");
  await interact("complete");
  await visit();
  await click("Sales");
  await page.getByText("Completed", { exact: true }).first().waitFor();
  await expect(page.getByText("Recommend final handover")).toHaveCount(0);
  await capture("sale-completed");
  await click("Sign out");
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  console.error(
    (error.stack || "")
      .split("\n")
      .filter((x) => x.includes("sale-browser.mjs:"))
      .map((x) => x.split("mjs:").pop().slice(0, 7)),
  );
  throw Error(
    "Sale journey failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack?.split("sale-browser.mjs:").pop()?.split(")")[0].slice(0, 8),
  );
} finally {
  await browser.close();
}
