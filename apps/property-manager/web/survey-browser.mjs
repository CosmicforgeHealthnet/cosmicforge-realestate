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

  await open("Record a land inspection");
  await page
    .getByLabel("Observations", { exact: true })
    .filter({ visible: true })
    .fill("Fence intact on three sides, drainage clear");
  await submit("P059", "Record a land inspection", true);
  await confirmed();
  await visit();
  await open("Report encroachment");
  await page
    .getByLabel("Describe the encroachment")
    .fill("Fence appears to cross the plot line. Survey needed.");
  await submit("P059", "Report encroachment", true);
  await confirmed();
  await visit();
  await open("Request a fit-out");
  await page
    .getByLabel("Proposed work")
    .fill("Partition walls and new lighting");
  await page
    .getByLabel("Summary for the owner")
    .filter({ visible: true })
    .fill("Shop fit-out");
  await submit("P019", "Request approval", true);
  await button("Check decision").waitFor();
  await interact("fit");
  await click("Check decision");
  await page.getByRole("heading", { name: "Approved terms" }).waitFor();
  await submit("P059", "Submit approved action", true);
  await confirmed();
  await visit();
  await open("Find a professional for a visit");
  await page
    .getByRole("combobox", { name: "Profession", exact: true })
    .selectOption("SURVEYOR");
  await page
    .getByLabel("Region", { exact: true })
    .filter({ visible: true })
    .fill("NG-LA");
  await page
    .getByLabel("Language code", { exact: true })
    .filter({ visible: true })
    .fill("en");
  await submit("P227", "Search directory");
  await expect(
    page.getByText(/Verified · 0 completed appointments/),
  ).toBeVisible();
  await open("Request a visit");
  await page
    .getByLabel("Type of work")
    .filter({ visible: true })
    .selectOption("SURVEY");
  await page
    .getByLabel("Describe the work")
    .filter({ visible: true })
    .fill("Boundary survey after the encroachment report");
  const currency = page
    .getByLabel("Currency", { exact: true })
    .filter({ visible: true });
  if (!(await currency.inputValue())) await currency.fill("NGN");
  await submit("P059", "Request a visit", true);
  await confirmed();
  const check = async (text) => {
    await visit();
    await click("Professional visits");
    await page.getByText(text).first().waitFor();
    await expect(page.getByText("Grant document access")).toHaveCount(0);
  };
  await check("Waiting for the professional to quote.");
  await interact("quote");
  await check("The owner must review the quote");
  await expect(page.getByText(/150,000/).first()).toBeVisible();
  await interact("appoint");
  await check("Appointed");
  await interact("report");
  await check("The owner accepted the report.");
  await expect(page.getByText(/Report submitted ·/)).toBeVisible();
  await expect(page.getByText(/Eastern fence crosses/)).toHaveCount(0);
  await capture("survey-report");
  await click("Sign out");
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  console.error(
    (error.stack || "")
      .split("\n")
      .filter((x) => x.includes("survey-browser.mjs:"))
      .map((x) => x.split("mjs:").pop().slice(0, 7)),
  );
  throw Error(
    "Survey journey failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack
        ?.split("survey-browser.mjs:")
        .pop()
        ?.split(")")[0]
        .slice(0, 8),
  );
} finally {
  await browser.close();
}
