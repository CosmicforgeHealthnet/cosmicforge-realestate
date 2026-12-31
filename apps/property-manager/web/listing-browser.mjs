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
  step = "draft";
  await page.locator("summary").filter({ hasText: "Draft a listing" }).click();
  await page.getByLabel("Listing title").fill("Garden flat");
  await page
    .getByLabel("Property description")
    .fill("Ground-floor flat with a quiet study overlooking a shared garden.");
  await page
    .getByRole("combobox", { name: "Offer", exact: true })
    .selectOption("RENT_LONG_TERM");
  await page
    .getByRole("combobox", { name: "Furnishing", exact: true })
    .selectOption("SEMI_FURNISHED");
  await page.getByLabel("Minimum term in months").fill("12");
  await page.getByLabel(/Highlights, up/).fill("Garden access");
  let sent = 0,
    accepted = false;
  await page.route("**/session/P059", async (r) => {
    sent++;
    const response = await r.fetch();
    accepted = response.ok();
    await r.abort("connectionreset");
  });
  await confirm("Draft a listing");
  await page.getByRole("alert").first().waitFor();
  expect(accepted).toBe(true);
  await confirm("Draft a listing");
  await confirmed();
  expect(sent).toBe(1);
  await page.unroute("**/session/P059");
  await visit();
  await click("Listings");
  step = "edit";
  const article = (name) =>
    page
      .locator("article")
      .filter({ has: page.getByText(name, { exact: true }) })
      .last();
  const draft = article("Garden flat");
  await draft.locator("summary").filter({ hasText: "Edit listing" }).click();
  await draft.getByLabel("Listing title").fill("Garden flat with study");
  await submit("P059", "Edit listing", true);
  await confirmed();
  step = "owner review";
  const review = await fetch(delivery + "/review", {
    method: "POST",
    headers: { "X-PM-Test": "listing" },
  });
  expect(review.status).toBe(204);
  await visit();
  await click("Listings");
  const ready = article("Garden flat with study");
  await ready
    .locator("summary")
    .filter({ hasText: "Submit for publication" })
    .click();
  await submit("P059", "Submit for publication", true);
  await confirmed();
  await visit();
  await click("Listings");
  await expect(ready.getByText("Published", { exact: true })).toBeVisible();
  await ready
    .locator("summary")
    .filter({ hasText: "Confirm availability" })
    .click();
  await submit("P059", "Confirm availability", true);
  await confirmed();
  await visit();
  await click("Listings");
  await expect(ready.getByText("Published", { exact: true })).toBeVisible();
  await expect(ready.getByText(/NGN.3,600,000.00/)).toBeVisible();
  await expect(ready.getByText("12 months", { exact: true })).toBeVisible();
  await page.keyboard.press("Control+Home");
  if (process.env.PM_REVIEW_DIR)
    await page.screenshot({
      path: process.env.PM_REVIEW_DIR + "/pm-listings.png",
      fullPage: true,
    });
  await click("Sign out");
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  throw Error(
    "Listing journey failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack
        ?.split("listing-browser.mjs:")
        .pop()
        ?.split(")")[0]
        .slice(0, 8),
  );
} finally {
  await browser.close();
}
