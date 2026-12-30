import { chromium, expect } from "@playwright/test";
const { PM_TEST_ORIGIN, PM_TEST_EMAIL, PM_TEST_PHONE, PM_TEST_OTP } =
  process.env;
for (const address of [PM_TEST_ORIGIN, PM_TEST_OTP])
  if (new URL(address).hostname !== "127.0.0.1")
    throw Error("Disposable loopback harness required");
const browser = await chromium.launch();
try {
  const page = await browser.newPage();
  const seen = [];
  page.on("response", (r) => {
    if (r.url().includes("/session/"))
      seen.push([r.url().split("/").pop(), r.status()]);
  });
  page.on("pageerror", (err) => console.error(err.name));
  try {
    await page.goto(PM_TEST_ORIGIN);
    await page.getByText("Create a manager account").click();
    await page.getByLabel("Full name").fill("Nora Ade");
    await page.getByLabel("Email", { exact: true }).fill(PM_TEST_EMAIL);
    await page.getByLabel("Phone with country code").fill(PM_TEST_PHONE);
    await page.getByText("Send code").click();
    await page.getByLabel("Verification code").waitFor();
    let code = "";
    await expect
      .poll(
        async () => {
          code = await (await fetch(PM_TEST_OTP + "/otp")).text();
          return /^\d{6}$/.test(code);
        },
        { timeout: 60000 },
      )
      .toBe(true);
    await page.getByLabel("Verification code").fill(code);
    await page.getByText("Verify code").click();
    await page.getByRole("heading", { name: "Today, Nora" }).waitFor();
    await page.getByText("Skip tour").click();
    await expect(page.getByText("Skip tour")).toHaveCount(0);
    await page.reload();
    await page.getByRole("heading", { name: "Today, Nora" }).waitFor();
    await expect
      .poll(() => seen.filter(([id, s]) => id === "P269" && s === 200).length)
      .toBeGreaterThanOrEqual(2);
    await expect(page.getByText("Skip tour")).toHaveCount(0);
    page.setDefaultTimeout(15000);
    const click = async (name) =>
      page.getByRole("button", { name, exact: true }).click();
    const confirm = async (name) => {
      await click(name);
      await page
        .getByRole("dialog")
        .getByRole("button", { name: "Confirm", exact: true })
        .click();
    };
    const saved = async (ref, fn) => {
      const result = page.waitForResponse(
        (r) => r.url().endsWith("/session/" + ref),
        { timeout: 25000 },
      );
      await fn();
      const r = await result;
      if (!r.ok()) throw Error(ref + " failed");
      await page.getByRole("heading", { name: "Your practice" }).waitFor();
    };
    await click("Practice");
    await saved("P263", () => confirm("Open verification case"));
    await page.getByLabel("Verification document").setInputFiles({
      name: "test.pdf",
      mimeType: "application/pdf",
      buffer: Buffer.from(
        "%PDF-1.7\n" + "manager identity fixture ".repeat(200),
      ),
    });
    await click("Attach evidence");
    await page.getByText(/Evidence attached/).waitFor({ timeout: 55000 });
    await saved("P266", () => confirm("Submit verification"));
    await expect
      .poll(
        async () => {
          if (await page.getByText("Verified", { exact: true }).count())
            return true;
          await click("Refresh");
          return false;
        },
        { timeout: 75000, intervals: [1200, 2200, 4000] },
      )
      .toBe(true);
    await saved("P229", () => click("Save profile"));
    await page.getByLabel("Service region").fill("NG-LA");
    await saved("P251", () => click("Add service area"));
    await page.getByLabel("Capacity region").fill("NG-LA");
    await page.getByLabel("Maximum units").fill("20");
    await saved("P043", () => click("Set capacity"));
    await page.getByText("Create service package", { exact: true }).click();
    await page.getByLabel("Package name").fill("Nora management");
    await page.getByLabel("Short code").fill("LONG_LET");
    await saved("P156", () => click("Save package"));
    await saved("P159", () => confirm("Publish package"));
    await page.getByText("Add a price book", { exact: true }).click();
    await page.getByLabel("Pricing region").fill("NG-LA");
    await page.getByLabel("Fee in selected currency").fill("50000");
    await saved("P172", () => click("Save price"));
    await saved("P175", () => confirm("Publish price"));
    await page.getByRole("checkbox").check();
    await saved("P231", () => confirm("Publish profile"));
    await page.getByRole("button", { name: "Pause public profile" }).waitFor();
    await saved("P230", () => confirm("Pause public profile"));
    await page.getByRole("button", { name: "Publish profile" }).waitFor();
    await page.locator("button.avatar").click();
    await page.getByText("Link another Ownesto account").click();
    await page.getByLabel("Other application").selectOption("marketplace");
    await page
      .getByLabel("Other Ownesto ID")
      .fill(process.env.PM_TEST_CUSTOMER);
    await page
      .getByLabel("Reason for sharing")
      .fill("Confirm the status of my account");
    await page.getByLabel("Verification status", { exact: true }).check();
    await confirm("Request link");
    await page.getByRole("button", { name: "Cancel request" }).waitFor();
    await confirm("Cancel request");
    await page.getByText("Cancelled", { exact: true }).waitFor();
    await click("Linked accounts");
    await page
      .getByText("No records here yet.", { exact: true })
      .first()
      .waitFor();
    await click("Consent history");
    await page.getByText(/Cancelled · Marketplace/).waitFor();
    await click("Alerts");
    await expect
      .poll(() => seen.some(([ref, s]) => ref === "P273" && s === 200))
      .toBe(true);
    await page.locator("aside").getByText("Sign out", { exact: true }).click();
    await page.getByText("Welcome back").waitFor();
    expect(seen).toContainEqual(["P270", 200]);
    expect(seen).toContainEqual(["P035", 200]);
    expect(
      seen
        .slice(seen.findIndex(([ref]) => ref === "P035"))
        .filter(([ref, s]) => s >= 400 && !(ref === "P228" && s === 404)),
    ).toEqual([]);
  } catch (error) {
    console.error(JSON.stringify(seen));
    throw Error(
      "Browser assertion failed: " +
        error.name +
        " at " +
        error.stack
          ?.split("signed-browser.mjs:")
          .pop()
          ?.split(")")[0]
          .slice(0, 8),
    );
  }
} finally {
  await browser.close();
}
