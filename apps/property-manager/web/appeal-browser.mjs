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

  async function complaint(state) {
    step = "complaint " + state;
    await click("Inbox");
    await click("Complaints and ratings");
    const row = page
      .locator("[data-guide=P052] article")
      .filter({ hasText: "Repeatedly missed agreed inspections" });
    await row.getByText(state, { exact: true }).waitFor();
    return row;
  }
  await click("Practice");
  await page.getByText("Restricted", { exact: true }).first().waitFor();
  await expect(button("Publish profile")).toHaveCount(0);
  await complaint("Upheld");
  const ratings = page.locator("[data-guide=P233]");
  await expect(
    ratings.getByText("Slow on repairs", { exact: true }),
  ).toBeVisible();
  await open("Report this rating");
  await ratings
    .getByLabel("Details")
    .fill("Please review the repair dates against the service records.");
  await submit("P234", "Request moderation", true);
  await expect(ratings.getByText("Moderation requested")).toBeVisible();
  await click("Home");
  const upheld = await complaint("Upheld");
  await expect(ratings.getByText("Moderation requested")).toBeVisible();
  await expect(ratings.getByText("Report this rating")).toHaveCount(0);
  await page
    .locator("[data-guide=P233]")
    .getByText(/1 published/)
    .waitFor();
  await upheld.getByText("Restrictions apply to your profile.").waitFor();
  await open("Appeal decision");
  await upheld
    .getByLabel("Details")
    .fill("Inspections were rescheduled at the organisation's request");
  await submit("P053", "Submit appeal", true);
  await click("Home");
  await complaint("Appealed");
  await expect(page.getByText("Appeal decision", { exact: true })).toHaveCount(
    0,
  );
  await interact("review");
  await click("Home");
  const overturned = await complaint("Appeal overturned");
  await expect(
    overturned.getByText("Restrictions apply to your profile."),
  ).toHaveCount(0);
  await capture("appeal-overturned");
  step = "explicit publication consent";
  await click("Practice");
  await page
    .getByRole("checkbox", { name: /I consent to public directory/ })
    .check();
  await submit("P231", "Publish profile", true);
  await button("Pause public profile").waitFor();
  await click("Sign out");
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  console.error(
    (error.stack || "")
      .split("\n")
      .filter((x) => x.includes("appeal-browser.mjs:"))
      .map((x) => x.split("mjs:").pop().slice(0, 7)),
  );
  throw Error(
    "Appeal journey failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack
        ?.split("appeal-browser.mjs:")
        .pop()
        ?.split(")")[0]
        .slice(0, 8),
  );
} finally {
  await browser.close();
}
