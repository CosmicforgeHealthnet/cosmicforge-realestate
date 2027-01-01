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
  step = "fee statement";
  const net = Number(process.env.PM_TEST_NET);
  expect(Number.isSafeInteger(net) && net > 0).toBe(true);
  const amount = new Intl.NumberFormat("en-US", {
    minimumFractionDigits: 2,
  }).format(net / 100);
  await click("Finance");
  await click("Statements");
  const today = new Date().toISOString().slice(0, 10);
  await page.getByLabel("From", { exact: true }).fill(today);
  await page.getByLabel("Through", { exact: true }).fill(today);
  await submit("P069", "Apply dates");
  await page.getByText("Settled", { exact: true }).first().waitFor();
  await click("Wallets");
  await page.getByText("No payout destination").waitFor();
  await page.getByText("Open an earnings wallet", { exact: true }).click();
  await submit("P163", "Open wallet", true);
  await click("Wallets");
  await page
    .getByText("Register a verified payout destination", { exact: true })
    .click();
  await page
    .getByLabel("Verified recipient reference")
    .fill("RCP_pm_disposable");
  await submit("P163", "Register destination", true);
  await click("Wallets");
  await page.getByText("Payout ready", { exact: true }).waitFor();
  step = "settled earnings";
  await click("Earnings");
  await page.getByText(/Payment balances · Available/).waitFor();
  await page.getByText(amount + " net", { exact: false }).click();
  await page
    .getByText(/· Due /)
    .first()
    .click();
  await page.getByText("Net earnings", { exact: true }).waitFor();
  await submit("P073", "Refresh payment status");
  step = "submit settled amount for review";
  const request = page.getByRole("button", { name: /^Request payout of / });
  await expect(request).toContainText(amount);
  await submit("P165", await request.innerText(), true);
  await page.getByText("Pending approval", { exact: true }).waitFor();
  await expect(request).toHaveCount(0);
  await page.reload();
  await page.getByText("Pending approval", { exact: true }).waitFor();
  if (process.env.PM_REVIEW_DIR)
    await page.screenshot({
      path: process.env.PM_REVIEW_DIR + "/pm-finance-signed.png",
      fullPage: true,
    });
  await click("All fees");
  await click("Payouts");
  await page.getByText("Pending approval", { exact: true }).waitFor();
  step = "confirm payment after independent review";
  const review = await fetch(delivery + "/review", {
    method: "POST",
    headers: { "X-PM-Test": "approve" },
  });
  expect(review.status).toBe(204);
  await click("Refresh");
  await click("Payouts");
  await page.getByText("Paid", { exact: true }).first().waitFor();
  await expect(page.getByText("Pending approval", { exact: true })).toHaveCount(
    0,
  );
  if (process.env.PM_REVIEW_DIR)
    await page.screenshot({
      path: process.env.PM_REVIEW_DIR + "/pm-transfer-confirmed.png",
      fullPage: true,
    });
  step = "revoked agreement";
  await click("Appointments");
  await page
    .getByRole("button", { name: /Owner · .*Due / })
    .first()
    .click();
  await page.getByText("Handover checklist", { exact: true }).waitFor();
  step = "set a limited handover window";
  await page
    .getByText("Allow time for remaining work", { exact: true })
    .click();
  const end = new Date(Date.now() + 48 * 3600000);
  await page
    .getByLabel("Until (local time)")
    .fill(
      new Date(+end - end.getTimezoneOffset() * 60000)
        .toISOString()
        .slice(0, 16),
    );
  await page
    .locator("textarea[name=reason]:visible")
    .fill("Read final water meter and return the keys");
  await submit("P112", "Allow residual work", true);
  await expect(page.getByText(/Limited handover work until/)).toBeVisible();
  for (const item of ["keys", "documents", "open tasks", "balances"]) {
    step = "resolve " + item;
    await page.getByText("Resolve " + item, { exact: true }).click();
    await page.locator("select[name=result]:visible").selectOption("DONE");
    await page
      .locator("textarea[name=note]:visible")
      .fill("Returned records and checked outstanding " + item + ".");
    await submit("P111", "Record decision", true);
  }
  await submit("P110", "Complete handover", true);
  await page.getByText("Completed", { exact: true }).first().waitFor();
  await expect(button("Complete handover")).toHaveCount(0);
  await expect(page.getByText(/Limited handover work until/)).toHaveCount(0);
  if (process.env.PM_REVIEW_DIR)
    await page.screenshot({
      path: process.env.PM_REVIEW_DIR + "/pm-handover-signed.png",
      fullPage: true,
    });
  step = "verify personal delivery history";
  const history = page.waitForResponse(
    (r) => r.url().endsWith("/session/P146") && r.ok(),
  );
  await click("Inbox");
  const response = await history;
  const list = (await response.json()).data.items;
  const handover = list.find(
    (r) => r.template_key === "manager.handover_opened",
  );
  expect(handover).toBeTruthy();
  expect(handover).not.toHaveProperty("variables");
  expect(handover).not.toHaveProperty("account_id");
  const updates = page.locator('[data-guide="P146"]');
  await updates
    .getByText(/^Handover started/)
    .first()
    .click();
  await expect(
    updates.getByText(
      "Reference · " + (handover.notification_id ?? handover.id),
      { exact: true },
    ),
  ).toBeVisible();
  if (process.env.PM_REVIEW_DIR)
    await updates.screenshot({
      path: process.env.PM_REVIEW_DIR + "/pm-delivery.png",
      animations: "disabled",
    });
  await updates
    .getByRole("button", { name: "Open agreements" })
    .first()
    .click();
  await expect(
    page.getByRole("button", { name: /Owner · .*Due / }).first(),
  ).toBeVisible();
  await click("Sign out");
  await page.getByText("Welcome back").waitFor();
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  throw Error(
    "Finance journey failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack
        ?.split("finance-browser.mjs:")
        .pop()
        ?.split(")")[0]
        .slice(0, 8),
  );
} finally {
  await browser.close();
}
