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
  for (const [id, choice, op, state, reason] of [
    [
      process.env.PM_TEST_DECLINE,
      "decline",
      "P016",
      "Declined",
      "The proposed term is too short.",
    ],
    [
      process.env.PM_TEST_SCOPE,
      "change",
      "P017",
      "Requote required",
      "Please confirm a full year of management.",
    ],
  ]) {
    step = choice;
    await click("Appointments");
    await page
      .getByText(new RegExp(id.slice(-8), "i"))
      .first()
      .click();
    await page.getByLabel("Alternative response").selectOption(choice);
    await page.getByLabel("Reason", { exact: true }).fill(reason);
    await submit(op, "Send response", true);
    await expect(page.getByText(state, { exact: true }).first()).toBeVisible();
    await expect(page.getByText(reason, { exact: true })).toBeVisible();
    await expect(button("Send response")).toHaveCount(0);
  }
  step = "appointment";
  await click("Appointments");
  await page
    .getByText(new RegExp(process.env.PM_TEST_REQUEST.slice(-8), "i"))
    .first()
    .click();
  await page
    .getByText(/12 months/)
    .first()
    .waitFor();
  await expect(button("Accept quoted appointment")).toHaveCount(0);
  await click("Check quote and breakdown");
  await expect(
    page.getByText("Charge breakdown", { exact: true }),
  ).toBeVisible();
  await expect(page.getByText(/Tax .*Total .*50,000/)).toBeVisible();
  for (const op of ["P178", "P179"]) expect(seen).toContainEqual([op, 200]);
  await submit("P015", "Accept quoted appointment", true);
  await click("Appointments");
  step = "pending agreement";
  await page.getByText("Pending signatures", { exact: true }).first().click();
  await page
    .getByText(/Version reference/)
    .first()
    .waitFor();
  const calculation = page
    .locator("p:visible")
    .filter({ hasText: " = " })
    .first();
  const displayed = (await calculation.innerText()).replace(/\s+/g, " ").trim();
  if (!/^1 × NGN\s*50,000\.00 = NGN\s*50,000\.00$/.test(displayed)) {
    throw new Error(
      "Currency format " +
        displayed.slice(0, 86).replace(/[^0-9A-Z ×,.=]/g, "?"),
    );
  }
  const consent = page.getByLabel(/I have reviewed these terms/);
  await expect(consent).not.toBeChecked();
  if (process.env.PM_REVIEW_DIR)
    await page.screenshot({
      path: process.env.PM_REVIEW_DIR + "/pm-terms.png",
      fullPage: true,
    });
  await consent.check();
  await submit("P004", "Accept agreement", true);
  await page.getByText("Manager accepted", { exact: true }).waitFor();
  await expect(button("Accept agreement")).toHaveCount(0);
  await click("Sign out");
  await page.getByText("Welcome back").waitFor();
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  if (error.message.startsWith("Currency format "))
    console.error(error.message);
  throw Error(
    "Appointment failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack
        ?.split("appointment-browser.mjs:")
        .pop()
        ?.split(")")[0]
        .slice(0, 8),
  );
} finally {
  await browser.close();
}
