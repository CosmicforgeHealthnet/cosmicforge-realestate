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
        await new Promise((resolve) => setTimeout(resolve, (delay + 1) * 1000));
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

    await submit(
      process.env.PM_TEST_MODE === "purchase"
        ? "P135"
        : process.env.PM_TEST_MODE === "service"
          ? "P138"
          : phase === "approve"
            ? "P136"
            : "P137",
      "Submit approved action",
      true,
    );
    await confirmed();
  };
  const local = (minutes) => {
    const d = new Date(Date.now() + minutes * 60000);
    return new Date(+d - d.getTimezoneOffset() * 60000)
      .toISOString()
      .slice(0, 16);
  };
  if (process.env.PM_TEST_MODE === "purchase") {
    await click("Materials");
    await page.getByLabel("Region code").fill("NG-LA");
    await submit("P259", "Search materials");
    await expect(
      page.getByText("Solar starter kit", { exact: true }),
    ).toBeVisible();
    await open("Request purchase");
    await page.getByLabel("Quantity", { exact: true }).fill("1");
    await page.getByLabel("Tax quoted by supplier in NGN").fill("10.00");
    await page.getByLabel("Approval and dispatch deadline").fill(local(15));
    await request("approve", "One solar kit with quoted tax", true);
    async function supply(state) {
      await visit();
      await submit("P148", "Orders");
      await page
        .locator("[data-guide=P148]")
        .getByRole("button")
        .filter({ hasText: /Supply purchase/i })
        .click();
      const card = page.locator("[data-guide=P139]");
      await expect(card.getByText(state, { exact: true })).toBeVisible();
      await expect(card.getByText(/Approved amount.*1,010.00/)).toBeVisible();
    }
    await supply("Reserved");
    await interact("book");
    await supply("Dispatched");
    await expect(page.getByText("Request release of this hold")).toHaveCount(0);
    await capture("purchase-dispatched");
  } else if (process.env.PM_TEST_MODE === "service") {
    await click("Services");
    await page.getByLabel("Region code").fill("NG-LA");
    await submit("P259", "Search services");
    await expect(
      page.getByText("Permanent pipe repairs", { exact: true }),
    ).toBeVisible();
    await expect(
      page.getByText("Workmanship for 30 days", { exact: true }),
    ).toBeVisible();
    await expect(
      page.getByText("Price by quotation", { exact: true }),
    ).toBeVisible();
    await expect(
      page.getByText("Emergency leak response", { exact: true }),
    ).toHaveCount(0);
    await expect(
      page.getByText("Leak detection and maintenance", { exact: true }),
    ).toHaveCount(0);
    await open("Request service");
    await page
      .getByRole("combobox", { name: "Property type", exact: true })
      .selectOption("RESIDENTIAL");
    await page
      .getByLabel("Scope of work", { exact: true })
      .fill("Repair damaged pipe on site");
    await page.getByLabel("Authorised budget in NGN").fill("1500");
    await page.getByLabel("Service completion deadline").fill(local(1440));
    await request("approve", "Repair the residential water pipe", true);
    await visit();
    await submit("P148", "Orders");
    await page
      .locator("[data-guide=P148]")
      .getByRole("button")
      .filter({ hasText: /Supply service/i })
      .click();
    const card = page.locator("[data-guide=P139]");
    await expect(card.getByText("Open", { exact: true })).toBeVisible();
    await expect(
      card.getByText(/Feedback opens after a confirmed booking/),
    ).toBeVisible();
    expect(seen.some(([op]) => op === "P140" || op === "P141")).toBe(false);
    await capture("service-request");
    await interact("book");
    async function feedback() {
      await visit();
      await submit("P148", "Orders");
      await page
        .locator("[data-guide=P148]")
        .getByRole("button")
        .filter({ hasText: /Supply service/i })
        .click();
      await expect(
        card.getByText("Report an issue", { exact: true }),
      ).toBeVisible({ timeout: 18000 });
      await expect(
        card.getByText("Review completed work", { exact: true }),
      ).toHaveCount(0);
    }
    await feedback();
    await open("Report an issue");
    await card
      .getByRole("combobox", { name: "Reason", exact: true })
      .selectOption("CONTRACT");
    await card
      .getByLabel("What happened?")
      .fill("The access arrangements conflict with the approved scope.");
    await submit("P141", "Submit complaint", true);
    await expect(card.getByText("Pending", { exact: true })).toBeVisible();
    await feedback();
    await expect(card.getByText("Complaint", { exact: true })).toBeVisible();
    await expect(card.getByText("Pending", { exact: true })).toBeVisible();
    await expect(
      card.getByText("Appeal decision", { exact: true }),
    ).toHaveCount(0);
    await capture("service-complaint");
  } else {
    await click("Vendors");
    await page.getByLabel("Region code").fill("NG-LA");
    await submit("P261", "Search vendors");
    await expect(
      page.getByRole("heading", { name: "Vendor directory" }),
    ).toBeVisible();
    for (const [op, title] of [
      ["P148", "Orders"],
      ["P268", "Warranties"],
      ["P258", "Supply handovers"],
    ]) {
      await submit(op, title);
      await expect(
        page
          .locator("[data-guide=" + op + "]")
          .getByText("No records here yet."),
      ).toBeVisible();
    }
    step = "find inspected equipment";
    await click("Equipment");
    await page.getByLabel("Region code").fill("NG-LA");
    await submit("P259", "Search equipment");
    await open("Request equipment");
    await page.getByLabel(/Rental duration in/).fill("1");
    await page.getByLabel("Tax quoted by supplier in NGN").fill("0.60");
    await page.getByLabel("Approval and dispatch deadline").fill(local(15));
    await page.getByLabel("Rental starts after deadline").fill(local(240));
    await request("approve", "Grounds equipment for one hour", true);
    async function check(state) {
      step = "supplier " + state;
      await visit();
      await click("Rentals");
      await page
        .locator("[data-guide=P238]")
        .getByRole("button")
        .filter({ hasText: /Supply rental/i })
        .click();
      step += " receipt";
      await page.getByRole("heading", { name: "Supplier readback" }).waitFor();
      await expect(
        page
          .locator("[data-guide=P139]")
          .getByText(state, { exact: true })
          .first(),
      ).toBeVisible();
      await expect(page.getByText(/Approved amount.*100.60/)).toBeVisible();
    }
    await check("Held");
    if (process.env.PM_TEST_MODE === "manager") {
      await open("Request release of this hold");
      await page.getByLabel("Reason for release").fill("Site access postponed");
      await page
        .getByLabel("Approval and dispatch deadline")
        .filter({ visible: true })
        .fill(local(15));
      await request("cancel", "Release the unused mower reservation");
    } else await interact("cancel");
    await check("Cancelled");
    await expect(page.getByText("Request release of this hold")).toHaveCount(0);
    await capture(
      process.env.PM_TEST_MODE === "manager"
        ? "equipment-released"
        : "equipment-cancelled",
    );
  }
  await click("Sign out");
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  console.error(
    (error.stack || "")
      .split("\n")
      .filter((x) => x.includes("hire-browser.mjs:"))
      .map((x) => x.split("mjs:").pop().slice(0, 7)),
  );
  throw Error(
    "Equipment journey failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack?.split("hire-browser.mjs:").pop()?.split(")")[0].slice(0, 8),
  );
} finally {
  await browser.close();
}
