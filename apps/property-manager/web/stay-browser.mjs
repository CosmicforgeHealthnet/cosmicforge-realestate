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

  const open = async (name) => {
    step = name;
    await page.locator("summary").filter({ hasText: name }).click();
  };
  const change = async (name, fill) => {
    await click("Reservations");
    await open(name);
    if (fill) await fill();
    await submit("P059", name, true);
    await confirmed();
    await visit();
  };
  const localDate = (offset) => {
    const t = new Date(Date.now() + offset);
    return new Date(+t - t.getTimezoneOffset() * 60000)
      .toISOString()
      .slice(0, 16);
  };
  await change("Check guest in");
  await change("Check guest out");
  await change("Schedule turnover", async () => {
    await page
      .getByRole("combobox", { name: "Job type" })
      .selectOption("RESTOCK");
    await page.getByLabel("Scheduled time").fill(localDate(3600000));
    await page
      .getByLabel(/Checklist, one item per line/)
      .fill("Replace towels\nRestock toiletries");
  });
  await click("Insurance incidents");
  await open("Report an incident");
  await page
    .getByRole("combobox", { name: "Incident", exact: true })
    .selectOption("ACCIDENTAL_DAMAGE");
  await page.getByLabel("When it happened").fill(localDate(-3600000));
  await page
    .getByLabel("What happened")
    .fill("Broken lamp found while restocking the room");
  await submit("P118", "Record incident", true);
  if (!(await page.getByRole("heading", { name: "Your reports" }).count()))
    await click("Insurance incidents");
  await open("Add evidence");
  const fixture = await (await page.request.get(origin + "/mark.png")).body();
  await page.getByLabel("Supporting file", { exact: true }).setInputFiles({
    name: "test.png",
    mimeType: "image/png",
    buffer: fixture,
  });
  await submit("P119", "Attach evidence");
  if (!(await page.getByRole("heading", { name: "Your reports" }).count()))
    await click("Insurance incidents");
  await expect(
    page.getByText("1 supporting file", { exact: true }),
  ).toBeVisible();
  await click("Reports");
  const properties = page.getByLabel("Filter by property");
  await expect(properties).toContainText(property.slice(-8));
  await properties.selectOption({ index: 1 });
  await page.getByLabel("Report type").selectOption("BOOKING");
  await page.getByLabel("Period start").fill(localDate(-86400000));
  await page.getByLabel("Period end").fill(localDate(120000));
  await page
    .getByLabel("Summary", { exact: true })
    .fill("One stay completed. Damage reported during turnover.");
  await submit("P240", "Generate draft");
  await page.getByRole("heading", { name: "Review draft" }).waitFor();
  await page.getByLabel(/I have reviewed this version/).check();
  await submit("P245", "Submit report", true);
  await page.getByRole("heading", { name: "Submitted report" }).waitFor();
  await page.evaluate(() => window.scrollTo(0, 0));
  if (process.env.PM_REVIEW_DIR)
    await page.screenshot({
      path: process.env.PM_REVIEW_DIR + "/pm-stay.png",
      fullPage: true,
    });
  await click("Sign out");
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  console.error(
    (error.stack || "")
      .split("\n")
      .filter((x) => x.includes("stay-browser.mjs:"))
      .map((x) => x.split("mjs:").pop().slice(0, 7)),
  );
  throw Error(
    "Stay journey failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack?.split("stay-browser.mjs:").pop()?.split(")")[0].slice(0, 8),
  );
} finally {
  await browser.close();
}
