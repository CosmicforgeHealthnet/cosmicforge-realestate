import { readFile } from "node:fs/promises";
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
  const cooldown = async (op, action) => {
    const response = page.waitForResponse((r) =>
      r.url().endsWith("/session/" + op),
    );
    await action();
    const seconds = (await (await response).json()).data.resend_after_seconds;
    if (!Number.isFinite(seconds)) throw Error("missing challenge cooldown");
    return Date.now() + 1000 * (seconds + 2);
  };
  const signInAllowed = await cooldown("P034", () => click("Send code"));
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
  const settings = async () => {
    if (!page.url().includes("/manager/account")) await click("Settings");
    await page.getByText("Recognised devices", { exact: true }).waitFor();
  };
  const option = async (label) =>
    page.locator("summary").filter({ hasText: label }).first().click();
  const confirmWithin = async (locator, op) => {
    const done = page.waitForResponse((r) =>
      r.url().endsWith("/session/" + op),
    );
    await locator.click();
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Confirm", exact: true })
      .click();
    if (!(await done).ok()) throw Error(op);
  };
  await settings();
  step = "device isolation";
  await expect(page.locator("section[data-guide=P062] article")).toHaveCount(2);
  await expect(page.getByText("This device", { exact: true })).toHaveCount(1);
  await submit("P254", "Revoke session", true);
  await expect(button("Revoke session")).toHaveCount(0);
  const account = await review("revoked");
  await submit("P063", "Remove device", true);
  await expect(
    page
      .locator("section[data-guide=P062]")
      .getByText("Revoked", { exact: true }),
  ).toHaveCount(1);
  await expect(page.getByText("This session", { exact: true })).toHaveCount(1);
  step = "consent";
  const analytics = page
    .locator("section[data-guide=P054] .row")
    .filter({ hasText: "Product analytics" });
  await confirmWithin(
    analytics.getByRole("button", { name: "Grant permission" }),
    "P055",
  );
  await confirmWithin(
    analytics.getByRole("button", { name: "Withdraw permission" }),
    "P055",
  );
  await expect(
    analytics.getByRole("button", { name: "Grant permission" }),
  ).toBeVisible();
  await option("Personal settings");
  await page
    .getByLabel("Display name", { exact: true })
    .fill("Ama at Coastline");
  await submit("P143", "Save personal settings");
  await page
    .locator("h2[data-guide=registration]")
    .filter({ hasText: "Ama at Coastline" })
    .waitFor();
  if (process.env.PM_REVIEW_DIR)
    await page
      .locator("section[data-guide=P062]")
      .screenshot({ path: process.env.PM_REVIEW_DIR + "/pm-devices.png" });
  await option("Confirm your identity");
  const previous = await (await fetch(delivery + "/otp")).text();
  const stepUpAllowed = await cooldown("P040", () =>
    submit("P040", "Request a security code"),
  );
  const code = await review("security");
  if (previous === code) throw Error("challenge delivery");
  await page.getByLabel(/Code sent to/).fill(code);
  await submit("P041", "Verify security code");
  await page.getByText(/Last confirmed until/).waitFor();
  const change = async (kind, value, request, approve) => {
    step = kind;
    await option("Change " + kind);
    const form = page
      .locator("details")
      .filter({ has: page.getByText("Change " + kind, { exact: true }) });
    await form.locator("input[name=contact]").fill(value);
    const done = page.waitForResponse((r) =>
      r.url().endsWith("/session/" + request),
    );
    await form.getByRole("button", { name: "Verify new contact" }).click();
    if (!(await done).ok()) throw Error(request);
    await form
      .getByLabel("Verification code", { exact: true })
      .fill(await review(kind));
    const reloaded = page.waitForResponse((r) =>
      r.url().endsWith("/session/P142"),
    );
    await confirmWithin(
      form.getByRole("button", { name: "Confirm change" }),
      approve,
    );
    const result = await (await reloaded).json();
    if (result.data.id !== account || result.data[kind] !== value)
      throw Error("wrong account readback");
    await settings();
  };
  await change("phone", process.env.PM_TEST_PHONE, "P037", "P036");
  await change("email", process.env.PM_TEST_NEXT, "P024", "P023");
  step = "private copy";
  await option("Make a privacy request");
  await page.getByLabel("Request type").selectOption("EXPORT");
  await submit("P181", "Send privacy request", true);
  for (let attempt = 0; attempt < 24; ++attempt) {
    await page
      .locator("section[data-guide=P180]")
      .getByText("Export", { exact: true })
      .first()
      .waitFor();
    if (await button("Download private copy").count()) break;
    await page.waitForTimeout(2000);
    await page.reload();
  }
  const pending = page.waitForEvent("download", { timeout: 30000 });
  await submit("P182", "Download private copy", true);
  const file = await pending;
  const data = await readFile(await file.path());
  if (
    !data.subarray(0, 5).equals(Buffer.from("%PDF-")) ||
    !data.includes(Buffer.from(process.env.PM_TEST_NEXT)) ||
    !data.includes(Buffer.from("%%EOF"))
  )
    throw Error("unexpected export");
  await file.delete();
  step = "logout all";
  page.once("dialog", (d) => d.accept());
  await submit("P033", "Sign out everywhere");
  await page.getByText("Welcome back", { exact: true }).waitFor();
  await page
    .getByLabel("Email or verified phone")
    .fill(process.env.PM_TEST_NEXT);
  await page.waitForTimeout(Math.max(0, signInAllowed - Date.now()));
  await click("Send code");
  await page.getByLabel("Verification code").waitFor();
  await page.getByLabel("Verification code").fill(await review("signin"));
  await click("Verify code");
  await settings();
  await expect(page.locator("section[data-guide=P062] article")).toHaveCount(2);
  await expect(page.getByText("This device", { exact: true })).toHaveCount(1);
  step = "verify new session";
  await page.waitForTimeout(Math.max(0, stepUpAllowed - Date.now()));
  await option("Confirm your identity");
  await submit("P040", "Request a security code");
  await page.getByLabel(/Code sent to/).fill(await review("closure"));
  await submit("P041", "Verify security code");
  await page.getByText(/Last confirmed until/).waitFor();
  step = "close synthetic account";
  await option("Close manager account");
  await page.getByLabel("I understand I will lose access.").check();
  await submit("P001", "Close account permanently", true);
  await page.getByText("Welcome back", { exact: true }).waitFor();
  await page.reload();
  await page.getByText("Welcome back", { exact: true }).waitFor();
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  throw Error(
    "Account flow failed at " +
      step +
      " " +
      error.name +
      " " +
      (error.stack
        ?.split("account-browser.mjs:")
        .pop()
        ?.split(")")[0]
        .slice(0, 9) || ""),
  );
} finally {
  await browser.close();
}
