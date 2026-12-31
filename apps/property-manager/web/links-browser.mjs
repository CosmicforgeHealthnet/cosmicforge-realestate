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
  let otp = "";
  await expect
    .poll(
      async () => {
        otp = await (await fetch(delivery + "/otp")).text();
        return /^\d{6}$/.test(otp);
      },
      { timeout: 45000 },
    )
    .toBe(true);
  await page.getByLabel("Verification code").fill(otp);
  await click("Verify code");
  await click("Skip tour");
  await expect(button("Skip tour")).toHaveCount(0);
  const review = async (phase) => {
    const res = await fetch(delivery + "/review", {
      method: "POST",
      headers: { "X-PM-Test": phase },
    });
    if (!res.ok) throw Error("test phase");
    return res.text();
  };
  await click("Settings");
  const own = page.locator("section[data-guide=P285]");
  await expect(
    own.getByText(process.env.PM_TEST_OWN, { exact: true }),
  ).toBeVisible();
  const link = async (kind, value, product) => {
    step = "prove " + kind;
    const field = own.getByLabel("Find by");
    if (!(await field.isVisible()))
      await own.getByText("Link another Ownesto account").click();
    await own.getByLabel("Other application").selectOption(product);
    await field.selectOption(kind);
    await own.locator("input[name=contact]").fill(value);
    await submit("P279", "Send contact code");
    await own.getByLabel(/Code sent to/).fill(await review(kind));
    await submit("P280", "Verify contact");
    await own
      .getByLabel("Reason for sharing")
      .fill("Compare my verified account status");
    await own.getByLabel("Verification status", { exact: true }).check();
    await submit("P278", "Request link", true);
    await button("Cancel request").waitFor();
  };
  await link("email", process.env.PM_TEST_ARTISAN, "artisan");
  await review("approve");
  await click("Linked accounts");
  await submit("P274", "Report unknown link", true);
  await page
    .locator("section[data-guide=P271]")
    .getByText("Suspended", { exact: true })
    .waitFor();
  await expect(button("Restore sharing")).toHaveCount(0);
  await review("review");
  await click("Consent history");
  await click("Linked accounts");
  await button("Restore sharing").waitFor();
  if (process.env.PM_REVIEW_DIR)
    await page
      .locator("section[data-guide=P271]")
      .screenshot({ path: process.env.PM_REVIEW_DIR + "/pm-link-cleared.png" });
  await submit("P275", "Restore sharing", true);
  await review("restored");
  await submit("P276", "End sharing", true);
  await click("Requests");
  await link("phone", process.env.PM_TEST_PHONE, "marketplace");
  await review("pending");
  await submit("P282", "Cancel request", true);
  await review("incoming");
  await click("Consent history");
  await click("Requests");
  await submit("P283", "Decline request", true);
  await review("unknown");
  await click("Consent history");
  await click("Requests");
  await submit("P284", "Report and block", true);
  await review("done");
  await click("Consent history");
  const history = page.locator("section[data-guide=P272]");
  await expect(history.getByText(/^Revoked · Artisan$/i)).toBeVisible();
  await expect(history.getByText(/^Restored · Artisan$/i)).toBeVisible();
  step = "verify security alerts";
  await click("Alerts");
  const alerts = page.locator("section[data-guide=P273]");
  await expect(alerts.getByText(/Artisan account .* ended on/i)).toBeVisible();
  await expect(
    alerts.getByText(/Artisan account .* works again since/i),
  ).toBeVisible();
  await page.locator("aside").getByText("Sign out", { exact: true }).click();
  await page.getByLabel("Email or verified phone").waitFor();
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  throw Error(
    "Account linking failed at " +
      step +
      " " +
      error.name +
      " " +
      (error.stack
        ?.split("links-browser.mjs:")
        .pop()
        ?.split(")")[0]
        .slice(0, 9) || ""),
  );
} finally {
  await browser.close();
}
