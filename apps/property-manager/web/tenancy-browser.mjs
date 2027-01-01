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

  if (process.env.PM_TEST_MODE === "collections") {
    for (const [op, title, caption, amount] of [
      ["P061", "Deposits", "Funded", "500,000.00"],
      ["P237", "Rent", "Paid", "3,600,000.00"],
    ]) {
      await submit(op, title);
      const panel = page.locator("[data-guide=" + op + "]");
      await expect(
        panel
          .locator("dl > div")
          .filter({ has: page.getByText(caption, { exact: true }) })
          .locator("dd"),
      ).toContainText(amount);
      await expect(
        panel.getByText("Payment status", { exact: true }),
      ).toBeVisible();
      await expect(panel.getByText("No payment update yet")).toHaveCount(0);
      if (op === "P061") {
        await expect(
          panel.getByText("Held", { exact: true }).first(),
        ).toBeVisible();
        await expect(panel.getByText("Refunded", { exact: true })).toHaveCount(
          0,
        );
        await expect(
          panel
            .locator("dl > div")
            .filter({ hasText: "Released" })
            .locator("dd"),
        ).toContainText("0.00");
      }
      if (process.env.PM_REVIEW_DIR)
        await page.screenshot({
          path:
            process.env.PM_REVIEW_DIR + "/pm-" + title.toLowerCase() + ".png",
          fullPage: true,
        });
    }
  } else {
    const interact = async (phase) => {
      step = phase;
      const r = await fetch(delivery + "/review", {
        method: "POST",
        headers: { "X-PM-Test": phase },
      });
      expect(r.status).toBe(phase === "admission" ? 200 : 204);
      return r.text();
    };
    const open = async (name) => {
      step = name;
      await page.locator("summary").filter({ hasText: name }).click();
    };
    async function change(tab, name, fill) {
      await click(tab);
      await open(name);
      if (fill) await fill();
      await submit("P059", name, true);
      await confirmed();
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
          await new Promise((resolve) =>
            setTimeout(resolve, (delay + 1) * 1000),
          );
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
      await confirmed();
    };
    await change("Tenancies", "Record move-in");
    await interact("entry");
    await visit();
    for (const [op, title] of [
      ["P061", "Deposits"],
      ["P237", "Rent"],
    ]) {
      await submit(op, title);
      await expect(
        page.getByRole("heading", { name: title, exact: true }),
      ).toBeVisible();
    }
    await click("Tenancies");
    await open("Prepare notice");
    await page
      .getByRole("combobox", { name: "Notice type" })
      .selectOption("TERMINATION");
    await page
      .getByRole("combobox", { name: "Approved template" })
      .selectOption({ index: 1 });
    await page.getByLabel("Notice for tenant").fill("Test tenancy notice");
    await request("draft", "Prepare a test termination draft", true);
    await visit();
    await click("Tenancies");
    await open("Issue notice");
    await request("issue", "Issue this exact draft to the test tenant");
    await interact("acknowledge");
    await visit();
    await change("Tenancies", "Start move-out", async () => {
      const day = page.getByLabel("Agreed move-out date");
      await day.fill(await day.getAttribute("min"));
    });
    await interact("inspection");
    await visit();
    await change("Tenancies", "Complete move-out inspection");
    await visit();
    await change("Tenancies", "Confirm key return");
    await visit();
    await click("Tenancies");
    await open("Complete move-out");
    await page
      .getByRole("combobox", { name: "After move-out" })
      .selectOption("OFF");
    await request("complete", "Close occupancy and keep off market");
    await visit();
    await click("Tenancies");
    await expect(page.getByText("Ended", { exact: true })).toBeVisible();
    await expect(page.getByText("Used", { exact: true })).toHaveCount(4);
    await expect(
      page.getByText("Keep off market", { exact: true }),
    ).toBeVisible();
    await expect(page.getByText("Record move-in", { exact: true })).toHaveCount(
      0,
    );
    await page.keyboard.press("Control+Home");
    if (process.env.PM_REVIEW_DIR)
      await page.screenshot({
        path: process.env.PM_REVIEW_DIR + "/pm-tenancy.png",
        fullPage: true,
      });
  }
  await click("Sign out");
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  console.error(
    (error.stack || "")
      .split("\n")
      .filter((x) => x.includes("tenancy-browser.mjs:"))
      .map((x) => x.split("mjs:").pop().slice(0, 7)),
  );
  throw Error(
    "Tenancy journey failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack
        ?.split("tenancy-browser.mjs:")
        .pop()
        ?.split(")")[0]
        .slice(0, 8),
  );
} finally {
  await browser.close();
}
