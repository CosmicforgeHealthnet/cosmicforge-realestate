import { chromium, expect } from "@playwright/test";
const {
  PM_TEST_ORIGIN: origin,
  PM_TEST_OTP: delivery,
  PM_TEST_EMAIL: email,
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
  const review = async (phase) => {
    const res = await fetch(delivery + "/review", {
      method: "POST",
      headers: { "X-PM-Test": phase },
    });
    expect(res.ok).toBeTruthy();
    return res.text();
  };
  step = "publish same service revision";
  await click("Practice");
  await page.getByText("Add a price book", { exact: true }).click();
  await page
    .getByRole("combobox", { name: "Price book", exact: true })
    .selectOption({ index: 1 });
  await page.getByLabel("Fee in selected currency").fill("52000");
  await submit("P174", "Preview revision");
  await submit("P177", "Save new price version", true);
  await submit("P175", "Publish price", true);
  const day = await review("published");
  step = "original terms";
  await click("Appointments");
  await page
    .locator("section[data-guide=P002]")
    .getByRole("button", { name: /Owner · .*Active/i })
    .first()
    .click();
  await page.getByText("Version 1", { exact: true }).waitFor();
  const calculation = page
    .locator("p:visible")
    .filter({ hasText: " = " })
    .first();
  await expect(calculation).toContainText(/50,000\.00/);
  await page.getByText("Propose a price or term change").click();
  await page.locator("details[open] input[name=day]:visible").fill(day);
  const reason = "Apply the revised monthly rate";
  await page
    .locator("details[open] textarea[name=reason]:visible")
    .fill(reason);
  await submit("P005", "Request amendment", true);
  await page.getByText(reason, { exact: true }).first().click();
  step = "review price adjustment";
  await page.getByText(/Changes from/).waitFor();
  await expect(calculation).toContainText(/52,000\.00/);
  await page.getByText(/Credit .*50,000\.00/).waitFor();
  await page.getByText(/Charge .*52,000\.00/).waitFor();
  const consent = page.getByLabel(/I have reviewed these terms/);
  await expect(consent).not.toBeChecked();
  if (process.env.PM_REVIEW_DIR)
    await page.screenshot({
      path: process.env.PM_REVIEW_DIR + "/pm-price-terms.png",
      fullPage: true,
    });
  await consent.check();
  await submit("P008", "Accept amendment", true);
  await page.getByText("Amendment 1", { exact: true }).waitFor();
  await expect(button("Accept amendment")).toHaveCount(0);
  await review("sign");
  step = "check effective version and history";
  await click("Current terms");
  await page.reload();
  await page.getByText("Version 2", { exact: true }).waitFor();
  await expect(calculation).toContainText(/52,000\.00/);
  await page
    .locator("summary")
    .filter({ hasText: /Version 1 ·/ })
    .click();
  await expect(
    page.locator("details[open]").filter({ hasText: "Version 1" }).first(),
  ).toContainText(/50,000\.00/);
  await click("Sign out");
  await page.getByText("Welcome back").waitFor();
  console.log(JSON.stringify(seen));
} catch (error) {
  if (process.env.PM_REVIEW_DIR)
    await page.screenshot({
      path: process.env.PM_REVIEW_DIR + "/pm-price-inspect.png",
      fullPage: true,
    });
  console.error(JSON.stringify(seen));
  if (error.message.startsWith("Currency format "))
    console.error(error.message);
  throw Error(
    "Price amendment failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack?.split("price-browser.mjs:").pop()?.split(")")[0].slice(0, 8),
  );
} finally {
  await browser.close();
}
